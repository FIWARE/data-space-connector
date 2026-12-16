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
	postgres     = "postgres"
	pgRelease    = "provider"
	pgServer     = "db.example.org"
	pgRowHost    = "kc-db.example.org"
	pgShared     = "dsc"
	pgPort       = "5432"
	pgPortInt    = 5432
	pgOtherPort  = "6543"
	pgOtherInt   = 6543
	layoutShared = "shared"
	layoutPer    = "perComponent"
	vcAuth       = "decentralizedIam.vcAuthentication."
	pgOperator   = vcAuth + "postgres-operator.enabled"
	pgManaged    = vcAuth + "managedPostgres.enabled"
	pgConfig     = vcAuth + "managedPostgres.config."
	tilDB        = vcAuth + "trusted-issuers-list.database."
	verifierDB   = vcAuth + "vcverifier.deployment.database."
	papDB        = "decentralizedIam.odrlAuthorization.odrl-pap.database."
	scorpioEnv   = "scorpio.additionalEnvVars"
	statusAuth   = "statusListServer.postgresql.auth.existingSecret"
	// operatorStatusSecret is the Zalando operator's Secret for the statuslist role of the cluster named postgres.
	operatorStatusSecret = "statuslist.postgres.credentials.postgresql.acid.zalan.do"
)

// postgresID is the prefix of every synthetic foundation of PostgreSQL.
var postgresID = model.InfraIDPrefix + postgres + "."

func postgresProfile(mode string, answers map[string]any) profile.Profile {
	p := profile.Profile{Target: profile.Target{Namespace: infraNS, ReleaseName: pgRelease}}
	if mode != "" {
		p.Infrastructure = map[string]profile.InfraChoice{postgres: {Mode: mode, Answers: answers}}
	}
	return p
}

// postgresLeaves returns the leaves PostgreSQL's foundations render, by path.
func postgresLeaves(tree Tree) map[string]any {
	out := map[string]any{}
	for _, l := range tree.Leaves {
		if strings.HasPrefix(l.Provenance.Foundation, postgresID) {
			out[l.Path.String()] = l.Value
		}
	}
	return out
}

// managedLeaves are what bundled and cluster render: the switches, Scorpio's and the status list's databases.
func managedLeaves(operator bool) map[string]any {
	return map[string]any{
		pgOperator: operator, pgManaged: true,
		pgConfig + "users.statuslist[0]": "createdb", pgConfig + "databases.statuslistdb": "statuslist",
		pgConfig + "preparedDatabases.ngb.extensions.postgis": "public",
		statusAuth: operatorStatusSecret,
	}
}

