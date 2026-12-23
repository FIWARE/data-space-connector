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
	"github.com/FIWARE/data-space-connector/config-tool/internal/export"
	"github.com/FIWARE/data-space-connector/config-tool/internal/gate"
	"github.com/FIWARE/data-space-connector/config-tool/internal/helmrender"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/nextsteps"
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
	flagOverwrite  = "overwrite"
	flagChartDir   = "chart-dir"
	// quickStartURL is the Quick Start guide that installs the trial releases.
	quickStartURL = "https://github.com/FIWARE/data-space-connector/blob/main/doc/deployment-integration/local-deployment/LOCAL.MD"
	warningPrefix = "warning: "
	// sourceNotLoaded and sourceChanged word the GUI's notes on reopening a profile (README § Profiles).
	sourceNotLoaded = "overrides not loaded: %s cannot be loaded (%v); rendering the answers alone"
	sourceChanged   = "overrides loaded from %s, which has changed since the profile was saved"
	// heldAnswers names the answers ADR 0051 § 8 holds: cleared, but their keys sit in an edited generated run.
	heldAnswers = "%s keeps the keys of answers the profile no longer holds (%s) until Review's Remove or an editor deletes them"
	// notSource warns that an existing output other than the profile's source is only the merge target (ADR 0051 § 1).
	notSource = "%s is not the profile's source %s: generating over it without the source's records, so it retires nothing"
	// profileUpdated, sourceStays and noSourceStays report ADR 0051 § 6's repoint rule after a file was written.
	profileUpdated = "%s updated: its source is now %s"
	sourceStays    = "%s not updated: its source stays %s"
	noSourceStays  = "%s not updated: it keeps no source, as %s is not in its directory"
	// writtenLine reports one file of an export bundle: its action, then its path.
	writtenLine = "%s %s\n"
	// savedAs reports a bundle written outside the profile's directory (ADR 0052 § 2).
	savedAs = "%s unchanged: the new profile beside its values is %s; generate with --" + flagProfile + " %[2]s from now on"
	// firstStageNumber is the number the wizard shows for the first stage of model's stage order.
	firstStageNumber = 1
)

var (
	// errBlockingFindings refuses a profile with an error finding; warnings never block.
	errBlockingFindings = errors.New("error findings block generate")
	// errOutputIsProfile refuses an output that is a profile file, which generate would overwrite with values.
	errOutputIsProfile = errors.New("the output must not be a profile file (" + profile.FileSuffix + ")")
	// errForeignValues refuses a bundle onto a values file that is not the profile's source (ADR 0052 § 3).
	errForeignValues = errors.New("a values file exists there that is not the profile's source; " +
		"write it with -o, or choose another --" + flagOutputDir)
	// errBesideProfile refuses a bundle onto the values file of the profile beside it, as a save-as leaves it.
	errBesideProfile = errors.New("a values file exists there that belongs to the profile beside it")
	// errOverwriteNeedsBundle refuses --overwrite outside bundle mode, which is the only mode it applies to.
	errOverwriteNeedsBundle = errors.New("--" + flagOverwrite + " needs --" + flagProfile + " and --" + flagOutputDir)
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
	var withTrial, overwrite bool
	cmd := &cobra.Command{
		Use:   "generate",
		Short: "Write the values.yaml or the export bundle of a profile, or the local trial's three, without the GUI",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if withTrial {
				return generateTrial(cmd.OutOrStdout(), cmd.ErrOrStderr(), outputDir)
			}
			// The default "." is --trial's; a bundle needs the directory named.
			bundle := cmd.Flags().Changed(flagOutputDir)
			if overwrite && !bundle {
				return fmt.Errorf("generate: %w", errOverwriteNeedsBundle)
			}
			var err error
			if bundle {
				err = generateBundle(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), profilePath, outputDir, overwrite,
					bundles.FS, chartFinder(*chartDir))
			} else {
				err = generateProfile(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), profilePath, outputPath, bundles.FS,
					chartFinder(*chartDir))
			}
			if err != nil {
				return fmt.Errorf("generate: %w", err)
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&profilePath, flagProfile, "p", "", "profile (.dscprofile.yaml) holding the answers")
	cmd.Flags().StringVarP(&outputPath, flagOutput, "o", stdoutPath, "file to write only the values.yaml to, "+stdoutPath+" for stdout")
	cmd.Flags().BoolVar(&withTrial, flagTrial, false, "write the local trial's trust-anchor, provider and consumer values files")
	cmd.Flags().StringVar(&outputDir, flagOutputDir, ".", "existing directory to write the export bundle of --"+flagProfile+
		" (values, profile, "+nextsteps.FileName+") or the --"+flagTrial+" values files to")
	cmd.Flags().BoolVar(&overwrite, flagOverwrite, false, "with --"+flagOutputDir+": replace a profile or "+
		nextsteps.FileName+" there that is not this profile's; never another values file")
	cmd.MarkFlagsOneRequired(flagProfile, flagTrial)
	cmd.MarkFlagsMutuallyExclusive(flagTrial, flagProfile)
	cmd.MarkFlagsMutuallyExclusive(flagTrial, flagOutput)
	cmd.MarkFlagsMutuallyExclusive(flagOutput, flagOutputDir)
	cmd.MarkFlagsMutuallyExclusive(flagTrial, flagOverwrite)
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

