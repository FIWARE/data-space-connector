package model

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

const (
	validQuestions    = "testdata/questions/valid.yaml"
	inheritsQuestions = "testdata/questions/inherits.yaml"
)

// Lines of validQuestions the invalid cases replace.
const (
	servicesQuestion = "{id: services, label: Services, type: stringList, default: [scorpio, tmforum], renders: [tracing.services]}"
	samplerOptions   = "options: [{value: always, label: Always}, {value: ratio, label: By ratio}]"
	scorpioFeature   = "  - id: data.scorpio\n    title: Scorpio\n    summary: Context broker.\n    group: data\n    keys: [scorpio]\n"
	endpointRule     = "  - {path: tracing.endpoint, answer: obs.tracing.endpoint, stage: configuration, kind: value}\n"
	ratioRule        = "  - {path: tracing.ratio, answer: obs.tracing.ratio, stage: configuration, kind: value}\n"
	insecureRule     = "  - {path: tracing.insecure, answer: obs.tracing.insecure, stage: configuration, kind: toggle}\n"
	tracingRenders   = "renders: [{path: tracing.enabled, value: true, whenDisabled: render, off: false}]"
	inheritsHost     = "inheritsFrom: host.scorpio"
	plainQuestion    = "{id: plain, label: Plain, type: string, renders: [scorpio.plain]}"
)

// scorpioWith is scorpioFeature with id and one stringList question q rendering path.
func scorpioWith(id, q, path string) string {
	return strings.Replace(scorpioFeature, "data.scorpio", id, 1) +
		"    questions: [{id: " + q + ", label: Q, type: stringList, renders: [" + path + "]}]\n"
}

func TestQuestionsCompile(t *testing.T) {
	b := loadFixture(t, validQuestions)
	qs := b.Questions("obs.tracing")
	want := []struct {
		id    string
		typ   FoundationType
		paths []string
	}{
		{"obs.tracing.endpoint", TypeString, []string{"tracing.endpoint"}},
		{"obs.tracing.insecure", TypeBool, []string{"tracing.insecure"}},
		{"obs.tracing.ratio", TypeNumber, []string{"tracing.ratio", "opentelemetry-collector.ratio"}},
		{"obs.tracing.sampler", TypeChoice, []string{"tracing.sampler"}},
		{"obs.tracing.headersSecret", TypeSecretName, []string{"tracing.headersSecret"}},
		{"obs.tracing.services", TypeStringList, []string{"tracing.services"}},
	}
	if len(qs) != len(want) {
		t.Fatalf("Questions(obs.tracing) = %d foundations, want %d", len(qs), len(want))
	}
	for i, w := range want {
		q := qs[i]
		if q.ID != w.id || q.Type != w.typ || q.Stage != StageConfiguration || !reflect.DeepEqual(q.Features, []string{"obs.tracing"}) {
			t.Errorf("questions[%d] = %s %s %s %v, want %s %s %s [obs.tracing]", i, q.ID, q.Type, q.Stage, q.Features, w.id, w.typ, StageConfiguration)
		}
		if q.HasDefault() {
			t.Errorf("%s has a default; a question's default is display only", q.ID)
		}
		var paths []string
		for _, ct := range q.Targets {
			paths = append(paths, ct.Path.String())
			if ct.Fn != FnCopy || !reflect.DeepEqual(ct.Refs, []string{w.id}) || !reflect.DeepEqual(ct.Features, []string{"obs.tracing"}) {
				t.Errorf("%s target %s = fn %s refs %v features %v, want a copy of itself gated on obs.tracing", q.ID, ct.Path, ct.Fn, ct.Refs, ct.Features)
			}
		}
		if !reflect.DeepEqual(paths, w.paths) {
			t.Errorf("%s targets = %v, want %v", q.ID, paths, w.paths)
		}
		if f, ok := b.Foundation(w.id); !ok || f.ID != w.id {
			t.Errorf("Foundation(%s) not found", w.id)
		}
	}
	if got := qs[3].optionValues(); !reflect.DeepEqual(got, []string{"always", "ratio"}) {
		t.Errorf("sampler options = %v, want [always ratio]", got)
	}
	for _, id := range []string{"data.scorpio", "unknown"} {
		if got := b.Questions(id); got != nil {
			t.Errorf("Questions(%s) = %v, want nil", id, got)
		}
	}
	if got := len(b.FoundationOrder()); got != len(want)+1 {
		t.Errorf("FoundationOrder has %d ids, want %d: the questions and host.scorpio", got, len(want)+1)
	}
}

