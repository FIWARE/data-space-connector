package render

import (
	"reflect"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

const (
	// hostStatusList is the source serverDomainID inherits from (ADR 0035).
	hostStatusList   = "host.statusList"
	serverDomainID   = "identity.statuslist.serverDomain"
	serverDomainPath = "statusListServer.env.serverDomain"
	// serverDomainLabel is serverDomainID's label in the shipped bundle.
	serverDomainLabel = "Status list server domain"
	statusListID      = "identity.statuslist"
	pinnedDomain      = "status.pinned.example.net"
	hostPinned        = "status.host.example.net"
	verificationID    = "access.verification"

	// inheritFixture's questions inherit a host, an infra answer and a release-derived name.
	inheritFixture = "testdata/inherit.yaml"
	// mismatchFixture's url and enum questions inherit a hostname their types refuse.
	mismatchFixture = "testdata/inherit-mismatch.yaml"
	fixtureVersion  = "1.0.0"
	fixtureDomain   = "fixture.example.org"
	fixtureRelease  = "rel"
	fixtureSecret   = "db-creds"
	scorpioDomainID = "data.scorpio.serverDomain"
	scorpioSecretID = "data.scorpio.secret"
	scorpioNameID   = "data.scorpio.name"
	databaseDep     = "database"
	brokerDep       = "broker"
	credentialsQ    = "credentials"
)

// withAnswers is p with answers.
func withAnswers(p profile.Profile, answers map[string]any) profile.Profile {
	p.Answers = answers
	return p
}

// TestInheritedRender: an unanswered inherited question writes its source's value; a given answer pins it.
func TestInheritedRender(t *testing.T) {
	bs := shippedBundles(t)
	b := providerBundle(t)
	src, _ := b.Foundation(hostStatusList)
	on := toggled(t, bs, presetProfile(t, bs, roleProvider), map[string]bool{statusListID: true})
	off := toggled(t, bs, presetProfile(t, bs, roleProvider), map[string]bool{statusListID: false})
	tests := []struct {
		name    string
		role    *profile.Profile
		answers map[string]any
		// want is the value at serverDomainPath, or absent.
		want any
	}{
		{name: "unanswered follows the source", answers: map[string]any{domainBase: referenceDomain},
			want: hostOn(t, b, src, referenceDomain)},
		{name: "the source changes", answers: map[string]any{domainBase: otherDomain}, want: hostOn(t, b, src, otherDomain)},
		{name: "a pinned source", answers: map[string]any{domainBase: referenceDomain, hostStatusList: hostPinned},
			want: hostPinned},
		{name: "answered keeps the answer", answers: map[string]any{domainBase: otherDomain, serverDomainID: pinnedDomain},
			want: pinnedDomain},
		{name: "answered without a source", answers: map[string]any{serverDomainID: pinnedDomain}, want: pinnedDomain},
		{name: "reset follows again", role: &on, answers: map[string]any{domainBase: otherDomain},
			want: hostOn(t, b, src, otherDomain)},
		{name: "source unresolved", answers: map[string]any{}, want: absent},
		{name: "feature off with a role", role: &off, answers: map[string]any{domainBase: referenceDomain}, want: absent},
		{name: "answered, feature off with a role", role: &off,
			answers: map[string]any{domainBase: referenceDomain, serverDomainID: pinnedDomain}, want: absent},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var tree Tree
			if tc.role != nil {
				tree = renderRole(t, bs, withAnswers(*tc.role, tc.answers), "")
			} else {
				var err error
				if tree, err = Render(b, onProvider(tc.answers), Options{}); err != nil {
					t.Fatal(err)
				}
			}
			l, ok := leafAt(tree, serverDomainPath)
			switch {
			case tc.want == absent && ok:
				t.Errorf("%s = %v, want no key", serverDomainPath, l.Value)
			case tc.want != absent && (!ok || l.Value != tc.want):
				t.Errorf("%s = %v (written %t), want %v", serverDomainPath, l.Value, ok, tc.want)
			}
		})
	}
}

// TestInheritedTypeMismatch: an inherited value the question's type refuses writes no key and fails nothing.
func TestInheritedTypeMismatch(t *testing.T) {
	b := modelFixture(t, mismatchFixture)
	p := onModel(b.Chart, fixtureVersion, map[string]any{domainBase: fixtureDomain})
	tree, err := Render(b, p, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"scorpio.endpoint", "scorpio.mode"} {
		if l, ok := leafAt(tree, path); ok {
			t.Errorf("%s = %v, want no key", path, l.Value)
		}
	}
	if _, err := DerivedDiff(b, p, withAnswers(p, map[string]any{domainBase: otherDomain}), model.Bundle{}); err != nil {
		t.Errorf("DerivedDiff: %v", err)
	}
	if _, err := Pins(b, p, Tree{}, model.Bundle{}); err != nil {
		t.Errorf("Pins: %v", err)
	}
}

