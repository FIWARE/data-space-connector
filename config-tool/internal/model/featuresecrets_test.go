package model

import (
	"strings"
	"testing"
)

// TestFeatureSecretsValidation refuses each malformed class-A Secret of a feature body (ADR 0048).
func TestFeatureSecretsValidation(t *testing.T) {
	const (
		body = "{id: ta.registry, keys: [trusted-issuers-list]"
		// valid is one complete entry; each case replaces one of its parts.
		valid = "{name: s, keys: [k], purpose: p, class: bootstrap, neededWhen: a.enabled, " +
			"createdBy: {kind: job, switches: [a.enabled]}, rotation: never}"
	)
	tests := []struct {
		name, old, new string
		wantErr        string
	}{
		{"valid", "", "", ""},
		{"name missing", "name: s, ", "", "secrets[0]: name is missing"},
		{"keys missing", "keys: [k], ", "", "secrets[0]: keys are missing"},
		{"purpose missing", "purpose: p, ", "", "secrets[0]: purpose is missing"},
		{"class unknown", "class: bootstrap", "class: user", `secrets[0]: class "user" is not "bootstrap"`},
		{"neededWhen missing", "neededWhen: a.enabled, ", "", "secrets[0]: neededWhen is missing"},
		{"creator unknown", "kind: job", "kind: hook", `secrets[0]: createdBy.kind "hook" is not "job"`},
		{"switches missing", "switches: [a.enabled]", "switches: []", "secrets[0]: createdBy.switches are missing"},
		{"rotation unknown", "rotation: never", "rotation: daily", `secrets[0]: rotation "daily" is not "never"`},
		{"otherwise unknown", "rotation: never", "rotation: never, otherwise: chart", `secrets[0]: otherwise "chart" is neither empty nor "user"`},
		{"path with wildcard", "switches: [a.enabled]", "switches: [a.*]", `secrets[0]: path "a.*" is not one leaf`},
		{"nameFrom malformed", "name: s, ", "name: s, nameFrom: 'a..b', ", "secrets[0]: roundtrip: invalid path"},
		{"unknown field", "rotation: never", "rotation: never, rotate: never", "field rotate not found"},
		{"key rule", "rotation: never", "rotation: never, keyRules: [{key: k, nameFrom: a.file, when: a.smtp}]", ""},
		{"key rule unknown key", "rotation: never", "rotation: never, keyRules: [{key: x, when: a.smtp}]",
			`secrets[0]: keyRules[0]: key "x" is not in keys`},
		{"key rule twice", "rotation: never", "rotation: never, keyRules: [{key: k, when: a.smtp}, {key: k, when: a.b}]",
			`secrets[0]: keyRules[1]: key "k" already has a rule`},
		{"key rule empty", "rotation: never", "rotation: never, keyRules: [{key: k}]",
			"secrets[0]: keyRules[0]: neither nameFrom nor when is set"},
		{"key rule path with wildcard", "rotation: never", "rotation: never, keyRules: [{key: k, when: a.*}]",
			`secrets[0]: path "a.*" is not one leaf`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fsys := catalogueFS(t, "", "")
			replaceIn(t, fsys, trustAnchorFixture, body, body+", secrets: ["+strings.Replace(valid, tc.old, tc.new, 1)+"]")
			_, err := Versions(fsys)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), trustAnchorFixture) || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want it to name %s and mention %q", err, trustAnchorFixture, tc.wantErr)
			}
		})
	}
}

// TestFeatureSecretsDuplicate refuses two Secrets of one feature under the same name.
func TestFeatureSecretsDuplicate(t *testing.T) {
	s := FeatureSecret{Name: "s", Keys: []string{"k"}, Purpose: "p", Class: SecretClassBootstrap, NeededWhen: "a.enabled",
		CreatedBy: SecretCreator{Kind: SecretCreatorJob, Switches: []string{"a.enabled"}}, Rotation: SecretRotationNever}
	err := checkFeatureSecrets([]FeatureSecret{s, s})
	if err == nil || !strings.Contains(err.Error(), `secrets[1]: name "s" is already used by secrets[0]`) {
		t.Fatalf("err = %v", err)
	}
}
