package render

import (
	"reflect"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

const (
	// pinsFixture holds a host whose default reads two answers.
	pinsFixture = "testdata/pins.yaml"
	handDID     = "did:web:id.acme.com"
	answerDID   = "did:web:answer.acme.com"
	handHost    = "sso.acme.com"
	pinsOther   = "other.org"
	// handDIDFile hand-edits didPath outside any owned block, so the render keeps it as a leaf pin.
	handDIDFile = "keycloak:\n  issuerDid: " + handDID + "\n"
)

// answerPins is Pins over p with no loaded file.
func answerPins(t *testing.T, b model.Bundle, p profile.Profile, cat model.Bundle) []Pin {
	t.Helper()
	pins, err := Pins(b, p, Tree{}, cat)
	if err != nil {
		t.Fatal(err)
	}
	return pins
}

// loadedTree renders answers over the loaded file src, whose leaves the bundle does not recognize.
func loadedTree(t *testing.T, b model.Bundle, answers map[string]any, src string) Tree {
	t.Helper()
	root := roundtrip.Path{}
	res, err := load.Load([]byte(src), "values.yaml", []model.Bundle{b}, load.Options{Root: &root, Bundle: &b})
	if err != nil {
		t.Fatal(err)
	}
	tree, err := Render(b, profile.Profile{Answers: answers}, Options{Overrides: res})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func TestPins(t *testing.T) {
	did := func(t *testing.T) model.Bundle { return modelFixture(t, didFixture) }
	hosts := func(t *testing.T) model.Bundle { return fixtureBundle(t) }
	two := func(t *testing.T) model.Bundle { return modelFixture(t, pinsFixture) }
	didPin := func(inherited string) Pin {
		return Pin{Kind: PinAnswer, ID: didValueID, Value: handDID, Inherited: inherited, Sources: []string{"did.method", domainBase},
			Foundation: didValueID, Label: "DID", Stage: model.StageFoundations}
	}
	tests := []struct {
		name    string
		bundle  func(*testing.T) model.Bundle
		answers map[string]any
		// loaded is a values file the render reads; "" loads none.
		loaded string
		want   []Pin
	}{
		{name: "nothing given", bundle: did, answers: map[string]any{}, want: []Pin{}},
		{name: "a derived DID is not listed", bundle: did, answers: map[string]any{domainBase: domain}, want: []Pin{}},
		{name: "a given method is a choice, not a pin", bundle: did,
			answers: map[string]any{domainBase: domain, "did.method": "did:web"}, want: []Pin{}},
		{name: "a hand-set DID lists its defaultWhen id as a source", bundle: did,
			answers: map[string]any{domainBase: domain, didValueID: handDID}, want: []Pin{didPin(didWeb)}},
		{name: "a domain change moves the inherited value, not the DID", bundle: did,
			answers: map[string]any{domainBase: pinsOther, didValueID: handDID}, want: []Pin{didPin("did:web:" + pinsOther)}},
		{name: "without its refs nothing is inherited", bundle: did,
			answers: map[string]any{didValueID: handDID}, want: []Pin{didPin("")}},
		{name: "a failing defaultWhen inherits nothing", bundle: did,
			answers: map[string]any{domainBase: domain, "did.method": "did:key", didValueID: didKey},
			want: []Pin{{Kind: PinAnswer, ID: didValueID, Value: didKey, Inherited: "", Sources: []string{"did.method", domainBase},
				Foundation: didValueID, Label: "DID", Stage: model.StageFoundations}}},
		{name: "a derived host", bundle: hosts,
			answers: map[string]any{domainBase: pinsOther, "host.keycloak": handHost},
			want: []Pin{{Kind: PinAnswer, ID: "host.keycloak", Value: handHost, Inherited: "keycloak." + pinsOther,
				Sources: []string{domainBase}, Foundation: "host.keycloak", Label: "Keycloak host", Stage: model.StageFoundations}}},
		{name: "a host without a default is not listed", bundle: hosts,
			answers: map[string]any{domainBase: domain, "host.scorpioAlt": scorpioAlt}, want: []Pin{}},
		{name: "a host reading two answers lists both", bundle: two,
			answers: map[string]any{domainBase: domain, "portal.prefix": "shop", "host.portal": handHost},
			want: []Pin{{Kind: PinAnswer, ID: "host.portal", Value: handHost, Inherited: "shop." + domain,
				Sources: []string{domainBase, "portal.prefix"}, Foundation: "host.portal", Label: "Portal host",
				Stage: model.StageFoundations}}},
		{name: "a loaded hand edit is a leaf pin", bundle: did, answers: map[string]any{domainBase: domain}, loaded: handDIDFile,
			want: []Pin{{Kind: PinLeaf, Path: didPath, Value: handDID, Inherited: didWeb, Sources: []string{didValueID},
				Foundation: didValueID, Label: "DID", Stage: model.StageFoundations}}},
		{name: "answer pins come before leaf pins", bundle: did, answers: map[string]any{domainBase: domain, didValueID: answerDID},
			loaded: handDIDFile,
			want: []Pin{
				{Kind: PinAnswer, ID: didValueID, Value: answerDID, Inherited: didWeb, Sources: []string{"did.method", domainBase},
					Foundation: didValueID, Label: "DID", Stage: model.StageFoundations},
				{Kind: PinLeaf, Path: didPath, Value: handDID, Inherited: answerDID, Sources: []string{didValueID},
					Foundation: didValueID, Label: "DID", Stage: model.StageFoundations},
			}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := tc.bundle(t)
			var tree Tree
			if tc.loaded != "" {
				tree = loadedTree(t, b, tc.answers, tc.loaded)
			}
			got, err := Pins(b, profile.Profile{Answers: tc.answers}, tree, model.Bundle{})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Pins = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestPinsErrors(t *testing.T) {
	_, err := Pins(modelFixture(t, didFixture), profile.Profile{Answers: map[string]any{"nope": "x"}}, Tree{}, model.Bundle{})
	if err == nil {
		t.Error("Pins accepted an answer the bundle does not declare")
	}
}

// TestPinnedDIDSurvivesDomainChange renders the same hand-set DID under two domains: the DID stays.
func TestPinnedDIDSurvivesDomainChange(t *testing.T) {
	for _, d := range []string{domain, pinsOther} {
		tree, err := renderDID(t, map[string]any{domainBase: d, didValueID: handDID})
		if err != nil {
			t.Fatal(err)
		}
		if got := leaf(t, tree, didPath).Value; got != handDID {
			t.Errorf("domain %s: %s = %v, want %s", d, didPath, got, handDID)
		}
	}
}

func TestPinsResourceProfile(t *testing.T) {
	b := providerBundle(t)
	label, stage, _ := b.AnswerLabel(resourceProfileID)
	tests := []struct {
		name    string
		answers map[string]any
		want    []Pin
	}{
		{"a given profile inherits the environment's", map[string]any{resourceProfileID: customProfile},
			[]Pin{{Kind: PinAnswer, ID: resourceProfileID, Value: customProfile, Inherited: prodProfile,
				Sources: []string{model.FieldTargetEnvironment}, Foundation: resourceProfileID, Label: label, Stage: stage}}},
		{"an un-given profile is not listed", map[string]any{}, []Pin{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := profile.Profile{Target: profile.Target{Environment: profile.EnvProduction}, Answers: tc.answers}
			if got := answerPins(t, b, p, model.Bundle{}); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Pins = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// TestPinsFollowFeature: an override of an inherited question leaves the list while its feature is off and
// returns, unchanged, once it is on again; dropping the answer resets it.
func TestPinsFollowFeature(t *testing.T) {
	bs := shippedBundles(t)
	b := providerBundle(t)
	at := func(on bool, answers map[string]any) (profile.Profile, model.Bundle) {
		p := toggled(t, bs, presetProfile(t, bs, roleProvider), map[string]bool{statusListID: on})
		p.Answers = answers
		cat, err := p.FeatureCatalogue(bs)
		if err != nil {
			t.Fatal(err)
		}
		return p, cat
	}
	pinned := map[string]any{domainBase: referenceDomain, serverDomainID: pinnedDomain}
	tests := []struct {
		name    string
		on      bool
		answers map[string]any
		want    bool
	}{
		{name: "on", on: true, answers: pinned, want: true},
		{name: "off", answers: pinned},
		{name: "on again", on: true, answers: pinned, want: true},
		{name: "reset", on: true, answers: map[string]any{domainBase: referenceDomain}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p, cat := at(tc.on, tc.answers)
			var got *Pin
			for _, pin := range answerPins(t, b, p, cat) {
				if pin.ID == serverDomainID {
					got = &pin
				}
			}
			if (got != nil) != tc.want {
				t.Fatalf("Pins lists %s: %t, want %t", serverDomainID, got != nil, tc.want)
			}
			if got != nil && got.Value != pinnedDomain {
				t.Errorf("%s pin value = %v, want %s", serverDomainID, got.Value, pinnedDomain)
			}
		})
	}
}

// TestLeafPinFollowsLoadedFile: a leaf pin lasts as long as the loaded file carries the hand edit.
func TestLeafPinFollowsLoadedFile(t *testing.T) {
	b := modelFixture(t, didFixture)
	answers := map[string]any{domainBase: domain}
	tests := []struct {
		name   string
		loaded string
		want   bool
	}{
		{name: "hand edit", loaded: handDIDFile, want: true},
		{name: "key removed", loaded: "keycloak: {}\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			pins, err := Pins(b, profile.Profile{Answers: answers}, loadedTree(t, b, answers, tc.loaded), model.Bundle{})
			if err != nil {
				t.Fatal(err)
			}
			if got := len(pins) == 1 && pins[0].Path == didPath; got != tc.want {
				t.Errorf("Pins = %+v, want a pin on %s: %t", pins, didPath, tc.want)
			}
		})
	}
}