// TestInheritedPins: a pinned inherited question is hand-set and pinned, not updated; a reset one is re-derived.
func TestInheritedPins(t *testing.T) {
	b := providerBundle(t)
	src, _ := b.Foundation(hostStatusList)
	before, after := hostOn(t, b, src, referenceDomain), hostOn(t, b, src, otherDomain)
	pinned := onProvider(map[string]any{domainBase: otherDomain, serverDomainID: pinnedDomain})
	pins, err := Pins(b, pinned, Tree{}, model.Bundle{})
	if err != nil {
		t.Fatal(err)
	}
	want := Pin{Kind: PinAnswer, ID: serverDomainID, Value: pinnedDomain, Inherited: after, Sources: []string{hostStatusList},
		Foundation: serverDomainID, Label: serverDomainLabel, Stage: model.StageConfiguration}
	if !slices.ContainsFunc(pins, func(p Pin) bool { return reflect.DeepEqual(p, want) }) {
		t.Errorf("Pins = %+v, want it to hold %+v", pins, want)
	}
	tests := []struct {
		name       string
		prev, next map[string]any
		rederived  []DerivedChange
		pinned     []PinnedAnswer
	}{
		{name: "pinned, not updated",
			prev:   map[string]any{domainBase: referenceDomain, serverDomainID: pinnedDomain},
			next:   map[string]any{domainBase: otherDomain, serverDomainID: pinnedDomain},
			pinned: []PinnedAnswer{{ID: serverDomainID, Kept: pinnedDomain, Before: before, After: after}}},
		{name: "re-derived after a reset",
			prev:      map[string]any{domainBase: referenceDomain},
			next:      map[string]any{domainBase: otherDomain},
			rederived: []DerivedChange{{ID: serverDomainID, Before: before, After: after}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DerivedDiff(b, onProvider(tc.prev), onProvider(tc.next), model.Bundle{})
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range tc.rederived {
				if !slices.Contains(got.Rederived, w) {
					t.Errorf("Rederived = %+v, want it to hold %+v", got.Rederived, w)
				}
			}
			for _, w := range tc.pinned {
				if !slices.Contains(got.Pinned, w) {
					t.Errorf("Pinned = %+v, want it to hold %+v", got.Pinned, w)
				}
			}
		})
	}
}

// TestSilencedNotListed: an answer whose every target the render drops is neither diffed nor hand-set (ADR 0035).
func TestSilencedNotListed(t *testing.T) {
	bs := shippedBundles(t)
	b := providerBundle(t)
	fixture := modelFixture(t, inheritFixture)
	role := func(set map[string]bool) profile.Profile {
		return toggled(t, bs, presetProfile(t, bs, roleProvider), set)
	}
	onFixture := func(broker string) profile.Profile {
		p := onModel(fixture.Chart, fixtureVersion, nil)
		p.Infrastructure = map[string]profile.InfraChoice{brokerDep: {Mode: broker}}
		return p
	}
	tests := []struct {
		name   string
		bundle model.Bundle
		base   profile.Profile
		// role gates the render with the shipped catalogue.
		role bool
		id   string
		// pin answers id by hand.
		pin  bool
		want bool
	}{
		{name: "feature on", bundle: b, base: role(map[string]bool{statusListID: true}), role: true, id: serverDomainID, want: true},
		{name: "feature on, pinned", bundle: b, base: role(map[string]bool{statusListID: true}), role: true, id: serverDomainID,
			pin: true, want: true},
		{name: "feature off", bundle: b, base: role(map[string]bool{statusListID: false}), role: true, id: serverDomainID},
		{name: "feature off, pinned", bundle: b, base: role(map[string]bool{statusListID: false}), role: true,
			id: serverDomainID, pin: true},
		{name: "a zero catalogue gates nothing", bundle: b, base: role(map[string]bool{statusListID: false}),
			id: serverDomainID, want: true},
		{name: "one target left", bundle: b,
			base: role(map[string]bool{verificationID: true, marketLocal: false}), role: true, id: hostVerifierID, want: true},
		{name: "not excluded", bundle: fixture, base: onFixture(modeBundled), id: scorpioDomainID, want: true},
		{name: "excluded", bundle: fixture, base: onFixture(modeExternal), id: scorpioDomainID},
		{name: "excluded, pinned", bundle: fixture, base: onFixture(modeExternal), id: scorpioDomainID, pin: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var cat model.Bundle
			if tc.role {
				var err error
				if cat, err = tc.base.FeatureCatalogue(bs); err != nil {
					t.Fatal(err)
				}
			}
			at := func(base string) profile.Profile {
				answers := map[string]any{domainBase: base}
				if tc.pin {
					answers[tc.id] = pinnedDomain
				}
				return withAnswers(tc.base, answers)
			}
			prev, next := at(referenceDomain), at(otherDomain)
			diff, err := DerivedDiff(tc.bundle, prev, next, cat)
			if err != nil {
				t.Fatal(err)
			}
			pins, err := Pins(tc.bundle, next, Tree{}, cat)
			if err != nil {
				t.Fatal(err)
			}
			listed := slices.ContainsFunc(diff.Rederived, func(c DerivedChange) bool { return c.ID == tc.id })
			if tc.pin {
				listed = slices.ContainsFunc(diff.Pinned, func(c PinnedAnswer) bool { return c.ID == tc.id })
				if pinned := slices.ContainsFunc(pins, func(p Pin) bool { return p.ID == tc.id }); pinned != tc.want {
					t.Errorf("Pins lists %s: %t, want %t", tc.id, pinned, tc.want)
				}
			}
			if listed != tc.want {
				t.Errorf("DerivedDiff lists %s: %t, want %t (%+v)", tc.id, listed, tc.want, diff)
			}
		})
	}
}