// generateProfile writes the values file of the profile at path to output (stdoutPath for stdout) through the gate
// (ADR 0049) and export.Generate (ADR 0051). Every finding goes to stderr; an error of any layer writes nothing. An
// existing output is the layer it composes over. A file output repoints the profile's source under ADR 0051 § 6.
func generateProfile(ctx context.Context, stdout, stderr io.Writer, path, output string, models fs.FS,
	chartDir func(string) string) error {
	var target outputFile
	if output != stdoutPath {
		if strings.HasSuffix(output, profile.FileSuffix) || export.SameFile(path, output) {
			return fmt.Errorf("%s: %w", output, errOutputIsProfile)
		}
		exists, err := export.Existing(output)
		if err != nil {
			return err
		}
		target = outputFile{path: output, exists: exists}
	}
	in, res, err := gateProfile(ctx, stderr, path, target, models, chartDir)
	if err != nil {
		return err
	}
	printFindings(stderr, in.Input, res)
	if res.Blocking {
		return fmt.Errorf("%s: %w", path, errBlockingFindings)
	}
	out, err := export.Generate(export.NewInput(in.Bundle, in.Options.Catalogue, in.saved, path, in.Tree, in.Layer))
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := writeOutput(stdout, output, out.Bytes, target.exists); err != nil {
		return err
	}
	if output == stdoutPath {
		return nil
	}
	return recordWrite(stderr, path, in, output, out)
}

// recordWrite points the profile at path, as saved (see prepared), at out.Source, the evidence of writing output, when
// prepare decided the repoint (ADR 0051 § 6). Either way one stderr line says what happened to the profile.
func recordWrite(stderr io.Writer, path string, in prepared, output string, out export.Output) error {
	p := in.saved
	switch {
	case in.repoint:
		p = export.BundleProfile(in.bundles, p, out, output)
		if err := profile.WriteFile(path, p, true); err != nil {
			return err
		}
		fmt.Fprintf(stderr, profileUpdated+"\n", path, p.Source.File)
	case p.Source != nil:
		fmt.Fprintf(stderr, sourceStays+"\n", path, p.Source.File)
	default:
		fmt.Fprintf(stderr, noSourceStays+"\n", path, output)
	}
	return nil
}

