package cli

import (
	"errors"
	"fmt"
	"io"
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
	// errBlockingValues fails validate on an error finding; warnings and info never do.
	errBlockingValues = errors.New("error findings in the values file")
	// errUnknownChart and errUnknownChartVersion are usage errors: the flag names no shipped bundle.
	errUnknownChart        = errors.New("usage: --" + flagChart + " names no shipped bundle")
	errUnknownChartVersion = errors.New("usage: --" + flagChartVersion + " names no shipped bundle")
)

func newValidateCommand(chartDir *string) *cobra.Command {
	var file, chart, chartVersion string
	cmd := &cobra.Command{
		Use:   "validate",
		Short: "Check a values.yaml against the chart's schema (L1) and its templates (L3), without a profile",
		Long: "validate checks a values.yaml against the schema of the chart it is for and renders the chart's\n" +
			"templates with it. The rules (L2) need a profile, so only generate runs them.\n" +
			"It exits non-zero when any finding is an error.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			blocking, err := validateFile(cmd, file, chart, chartVersion, bundles.FS, chartFinder(*chartDir))
			if err != nil {
				return fmt.Errorf("validate: %w", err)
			}
			if blocking {
				return fmt.Errorf("validate: %s: %w", file, errBlockingValues)
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&file, flagFile, "f", "", "values file to validate")
	cmd.Flags().StringVar(&chart, flagChart, "", "chart the file is for; default: from its header, else from its top-level keys")
	cmd.Flags().StringVar(&chartVersion, flagChartVersion, "",
		"chart version whose bundle validates the file; default: from its header, else the newest shipped bundle of the chart")
	_ = cmd.MarkFlagRequired(flagFile)
	return cmd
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
	result := gate.ValidateFile(cmd.Context(), gate.Input{
		Bundle: b, Tree: render.Tree{}, Layer: layer, Chart: chartCopy, ChartDir: chartDir(b.Chart),
		// A values file names no release; the chart name is a valid one.
		Profile: profile.Profile{Target: profile.Target{ReleaseName: b.Chart, Namespace: validateNamespace}},
	})
	printFindings(cmd.OutOrStdout(), result)
	return result.Blocking, nil
}

// printFindings writes one findingLine per finding.
func printFindings(w io.Writer, r gate.Result) {
	for _, f := range r.Findings {
		fmt.Fprintln(w, findingLine(f))
	}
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
