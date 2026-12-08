package render

import (
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

const (
	// handWrittenQuestions sets a scalar and a list question by hand, without markers.
	handWrittenQuestions = "../load/testdata/questions-handwritten.yaml"
	samplerQuestion      = "obs.tracing.sampler"
	samplerPath          = "tracing.sampler"
	loadedSampler        = "always_on"
	modelsQuestion       = "dsp.config.supportedModels"
	modelsPath           = "dataSpaceConfig.supportedModels"
	sampleNumber         = 3
	sampleString         = "sample"
	sampleSecret         = "sample-secret"
	sampleURL            = "https://sample.example.org"
	// umbrellaKey nests a values file under a parent chart's dependency key.
	umbrellaKey = "dsc"
)

var (
	// loadedModels are the items handWrittenQuestions lists.
	loadedModels = []any{"https://example.org/schemas/a.json", "https://example.org/schemas/b.json"}
	sampleList   = []any{"first", "second"}
	// sampleServices is an edited data-service seed row: a valid table that differs from the seeds.
	sampleServices = []any{map[string]any{
		"id": "data-service", "feature": "data.scorpio", "publicHost": "host.dataService", "path": "/ngsi-ld/*",
		"address": map[string]any{"host": "data-service-scorpio", "port": 9090},
		"scopes":  []any{map[string]any{"name": "default", "credentials": []any{map[string]any{"type": "UserCredential"}}}},
	}}
)

// sampleAnswer is a valid answer to q that differs from its default.
func sampleAnswer(t *testing.T, q model.FeatureQuestion) any {
	t.Helper()
	switch q.Type {
	case model.QuestionBool:
		return q.Default != true
	case model.QuestionNumber, model.QuestionInteger:
		return sampleNumber
	case model.QuestionString:
		return sampleString
	case model.QuestionURL:
		return sampleURL
	case model.QuestionSecretRef:
		return sampleSecret
	case model.QuestionStringList:
		return sampleList
	case model.QuestionServiceTable:
		return sampleServices
	case model.QuestionEnum:
		i := slices.IndexFunc(q.Options, func(o model.Option) bool { return o.Value != q.Default })
		if i < 0 {
			t.Fatalf("enum %s offers nothing but its default", q.ID)
		}
		return q.Options[i].Value
	}
	t.Fatalf("question %s: no sample for type %s", q.ID, q.Type)
	return nil
}

// TestQuestionsRender renders every question of the shipped bundle with its feature on: unanswered it writes no key,
// and an answer, the chart default included, is copied to every renders path with its type (ADR 0044, Decision 3).
// A question without renders writes no leaf at all; the protected services table renders in a later step (ADR 0046).
func TestQuestionsRender(t *testing.T) {
	bs := shippedBundles(t)
	b := providerBundle(t)
	for _, f := range b.Features {
		for _, q := range f.Questions {
			id := model.QuestionID(f.ID, q.ID)
			t.Run(id, func(t *testing.T) {
				base := toggled(t, bs, presetProfile(t, bs, roleProvider), map[string]bool{f.ID: true})
				cases := []struct {
					name   string
					answer any
				}{
					{name: "unanswered"},
					{name: "chart default", answer: q.Default},
					{name: "answered", answer: sampleAnswer(t, q)},
				}
				for _, tc := range cases {
					p := base
					if tc.answer != nil {
						p.Answers = map[string]any{id: tc.answer}
					}
					tree := renderRole(t, bs, p, "")
					if len(q.Renders) == 0 {
						for _, l := range tree.Leaves {
							if l.Provenance.Foundation == id {
								t.Errorf("%s: %s written from %s, which has no renders", tc.name, l.Path, id)
							}
						}
					}
					for _, path := range q.Renders {
						l, ok := leafAt(tree, path)
						switch {
						case tc.answer == nil && ok:
							t.Errorf("%s: %s = %v, want no key", tc.name, path, l.Value)
						case tc.answer == nil:
						case !ok:
							t.Errorf("%s: %s not written, want %#v", tc.name, path, tc.answer)
						case !reflect.DeepEqual(l.Value, tc.answer) || l.Provenance.Foundation != id:
							t.Errorf("%s: %s = %#v from %s, want %#v from %s", tc.name, path, l.Value, l.Provenance.Foundation, tc.answer, id)
						}
					}
				}
			})
		}
	}
}

// renderLoaded loads src, answers p with every answer the load derived, then with answers, and renders it.
func renderLoaded(t *testing.T, bs []model.Bundle, p profile.Profile, src []byte, answers map[string]any) Values {
	t.Helper()
	b := providerBundle(t)
	cat, err := p.FeatureCatalogue(bs)
	if err != nil {
		t.Fatal(err)
	}
	root := roundtrip.Path{}
	res, err := load.Load(src, "values.yaml", []model.Bundle{b}, load.Options{Root: &root, Bundle: &b})
	if err != nil {
		t.Fatal(err)
	}
	p.Answers = map[string]any{}
	for _, a := range res.Report.Answers {
		p.Answers[a.ID] = a.Value
	}
	maps.Copy(p.Answers, answers)
	tree, err := Render(b, p, Options{Catalogue: cat, Overrides: res})
	if err != nil {
		t.Fatal(err)
	}
	return NewValues(tree, res)
}

// TestQuestionsLoadedHandWritten loads hand-written question values (ADR 0044, Decision 7): the recognized scalar
// re-renders from its answer, and the list, which no rule reads back, is pinned whole even once it is answered.
func TestQuestionsLoadedHandWritten(t *testing.T) {
	bs := shippedBundles(t)
	src, err := os.ReadFile(handWrittenQuestions)
	if err != nil {
		t.Fatal(err)
	}
	base := toggled(t, bs, presetProfile(t, bs, roleProvider), map[string]bool{"obs.tracing": true, "dsp.config": true})
	sampler, models := roundtrip.Path{roundtrip.Key("tracing"), roundtrip.Key("sampler")},
		roundtrip.Path{roundtrip.Key("dataSpaceConfig"), roundtrip.Key("supportedModels")}
	tests := []struct {
		name    string
		answers map[string]any
		// pinned is whether a rendered leaf at modelsPath defers to the loaded list.
		pinned bool
	}{
		{name: "list unanswered"},
		{name: "list answered", answers: map[string]any{modelsQuestion: sampleList}, pinned: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v := renderLoaded(t, bs, base, src, tc.answers)
			if got, ok := v.Rendered(sampler); !ok || got != loadedSampler {
				t.Errorf("%s rendered = %v (%t), want %s from %s", samplerPath, got, ok, loadedSampler, samplerQuestion)
			}
			if _, ok := v.Rendered(models); ok {
				t.Errorf("%s renders over the loaded list", modelsPath)
			}
			pinned := slices.ContainsFunc(v.Leaves(), func(l Leaf) bool { return l.Path.String() == modelsPath && l.Provenance.Pinned })
			if pinned != tc.pinned {
				t.Errorf("%s pinned = %t, want %t", modelsPath, pinned, tc.pinned)
			}
			n, ok := v.Loaded(models)
			var got []any
			if ok {
				if err := n.Decode(&got); err != nil {
					t.Fatal(err)
				}
			}
			if !reflect.DeepEqual(got, loadedModels) {
				t.Errorf("%s keeps %v, want the loaded %v", modelsPath, got, loadedModels)
			}
		})
	}
}