// TestInheritedAnswers judges a loaded value against its inherited one, as a profile open (the profile's target,
// infrastructure and answers) and as POST /api/load (the report's chart alone) call it.
func TestInheritedAnswers(t *testing.T) {
	b := providerBundle(t)
	src, _ := b.Foundation(hostStatusList)
	generated := hostOn(t, b, src, referenceDomain)
	fixture := modelFixture(t, inheritFixture)
	withInfra := onModel(fixture.Chart, fixtureVersion, nil)
	withInfra.Infrastructure = map[string]profile.InfraChoice{
		databaseDep: {Mode: modeExternal, Answers: map[string]any{credentialsQ: fixtureSecret}}}
	withRelease := onModel(fixture.Chart, fixtureVersion, nil)
	withRelease.Target = profile.Target{Chart: fixture.Chart, ReleaseName: fixtureRelease, Namespace: namespace}
	tests := []struct {
		name   string
		bundle model.Bundle
		// opened is the profile a profile open judges against.
		opened profile.Profile
		loaded map[string]any
		// open and fresh are the ids flagged on a profile open and on POST /api/load.
		open, fresh []string
	}{
		{name: "generated", bundle: b, opened: onProvider(nil),
			loaded: map[string]any{domainBase: referenceDomain, serverDomainID: generated},
			open:   []string{serverDomainID}, fresh: []string{serverDomainID}},
		{name: "hand-edited", bundle: b, opened: onProvider(nil),
			loaded: map[string]any{domainBase: referenceDomain, serverDomainID: pinnedDomain}},
		{name: "a saved override is given, never judged", bundle: b,
			opened: onProvider(map[string]any{domainBase: referenceDomain, serverDomainID: generated}),
			loaded: map[string]any{serverDomainID: generated}},
		{name: "the profile's source wins the merge", bundle: b, opened: onProvider(map[string]any{hostStatusList: hostPinned}),
			loaded: map[string]any{domainBase: referenceDomain, serverDomainID: generated}, fresh: []string{serverDomainID}},
		{name: "an infra source", bundle: fixture, opened: withInfra, loaded: map[string]any{scorpioSecretID: fixtureSecret},
			open: []string{scorpioSecretID}},
		{name: "a target source", bundle: fixture, opened: withRelease,
			loaded: map[string]any{scorpioNameID: fixtureRelease + "-scorpio"}, open: []string{scorpioNameID}},
		{name: "a host source", bundle: fixture, opened: withRelease,
			loaded: map[string]any{domainBase: fixtureDomain, scorpioDomainID: "scorpio." + fixtureDomain},
			open:   []string{scorpioDomainID}, fresh: []string{scorpioDomainID}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := load.Report{Chart: tc.bundle.Chart, ChartVersion: tc.bundle.Version}
			for id, v := range tc.loaded {
				stage := string(model.StageConfiguration)
				if f, _ := tc.bundle.Foundation(id); f.Stage == model.StageFoundations {
					stage = string(model.StageFoundations)
				}
				r.Answers = append(r.Answers, load.Answer{ID: id, Value: v, Stage: stage})
			}
			fresh := profile.Profile{Model: profile.ModelRef{Chart: r.Chart, Version: r.ChartVersion}}
			for name, c := range map[string]struct {
				p    profile.Profile
				want []string
			}{"open": {tc.opened, tc.open}, "load": {fresh, tc.fresh}} {
				got, err := InheritedAnswers(tc.bundle, c.p, r)
				if err != nil {
					t.Fatal(err)
				}
				if !slices.Equal(got, c.want) && len(got)+len(c.want) > 0 {
					t.Errorf("%s: InheritedAnswers = %v, want %v", name, got, c.want)
				}
			}
		})
	}
}
