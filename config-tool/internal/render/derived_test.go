package render

import (
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	hostPrefix = "host."
	// domainRef is how a host's default names domain.base.
	domainRef          = "{{ .domain.base }}"
	pinnedHost         = "pinned.acme.com"
	hostKeycloakID     = "host.keycloak"
	trustAnchor        = "trust-anchor"
	trustAnchorVer     = "1.3.6"
	hostTIR            = "host.tir"
	hostTIL            = "host.til"
	hostConsentManager = "host.consentManager"
	hostConsentFacade  = "host.consentFacade"
	// onboardingFeature gates hostTIL: the TIL management ingress serves only onboarding.
	onboardingFeature = "ta.onboarding"
	verifierIngress   = "decentralizedIam.vcAuthentication.vcverifier.ingress"
	didIngress        = "did.ingress"
	// The leaves of the certificates US-8.11 owns; a host change must not write them.
	tlsSegment         = ".tls"
	annotationsSegment = ".annotations"
	verifierSecretKey  = verifierIngress + ".tls[0].secretName"
	verifierCNKey      = verifierIngress + `.annotations."cert-manager.io/common-name"`
	verifierHostKey    = verifierIngress + ".hosts[0].host"
	didSecretKey       = didIngress + ".tls[0].secretName"
	didCNKey           = didIngress + `.annotations."cert-manager.io/common-name"`
	didHostKey         = didIngress + ".hosts[0].host"
	siopVerifierKey    = "marketplace.siop.verifier.host"
	tlsSecretSuffix    = "-tls"
	httpsScheme        = "https://"
	// certificateNote ends an owned marker's scope above a certificate key, which US-8.11 owns.
	certificateNote   = "# certificate (US-8.11)"
	markedToolVersion = "test"
)

// markedProvider is provider.yaml as dsc-config generates it: header plus owned markers on the host leaves only,
// so every other leaf, the certificates included, stays a hand edit.
func markedProvider(t *testing.T, src []byte) []byte {
	t.Helper()
	marker := func(indent string, id string) string { return indent + roundtrip.MarkerPrefix + id + "\n" }
	edits := []struct{ anchor, insert string }{
		{"        hosts:\n          - host: verifier.", marker("        ", hostVerifierID)},
		{"    hosts:\n      - host: mp-operations.org", marker("    ", hostDIDID)},
		{"    tls:\n      - secretName: mp-operations.org-tls", "    " + certificateNote + "\n"},
		{"      host: https://verifier.mp-operations.org\n    allowedRoles:", marker("      ", hostVerifierID)},
	}
	out := string(src)
	for _, e := range edits {
		if strings.Count(out, e.anchor) != 1 {
			t.Fatalf("%q does not occur exactly once in %s", e.anchor, providerValues)
		}
		out = strings.Replace(out, e.anchor, e.insert+e.anchor, 1)
	}
	return append(roundtrip.Header{ToolVersion: markedToolVersion, ChartVersion: providerVersion}.Render(), out...)
}

// onModel is a profile of answers on the bundle chart/version.
func onModel(chart, version string, answers map[string]any) profile.Profile {
	return profile.Profile{Model: profile.ModelRef{Chart: chart, Version: version}, Answers: answers}
}

func onProvider(answers map[string]any) profile.Profile {
	return onModel(providerChart, providerVersion, answers)
}

// shippedHosts returns the derived host foundations of b in FoundationOrder.
func shippedHosts(t *testing.T, b model.Bundle) []model.CompiledFoundation {
	t.Helper()
	var hosts []model.CompiledFoundation
	for _, id := range b.FoundationOrder() {
		f, _ := b.Foundation(id)
		if strings.HasPrefix(id, hostPrefix) && f.HasDefault() && len(f.DefaultRefs()) > 0 {
			hosts = append(hosts, f)
		}
	}
	for _, id := range []string{hostVerifierID, hostDIDID, hostKeycloakID} {
		if !slices.ContainsFunc(hosts, func(f model.CompiledFoundation) bool { return f.ID == id }) {
			t.Fatalf("no derived %s among the shipped hosts", id)
		}
	}
	return hosts
}