func TestQuestionID(t *testing.T) {
	if got := QuestionID("obs.tracing", "sampler"); got != "obs.tracing.sampler" {
		t.Errorf("QuestionID = %q", got)
	}
}

func TestQuestionsInvalid(t *testing.T) {
	src, err := os.ReadFile(validQuestions)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		// replace holds old, new pairs applied to validQuestions in order.
		replace []string
		err     string
	}{
		{"id not one segment", []string{servicesQuestion, "{id: ser-vices, label: S, type: stringList, renders: [tracing.services]}"},
			`features[0] (obs.tracing): questions[5] (ser-vices): id "ser-vices" is not one segment`},
		{"id repeated", []string{servicesQuestion, "{id: endpoint, label: S, type: stringList, renders: [tracing.services]}"},
			`questions[5] (endpoint): id is already declared by questions[0]`},
		{"id enabled", []string{servicesQuestion, "{id: enabled, label: S, type: stringList, renders: [tracing.services]}"},
			`questions[5] (enabled): id "enabled" is reserved for the feature's toggle answer`},
		{"type unknown", []string{"type: stringList,", "type: strings,"}, `questions[5] (services): type "strings" is unknown`},
		{"label missing", []string{"label: Services, ", ""}, `questions[5] (services): label is missing`},
		{"options on a stringList", []string{"type: stringList,", "type: stringList, options: [{value: a, label: A}],"},
			`questions[5] (services): options are only allowed on an enum`},
		{"enum without options", []string{samplerOptions, "options: []"}, `questions[3] (sampler): an enum needs options`},
		{"enum option repeated", []string{samplerOptions, "options: [{value: always, label: Always}, {value: always, label: Again}]"},
			`questions[3] (sampler): options[1]: value "always" is already declared`},
		{"enum default not an option", []string{"default: always", "default: never"}, `questions[3] (sampler): default never is not one of the options`},
		{"number default text", []string{"default: 0.5", "default: half"}, `questions[2] (ratio): default half: must be a finite number`},
		{"bool default text", []string{"default: false", `default: "no"`}, `questions[1] (insecure): default no:`},
		{"minimum on a string", []string{"label: Services, ", "label: Services, minimum: 1, "},
			`questions[5] (services): minimum is only allowed on a number or an integer`},
		{"number default below its minimum", []string{"default: 0.5", "minimum: 1, default: 0.5"},
			`questions[2] (ratio): default 0.5: must be at least 1`},
		{"integer default fractional", []string{"type: number, default: 0.5", "type: integer, default: 0.5"},
			`questions[2] (ratio): default 0.5: must be a whole number`},
		{"integer minimum fractional", []string{"type: number, default: 0.5", "type: integer, minimum: 0.5, default: 1"},
			`questions[2] (ratio): minimum 0.5: must be a whole number`},
		{"url default with user info", []string{"type: string, required: true,", "type: url, default: 'http://user:secret@otel:4317',"},
			`questions[0] (endpoint): default http://user:secret@otel:4317:`},
		{"stringList default with an empty entry", []string{"default: [scorpio, tmforum]", `default: [scorpio, ""]`},
			`questions[5] (services): default [scorpio ]: [1] must be a single non-empty line`},
		{"renders missing", []string{"renders: [tracing.services]", "renders: []"}, `questions[5] (services): renders and targets are missing`},
		{"renders wildcard", []string{"renders: [tracing.services]", `renders: ["tracing.*"]`}, `questions[5] (services): renders[0]: "tracing.*" holds "*"`},
		{"renders index", []string{"renders: [tracing.services]", `renders: ["tracing.services[0]"]`},
			`questions[5] (services): renders[0]: "tracing.services[0]" holds a list index`},
		{"renders outside the keys", []string{"renders: [tracing.services]", "renders: [scorpio.services]"},
			`questions[5] (services): renders[0]: "scorpio.services" is under none of the feature's keys`},
		{"docs not repo-relative", []string{"docs: doc/deployment-integration/observability/README.md", "docs: /abs.md"},
			`questions[3] (sampler): docs: doc "/abs.md" is not a repo-relative path`},
		{"feature of another chart", []string{scorpioFeature, strings.Replace(scorpioWith("data.scorpio", "x", "scorpio.x"), "    keys:", "    chart: trust-anchor\n    keys:", 1)},
			`features[1] (data.scorpio): keys belongs in the feature's body in the bundle of chart trust-anchor`},
		{"answer is a foundation", []string{scorpioFeature, scorpioWith("host", "scorpio", "scorpio.x")},
			`features[1] (host): questions[0] (scorpio): answer "host.scorpio" is already a foundation`},
		{"answer nests under a foundation", []string{scorpioFeature, scorpioWith("host.scorpio", "port", "scorpio.port")},
			`id "host.scorpio" is a prefix of foundations[7] "host.scorpio.port"`},
		{"answer is a reserved ref", []string{scorpioFeature, scorpioWith("target", "release", "scorpio.release")},
			`features[1] (target): questions[0] (release): answer "target.release" collides with the reserved ref target.release`},
		{"answer under infra", []string{scorpioFeature, scorpioWith("infra", "scorpio", "scorpio.x")},
			`features[1] (infra): questions[0] (scorpio): answer "infra.scorpio" lies under infra.`},
		{"answer nests with a toggle answer", []string{scorpioFeature, scorpioWith("obs", "tracing", "scorpio.x")},
			`features[1] (obs): questions[0] (tracing): answer "obs.tracing" collides with the answer "obs.tracing.enabled" of recognize[0]`},
		{"render is a foundation target", []string{scorpioFeature, scorpioWith("data.scorpio", "host", "scorpio.ingress.host")},
			`foundations[7] (data.scorpio.host): targets[0]: path "scorpio.ingress.host" is already written by foundations[0] targets[0]`},
		{"render is above a foundation target", []string{scorpioFeature, scorpioWith("data.scorpio", "ingress", "scorpio.ingress")},
			`foundations[7] (data.scorpio.ingress): targets[0]: path "scorpio.ingress" is a prefix of another target's path`},
		{"render is another question's", []string{"renders: [tracing.services]", "renders: [tracing.endpoint]"},
			`foundations[6] (obs.tracing.services): targets[0]: path "tracing.endpoint" is already written by foundations[1] targets[0]`},
		{"feature render is a question's", []string{tracingRenders, tracingRenders[:len(tracingRenders)-1] + ", {path: tracing.endpoint, value: x}]"},
			`features[0] (obs.tracing): renders[1]: "tracing.endpoint" collides with a target of foundation obs.tracing.endpoint at tracing.endpoint`},
		{"scalar without a rule", []string{endpointRule, ""},
			`questions[0] (endpoint): needs exactly one recognize rule with answer obs.tracing.endpoint at tracing.endpoint, found 0`},
		{"scalar with two rules", []string{endpointRule, endpointRule + strings.Replace(endpointRule, "tracing.endpoint,", "tracing.url,", 1)},
			`questions[0] (endpoint): needs exactly one recognize rule with answer obs.tracing.endpoint at tracing.endpoint, found 2`},
		{"rule at a later render path", []string{ratioRule, strings.Replace(ratioRule, "tracing.ratio,", "opentelemetry-collector.ratio,", 1)},
			`questions[2] (ratio): recognize[3] reads opentelemetry-collector.ratio, not the first render path tracing.ratio`},
		{"rule of another stage", []string{endpointRule, strings.Replace(endpointRule, "configuration", "foundations", 1)},
			`recognize[1]: answer "obs.tracing.endpoint" is a foundation of stage configuration, not foundations`},
		{"bool read by a value rule", []string{insecureRule, strings.Replace(insecureRule, "toggle", "value", 1)},
			`recognize[2]: answer "obs.tracing.insecure" is a bool, which only a toggle rule reads`},
		{"number read by a toggle rule", []string{ratioRule, strings.Replace(ratioRule, "value", "toggle", 1)},
			`recognize[3]: answer "obs.tracing.ratio" is a number, which only a value rule reads`},
		{"number rule with a pattern", []string{ratioRule, strings.Replace(ratioRule, "kind: value", "kind: value, pattern: '^(.*)$'", 1)},
			`questions[2] (ratio): recognize[3] has a pattern, whose capture is text, not a number`},
		{"stringList read by a value rule", []string{endpointRule, endpointRule + "  - {path: tracing.services, answer: obs.tracing.services, stage: configuration, kind: value}\n"},
			`questions[5] (services): recognize[2] answers it, but a stringList is not back-derived`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := string(src)
			for i := 0; i < len(tc.replace); i += 2 {
				if !strings.Contains(s, tc.replace[i]) {
					t.Fatalf("fixture does not contain %q", tc.replace[i])
				}
				s = strings.Replace(s, tc.replace[i], tc.replace[i+1], 1)
			}
			_, err := Versions(fstest.MapFS{fixtureFile: {Data: []byte(s)}})
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("Versions error = %v, want it to contain %q", err, tc.err)
			}
		})
	}
}

