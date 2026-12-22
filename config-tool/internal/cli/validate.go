package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/spf13/cobra"

	"github.com/FIWARE/data-space-connector/config-tool/internal/gate"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/overrides"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	flagFile         = "file"
	flagChart        = "chart"
	flagChartVersion = "chart-version"
	// validateNamespace is the namespace L3 renders a values file in, as a file names none.
	validateNamespace = "default"
)

var (
	// errBlockingValidate fails validate on an error finding; warnings and info never do.
	errBlockingValidate = errors.New("error findings")
	// errUnknownChart and errUnknownChartVersion are usage errors: the flag names no shipped bundle.
	errUnknownChart        = errors.New("usage: --" + flagChart + " names no shipped bundle")
	errUnknownChartVersion = errors.New("usage: --" + flagChartVersion + " names no shipped bundle")
)

func newValidateCommand(chartDir *string) *cobra.Command {
	var file, profilePath, chart, chartVersion string
	cmd := &cobra.Command{
		Use:   "validate",
		Short: "Check a profile (schema, rules and templates) or a values.yaml (schema and templates)",
		Long: "validate checks a profile, or a values.yaml, and prints every finding with its stage, field,\n" +
			"consequence and the guide to read.\n" +
			"With -p it runs all three layers over the profile as generate does: the chart's schema (L1),\n" +
			"the rules (L2) and the chart's templates (L3). With -f it checks the values file against the\n" +
			"schema of the chart it is for and renders the templates with it; the rules need a profile.\n" +
			"It exits non-zero when any finding is an error.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, run := file, func() (bool, error) {
				return validateFile(cmd, file, chart, chartVersion, bundles.FS, chartFinder(*chartDir))
			}
			if profilePath != "" {
				path, run = profilePath, func() (bool, error) {
					return validateProfile(cmd, profilePath, bundles.FS, chartFinder(*chartDir))
				}
			}
			blocking, err := run()
			if err != nil {
				return fmt.Errorf("validate: %w", err)
			}
			if blocking {
				return fmt.Errorf("validate: %s: %w", path, errBlockingValidate)
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&profilePath, flagProfile, "p", "", "profile (.dscprofile.yaml) to validate")
	cmd.Flags().StringVarP(&file, flagFile, "f", "", "values file to validate")
	cmd.Flags().StringVar(&chart, flagChart, "", "chart the file is for; default: from its header, else from its top-level keys")
	cmd.Flags().StringVar(&chartVersion, flagChartVersion, "",
		"chart version whose bundle validates the file; default: from its header, else the newest shipped bundle of the chart")
	cmd.MarkFlagsOneRequired(flagProfile, flagFile)
	cmd.MarkFlagsMutuallyExclusive(flagProfile, flagFile)
	// A profile names its chart and version.
	cmd.MarkFlagsMutuallyExclusive(flagProfile, flagChart)
	cmd.MarkFlagsMutuallyExclusive(flagProfile, flagChartVersion)
	return cmd
}

// validateProfile runs L1, L2 and L3 (gate.Validate) over the profile at path as generate does and prints every
// finding to stdout; it reports whether one is an error. Warnings about the profile's source file go to stderr.
func validateProfile(cmd *cobra.Command, path string, models fs.FS, chartDir func(string) string) (bool, error) {
	in, res, err := gateProfile(cmd.Context(), cmd.ErrOrStderr(), path, outputFile{}, models, chartDir)
	if err != nil {
		return false, err
	}
	printFindings(cmd.OutOrStdout(), in.Input, res)
	return res.Blocking, nil
}

// validateFile runs L1 and L3 (gate.ValidateFile) over the values file at path and prints every finding to stdout;
// it reports whether one is an error.
func validateFile(cmd *cobra.Command, path, chart, version string, models fs.FS, chartDir func(string) string) (bool, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	shipped, err := model.Versions(models)
	if err != nil {
		return false, err
	}
	b, err := fileBundle(src, shipped, chart, version)
	if err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	res, err := load.Load(src, filepath.Base(path), shipped, load.Options{Bundle: &b})
	if err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	layer, err := overrides.FromLoad(res, b.Guard())
	if err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	chartCopy, err := model.ChartCopy(models, b.Version)
	if err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	in := gate.Input{
		Bundle: b, Tree: render.Tree{}, Layer: layer, Chart: chartCopy, ChartDir: chartDir(b.Chart),
		// A values file names no release; the chart name is a valid one.
		Profile: profile.Profile{Target: profile.Target{ReleaseName: b.Chart, Namespace: validateNamespace}},
	}
	result := gate.ValidateFile(cmd.Context(), in)
	printFindings(cmd.OutOrStdout(), in, result)
	return result.Blocking, nil
}

// fileBundle is the shipped bundle that validates src: the one of version when given (of chart, when given too), else
// of the header's chart version, else the newest of chart or of the chart the file's top-level keys name.
func fileBundle(src []byte, shipped []model.Bundle, chart, version string) (model.Bundle, error) {
	ofChart := func(b model.Bundle) bool { return chart == "" || b.Chart == chart }
	if chart != "" && !slices.ContainsFunc(shipped, ofChart) {
		return model.Bundle{}, fmt.Errorf("%w: %s", errUnknownChart, chart)
	}
	if version != "" {
		i := slices.IndexFunc(shipped, func(b model.Bundle) bool { return ofChart(b) && b.Version == version })
		if i < 0 {
			return model.Bundle{}, fmt.Errorf("%w: %s", errUnknownChartVersion, version)
		}
		return shipped[i], nil
	}
	doc, err := roundtrip.Parse(src)
	if err != nil {
		return model.Bundle{}, err
	}
	if v := doc.Header().ChartVersion; v != "" {
		if i := slices.IndexFunc(shipped, func(b model.Bundle) bool { return ofChart(b) && b.Version == v }); i >= 0 {
			return shipped[i], nil
		}
	}
	if chart == "" {
		// DetectChart falls back to load.DefaultChart.
		chart, _ = load.DetectChart(doc, shipped)
	}
	i := slices.IndexFunc(shipped, func(b model.Bundle) bool { return b.Chart == chart && b.Latest })
	if i < 0 {
		return model.Bundle{}, fmt.Errorf("%w: %s", load.ErrNoBundle, chart)
	}
	return shipped[i], nil
}