// hostOn is what host f of b derives to on base: <component>.<base>, or base itself for the DID document.
func hostOn(t *testing.T, b model.Bundle, f model.CompiledFoundation, base string) string {
	t.Helper()
	i := slices.IndexFunc(b.Foundations, func(d model.Foundation) bool { return d.ID == f.ID })
	if i < 0 || !strings.Contains(b.Foundations[i].Default, domainRef) || !slices.Equal(f.DefaultRefs(), []string{domainBase}) {
		t.Fatalf("%s does not derive from %s alone", f.ID, domainBase)
	}
	return strings.ReplaceAll(b.Foundations[i].Default, domainRef, base)
}

func foundationLeaves(tree Tree, id string) map[string]any {
	m := map[string]any{}
	for _, l := range tree.Leaves {
		if l.Provenance.Foundation == id {
			m[l.Path.String()] = l.Value
		}
	}
	return m
}

// TestDerivedDiffPinsEachHost pins each shipped host in turn and moves the domain: only that host is kept.
func TestDerivedDiffPinsEachHost(t *testing.T) {
	b := providerBundle(t)
	for _, pin := range shippedHosts(t, b) {
		t.Run(pin.ID, func(t *testing.T) {
			prev := map[string]any{domainBase: referenceDomain, pin.ID: pinnedHost}
			next := map[string]any{domainBase: otherDomain, pin.ID: pinnedHost}
			want := AnswerDiff{Rederived: []DerivedChange{}, Pinned: []PinnedAnswer{{
				ID: pin.ID, Kept: pinnedHost, Before: hostOn(t, b, pin, referenceDomain), After: hostOn(t, b, pin, otherDomain),
			}}}
			for _, id := range b.FoundationOrder() {
				f, _ := b.Foundation(id)
				switch {
				case id == pin.ID:
				case id == serverDomainID && pin.ID != hostStatusList:
					src, _ := b.Foundation(hostStatusList)
					want.Rederived = append(want.Rederived, DerivedChange{ID: id,
						Before: hostOn(t, b, src, referenceDomain), After: hostOn(t, b, src, otherDomain)})
				case id == didValueID && pin.ID != hostDIDID:
					want.Rederived = append(want.Rederived, DerivedChange{ID: id,
						Before: didWebMethod + ":" + referenceDomain, After: didWebMethod + ":" + otherDomain})
				case strings.HasPrefix(id, hostPrefix) && f.HasDefault():
					want.Rederived = append(want.Rederived, DerivedChange{ID: id,
						Before: hostOn(t, b, f, referenceDomain), After: hostOn(t, b, f, otherDomain)})
				}
			}
			got, err := DerivedDiff(b, onProvider(prev), onProvider(next), model.Bundle{})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("DerivedDiff = %+v\nwant %+v", got, want)
			}
			before, after := foundationLeaves(renderProvider(t, b, prev), pin.ID), foundationLeaves(renderProvider(t, b, next), pin.ID)
			if len(after) == 0 || !reflect.DeepEqual(before, after) {
				t.Errorf("leaves of pinned %s moved with the domain: %v, then %v", pin.ID, before, after)
			}
		})
	}
}

