package model

import (
	"cmp"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

// TestWritablePaths checks that the DSC bundle's writable paths take targets, feature renders and lists, and that a
// path is writable at or below one of them only.
func TestWritablePaths(t *testing.T) {
	bs, err := Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(bs, func(b Bundle) bool { return b.Version == "10.16.0" })
	if i < 0 {
		t.Fatal("no bundle 10.16.0")
	}
	paths := bs[i].WritablePaths()
	if !slices.IsSortedFunc(paths, func(a, b roundtrip.Path) int { return cmp.Compare(a.String(), b.String()) }) {
		t.Error("writable paths are not sorted")
	}
	tests := []struct {
		path string
		want bool
	}{
		{"keycloak.realm.displayNameHtml", true},                       // a foundation target
		{"keycloak.enabled", true},                                     // a feature render
		{"marketplace.bizEcosystemLogicProxy.additionalEnvVars", true}, // a lists-table list
		{"keycloak.realm.displayNameHtml.below", true},
		{"marketplace", false},
		{"noSuchKey.anywhere", false},
	}
	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			p, err := roundtrip.ParsePath(tc.path)
			if err != nil {
				t.Fatal(err)
			}
			if got := Writable(paths, p); got != tc.want {
				t.Errorf("Writable(%s) = %t, want %t", tc.path, got, tc.want)
			}
		})
	}
}