// TestPinnedPaths checks that the paths a render keeps as loaded are chart paths, whatever root the file nests the
// chart's values under, and that the hand-written list counts whether or not it is answered.
func TestPinnedPaths(t *testing.T) {
	if got := PinnedPaths(Tree{}, nil); got != nil {
		t.Errorf("PinnedPaths without overrides = %v, want nil", got)
	}
	bs := shippedBundles(t)
	b := providerBundle(t)
	src, err := os.ReadFile(handWrittenQuestions)
	if err != nil {
		t.Fatal(err)
	}
	p := toggled(t, bs, presetProfile(t, bs, roleProvider), map[string]bool{"obs.tracing": true, "dsp.config": true})
	cat, err := p.FeatureCatalogue(bs)
	if err != nil {
		t.Fatal(err)
	}
	nested := []byte(umbrellaKey + ":\n")
	for line := range strings.Lines(string(src)) {
		nested = append(nested, "  "+line...)
	}
	tests := []struct {
		name string
		src  []byte
		root roundtrip.Path
	}{
		{name: "at the top", src: src, root: roundtrip.Path{}},
		{name: "nested", src: nested, root: roundtrip.Path{roundtrip.Key(umbrellaKey)}},
	}
	for _, tc := range tests {
		for _, answers := range []map[string]any{nil, {modelsQuestion: sampleList}} {
			res, err := load.Load(tc.src, "values.yaml", []model.Bundle{b}, load.Options{Root: &tc.root, Bundle: &b})
			if err != nil {
				t.Fatal(err)
			}
			p.Answers = answers
			tree, err := Render(b, p, Options{Catalogue: cat, Overrides: res})
			if err != nil {
				t.Fatal(err)
			}
			got := PinnedPaths(tree, res)
			if !slices.ContainsFunc(got, func(s string) bool { return s == modelsPath || strings.HasPrefix(s, modelsPath+"[") }) {
				t.Errorf("%s, answers %v: PinnedPaths = %v, want %s", tc.name, answers, got, modelsPath)
			}
			if slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, umbrellaKey) }) {
				t.Errorf("%s, answers %v: PinnedPaths = %v, want chart paths without the file's root", tc.name, answers, got)
			}
		}
	}
}