func TestDerivedDiff(t *testing.T) {
	const handSSO = "sso.acme.com"
	b := providerBundle(t)
	ta, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	trust := ta[slices.IndexFunc(ta, func(b model.Bundle) bool { return b.Chart == trustAnchor && b.Version == trustAnchorVer })]
	empty := AnswerDiff{Rederived: []DerivedChange{}, Pinned: []PinnedAnswer{}}
	tests := []struct {
		name       string
		bundle     model.Bundle
		prev, next profile.Profile
		want       AnswerDiff
	}{
		{name: "an unchanged domain moves nothing", bundle: b,
			prev: onProvider(map[string]any{domainBase: referenceDomain, hostKeycloakID: handSSO}),
			next: onProvider(map[string]any{domainBase: referenceDomain, hostKeycloakID: handSSO}), want: empty},
		{name: "reset to derived is a re-derivation", bundle: b,
			prev: onProvider(map[string]any{domainBase: otherDomain, hostKeycloakID: handSSO}),
			next: onProvider(map[string]any{domainBase: otherDomain}),
			want: AnswerDiff{Rederived: []DerivedChange{{ID: hostKeycloakID, Before: handSSO, After: "keycloak." + otherDomain}},
				Pinned: []PinnedAnswer{}}},
		{name: "pinning without a domain change is no pin of a moved value", bundle: b,
			prev: onProvider(map[string]any{domainBase: otherDomain}),
			next: onProvider(map[string]any{domainBase: otherDomain, hostKeycloakID: handSSO}),
			want: empty},
		{name: "a prev on another chart is no baseline", bundle: trust,
			prev: onProvider(map[string]any{domainBase: referenceDomain, hostKeycloakID: handSSO, hostDIDID: pinnedHost}),
			next: onModel(trustAnchor, trustAnchorVer, map[string]any{domainBase: otherDomain}), want: empty},
		{name: "the trust anchor re-derives its hosts", bundle: trust,
			prev: onModel(trustAnchor, trustAnchorVer, map[string]any{domainBase: referenceDomain, hostTIL: pinnedHost}),
			next: onModel(trustAnchor, trustAnchorVer, map[string]any{domainBase: otherDomain, hostTIL: pinnedHost}),
			want: AnswerDiff{Rederived: []DerivedChange{{ID: hostTIR, Before: "tir." + referenceDomain, After: "tir." + otherDomain},
				{ID: hostConsentManager, Before: "consent-manager." + referenceDomain, After: "consent-manager." + otherDomain},
				{ID: hostConsentFacade, Before: "consent-facade." + referenceDomain, After: "consent-facade." + otherDomain}},
				Pinned: []PinnedAnswer{{ID: hostTIL, Kept: pinnedHost, Before: "til." + referenceDomain, After: "til." + otherDomain}}}},
		{name: "a prev on another version is no baseline", bundle: b,
			prev: onModel(providerChart, trustAnchorVer, map[string]any{domainBase: referenceDomain}),
			next: onProvider(map[string]any{domainBase: otherDomain}), want: empty},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DerivedDiff(tc.bundle, tc.prev, tc.next, model.Bundle{})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("DerivedDiff = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// TestDerivedDiffDID covers the chain domain.base → host.did → did.value under a domain change.
func TestDerivedDiffDID(t *testing.T) {
	const handDID = "did:web:id.acme.com"
	b := providerBundle(t)
	oldDIDWeb, newDIDWeb := didWebMethod+":"+referenceDomain, didWebMethod+":"+otherDomain
	tests := []struct {
		name          string
		pinned        map[string]any
		wantPinned    []PinnedAnswer
		wantRederived []string
		wantNeither   []string
	}{
		{name: "a derived DID follows its host", pinned: map[string]any{}, wantPinned: []PinnedAnswer{},
			wantRederived: []string{hostDIDID, didValueID}},
		{name: "a pinned DID stays while its host moves", pinned: map[string]any{didValueID: handDID},
			wantPinned:    []PinnedAnswer{{ID: didValueID, Kept: handDID, Before: oldDIDWeb, After: newDIDWeb}},
			wantRederived: []string{hostDIDID}, wantNeither: []string{}},
		{name: "a derived DID follows a pinned host", pinned: map[string]any{hostDIDID: pinnedHost},
			wantPinned:  []PinnedAnswer{{ID: hostDIDID, Kept: pinnedHost, Before: referenceDomain, After: otherDomain}},
			wantNeither: []string{didValueID}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			prev := merge(map[string]any{domainBase: referenceDomain}, tc.pinned)
			next := merge(map[string]any{domainBase: otherDomain}, tc.pinned)
			got, err := DerivedDiff(b, onProvider(prev), onProvider(next), model.Bundle{})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Pinned, tc.wantPinned) {
				t.Errorf("Pinned = %+v, want %+v", got.Pinned, tc.wantPinned)
			}
			rederived := map[string]bool{}
			for _, c := range got.Rederived {
				rederived[c.ID] = true
			}
			for _, id := range tc.wantRederived {
				if !rederived[id] {
					t.Errorf("%s is not re-derived: %+v", id, got.Rederived)
				}
			}
			for _, id := range tc.wantNeither {
				if rederived[id] || slices.ContainsFunc(got.Pinned, func(p PinnedAnswer) bool { return p.ID == id }) {
					t.Errorf("%s is listed, but follows a pinned host: %+v", id, got)
				}
			}
		})
	}
}

func TestDerivedDiffErrors(t *testing.T) {
	b := providerBundle(t)
	undeclared := map[string]any{"nope": "x"}
	for name, pair := range map[string][2]map[string]any{
		"prev": {undeclared, {domainBase: domain}},
		"next": {{domainBase: domain}, undeclared},
	} {
		if _, err := DerivedDiff(b, onProvider(pair[0]), onProvider(pair[1]), model.Bundle{}); err == nil {
			t.Errorf("DerivedDiff accepted an undeclared answer in %s", name)
		}
	}
}

// TestHostChangeKeepsLoadedCertificates renders host changes over a generated provider.yaml: the ingress host follows,
// while the TLS secret and its cert-manager annotations, which other mounts reference, stay as loaded (US-8.11).
func TestHostChangeKeepsLoadedCertificates(t *testing.T) {
	const handVerifier, handDID = "verify.acme.com", "id.acme.com"
	b := providerBundle(t)
	plain, err := os.ReadFile(providerValues)
	if err != nil {
		t.Fatal(err)
	}
	src := markedProvider(t, plain)
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	root := roundtrip.Path{}
	loaded, err := load.Load(src, providerValues, bs, load.Options{Root: &root})
	if err != nil {
		t.Fatal(err)
	}
	kept := map[string]string{
		verifierSecretKey: referenceVerifierHost + tlsSecretSuffix,
		verifierCNKey:     referenceVerifierHost,
		didSecretKey:      referenceDIDHost + tlsSecretSuffix,
		didCNKey:          referenceDIDHost,
	}
	tests := []struct {
		name                  string
		answers               map[string]any
		verifierHost, didHost string
	}{
		{"pinned verifier", map[string]any{domainBase: otherDomain, hostVerifierID: handVerifier}, handVerifier, otherDomain},
		{"pinned DID host", map[string]any{domainBase: otherDomain, hostDIDID: handDID}, "verifier." + otherDomain, handDID},
		{"domain change", map[string]any{domainBase: otherDomain}, "verifier." + otherDomain, otherDomain},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tree, err := Render(b, profile.Profile{Answers: tc.answers}, Options{Overrides: loaded})
			if err != nil {
				t.Fatal(err)
			}
			for _, l := range tree.Leaves {
				p := l.Path.String()
				for _, ingress := range []string{verifierIngress, didIngress} {
					if strings.HasPrefix(p, ingress+tlsSegment) || strings.HasPrefix(p, ingress+annotationsSegment) {
						t.Errorf("a host change writes certificate leaf %s", p)
					}
				}
			}
			merged := map[string]any{}
			if err := yaml.Unmarshal(src, &merged); err != nil {
				t.Fatal(err)
			}
			for _, l := range nestedLeaves(tree) {
				merged = insert(merged, l.Path, l.Value).(map[string]any)
			}
			want := map[string]string{
				verifierHostKey: tc.verifierHost,
				siopVerifierKey: httpsScheme + tc.verifierHost,
				didHostKey:      tc.didHost,
			}
			for k, v := range kept {
				want[k] = v
			}
			for k, v := range want {
				if got := subtree(merged, mustPath(t, k)); got != v {
					t.Errorf("%s = %v, want %s", k, got, v)
				}
			}
		})
	}
}