// externalLeaves is what external renders with server pgServer; db is the shared database, or "" per component.
func externalLeaves(db string) map[string]any {
	name := func(own string) string {
		if db != "" {
			return db
		}
		return own
	}
	secret := func(row string) string { return pgRelease + "-" + row + "-postgres" }
	out := map[string]any{
		pgOperator: false, pgManaged: false,
		"keycloak.database.host": pgServer, "keycloak.database.port": pgPort, "keycloak.database.name": name("keycloakdb"),
		"keycloak.database.existingSecret":         secret("keycloak"),
		"keycloak.database.secretKeys.usernameKey": "username", "keycloak.database.secretKeys.passwordKey": "password",
		tilDB + "host": pgServer, tilDB + "port": pgPortInt, tilDB + "name": name("tildb"), tilDB + "username": "til",
		tilDB + "existingSecret.enabled": true, tilDB + "existingSecret.name": secret("til"), tilDB + "existingSecret.key": "password",
		verifierDB + "host": pgServer, verifierDB + "port": pgPortInt, verifierDB + "name": name("ccsdb"),
		verifierDB + "existingSecret.name":        secret("verifier"),
		verifierDB + "existingSecret.usernameKey": "username", verifierDB + "existingSecret.passwordKey": "password",
		papDB + "url": "jdbc:postgresql://" + pgServer + ":" + pgPort + "/" + name("papdb"), papDB + "username": "pap",
		papDB + "existingSecret.enabled": true, papDB + "existingSecret.name": secret("pap"), papDB + "existingSecret.key": "password",
		"scorpio.db.dbhost": pgServer, "scorpio.db.user": "ngb", "scorpio.db.existingSecret.enabled": true,
		"scorpio.db.existingSecret.name": secret("scorpio"), "scorpio.db.existingSecret.key": "password",
		scorpioEnv + "[0].name": "QUARKUS_OTEL_ENABLED", scorpioEnv + "[0].value": "false",
		scorpioEnv + "[1].name": "QUARKUS_OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", scorpioEnv + "[1].value": "",
		scorpioEnv + "[2].name": "QUARKUS_OTEL_EXPORTER_OTLP_TRACES_PROTOCOL", scorpioEnv + "[2].value": "grpc",
		scorpioEnv + "[3].name": "QUARKUS_OTEL_SERVICE_NAME", scorpioEnv + "[3].value": "scorpio",
		scorpioEnv + "[4].name": "QUARKUS_FLYWAY_SCHEMAS", scorpioEnv + "[4].value": "public",
		scorpioEnv + "[5].name": "QUARKUS_FLYWAY_DEFAULT_SCHEMA", scorpioEnv + "[5].value": "public",
		scorpioEnv + "[6].name": "DBPORT", scorpioEnv + "[6].value": pgPort,
		// Scorpio and IdentityHub pin the schema public, so they keep their own database in shared.
		scorpioEnv + "[7].name": "DBNAME", scorpioEnv + "[7].value": "ngb",
		"identityhub.postgresql.host": pgServer, "identityhub.postgresql.port": pgPort, "identityhub.postgresql.database": "ih",
		"identityhub.postgresql.auth.username": "ih", "identityhub.postgresql.auth.existingSecret": secret("identityhub"),
		"identityhub.postgresql.auth.existingSecretPasswordKey": "password",
		"statusListServer.postgresql.host":                      pgServer, "statusListServer.postgresql.port": pgPort,
		"statusListServer.postgresql.database": name("statuslistdb"), "statusListServer.postgresql.auth.username": "statuslist",
		statusAuth: secret("status-list"), "statusListServer.postgresql.auth.existingSecretPasswordKey": "password",
	}
	if db != "" {
		out["keycloak.database.schema"] = "keycloak"
	}
	return out
}

func with(leaves map[string]any, set map[string]any) map[string]any {
	out := maps.Clone(leaves)
	maps.Copy(out, set)
	return out
}

func TestPostgresModeKeySets(t *testing.T) {
	b := providerBundle(t)
	tests := []struct {
		name    string
		mode    string
		answers map[string]any
		want    map[string]any
	}{
		{"unset", "", nil, map[string]any{}},
		{"bundled", model.ModeBundled, nil, managedLeaves(true)},
		{"cluster", model.ModeCluster, map[string]any{"clusterPostgis": "yes"}, managedLeaves(false)},
		{"external, per component", model.ModeExternal, map[string]any{"server": pgServer}, externalLeaves("")},
		{"external, per component, explicit layout", model.ModeExternal,
			map[string]any{"layout": layoutPer, "server": pgServer, "sharedDatabase": pgShared}, externalLeaves("")},
		{"external, shared", model.ModeExternal,
			map[string]any{"layout": layoutShared, "server": pgServer, "sharedDatabase": pgShared}, externalLeaves(pgShared)},
		{"external, row overrides", model.ModeExternal,
			map[string]any{"server": pgServer, "host.keycloak": pgRowHost, "port.til": pgOtherPort, "port.scorpio": pgOtherPort},
			with(externalLeaves(""), map[string]any{"keycloak.database.host": pgRowHost, tilDB + "port": pgOtherInt,
				scorpioEnv + "[6].value": pgOtherPort})},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tree, err := Render(b, postgresProfile(tc.mode, tc.answers), Options{})
			if err != nil {
				t.Fatal(err)
			}
			got := postgresLeaves(tree)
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
			own := pathStrings(ModeTargets(b, postgres, tc.mode))
			for p := range got {
				if !slices.ContainsFunc(own, func(o string) bool { return p == o || strings.HasPrefix(p, o+"[") }) {
					t.Errorf("%s is rendered but not declared by mode %s", p, tc.mode)
				}
			}
		})
	}
}