func TestQuestionsInherit(t *testing.T) {
	b := loadFixture(t, inheritsQuestions)
	order := b.FoundationOrder()
	tests := []struct {
		id, source string
	}{
		{"data.scorpio.serverDomain", "host.scorpio"},
		{"data.scorpio.secret", "infra.database.credentials"},
		{"data.scorpio.plain", ""},
	}
	for _, tc := range tests {
		t.Run(tc.id, func(t *testing.T) {
			q, ok := b.Foundation(tc.id)
			if !ok {
				t.Fatalf("Foundation(%s) not found", tc.id)
			}
			if got := q.InheritsFrom(); got != tc.source {
				t.Errorf("InheritsFrom = %q, want %q", got, tc.source)
			}
			if tc.source == "" {
				if q.HasDefault() {
					t.Errorf("%s has a default without inheritsFrom", tc.id)
				}
				return
			}
			if !reflect.DeepEqual(q.DefaultRefs(), []string{tc.source}) || !reflect.DeepEqual(q.Refs, []string{tc.source}) {
				t.Errorf("DefaultRefs = %v, Refs = %v, want [%s]", q.DefaultRefs(), q.Refs, tc.source)
			}
			if d := q.Defaults(); len(d) != 1 || d[0].Source() != "{{ ."+tc.source+" }}" {
				t.Errorf("Defaults = %v, want one {{ .%s }}", d, tc.source)
			}
			if src, at := slices.Index(order, tc.source), slices.Index(order, tc.id); src < 0 || at < src {
				t.Errorf("FoundationOrder places %s at %d, its source %s at %d", tc.id, at, tc.source, src)
			}
		})
	}
}

