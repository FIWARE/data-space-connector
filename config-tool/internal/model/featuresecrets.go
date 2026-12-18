package model

import (
	"errors"
	"fmt"
	"slices"

	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// Values a FeatureSecret takes; doc/config-tool/SECRETS.md names the classes.
const (
	// SecretClassBootstrap is class A: a bootstrap credential the chart generates itself.
	SecretClassBootstrap = "bootstrap"
	// SecretCreatorJob is a chart Job that writes the Secret once.
	SecretCreatorJob = "job"
	// SecretRotationNever keeps the first value for the release's lifetime.
	SecretRotationNever = "never"
	// SecretOtherwiseUser makes the user create the Secret while a creating switch is off.
	SecretOtherwiseUser = "user"
)

// FeatureSecret is a Secret a feature's workload reads and its chart creates (ADR 0048). Paths are values leaves, read
// from the composed values with the chart default as fallback; the tool never reads or writes the Secret's content.
type FeatureSecret struct {
	// Name is the chart's default name; NameFrom, when set, is the leaf the chart reads the name from instead.
	Name     string   `yaml:"name"`
	NameFrom string   `yaml:"nameFrom"`
	Keys     []string `yaml:"keys"`
	Purpose  string   `yaml:"purpose"`
	Class    string   `yaml:"class"`
	// NeededWhen is the leaf that turns the consuming workload on; while it is not true nothing is listed.
	NeededWhen string        `yaml:"neededWhen"`
	CreatedBy  SecretCreator `yaml:"createdBy"`
	Rotation   string        `yaml:"rotation"`
	// Otherwise is SecretOtherwiseUser when the user creates the Secret while a switch is off; empty lists nothing then.
	Otherwise string `yaml:"otherwise"`
	// KeyRules rename or gate single entries of Keys, as the chart's templates do.
	KeyRules []SecretKeyRule `yaml:"keyRules"`
}

// SecretKeyRule is how the chart names or writes one of a FeatureSecret's Keys: NameFrom is the leaf that renames the
// key, When the leaf that must be set (true, or not empty) for the chart to write it at all.
type SecretKeyRule struct {
	Key      string `yaml:"key"`
	NameFrom string `yaml:"nameFrom"`
	When     string `yaml:"when"`
}

// SecretCreator says what in the chart creates a FeatureSecret: Kind, while every one of Switches reads true.
type SecretCreator struct {
	Kind     string   `yaml:"kind"`
	Switches []string `yaml:"switches"`
}

// Paths are the values leaves s reads: NameFrom when set, NeededWhen, the switches and the key rules' leaves.
func (s FeatureSecret) Paths() []string {
	var out []string
	if s.NameFrom != "" {
		out = append(out, s.NameFrom)
	}
	out = append(append(out, s.NeededWhen), s.CreatedBy.Switches...)
	for _, r := range s.KeyRules {
		for _, path := range []string{r.NameFrom, r.When} {
			if path != "" {
				out = append(out, path)
			}
		}
	}
	return out
}

// checkFeatureSecrets refuses an incomplete entry, an unknown class, creator, rotation or otherwise, and a bad path.
func checkFeatureSecrets(secrets []FeatureSecret) error {
	seen := map[string]int{}
	for i, s := range secrets {
		if err := checkFeatureSecret(s); err != nil {
			return fmt.Errorf("secrets[%d]: %w", i, err)
		}
		if j, dup := seen[s.Name]; dup {
			return fmt.Errorf("secrets[%d]: name %q is already used by secrets[%d]", i, s.Name, j)
		}
		seen[s.Name] = i
	}
	return nil
}

func checkFeatureSecret(s FeatureSecret) error {
	switch {
	case s.Name == "":
		return errors.New("name is missing")
	case len(s.Keys) == 0:
		return errors.New("keys are missing")
	case s.Purpose == "":
		return errors.New("purpose is missing")
	case s.Class != SecretClassBootstrap:
		return fmt.Errorf("class %q is not %q", s.Class, SecretClassBootstrap)
	case s.NeededWhen == "":
		return errors.New("neededWhen is missing")
	case s.CreatedBy.Kind != SecretCreatorJob:
		return fmt.Errorf("createdBy.kind %q is not %q", s.CreatedBy.Kind, SecretCreatorJob)
	case len(s.CreatedBy.Switches) == 0:
		return errors.New("createdBy.switches are missing")
	case s.Rotation != SecretRotationNever:
		return fmt.Errorf("rotation %q is not %q", s.Rotation, SecretRotationNever)
	case s.Otherwise != "" && s.Otherwise != SecretOtherwiseUser:
		return fmt.Errorf("otherwise %q is neither empty nor %q", s.Otherwise, SecretOtherwiseUser)
	}
	ruled := map[string]bool{}
	for i, r := range s.KeyRules {
		switch {
		case !slices.Contains(s.Keys, r.Key):
			return fmt.Errorf("keyRules[%d]: key %q is not in keys", i, r.Key)
		case ruled[r.Key]:
			return fmt.Errorf("keyRules[%d]: key %q already has a rule", i, r.Key)
		case r.NameFrom == "" && r.When == "":
			return fmt.Errorf("keyRules[%d]: neither nameFrom nor when is set", i)
		}
		ruled[r.Key] = true
	}
	for _, path := range s.Paths() {
		p, err := roundtrip.ParsePath(path)
		if err != nil {
			return err
		}
		if len(p) == 0 || hasWildcard(p) {
			return fmt.Errorf("path %q is not one leaf", path)
		}
	}
	return nil
}
