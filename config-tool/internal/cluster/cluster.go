// Package cluster reads kubeconfig files to offer kube contexts. Only the clients built by Connect
// reach a cluster, and they are read-only. It never writes a file.
package cluster

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

// home is the "~" a user may type for the home directory, alone or followed by a separator.
const home = "~"

// maxKubeconfigBytes caps every kubeconfig read; real files with embedded certificates stay
// far below it, while a mistyped path to a huge file must not be loaded whole.
const maxKubeconfigBytes = 8 << 20

var (
	// ErrKubeconfigNotFound reports a kubeconfig path that is missing, unreadable or not a regular
	// file; the wrapped error says which.
	ErrKubeconfigNotFound = errors.New("cannot read kubeconfig")
	// ErrKubeconfigTooLarge reports a kubeconfig above maxKubeconfigBytes.
	ErrKubeconfigTooLarge = errors.New("kubeconfig too large")
)

// Kubeconfig is what the Target stage needs from the kubeconfig files: names only, no credentials
// and no server URLs.
type Kubeconfig struct {
	// Paths are the files actually read, in precedence order.
	Paths    []string `json:"paths"`
	Contexts []string `json:"contexts"`
	Current  string   `json:"current"`
}

// Contexts lists the contexts of explicitPath, or under clientcmd's default loading rules
// (KUBECONFIG, else ~/.kube/config) when it is empty. Missing default files are skipped; a missing
// explicitPath, or any file that is not a regular one, yields an error wrapping ErrKubeconfigNotFound.
// A relative explicitPath is resolved against the working directory, and Paths holds the result.
func Contexts(explicitPath string) (Kubeconfig, error) {
	paths, config, err := load(explicitPath)
	if err != nil {
		return Kubeconfig{}, err
	}
	return summarize(paths, config), nil
}

// load reads explicitPath, or the default precedence when it is empty, and returns the files read
// with their merged config. Relative file references in it are resolved against their own file.
func load(explicitPath string) ([]string, *clientcmdapi.Config, error) {
	if explicitPath == "" {
		return fromPrecedence(clientcmd.NewDefaultClientConfigLoadingRules().GetLoadingPrecedence())
	}
	path, err := expandHome(explicitPath)
	if err != nil {
		return nil, nil, err
	}
	// The browser cannot see the tool's working directory, so report the file actually read.
	if path, err = filepath.Abs(path); err != nil {
		return nil, nil, fmt.Errorf("resolve %s: %w", explicitPath, err)
	}
	config, err := loadFile(path)
	if err != nil {
		return nil, nil, err
	}
	return []string{path}, config, nil
}

// fromPrecedence merges the existing files of precedence with clientcmd's rules: the first file
// that sets a context, cluster, user or current-context wins. Only a file that does not exist is
// skipped; every other one is read through readRegular, so it gets the same checks as an explicit path.
func fromPrecedence(precedence []string) ([]string, *clientcmdapi.Config, error) {
	existing := []string{}
	merged := clientcmdapi.NewConfig()
	for _, path := range precedence {
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		config, err := loadFile(path)
		if err != nil {
			return nil, nil, err
		}
		keepFirst(merged.Contexts, config.Contexts)
		keepFirst(merged.Clusters, config.Clusters)
		keepFirst(merged.AuthInfos, config.AuthInfos)
		if merged.CurrentContext == "" {
			merged.CurrentContext = config.CurrentContext
		}
		existing = append(existing, path)
	}
	return existing, merged, nil
}

// loadFile parses the kubeconfig at path and resolves its relative file references against it,
// as clientcmd.LoadFromFile does, but through readRegular.
func loadFile(path string) (*clientcmdapi.Config, error) {
	data, err := readRegular(path)
	if err != nil {
		return nil, err
	}
	config, err := clientcmd.Load(data)
	if err != nil {
		return nil, fmt.Errorf("read kubeconfig %s: %w", path, err)
	}
	for _, c := range config.Clusters {
		c.LocationOfOrigin = path
	}
	for _, a := range config.AuthInfos {
		a.LocationOfOrigin = path
	}
	for _, c := range config.Contexts {
		c.LocationOfOrigin = path
	}
	if err := clientcmd.ResolveLocalPaths(config); err != nil {
		return nil, fmt.Errorf("read kubeconfig %s: %w", path, err)
	}
	return config, nil
}

// keepFirst adds the entries of src that dst does not have yet.
func keepFirst[V any](dst, src map[string]V) {
	for name, v := range src {
		if _, ok := dst[name]; !ok {
			dst[name] = v
		}
	}
}

// readRegular reads path, which must pass checkFile. The check comes before the open, so a FIFO
// or device such as /dev/zero can neither block nor fill memory.
func readRegular(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err := checkFile(path, info, err); err != nil {
		return nil, err
	}
	return readOpened(path)
}

// readOpened opens path without blocking and re-checks what it opened, since the path may have
// been swapped for a FIFO or device after readRegular's stat.
func readOpened(path string) ([]byte, error) {
	f, err := os.OpenFile(path, openFlags, 0)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrKubeconfigNotFound, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err := checkFile(path, info, err); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(f, maxKubeconfigBytes+1))
	switch {
	case err != nil:
		return nil, fmt.Errorf("%w: %w", ErrKubeconfigNotFound, err)
	case len(data) > maxKubeconfigBytes:
		return nil, fmt.Errorf("%w: %s exceeds %d bytes", ErrKubeconfigTooLarge, path, maxKubeconfigBytes)
	}
	return data, nil
}

func checkFile(path string, info os.FileInfo, err error) error {
	switch {
	case err != nil:
		return fmt.Errorf("%w: %w", ErrKubeconfigNotFound, err)
	case !info.Mode().IsRegular():
		return fmt.Errorf("%w: %s is not a regular file", ErrKubeconfigNotFound, path)
	case info.Size() > maxKubeconfigBytes:
		return fmt.Errorf("%w: %s exceeds %d bytes", ErrKubeconfigTooLarge, path, maxKubeconfigBytes)
	}
	return nil
}

func summarize(paths []string, config *clientcmdapi.Config) Kubeconfig {
	contexts := make([]string, 0, len(config.Contexts))
	for name := range config.Contexts {
		contexts = append(contexts, name)
	}
	slices.Sort(contexts)
	return Kubeconfig{Paths: paths, Contexts: contexts, Current: config.CurrentContext}
}

// expandHome replaces a leading "~", "~/" or (on Windows) "~\" with the home directory.
func expandHome(path string) (string, error) {
	rest, ok := strings.CutPrefix(path, home)
	if !ok || (rest != "" && rest[0] != '/' && rest[0] != filepath.Separator) {
		return path, nil
	}
	dir, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("expand %s: %w", path, err)
	}
	return filepath.Join(dir, rest), nil
}