func TestQuestionsInheritInvalid(t *testing.T) {
	src, err := os.ReadFile(inheritsQuestions)
	if err != nil {
		t.Fatal(err)
	}
	const where = "features[0] (data.scorpio): questions[0] (serverDomain): "
	tests := []struct {
		name string
		// replace holds old, new pairs applied to inheritsQuestions in order.
		replace []string
		err     string
	}{
		{"source unknown", []string{inheritsHost, "inheritsFrom: host.nowhere"}, where + `inheritsFrom "host.nowhere" is not a foundation`},
		{"source reserved", []string{inheritsHost, "inheritsFrom: target.environment"}, where + `inheritsFrom "target.environment" is not a foundation`},
		{"source not an id", []string{inheritsHost, "inheritsFrom: 'host scorpio'"}, where + `inheritsFrom: id "host scorpio"`},
		{"source a later question", []string{inheritsHost, "inheritsFrom: data.scorpio.plain"},
			where + `inheritsFrom "data.scorpio.plain" is a question; only a foundation may be inherited`},
		{"source an earlier question", []string{plainQuestion, "{id: plain, label: Plain, type: string, inheritsFrom: data.scorpio.serverDomain, renders: [scorpio.plain]}"},
			`questions[2] (plain): inheritsFrom "data.scorpio.serverDomain" is a question`},
		{"source not a string", []string{inheritsHost, "inheritsFrom: org.public"}, where + `inheritsFrom "org.public" is a bool, not a string`},
		{"with a default", []string{inheritsHost, inheritsHost + ", default: scorpio.local"}, where + "inheritsFrom and default are mutually exclusive"},
		{"on a bool", []string{"type: string, " + inheritsHost, "type: bool, " + inheritsHost},
			where + "inheritsFrom is not allowed on a bool, only on string, url, enum, secretRef"},
		{"on a stringList", []string{"type: string, " + inheritsHost, "type: stringList, " + inheritsHost},
			where + "inheritsFrom is not allowed on a stringList"},
		{"on a number", []string{"type: string, " + inheritsHost, "type: number, " + inheritsHost},
			where + "inheritsFrom is not allowed on a number"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := string(src)
			for i := 0; i < len(tc.replace); i += 2 {
				if !strings.Contains(s, tc.replace[i]) {
					t.Fatalf("fixture does not contain %q", tc.replace[i])
				}
				s = strings.Replace(s, tc.replace[i], tc.replace[i+1], 1)
			}
			_, err := Versions(fstest.MapFS{fixtureFile: {Data: []byte(s)}})
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("Versions error = %v, want it to contain %q", err, tc.err)
			}
		})
	}
}

