package model

import (
	"testing"

	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

// TestAnswerLabelCoversEveryID keeps every compiled foundation and reserved ref of every shipped bundle labelled.
func TestAnswerLabelCoversEveryID(t *testing.T) {
	bs, err := Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bs {
		ids := append([]string{}, reservedRefs...)
		for _, f := range b.CompiledFoundations() {
			ids = append(ids, f.ID)
		}
		for _, id := range ids {
			if label, stage, ok := b.AnswerLabel(id); !ok || label == "" || stage == "" {
				t.Errorf("%s@%s: AnswerLabel(%s) = %q, %q, %t", b.Chart, b.Version, id, label, stage, ok)
			}
		}
	}
}

func TestAnswerLabel(t *testing.T) {
	bs, err := Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	var b Bundle
	for _, c := range bs {
		if c.Chart == "data-space-connector" && c.Version == "10.16.0" {
			b = c
		}
	}
	tests := []struct {
		id    string
		label string
		stage Stage
		ok    bool
	}{
		{"host.statusList", "Status list host", StageFoundations, true},
		{"identity.statuslist.serverDomain", "Status list server domain", StageConfiguration, true},
		{"infra.certManager.mode", "TLS certificates (cert-manager)", StageInfrastructure, true},
		{"infra.certManager.secret.keycloak", "TLS Secret (Keycloak)", StageInfrastructure, true},
		{FieldTargetEnvironment, "Environment", StageTarget, true},
		{RefTargetRelease, "Release name", StageTarget, true},
		{RefTargetNamespace, "Namespace", StageTarget, true},
		{"nope", "", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.id, func(t *testing.T) {
			label, stage, ok := b.AnswerLabel(tc.id)
			if label != tc.label || stage != tc.stage || ok != tc.ok {
				t.Errorf("AnswerLabel(%s) = %q, %q, %t, want %q, %q, %t", tc.id, label, stage, ok, tc.label, tc.stage, tc.ok)
			}
		})
	}
}
