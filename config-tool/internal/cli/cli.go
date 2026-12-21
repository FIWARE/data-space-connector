// Package cli is the command-line front end of dsc-config; it calls the same core as the GUI.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/FIWARE/data-space-connector/config-tool/internal/atomicfile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/check"
	"github.com/FIWARE/data-space-connector/config-tool/internal/gate"
	"github.com/FIWARE/data-space-connector/config-tool/internal/helmrender"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/overrides"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	"github.com/FIWARE/data-space-connector/config-tool/internal/trial"
	"github.com/FIWARE/data-space-connector/config-tool/internal/validate"
	"github.com/FIWARE/data-space-connector/config-tool/internal/version"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
	trialdata "github.com/FIWARE/data-space-connector/config-tool/trial"
)

const (
	binaryName = "dsc-config"
	// stdoutPath as --output writes the values to standard output.
	stdoutPath = "-"
	// pathLineSuffix names a finding's line in the composed file.
	pathLineSuffix = " (line %d)"
	flagProfile    = "profile"
	flagOutput     = "output"
	flagNoBrowser  = "no-browser"
	flagTrial      = "trial"
	flagOutputDir  = "output-dir"
	flagChartDir   = "chart-dir"
	// quickStartURL is the Quick Start guide that installs the trial releases.
	quickStartURL = "https://github.com/FIWARE/data-space-connector/blob/main/doc/deployment-integration/local-deployment/LOCAL.MD"
	warningPrefix = "warning: "
	// sourceNotLoaded and sourceChanged word the GUI's notes on reopening a profile (README § Profiles).
	sourceNotLoaded = "overrides not loaded: %s cannot be loaded (%v); rendering the answers alone"
	sourceChanged   = "overrides loaded from %s, which has changed since the profile was saved"
	// firstStageNumber is the number the wizard shows for the first stage of model's stage order.
	firstStageNumber = 1
)

var (
	// errGeneratePending answers a profile that renders until writing the values file is wired in.
	errGeneratePending = errors.New("writing values.yaml lands with US-7.1")
	// errBlockingFindings refuses a profile with an error finding; warnings never block.
	errBlockingFindings = errors.New("error findings block generate")
)

// GUIOptions are the root command's settings for the GUI.
type GUIOptions struct {
	// NoBrowser only prints the URL instead of also opening a browser.
	NoBrowser bool
	// ChartDir is --chart-dir: the chart L3 renders; empty looks for charts/<chart> above the working directory.
	ChartDir string
	Stdout   io.Writer
	Stderr   io.Writer
}

// chartFinder resolves --chart-dir to the chart L3 renders for a chart name; tests swap it.
var chartFinder = helmrender.Finder

// GUIRunner starts the GUI and blocks until it is closed or ctx is cancelled.
type GUIRunner func(ctx context.Context, opts GUIOptions) error

// NewRootCommand builds the dsc-config command tree; runGUI runs when no subcommand is given.
func NewRootCommand(runGUI GUIRunner) *cobra.Command {
	var noBrowser bool
	var chartDir string
	root := &cobra.Command{
		Use:   binaryName,
		Short: "Guided configuration of the FIWARE Data Space Connector charts",
		Long: binaryName + " produces a values.yaml for a chart of the FIWARE Data Space Connector\n" +
			"(data-space-connector or trust-anchor); a profile names its chart.\n" +
			"Without a subcommand it starts the GUI; the subcommands run headless.",
		Version:       fmt.Sprintf("%s (%s)", version.Version, version.Commit),
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runGUI(cmd.Context(), GUIOptions{NoBrowser: noBrowser, ChartDir: chartDir, Stdout: cmd.OutOrStdout(), Stderr: cmd.ErrOrStderr()})
		},
	}
	root.Flags().BoolVar(&noBrowser, flagNoBrowser, false, "only print the URL of the GUI, do not open a browser")
	root.PersistentFlags().StringVar(&chartDir, flagChartDir, "",
		"chart directory the template render (L3) uses; default: charts/<chart> in a checkout above the working directory")
	root.SetVersionTemplate(binaryName + " {{.Version}}\n")
	root.AddCommand(newGenerateCommand(&chartDir), newValidateCommand(&chartDir))
	return root
}