// generateBundle writes the export bundle of the profile at path into dir (ADR 0052): NEXT_STEPS.md, the values file
// and the profile beside it, all or nothing, after the gate generateProfile runs. overwrite replaces a foreign profile
// or NEXT_STEPS.md, never a values file other than the profile's source.
func generateBundle(ctx context.Context, stdout, stderr io.Writer, path, dir string, overwrite bool, models fs.FS,
	chartDir func(string) string) error {
	// Validated first, so a profile Open refuses writes nothing whatever dir holds.
	p, _, _, err := loadProfile(path, models)
	if err != nil {
		return err
	}
	valuesName, profileName := export.BundleNames(path, p)
	valuesPath, profilePath := filepath.Join(dir, valuesName), filepath.Join(dir, profileName)
	nextPath := filepath.Join(dir, nextsteps.FileName)
	valuesExists, err := export.Existing(valuesPath)
	if err != nil {
		return err
	}
	if valuesExists && !export.IsSource(path, p, valuesPath) {
		return foreignValuesError(valuesPath, profilePath)
	}
	profileExists, err := export.Existing(profilePath)
	if err != nil {
		return err
	}
	ownProfile := export.SameFile(path, profilePath)
	ownNext, err := export.OwnNextSteps(nextPath, profileName, ownProfile || !profileExists)
	if err != nil {
		return err
	}
	in, res, err := gateProfile(ctx, stderr, path, outputFile{path: valuesPath, exists: valuesExists}, models, chartDir)
	if err != nil {
		return err
	}
	printFindings(stderr, in.Input, res)
	if res.Blocking {
		return fmt.Errorf("%s: %w", path, errBlockingFindings)
	}
	out, err := export.Generate(export.NewInput(in.Bundle, in.Options.Catalogue, in.saved, profilePath, in.Tree, in.Layer))
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	values, err := validate.Coalesced(in.Chart, out.Bytes, in.Layer.Root())
	if err != nil {
		return fmt.Errorf("%s: %w", valuesPath, err)
	}
	// No scan: the CLI never scans, so every dependency in mode cluster is listed as to verify.
	next, err := nextsteps.Render(nextsteps.Input{Bundle: in.Bundle, Catalogue: in.Options.Catalogue, Profile: in.Profile,
		ProfileName: profilePath, ValuesFile: valuesPath, Values: values, ToolVersion: version.Version})
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	prof, err := profile.Marshal(export.BundleProfile(in.bundles, in.saved, out, valuesPath))
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	written, err := export.WriteBundle([]export.BundleFile{
		{Kind: export.KindNextSteps, Path: nextPath, Data: next, Replace: ownNext},
		{Kind: export.KindValues, Path: valuesPath, Data: out.Bytes, Replace: valuesExists},
		{Kind: export.KindProfile, Path: profilePath, Data: prof, Replace: ownProfile},
	}, overwrite)
	var foreignValues *export.ValuesExistsError
	var foreign *export.BundleExistsError
	switch {
	case errors.As(err, &foreignValues):
		return foreignValuesError(foreignValues.Path, profilePath)
	case errors.As(err, &foreign):
		return fmt.Errorf("%w; --%s replaces them", err, flagOverwrite)
	case err != nil:
		return err
	}
	for _, w := range written {
		fmt.Fprintf(stdout, writtenLine, w.Action, w.Path)
	}
	if !ownProfile {
		fmt.Fprintf(stderr, savedAs+"\n", path, profilePath)
	}
	return nil
}

// foreignValuesError refuses a bundle onto valuesPath, which is not the source of the profile at -p. When it is the
// source of the bundle's profile at profilePath, as after a save-as, the hint is to generate from that profile.
func foreignValuesError(valuesPath, profilePath string) error {
	if p, err := profile.ReadFile(profilePath); err == nil && export.IsSource(profilePath, p, valuesPath) {
		return fmt.Errorf("%s: %w; generate with --%s %s", valuesPath, errBesideProfile, flagProfile, profilePath)
	}
	return fmt.Errorf("%s: %w", valuesPath, errForeignValues)
}

// gateProfile runs every layer of the gate over the profile at path, written to target (see prepare); prepare's
// warnings go to stderr.
func gateProfile(ctx context.Context, stderr io.Writer, path string, target outputFile, models fs.FS,
	chartDir func(string) string) (prepared, gate.Result, error) {
	in, err := prepare(stderr, path, target, models)
	if err != nil {
		return prepared{}, gate.Result{}, err
	}
	in.ChartDir = chartDir(in.Bundle.Chart)
	return in, gate.Validate(ctx, in.Input), nil
}

// printFindings writes one printFinding block per finding of r, labelling fields from in's bundle and catalogue.
func printFindings(w io.Writer, in gate.Input, r gate.Result) {
	for _, f := range r.Findings {
		printFinding(w, in.Bundle, in.Options.Catalogue, f)
	}
}

// Parts of a printed finding (README § Printed findings): a heading, then one indented line per non-empty part.
const (
	// severityWidth pads the severity to the longest one, so the layers line up.
	severityWidth  = len(model.SeverityWarning)
	stagePrefix    = "Stage %d %s"
	fieldSeparator = " › "
	detailIndent   = "  "
	consequenceTag = "Consequence: "
	keyTag         = "Key: "
	templateTag    = "Template: "
	docTag         = "Read more: "
	// templateLineSuffix appends a render finding's template line.
	templateLineSuffix = ":%d"
)