// TestQuestionsInheritAllowedTypes accepts inheritsFrom on every allowed type; an enum's options must offer the value.
func TestQuestionsInheritAllowedTypes(t *testing.T) {
	src, err := os.ReadFile(inheritsQuestions)
	if err != nil {
		t.Fatal(err)
	}
	for _, typ := range inheritingQuestionTypes {
		t.Run(string(typ), func(t *testing.T) {
			q := "type: " + string(typ) + ", "
			if typ == QuestionEnum {
				q += "options: [{value: scorpio.example.org, label: Example}], "
			}
			s := strings.Replace(string(src), "type: string, "+inheritsHost, q+inheritsHost, 1)
			got, err := Versions(fstest.MapFS{fixtureFile: {Data: []byte(s)}})
			if err != nil {
				t.Fatal(err)
			}
			if f, _ := got[0].Foundation("data.scorpio.serverDomain"); f.InheritsFrom() != "host.scorpio" {
				t.Errorf("InheritsFrom = %q, want host.scorpio", f.InheritsFrom())
			}
		})
	}
}

// TestRefsRefuseNumberAndStringList pins the IsString change: only a copy target or a requires may read a number or
// a stringList answer.
func TestRefsRefuseNumberAndStringList(t *testing.T) {
	keys := []string{"tracing"}
	for _, typ := range []FoundationType{TypeNumber, TypeStringList} {
		answer := CompiledFoundation{ID: "obs.tracing.q", Stage: StageConfiguration, Type: typ}
		tests := []struct {
			name string
			f    Foundation
			when bool
			err  string
		}{
			{"tpl target", Foundation{Targets: []Target{{Path: "tracing.a", Fn: FnTpl, Args: []any{"x{{ .obs.tracing.q }}"}}}}, false, "which only a copy target may take"},
			{"default", Foundation{Default: "{{ .obs.tracing.q }}"}, false, "default references obs.tracing.q"},
			{"when", Foundation{Targets: []Target{{Path: "tracing.a", Fn: FnConst, Args: []any{"x"}, Requires: []string{"obs.tracing.q"}}}}, true, "a condition compares a string answer"},
			{"copy target", Foundation{Targets: []Target{{Path: "tracing.a", Fn: FnCopy, Args: []any{"{{ .obs.tracing.q }}"}}}}, false, ""},
		}
		for _, tc := range tests {
			t.Run(string(typ)+" "+tc.name, func(t *testing.T) {
				tc.f.ID, tc.f.Stage, tc.f.Type, tc.f.Label = "org.user", StageFoundations, TypeString, "User"
				c, err := compileFoundation(tc.f, keys)
				if err != nil {
					t.Fatal(err)
				}
				if tc.when {
					c.Targets[0].When = []TargetCondition{{ID: answer.ID, Equals: "1"}}
				}
				err = checkRefs([]CompiledFoundation{answer, c})
				if tc.err == "" && err != nil || tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)) {
					t.Errorf("checkRefs = %v, want %q", err, tc.err)
				}
			})
		}
	}
}