func newGenerateCommand(chartDir *string) *cobra.Command {
	var profilePath, outputPath, outputDir string
	var withTrial bool
	cmd := &cobra.Command{
		Use:   "generate",
		Short: "Render a values.yaml from a profile, or the local trial's three, without the GUI",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if withTrial {
				return generateTrial(cmd.OutOrStdout(), cmd.ErrOrStderr(), outputDir)
			}
			if err := renderProfile(cmd.Context(), cmd.ErrOrStderr(), profilePath, bundles.FS, chartFinder(*chartDir)); err != nil {
				return fmt.Errorf("generate: %w", err)
			}
			return fmt.Errorf("generate: %w", errGeneratePending)
		},
	}
	cmd.Flags().StringVarP(&profilePath, flagProfile, "p", "", "profile (.dscprofile.yaml) holding the answers")
	cmd.Flags().StringVarP(&outputPath, flagOutput, "o", stdoutPath, "file to write the values.yaml to, "+stdoutPath+" for stdout")
	cmd.Flags().BoolVar(&withTrial, flagTrial, false, "write the local trial's trust-anchor, provider and consumer values files")
	cmd.Flags().StringVar(&outputDir, flagOutputDir, ".", "directory to write the --"+flagTrial+" values files to")
	cmd.MarkFlagsOneRequired(flagProfile, flagTrial)
	cmd.MarkFlagsMutuallyExclusive(flagTrial, flagProfile)
	cmd.MarkFlagsMutuallyExclusive(flagTrial, flagOutput)
	cmd.MarkFlagsMutuallyExclusive(flagProfile, flagOutputDir)
	return cmd
}

// generateTrial writes the local trial's values files to dir, never overwriting. Every production
// warning goes to stderr first, so a refused or failed write still shows them.
func generateTrial(stdout, stderr io.Writer, dir string) error {
	for _, w := range trial.Warnings() {
		msg := warningPrefix + w.Message
		if w.Link != "" {
			msg += " See " + w.Link
		}
		fmt.Fprintln(stderr, msg)
	}
	t, err := trial.Load(trialdata.FS)
	if err != nil {
		return fmt.Errorf("generate: %w", err)
	}
	outs, err := trial.Render(t, trialdata.FS, version.Version)
	if err != nil {
		return fmt.Errorf("generate: %w", err)
	}
	paths, err := trial.WriteAll(dir, outs)
	if err != nil {
		return fmt.Errorf("generate: %w", err)
	}
	for _, p := range paths {
		fmt.Fprintln(stdout, p)
	}
	fmt.Fprintln(stdout, "Install them as the Quick Start does: "+quickStartURL)
	return nil
}

// loadProfile reads the profile at path and refuses it unless it is complete enough to render:
// beyond the structural checks of save and open, every Target field must be answered and well-formed.
// It returns the shipped bundle the profile names and every shipped bundle.
func loadProfile(path string, models fs.FS) (profile.Profile, model.Bundle, []model.Bundle, error) {
	p, err := profile.ReadFile(path)
	if err != nil {
		return profile.Profile{}, model.Bundle{}, nil, err
	}
	shipped, err := model.Versions(models)
	if err != nil {
		return profile.Profile{}, model.Bundle{}, nil, err
	}
	errs := p.Validate(shipped)
	for _, e := range p.Target.Validate() {
		e.Field = profile.TargetFieldPrefix + e.Field
		if !slices.Contains(errs, e) {
			errs = append(errs, e)
		}
	}
	if len(errs) == 0 {
		// Validate refuses a profile whose bundle is not shipped.
		i := slices.IndexFunc(shipped, func(b model.Bundle) bool { return b.Chart == p.Model.Chart && b.Version == p.Model.Version })
		return p, shipped[i], shipped, nil
	}
	msgs := make([]string, len(errs))
	for i, e := range errs {
		msgs[i] = e.Error()
	}
	return profile.Profile{}, model.Bundle{}, nil, fmt.Errorf("%s: %w", path, &invalidProfileError{msgs})
}