// printFinding writes f as generate and validate print it: severity, layer, stage and field, then the message,
// consequence, values key, template and doc, each on its own indented line and left out when empty.
// The field is labelled from b's foundations and dependencies or cat's features, else shown as its id.
func printFinding(w io.Writer, b, cat model.Bundle, f check.Finding) {
	head := fmt.Sprintf("%-*s [%s] "+stagePrefix, severityWidth, f.Severity, f.Layer, f.Stage.Rank()+firstStageNumber, stageLabel(f.Stage))
	if f.Field != "" {
		head += fieldSeparator + fieldName(b, cat, f.Field)
	}
	fmt.Fprintln(w, head)
	detail := func(tag, text string) {
		if text != "" {
			fmt.Fprintln(w, detailIndent+tag+strings.ReplaceAll(text, "\n", "\n"+detailIndent))
		}
	}
	detail("", f.Message)
	detail(consequenceTag, f.Consequence)
	if f.Path != "" {
		key := f.Path
		if f.PathLine > 0 {
			key += fmt.Sprintf(pathLineSuffix, f.PathLine)
		}
		detail(keyTag, key)
	}
	if f.Template != "" {
		tpl := f.Template
		// A YAML parse error names the template but has no line.
		if f.Line > 0 {
			tpl += fmt.Sprintf(templateLineSuffix, f.Line)
		}
		detail(templateTag, tpl)
	}
	detail(docTag, f.Doc)
}

// fieldName is "<label> (<field>)" when b or cat labels field, else field itself.
func fieldName(b, cat model.Bundle, field string) string {
	if label := fieldLabel(b, cat, field); label != "" {
		return label + " (" + field + ")"
	}
	return field
}

// targetOnlyFieldLabels label the Target fields that are no answer id (AnswerLabel knows target.release, not
// target.releaseName), worded as ui/src/stages/Target.tsx shows them.
var targetOnlyFieldLabels = map[string]string{
	model.FieldTargetReleaseName:  "Release name",
	model.FieldTargetChartVersion: "Chart version",
}

// fieldLabel is the wizard's label of field: a foundation's label (Target fields and synthetic Stage 4 answers
// included), a dependency's title for its mode, or a feature's title; "" when none names it.
func fieldLabel(b, cat model.Bundle, field string) string {
	id, ok := strings.CutPrefix(field, model.AnswerFieldPrefix)
	if !ok {
		id, ok = b.InfraFieldAnswer(field)
	}
	if !ok {
		id = field
	}
	if label, _, ok := b.AnswerLabel(id); ok {
		return label
	}
	if label, ok := targetOnlyFieldLabels[field]; ok {
		return label
	}
	if id, ok := strings.CutPrefix(field, model.FeatureFieldPrefix); ok {
		for _, features := range [][]model.Feature{b.Features, cat.Features} {
			if i := slices.IndexFunc(features, func(f model.Feature) bool { return f.ID == id }); i >= 0 {
				return features[i].Title
			}
		}
	}
	return ""
}

// rendering is what the CLI computes for a profile; POST /api/render computes the same for the same profile and file.
// It keeps the settled profile, bundle and catalogue so a caller that reports pins can compute them; generate does not.
// values is the tree composed over the source file's overrides layer, the content generate writes before its trivia.
type rendering struct {
	tree      render.Tree
	values    []byte
	findings  []check.Finding
	profile   profile.Profile
	bundle    model.Bundle
	catalogue model.Bundle
}

// prepared is the gate's input of one profile plus that profile as saved: seeded on open but not settled, so a
// stored tool suggestion that ownership.Settle drops for the render stays in the file, as a GUI save keeps it.
// repoint says whether writing the output repoints the profile at it (ADR 0051 § 6).
type prepared struct {
	gate.Input
	saved   profile.Profile
	bundles []model.Bundle
	repoint bool
}

// outputFile is the file generate writes; the zero value is no file (stdout, render, validate).
type outputFile struct {
	path   string
	exists bool
}

