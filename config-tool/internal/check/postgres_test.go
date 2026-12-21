package check

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
)

const (
	pgDep            = "postgres"
	pgField          = model.InfrastructureFieldPrefix + pgDep
	pgServer         = "db.example.org"
	pgSharedDB       = "dsc"
	pgSameUser       = "app"
	postgisCluster   = "postgis-for-scorpio-cluster"
	postgisExternal  = "postgis-for-scorpio-external"
	pgHostUnresolved = "postgres-host-unresolved"
	pgSharedUnset    = "postgres-shared-database-unset"
	pgDistinctUsers  = "distinct-db-users"
	issuerFeature    = "identity.issuer"
)

// pgRules are the rules these tests look at; the profile may trigger others.
var pgRules = []string{postgisCluster, postgisExternal, pgHostUnresolved, pgSharedUnset, pgDistinctUsers}

// pgRows maps each components row of the shipped postgres dependency to its feature.
var pgRows = map[string]string{
	"keycloak": issuerFeature, "til": "access.verification", "verifier": "access.verification", "pap": "access.policies",
	"scorpio": scorpioFeature, "identityhub": "dsp.edc", "statusList": "identity.statuslist",
}

// pgLabels are the rows' labels, which the findings name.
var pgLabels = map[string]string{
	"keycloak": "Keycloak", "til": "Trusted Issuers List", "verifier": "Verifier", "pap": "Policy administration",
	"scorpio": "Scorpio", "identityhub": "IdentityHub", "statusList": "Status list",
}

// pgProfile chooses mode with answers, with every row's feature on except off.
func pgProfile(mode string, answers map[string]any, off ...string) profile.Profile {
	p := profile.Profile{Features: map[string]profile.FeatureState{}}
	for _, f := range pgRows {
		p.Features[f] = profile.FeatureState{Enabled: !slices.Contains(off, f)}
	}
	if mode != "" {
		p.Infrastructure = map[string]profile.InfraChoice{pgDep: {Mode: mode, Answers: answers}}
	}
	return p
}

// pgAnswers merges the given answer maps.
func pgAnswers(sets ...map[string]any) map[string]any {
	out := map[string]any{}
	for _, s := range sets {
		maps.Copy(out, s)
	}
	return out
}

// rowHosts answers an explicit host on every row but skip.
func rowHosts(skip string) map[string]any {
	out := map[string]any{}
	for row := range pgRows {
		if row != skip {
			out["host."+row] = pgServer
		}
	}
	return out
}

func TestPostgresRules(t *testing.T) {
	b := shipped(t)
	server := map[string]any{"server": pgServer}
	confirmed := map[string]any{"postgis": "yes"}
	shared := map[string]any{"layout": "shared", "sharedDatabase": pgSharedDB}
	sameUser := map[string]any{"user.til": pgSameUser, "user.pap": pgSameUser}
	hostFindings := func() []string {
		var out []string
		for _, row := range slices.Sorted(maps.Keys(pgRows)) {
			out = append(out, pgHostUnresolved+" "+pgField+".host."+row)
		}
		return out
	}
	tests := []struct {
		name string
		p    profile.Profile
		// want holds "<rule> <field>" per finding, in any order.
		want []string
		// labels must each appear in some finding's message.
		labels []string
	}{
		{name: "no mode", p: pgProfile("", nil)},
		{name: "bundled", p: pgProfile(model.ModeBundled, nil)},
		{name: "cluster, PostGIS unanswered", p: pgProfile(model.ModeCluster, nil),
			want: []string{postgisCluster + " " + pgField + ".clusterPostgis"}},
		{name: "cluster, PostGIS denied", p: pgProfile(model.ModeCluster, map[string]any{"clusterPostgis": "no"}),
			want: []string{postgisCluster + " " + pgField + ".clusterPostgis"}},
		{name: "cluster, PostGIS confirmed", p: pgProfile(model.ModeCluster, map[string]any{"clusterPostgis": "yes"})},
		{name: "cluster, Scorpio off", p: pgProfile(model.ModeCluster, nil, scorpioFeature)},
		{name: "external, PostGIS unanswered", p: pgProfile(model.ModeExternal, server),
			want: []string{postgisExternal + " " + pgField + ".postgis"}},
		{name: "external, PostGIS denied", p: pgProfile(model.ModeExternal, pgAnswers(server, map[string]any{"postgis": "no"})),
			want: []string{postgisExternal + " " + pgField + ".postgis"}},
		{name: "external, PostGIS confirmed", p: pgProfile(model.ModeExternal, pgAnswers(server, confirmed))},
		{name: "external, Scorpio off", p: pgProfile(model.ModeExternal, server, scorpioFeature)},
		{name: "external, no host anywhere", p: pgProfile(model.ModeExternal, confirmed), want: hostFindings(),
			labels: slices.Collect(maps.Values(pgLabels))},
		{name: "external, a host on every row", p: pgProfile(model.ModeExternal, pgAnswers(rowHosts(""), confirmed))},
		{name: "external, a hidden row without a host", p: pgProfile(model.ModeExternal, rowHosts("scorpio"), scorpioFeature)},
		{name: "external, Keycloak hidden without a host",
			p: pgProfile(model.ModeExternal, pgAnswers(rowHosts("keycloak"), confirmed), issuerFeature)},
		{name: "shared, shared database unset", p: pgProfile(model.ModeExternal, pgAnswers(server, confirmed, map[string]any{"layout": "shared"})),
			want: []string{pgSharedUnset + " " + pgField + ".sharedDatabase"}},
		{name: "shared, default users", p: pgProfile(model.ModeExternal, pgAnswers(server, confirmed, shared))},
		{name: "shared, two rows on one user", p: pgProfile(model.ModeExternal, pgAnswers(server, confirmed, shared, sameUser)),
			want: []string{pgDistinctUsers + " " + pgField + ".user.pap"}, labels: []string{pgLabels["til"], pgLabels["pap"]}},
		{name: "per component, two rows on one user", p: pgProfile(model.ModeExternal, pgAnswers(server, confirmed, sameUser))},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			findings, err := evaluate(t, b, tc.p, render.Options{}, ownership.Env{})
			if err != nil {
				t.Fatal(err)
			}
			var got []Finding
			for _, f := range findings {
				if slices.Contains(pgRules, f.Rule) {
					got = append(got, f)
				}
			}
			var keys []string
			for _, f := range got {
				keys = append(keys, f.Rule+" "+f.Field)
			}
			slices.Sort(keys)
			want := slices.Sorted(slices.Values(tc.want))
			if !reflect.DeepEqual(keys, want) {
				t.Errorf("findings = %v, want %v", keys, want)
			}
			if Blocking(got) != (len(tc.want) > 0) {
				t.Errorf("Blocking = %v, want %v", Blocking(got), len(tc.want) > 0)
			}
			for _, l := range tc.labels {
				if !slices.ContainsFunc(got, func(f Finding) bool { return strings.Contains(f.Message, l) }) {
					t.Errorf("no finding names %q", l)
				}
			}
		})
	}
}