// renderProfile runs the gate (ADR 0049) over the profile at path, so bundle and profile errors surface before
// anything is written. Every finding goes to stderr; an error of any layer fails, a warning never does.
func renderProfile(ctx context.Context, stderr io.Writer, path string, models fs.FS, chartDir func(string) string) error {
	in, err := prepare(stderr, path, models)
	if err != nil {
		return err
	}
	in.ChartDir = chartDir(in.Bundle.Chart)
	res := gate.Validate(ctx, in)
	for _, f := range res.Findings {
		fmt.Fprintln(stderr, findingLine(f))
	}
	if res.Blocking {
		return fmt.Errorf("%s: %w", path, errBlockingFindings)
	}
	return nil
}

// findingLine is a finding as generate prints it: severity, layer (with template:line for L3), stage, field, message
// and doc; empty parts are left out.
func findingLine(f check.Finding) string {
	where := string(f.Layer)
	if f.Template != "" {
		where += " " + f.Template
		// A YAML parse error names the template but has no line.
		if f.Line > 0 {
			where += fmt.Sprintf(":%d", f.Line)
		}
	}
	line := fmt.Sprintf("%s [%s]: Stage %d %s, ", f.Severity, where, f.Stage.Rank()+firstStageNumber, stageLabel(f.Stage))
	if f.Field != "" {
		line += f.Field + ": "
	}
	// The values path is a detail of a finding attributed to an answer; an override's field already names it.
	if f.Path != "" && f.Field != model.OverridesFieldPrefix+f.Path {
		line += f.Path + ": "
	}
	line += f.Message
	if f.PathLine > 0 {
		line += fmt.Sprintf(pathLineSuffix, f.PathLine)
	}
	if f.Doc != "" {
		line += " (" + f.Doc + ")"
	}
	return line
}

// rendering is what the CLI computes for a profile; POST /api/render computes the same for the same profile and file.
// It keeps the settled profile, bundle and catalogue so a caller that reports pins can compute them; generate does not.
// values is the tree composed over the source file's overrides layer, the bytes generate will write (US-7.1).
type rendering struct {
	tree      render.Tree
	values    []byte
	findings  []check.Finding
	profile   profile.Profile
	bundle    model.Bundle
	catalogue model.Bundle
}

// prepare loads the profile at path, settles it and renders it over its source file's overrides layer (ADR 0046):
// the gate's input without a chart directory or a scan, which the CLI never has.
func prepare(stderr io.Writer, path string, models fs.FS) (gate.Input, error) {
	p, b, shipped, err := loadProfile(path, models)
	if err != nil {
		return gate.Input{}, err
	}
	cat, err := p.FeatureCatalogue(shipped)
	if err != nil {
		return gate.Input{}, fmt.Errorf("%s: %w", path, err)
	}
	res := loadSource(stderr, path, p, b)
	opts := render.Options{Overrides: res, Catalogue: cat}
	p = ownership.Settle(b, p, res)
	tree, err := render.Render(b, p, opts)
	if err != nil {
		return gate.Input{}, fmt.Errorf("%s: %w", path, err)
	}
	layer := overrides.Empty(b.Guard())
	if res != nil {
		if layer, err = overrides.FromLoad(res, b.Guard()); err != nil {
			return gate.Input{}, fmt.Errorf("%s: %w", path, err)
		}
	}
	chart, err := model.ChartCopy(models, b.Version)
	if err != nil {
		return gate.Input{}, fmt.Errorf("%s: %w", path, err)
	}
	return gate.Input{Bundle: b, Profile: p, Options: opts, Tree: tree, Layer: layer, Chart: chart}, nil
}

// renderOutput is L1 and L2 of the profile at path, as POST /api/render reports them.
func renderOutput(stderr io.Writer, path string, models fs.FS) (rendering, error) {
	in, err := prepare(stderr, path, models)
	if err != nil {
		return rendering{}, err
	}
	// The CLI never scans, so only the declared shared cluster refuses, and only as a warning.
	findings, err := check.Evaluate(in.Bundle, in.Profile, in.Options, in.Env)
	if err != nil {
		return rendering{}, fmt.Errorf("%s: %w", path, err)
	}
	values, composed, err := compose(in)
	if err != nil {
		return rendering{}, fmt.Errorf("%s: %w", path, err)
	}
	findings = append(findings, composed...)
	check.Sort(findings)
	return rendering{tree: in.Tree, values: values, findings: findings, profile: in.Profile, bundle: in.Bundle,
		catalogue: in.Options.Catalogue}, nil
}

