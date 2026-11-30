package render

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

const (
	mongo         = "mongo"
	mongoServer   = "mongo.example.org"
	mongoPortInt  = 27017
	mongoOther    = "27018"
	mongoOtherInt = 27018
	mongoOperator = "mongo-operator.enabled"
	mongoManaged  = "managedMongo.enabled"
	chargingBE    = "marketplace.bizEcosystemChargingBackend."
	logicProxy    = "marketplace.bizEcosystemLogicProxy."
)

// mongoID is the prefix of every synthetic foundation of MongoDB.
var mongoID = model.InfraIDPrefix + mongo + "."

// mongoLeaves renders mode with answers and returns the leaves MongoDB's foundations write, by path.
func mongoLeaves(t *testing.T, b model.Bundle, mode string, answers map[string]any) map[string]any {
	t.Helper()
	p := profile.Profile{Target: profile.Target{Namespace: infraNS, ReleaseName: pgRelease}}
	if mode != "" {
		p.Infrastructure = map[string]profile.InfraChoice{mongo: {Mode: mode, Answers: answers}}
	}
	tree, err := Render(b, p, Options{})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]any{}
	for _, l := range tree.Leaves {
		if strings.HasPrefix(l.Provenance.Foundation, mongoID) {
			out[l.Path.String()] = l.Value
		}
	}
	return out
}

// mongoExternal is what external renders with server mongoServer and port.
func mongoExternal(port int) map[string]any {
	return map[string]any{
		mongoOperator: false, mongoManaged: false,
		chargingBE + "db.host": mongoServer, chargingBE + "db.port": port, chargingBE + "db.database": "charging_db",
		chargingBE + "db.user": "charging", chargingBE + "existingSecret": pgRelease + "-charging-mongo",
		chargingBE + "db.secretKey": "password",
		logicProxy + "db.host":      mongoServer, logicProxy + "db.port": port, logicProxy + "db.database": "belp_db",
		logicProxy + "db.user": "belp", logicProxy + "existingSecret": pgRelease + "-logic-proxy-mongo",
		logicProxy + "db.secretKey": "password",
	}
}

func TestMongoModeKeySets(t *testing.T) {
	b := providerBundle(t)
	tests := []struct {
		name    string
		mode    string
		answers map[string]any
		want    map[string]any
	}{
		{"unset", "", nil, map[string]any{}},
		{"bundled", model.ModeBundled, nil, map[string]any{mongoOperator: true, mongoManaged: true}},
		{"cluster", model.ModeCluster, nil, map[string]any{mongoOperator: false, mongoManaged: true}},
		{"external", model.ModeExternal, map[string]any{"server": mongoServer}, mongoExternal(mongoPortInt)},
		{"external, other port", model.ModeExternal, map[string]any{"server": mongoServer, "serverPort": mongoOther},
			mongoExternal(mongoOtherInt)},
		{"external, row overrides", model.ModeExternal,
			map[string]any{"server": mongoServer, "database.charging": "bill", "user.logicProxy": "proxy"},
			with(mongoExternal(mongoPortInt), map[string]any{chargingBE + "db.database": "bill", logicProxy + "db.user": "proxy"})},
		{"external, managed-service names", model.ModeExternal,
			map[string]any{"server": mongoServer, "database.charging": "bae-charging", "user.charging": "svc.marketplace"},
			with(mongoExternal(mongoPortInt), map[string]any{chargingBE + "db.database": "bae-charging", chargingBE + "db.user": "svc.marketplace"})},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := mongoLeaves(t, b, tc.mode, tc.answers)
			for _, p := range slices.Sorted(maps.Keys(tc.want)) {
				if g, ok := got[p]; !ok || g != tc.want[p] {
					t.Errorf("%s = %#v (rendered %t), want %#v", p, g, ok, tc.want[p])
				}
			}
			for _, p := range slices.Sorted(maps.Keys(got)) {
				if _, ok := tc.want[p]; !ok {
					t.Errorf("%s = %#v is rendered, want nothing", p, got[p])
				}
			}
			if tc.mode == "" {
				return
			}
			own := pathStrings(ModeTargets(b, mongo, tc.mode))
			for p := range got {
				if !slices.Contains(own, p) {
					t.Errorf("%s is rendered but not declared by mode %s", p, tc.mode)
				}
			}
		})
	}
}

// TestMongoNameTypes pins that MongoDB's database and user fields take MongoDB's naming rules, not PostgreSQL's.
func TestMongoNameTypes(t *testing.T) {
	b := providerBundle(t)
	tests := []struct {
		id    string
		value string
		ok    bool
	}{
		{mongoID + "database.charging", "bae-charging", true},
		{mongoID + "database.charging", "bae.charging", false},
		{mongoID + "user.logicProxy", "svc.marketplace", true},
		{mongoID + "user.logicProxy", "bae-charging", true},
		{mongoID + "user.logicProxy", "bae charging", false},
		{model.InfraIDPrefix + "postgres.user.til", "bae-charging", false},
	}
	for _, tc := range tests {
		t.Run(tc.id+"="+tc.value, func(t *testing.T) {
			f, ok := b.Foundation(tc.id)
			if !ok {
				t.Fatalf("no foundation %s", tc.id)
			}
			if err := f.Check(tc.value); (err == nil) != tc.ok {
				t.Errorf("Check(%q) = %v, want ok %t", tc.value, err, tc.ok)
			}
		})
	}
}