func TestNumberAndStringListCheck(t *testing.T) {
	tooLong := make([]any, maxStringListItems+1)
	for i := range tooLong {
		tooLong[i] = "x"
	}
	tests := []struct {
		typ FoundationType
		v   any
		ok  bool
	}{
		{TypeNumber, 3, true},
		{TypeNumber, int64(3), true},
		{TypeNumber, uint64(3), true},
		{TypeNumber, 0.25, true},
		{TypeNumber, "3", false},
		{TypeNumber, true, false},
		{TypeInteger, 3, true},
		{TypeInteger, int64(-3), true},
		{TypeInteger, uint64(3), true},
		{TypeInteger, 3.0, true},
		{TypeInteger, 1.5, false},
		{TypeInteger, float64(maxExactInteger) * 2, false},
		{TypeInteger, "3", false},
		{TypeStringList, []any{"a", "b"}, true},
		{TypeStringList, []any{}, true},
		{TypeStringList, []any{"a", ""}, false},
		{TypeStringList, []any{"a", "b\nc"}, false},
		{TypeStringList, []any{" a"}, false},
		{TypeStringList, []any{"a", 1}, false},
		{TypeStringList, []string{"a"}, false},
		{TypeStringList, "a", false},
		{TypeStringList, tooLong, false},
	}
	for _, tc := range tests {
		if err := tc.typ.Check(tc.v); (err == nil) != tc.ok {
			t.Errorf("%s.Check(%#v) = %v, want ok %v", tc.typ, tc.v, err, tc.ok)
		}
	}
}

func TestIsString(t *testing.T) {
	for _, typ := range []FoundationType{TypeBool, TypeCredentialTypes, TypeNumber, TypeInteger, TypeStringList} {
		if typ.IsString() {
			t.Errorf("%s.IsString() = true", typ)
		}
	}
	for _, typ := range []FoundationType{TypeString, TypeChoice, TypeSecretName} {
		if !typ.IsString() {
			t.Errorf("%s.IsString() = false", typ)
		}
	}
}

func TestQuestionTypeFoundationType(t *testing.T) {
	for qt, want := range questionTypes {
		if got, ok := qt.FoundationType(); !ok || got != want {
			t.Errorf("%s.FoundationType() = %s, %v, want %s", qt, got, ok, want)
		}
	}
	if _, ok := QuestionType("strings").FoundationType(); ok {
		t.Error("an unknown question type mapped onto a foundation type")
	}
}