// compose composes in's tree over its overrides layer and validates the result against the embedded chart copy and
// the rules over composed values, as POST /api/render does (ADR 0047, Decision 7).
func compose(in gate.Input) ([]byte, []check.Finding, error) {
	composed, findings, err := overrides.Check(in.Layer, in.Tree, in.Bundle, in.Chart)
	if err != nil {
		return nil, nil, err
	}
	values, err := validate.Coalesced(in.Chart, composed.Bytes, in.Layer.Root())
	if err != nil {
		return nil, nil, err
	}
	valueFindings, err := check.Values(in.Bundle, in.Options.Catalogue, in.Profile, values)
	if err != nil {
		return nil, nil, err
	}
	return composed.Bytes, overrides.Locate(append(findings, valueFindings...), composed), nil
}

// loadSource loads the values file the profile at path references, resolved against its directory; nil without
// one. Like reopening the profile in the GUI, a missing, broken or changed file is a warning on stderr, never a failure.
func loadSource(stderr io.Writer, path string, p profile.Profile, b model.Bundle) *load.Result {
	if p.Source == nil {
		return nil
	}
	name := filepath.Join(filepath.Dir(path), p.Source.File)
	res, err := readSource(name, p.Source.Root, b)
	if err != nil {
		fmt.Fprintf(stderr, warningPrefix+sourceNotLoaded+"\n", name, err)
		return nil
	}
	if res.Report.SHA256 != p.Source.SHA256 {
		fmt.Fprintf(stderr, warningPrefix+sourceChanged+"\n", name)
	}
	return res
}

// readSource loads the values file name under root against b.
func readSource(name, root string, b model.Bundle) (*load.Result, error) {
	src, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	r, err := roundtrip.ParsePath(root)
	if err != nil {
		return nil, err
	}
	return load.Load(src, name, []model.Bundle{b}, load.Options{Root: &r, Bundle: &b})
}

// stageLabel is the wizard's rail label of s, which is its id capitalized.
func stageLabel(s model.Stage) string {
	id := string(s)
	if id == "" {
		return id
	}
	return strings.ToUpper(id[:1]) + id[1:]
}

// invalidProfileError lists every field error of a profile generate refuses.
type invalidProfileError struct {
	msgs []string
}

func (e *invalidProfileError) Error() string {
	return "invalid profile: " + strings.Join(e.msgs, "; ")
}

// outputExistsError refuses an existing output file; it matches fs.ErrExist.
type outputExistsError struct {
	path string
}

func (e *outputExistsError) Error() string {
	return e.path + " exists; merging into an existing values file arrives with the render epic"
}

func (e *outputExistsError) Unwrap() error { return fs.ErrExist }

// writeOutput writes data to stdout or to a new file at path; an existing path, symlinks
// included, is refused and left untouched, and a failed write removes the file it created.
func writeOutput(stdout io.Writer, path string, data []byte) error {
	if path == stdoutPath {
		_, err := stdout.Write(data)
		return err
	}
	// The bytes come from overrides.Compose, which merges the render under the overrides layer so the overrides win
	// (ADR 0047); replacing an existing file lands with US-7.1.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, roundtrip.ValuesFileMode)
	if errors.Is(err, fs.ErrExist) {
		return &outputExistsError{path}
	}
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

// replaceOutput applies edit to the existing values file at path and replaces it atomically,
// keeping its mode and every byte edit does not touch (ADR 0023). A symlink is refused.
func replaceOutput(path string, edit func(*roundtrip.Document) error) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%s: %w", path, atomicfile.ErrSymlink)
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	doc, err := roundtrip.Parse(src)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := edit(doc); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	out, err := doc.Write()
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return atomicfile.Write(path, out, roundtrip.ValuesFileMode, true)
}

// Execute runs dsc-config with the process arguments and returns the exit code.
func Execute(ctx context.Context) int {
	return run(ctx, NewRootCommand(runGUI), os.Args[1:], os.Stderr)
}

func run(ctx context.Context, root *cobra.Command, args []string, stderr io.Writer) int {
	root.SetArgs(args)
	if err := root.ExecuteContext(ctx); err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", binaryName, err)
		return 1
	}
	return 0
}