// TestDerivedDiffResourceProfile resolves prev and next with their own environments.
func TestDerivedDiffResourceProfile(t *testing.T) {
	b := providerBundle(t)
	on := func(env profile.Environment, answers map[string]any) profile.Profile {
		p := onProvider(answers)
		p.Target.Environment = env
		return p
	}
	tests := []struct {
		name    string
		answers map[string]any
		want    AnswerDiff
	}{
		{"an un-given profile is re-derived", map[string]any{}, AnswerDiff{
			Rederived: []DerivedChange{{ID: resourceProfileID, Before: devProfile, After: prodProfile}}, Pinned: []PinnedAnswer{}}},
		{"a given profile is pinned", map[string]any{resourceProfileID: customProfile}, AnswerDiff{
			Rederived: []DerivedChange{},
			Pinned:    []PinnedAnswer{{ID: resourceProfileID, Kept: customProfile, Before: devProfile, After: prodProfile}}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DerivedDiff(b, on(profile.EnvDevelopment, tc.answers), on(profile.EnvProduction, tc.answers), model.Bundle{})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("DerivedDiff = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// TestTrustAnchorHosts renders the Operator preset with onboarding on the k3s domain: each host writes its ingress
// leaves, the hosts and certificate names equal to k3s/trust-anchor.yaml. Without onboarding the TIL host writes nothing.
func TestTrustAnchorHosts(t *testing.T) {
	bs := shippedBundles(t)
	p := presetProfile(t, bs, roleOperator)
	p.Answers = map[string]any{domainBase: referenceDomain}
	if got := foundationLeaves(renderRole(t, bs, p, ""), hostTIL); len(got) != 0 {
		t.Errorf("%s without %s wrote %v", hostTIL, onboardingFeature, got)
	}
	tree := renderRole(t, bs, toggled(t, bs, p, map[string]bool{onboardingFeature: true}), "")
	for _, tt := range []struct{ id, ingress, host string }{
		{hostTIR, "trusted-issuers-list.ingress.tir", "tir." + referenceDomain},
		{hostTIL, "trusted-issuers-list.ingress.til", "til." + referenceDomain},
	} {
		t.Run(tt.id, func(t *testing.T) {
			want := map[string]any{
				tt.ingress + `.annotations."cert-manager.io/common-name"`: tt.host,
				tt.ingress + `.annotations."cert-manager.io/alt-names"`:   tt.host,
				tt.ingress + ".hosts[0].host":                             tt.host,
				tt.ingress + ".tls[0].secretName":                         tt.host + tlsSecretSuffix,
				tt.ingress + ".tls[0].hosts[0]":                           tt.host,
			}
			if got := foundationLeaves(tree, tt.id); !reflect.DeepEqual(got, want) {
				t.Errorf("leaves of %s = %v, want %v", tt.id, got, want)
			}
		})
	}
}

// TestTrustAnchorLoadFollowsDomain loads k3s/trust-anchor.yaml as a fresh load seeds it and moves the base domain: a
// loaded host equal to its derived default is not seeded, so it re-derives; a hand-edited one is seeded and pinned.
func TestTrustAnchorLoadFollowsDomain(t *testing.T) {
	const (
		loadedTIL = "til." + referenceDomain
		handTIL   = "onboarding.acme.com"
	)
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	trust := bs[slices.IndexFunc(bs, func(b model.Bundle) bool { return b.Chart == trustAnchor && b.Version == trustAnchorVer })]
	src, err := os.ReadFile(trustAnchorValues)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name       string
		tilHost    string
		wantPinned []PinnedAnswer
		rederived  []string
	}{
		{name: "as generated", tilHost: loadedTIL, wantPinned: []PinnedAnswer{}, rederived: []string{hostTIR, hostTIL, hostConsentManager, hostConsentFacade}},
		{name: "a hand-edited TIL host", tilHost: handTIL, rederived: []string{hostTIR, hostConsentManager, hostConsentFacade},
			wantPinned: []PinnedAnswer{{ID: hostTIL, Kept: handTIL, Before: loadedTIL, After: "til." + otherDomain}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			file := strings.Replace(string(src), "- host: "+loadedTIL, "- host: "+tc.tilHost, 1)
			root := roundtrip.Path{}
			loaded, err := load.Load([]byte(file), trustAnchorValues, bs, load.Options{Root: &root})
			if err != nil {
				t.Fatal(err)
			}
			prev := onModel(trustAnchor, trustAnchorVer, nil)
			unseeded, err := DerivedAnswers(trust, prev, loaded.Report)
			if err != nil {
				t.Fatal(err)
			}
			prev.Answers = load.SeedAnswers(loaded.Report, nil)
			for _, id := range unseeded {
				delete(prev.Answers, id)
			}
			if prev.Answers[domainBase] != referenceDomain {
				t.Fatalf("loaded %s = %v, want %s", domainBase, prev.Answers[domainBase], referenceDomain)
			}
			next := onModel(trustAnchor, trustAnchorVer, maps.Clone(prev.Answers))
			next.Answers[domainBase] = otherDomain
			diff, err := DerivedDiff(trust, prev, next, model.Bundle{})
			if err != nil {
				t.Fatal(err)
			}
			rederived := []string{}
			for _, c := range diff.Rederived {
				rederived = append(rederived, c.ID)
			}
			if !slices.Equal(rederived, tc.rederived) || !reflect.DeepEqual(diff.Pinned, tc.wantPinned) {
				t.Errorf("DerivedDiff = %+v, want re-derived %v and pinned %+v", diff, tc.rederived, tc.wantPinned)
			}
		})
	}
}

// TestTrustAnchorResources sizes the Operator's components: each is sized only while the feature that deploys it is
// on, so turning ta.registry off writes no TIL resources next to its disabled switch.
func TestTrustAnchorResources(t *testing.T) {
	const (
		resourcesID   = "resources.profile"
		tilResources  = "trusted-issuers-list.deployment.resources."
		consentPrefix = "consent-"
	)
	bs := shippedBundles(t)
	tests := []struct {
		name          string
		set           map[string]bool
		til, consents bool
	}{
		{name: "the preset", set: map[string]bool{}, til: true},
		{name: "registry off", set: map[string]bool{"ta.registry": false}},
		{name: "consent authority on", set: map[string]bool{"consent.authority": true}, til: true, consents: true},
		{name: "registry off, consent authority on", set: map[string]bool{"ta.registry": false, "consent.authority": true},
			consents: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := presetProfile(t, bs, roleOperator)
			p.Answers = map[string]any{domainBase: referenceDomain, resourcesID: "development"}
			til, consents := false, false
			for path := range foundationLeaves(renderRole(t, bs, toggled(t, bs, p, tc.set), ""), resourcesID) {
				til = til || strings.HasPrefix(path, tilResources)
				consents = consents || strings.HasPrefix(path, consentPrefix)
			}
			if til != tc.til || consents != tc.consents {
				t.Errorf("TIL sized %t, consent components sized %t; want %t, %t", til, consents, tc.til, tc.consents)
			}
		})
	}
}

// TestTrustAnchorOID4VPSwitch: the facade's OID4VP turns on only once the holder DID and both Secrets it mounts by
// name are given, since an empty secretName renders a volume the API server rejects.
func TestTrustAnchorOID4VPSwitch(t *testing.T) {
	const (
		authority  = "consent.authority."
		oid4vpOn   = "consent-facade.oid4vp.enabled"
		holderDid  = authority + "holderDid"
		keySecret  = authority + "signingKeySecret"
		credSecret = authority + "operatorCredentialSecret"
	)
	given := map[string]any{holderDid: "did:web:dataspace-authority.org", keySecret: "dataspace-authority.org-tls",
		credSecret: "vc-operator-credential"}
	bs := shippedBundles(t)
	tests := []struct {
		name    string
		omitted string
		want    bool
	}{
		{name: "all three", want: true},
		{name: "no holder DID", omitted: holderDid},
		{name: "no holder key Secret", omitted: keySecret},
		{name: "no OperatorCredential Secret", omitted: credSecret},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := toggled(t, bs, presetProfile(t, bs, roleOperator), map[string]bool{"consent.authority": true})
			p.Answers = maps.Clone(given)
			delete(p.Answers, tc.omitted)
			got := slices.ContainsFunc(renderRole(t, bs, p, "").Leaves, func(l Leaf) bool { return l.Path.String() == oid4vpOn })
			if got != tc.want {
				t.Errorf("%s written = %t, want %t", oid4vpOn, got, tc.want)
			}
		})
	}
}
