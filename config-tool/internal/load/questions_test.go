package load

import (
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	samplerAnswer  = "obs.tracing.sampler"
	samplerLeaf    = "tracing.sampler"
	samplerValue   = "always_on"
	modelsAnswer   = "dsp.config.supportedModels"
	questionsModel = "dataSpaceConfig.supportedModels"
)

// modelLeaves are the index leaves roundtrip walks the loaded supportedModels list into.
var modelLeaves = []string{questionsModel + "[0]", questionsModel + "[1]"}

// TestLoadQuestions loads feature question values (ADR 0034, Decision 7): a scalar question is read back through
// its recognize rule, owned or hand-written; a list question never is, so a generated list is underived on its
// marker and a hand-written one stays unknown, which pins it.
func TestLoadQuestions(t *testing.T) {
	embedded, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name         string
		file         string
		samplerClass string
		samplerFrom  Origin
		modelsClass  string
		underived    []string
	}{
		{name: "generated", file: "testdata/questions-generated.yaml", samplerClass: "owned", samplerFrom: FromOwned,
			modelsClass: "owned", underived: []string{modelsAnswer}},
		{name: "hand-written", file: "testdata/questions-handwritten.yaml", samplerClass: "recognized",
			samplerFrom: FromRecognized, modelsClass: "unknown"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := readFile(t, tt.file)
			res, err := Load(src, tt.file, embedded, Options{})
			if err != nil {
				t.Fatal(err)
			}
			assertInvariants(t, src, res)
			r := res.Report
			leaves := byPath(r)
			if got := leaves[samplerLeaf].class; got != tt.samplerClass {
				t.Errorf("%s is %s, want %s", samplerLeaf, got, tt.samplerClass)
			}
			for _, l := range modelLeaves {
				if got := leaves[l].class; got != tt.modelsClass {
					t.Errorf("%s is %s, want %s", l, got, tt.modelsClass)
				}
			}
			assertAnswers(t, r.Answers, map[string]answerWant{
				samplerAnswer: {value: samplerValue, from: tt.samplerFrom, paths: []string{samplerLeaf}},
			})
			var underived []string
			for _, m := range r.Markers {
				underived = append(underived, m.Underived...)
			}
			if !slices.Equal(underived, tt.underived) {
				t.Errorf("underived = %v, want %v", underived, tt.underived)
			}
			if len(r.Skipped) > 0 {
				t.Errorf("skipped = %+v, want none", r.Skipped)
			}
		})
	}
}