// prepare loads the profile at path, seeds its answers from its source as an open does (ADR 0051 § 8), settles it
// and renders it over its overrides layer: target when it exists, else the source, else an empty layer (ADR 0051
// § 1). The source's run records apply only when the layer is the source. An existing target a source-less profile
// adopts seeds it as opening that file would, so the next run renders the same. The gate's input has no chart
// directory or scan, which the CLI never has.
func prepare(stderr io.Writer, path string, target outputFile, models fs.FS) (prepared, error) {
	p, b, shipped, err := loadProfile(path, models)
	if err != nil {
		return prepared{}, err
	}
	p = profile.Prepare(shipped, p)
	cat, err := p.FeatureCatalogue(shipped)
	if err != nil {
		return prepared{}, fmt.Errorf("%s: %w", path, err)
	}
	res := loadSource(stderr, path, p, b)
	opened := render.OpenAnswers(b, p, res)
	p.Answers = opened.Answers
	if len(opened.HeldAnswers) > 0 {
		fmt.Fprintf(stderr, warningPrefix+heldAnswers+"\n", p.Source.File, strings.Join(opened.HeldAnswers, ", "))
	}
	var layerPath string
	if target.exists {
		layerPath = target.path
	}
	repoint := target.path != "" && export.Repoints(path, p, target.path)
	layerRes, recorded := res, res != nil
	if layerPath != "" && !(recorded && export.IsSource(path, p, layerPath)) {
		// source.root describes the source only, so any other file's root is detected, as an open of it in the GUI does.
		var root *string
		if export.IsSource(path, p, layerPath) {
			root = &p.Source.Root
		} else if p.Source != nil {
			fmt.Fprintf(stderr, warningPrefix+notSource+"\n", layerPath, p.Source.File)
		}
		if layerRes, err = readSource(layerPath, root, b); err != nil {
			return prepared{}, fmt.Errorf("%s: %w", layerPath, err)
		}
		recorded = false
		if repoint && p.Source == nil {
			// No source means no run records, so this seeds every derived answer and holds none.
			p.Answers = render.OpenAnswers(b, p, layerRes).Answers
		}
	}
	opts := render.Options{Overrides: layerRes, Catalogue: cat}
	saved := p
	p = ownership.Settle(b, p, layerRes)
	tree, err := render.Render(b, p, opts)
	if err != nil {
		return prepared{}, fmt.Errorf("%s: %w", path, err)
	}
	layer := overrides.Empty(b.Guard())
	if layerRes != nil {
		if layer, err = overrides.FromLoad(layerRes, b.Guard()); err != nil {
			return prepared{}, fmt.Errorf("%s: %w", path, err)
		}
		var runs []profile.GeneratedRun
		var written []profile.WrittenElement
		if recorded {
			runs, written = p.Source.Generated, p.Source.Written
		}
		layer = layer.Retiring(b, runs, written)
	}
	chart, err := model.ChartCopy(models, b.Version)
	if err != nil {
		return prepared{}, fmt.Errorf("%s: %w", path, err)
	}
	in := gate.Input{Bundle: b, Profile: p, Options: opts, Tree: tree, Layer: layer, Chart: chart}
	return prepared{Input: in, saved: saved, bundles: shipped, repoint: repoint}, nil
}

// renderOutput is L1 and L2 of the profile at path, as POST /api/render reports them.
func renderOutput(stderr io.Writer, path string, models fs.FS) (rendering, error) {
	in, err := prepare(stderr, path, outputFile{}, models)
	if err != nil {
		return rendering{}, err
	}
	// The CLI never scans, so only the declared shared cluster refuses, and only as a warning.
	findings, err := check.Evaluate(in.Bundle, in.Profile, in.Options, in.Env)
	if err != nil {
		return rendering{}, fmt.Errorf("%s: %w", path, err)
	}
	values, composed, err := compose(in.Input)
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
	res, err := readSource(name, &p.Source.Root, b)
	if err != nil {
		fmt.Fprintf(stderr, warningPrefix+sourceNotLoaded+"\n", name, err)
		return nil
	}
	if res.Report.SHA256 != p.Source.SHA256 {
		fmt.Fprintf(stderr, warningPrefix+sourceChanged+"\n", name)
	}
	return res
}

// readSource loads the values file name under root, in path syntax, against b; a nil root is detected.
func readSource(name string, root *string, b model.Bundle) (*load.Result, error) {
	src, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	opts := load.Options{Bundle: &b}
	if root != nil {
		r, err := roundtrip.ParsePath(*root)
		if err != nil {
			return nil, err
		}
		opts.Root = &r
	}
	return load.Load(src, name, []model.Bundle{b}, opts)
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

// writeOutput writes data to stdout, or to the file at path through export.Write, the server's write.
func writeOutput(stdout io.Writer, path string, data []byte, replace bool) error {
	if path == stdoutPath {
		_, err := stdout.Write(data)
		return err
	}
	return export.Write(path, data, replace)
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