// headersQuestion is the line of validQuestions TestQuestionTargets replaces; secretTarget copies its answer.
const (
	headersQuestion = "{id: headersSecret, label: Headers Secret, type: secretRef, renders: [tracing.headersSecret]}"
	secretTarget    = `{path: tracing.headersSecret, fn: copy, args: ["{{ .obs.tracing.headersSecret }}"]}`
	requiresSecret  = "requires: [obs.tracing.headersSecret]"
)

// TestQuestionTargets: a question's targets compile like a foundation's, under the feature's keys.
func TestQuestionTargets(t *testing.T) {
	src, err := os.ReadFile(validQuestions)
	if err != nil {
		t.Fatal(err)
	}
	withTargets := func(targets string) string {
		return strings.Replace(headersQuestion, "}", ", targets: ["+targets+"]}", 1)
	}
	tests := []struct {
		name string
		// replace holds old, new pairs applied to validQuestions in order.
		replace []string
		// paths are the compiled target paths on success.
		paths []string
		err   string
	}{
		{name: "const with requires",
			replace: []string{headersQuestion, withTargets("{path: tracing.headersOn, fn: const, args: [true], " + requiresSecret + "}")},
			paths:   []string{"tracing.headersSecret", "tracing.headersOn"}},
		{name: "const without requires",
			replace: []string{headersQuestion, withTargets("{path: tracing.headersOn, fn: const, args: [true]}")},
			err:     "questions[4] (headersSecret): targets[0]: const is only allowed under a list index"},
		{name: "index into an owned list",
			replace: []string{headersQuestion, withTargets(`{path: 'tracing.headers[0].name', fn: copy, args: ["{{ .obs.tracing.headersSecret }}"]}, ` +
				"{path: 'tracing.headers[0].key', fn: const, args: [token], " + requiresSecret + "}")},
			paths: []string{"tracing.headersSecret", "tracing.headers[0].name", "tracing.headers[0].key"}},
		{name: "index with a gap",
			replace: []string{headersQuestion, withTargets(`{path: 'tracing.headers[1].name', fn: copy, args: ["{{ .obs.tracing.headersSecret }}"]}`)},
			err:     "index 0 is missing"},
		{name: "path outside the keys",
			replace: []string{headersQuestion, withTargets(`{path: scorpio.headers, fn: copy, args: ["{{ .obs.tracing.headersSecret }}"]}`)},
			err:     `questions[4] (headersSecret): targets[0]: "scorpio.headers" is under none of the feature's keys`},
		{name: "targets only",
			replace: []string{headersQuestion, "{id: headersSecret, label: Headers Secret, type: secretRef, targets: [" + secretTarget + "]}"},
			paths:   []string{"tracing.headersSecret"}},
		{name: "collision with a foundation target",
			replace: []string{"path: scorpio.ingress.host", "path: tracing.host",
				headersQuestion, withTargets(`{path: tracing.host, fn: copy, args: ["{{ .obs.tracing.headersSecret }}"]}`)},
			err: `path "tracing.host" is already written by`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := string(src)
			for i := 0; i < len(tc.replace); i += 2 {
				if !strings.Contains(s, tc.replace[i]) {
					t.Fatalf("fixture does not contain %q", tc.replace[i])
				}
				s = strings.Replace(s, tc.replace[i], tc.replace[i+1], 1)
			}
			bundles, err := Versions(fstest.MapFS{fixtureFile: {Data: []byte(s)}})
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Errorf("Versions error = %v, want it to contain %q", err, tc.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			q, ok := bundles[0].Foundation("obs.tracing.headersSecret")
			if !ok {
				t.Fatal("question obs.tracing.headersSecret is not compiled")
			}
			var got []string
			for _, ct := range q.Targets {
				got = append(got, ct.Path.String())
				if !slices.Equal(ct.Features, []string{"obs.tracing"}) {
					t.Errorf("target %s is gated by %v, want [obs.tracing]", ct.Path, ct.Features)
				}
			}
			if !slices.Equal(got, tc.paths) {
				t.Errorf("target paths = %v, want %v", got, tc.paths)
			}
		})
	}
}
