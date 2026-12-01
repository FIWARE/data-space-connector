package render

import (
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

func TestValuesBool(t *testing.T) {
	const loadedFile = `
enabled: false
text: "true"
pinned: false
off: off
yes: Yes
n: N
quotedNo: "no"
taggedOff: !!str off
mixedOff: oFf
`
	doc, err := roundtrip.Parse([]byte(loadedFile))
	if err != nil {
		t.Fatal(err)
	}
	key := func(k string) roundtrip.Path { return roundtrip.Path{roundtrip.Key(k)} }
	tree := Tree{Leaves: []Leaf{
		{Path: key("rendered"), Value: false},
		{Path: key("renderedText"), Value: "false"},
		{Path: key("pinned"), Value: true, Provenance: Provenance{Pinned: true}},
		{Path: key("enabled"), Value: true},
	}}
	tests := []struct {
		name     string
		path     string
		withTree bool
		def      bool
		want     bool
	}{
		{"rendered leaf", "rendered", true, true, false},
		{"rendered leaf beats the loaded one", "enabled", true, false, true},
		{"rendered non-bool", "renderedText", true, true, true},
		{"pinned leaf reads the loaded value", "pinned", true, true, false},
		{"loaded only", "enabled", false, true, false},
		{"absent", "missing", true, true, true},
		{"absent, default false", "missing", true, false, false},
		{"loaded non-bool", "text", true, false, false},
		{"YAML 1.1 off", "off", false, true, false},
		{"YAML 1.1 Yes", "yes", false, false, true},
		{"YAML 1.1 N", "n", false, true, false},
		{"quoted no stays a string", "quotedNo", false, true, true},
		{"str-tagged off stays a string", "taggedOff", false, true, true},
		{"mixed-case oFf stays a string", "mixedOff", false, true, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tr := tree
			if !tc.withTree {
				tr = Tree{}
			}
			v := NewValues(tr, &load.Result{Doc: doc})
			if got := v.Bool(key(tc.path), tc.def); got != tc.want {
				t.Errorf("Bool(%s, %v) = %v, want %v", tc.path, tc.def, got, tc.want)
			}
		})
	}
}

func TestValuesWithoutLoadedFile(t *testing.T) {
	v := NewValues(Tree{}, nil)
	if _, ok := v.Loaded(nil); ok {
		t.Error("Loaded found a node without a loaded file")
	}
	if !v.Bool(roundtrip.Path{roundtrip.Key("x")}, true) {
		t.Error("Bool ignored its default")
	}
}
