package render

import (
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

const (
	// routesList is the protected-services table's routes list.
	routesList = "decentralizedIam.odrlAuthorization.apisix.routes"
	// plainLeaf is a path no lists row declares.
	plainLeaf = "scorpio.db.user"
)

// TestToolList pins which loaded list elements retirement may delete as dsc-config's own (ADR 0046, 0051 § 2), over
// the routes table and scorpioEnv (base elements plus element targets such as DBPORT).
func TestToolList(t *testing.T) {
	var b model.Bundle
	for _, c := range shippedBundles(t) {
		if c.Version == providerVersion {
			b = c
		}
	}
	tool := map[string]any{"host": "a.example", "uri": "/tool", "priority": 1}
	mine := map[string]any{"host": "a.example", "uri": "/events", "priority": 1}
	routes, _ := b.List(mustPath(t, routesList))
	key, _ := routes.KeyOf(tool)
	written := []profile.WrittenElement{{List: profile.WrittenRoutes, Key: key, SHA256: ElementHash(tool)}}
	tests := []struct {
		name  string
		path  string
		elems []any
		want  bool
	}{
		{name: "a table element source.written holds", path: routesList, elems: []any{tool}, want: true},
		{name: "a hand-written route beside it", path: routesList, elems: []any{tool, mine}, want: false},
		{name: "a written key whose element changed", path: routesList,
			elems: []any{map[string]any{"host": "a.example", "uri": "/tool", "priority": 1, "x": 1}}, want: false},
		{name: "a base element", path: scorpioEnv,
			elems: []any{map[string]any{"name": "QUARKUS_OTEL_ENABLED", "value": "false"}}, want: true},
		{name: "an element target's key", path: scorpioEnv,
			elems: []any{map[string]any{"name": "DBPORT", "value": "5432"}}, want: true},
		{name: "a foreign env var", path: scorpioEnv,
			elems: []any{map[string]any{"name": "MY_FLAG", "value": "1"}}, want: false},
		{name: "a non-mapping element", path: scorpioEnv, elems: []any{"loose"}, want: false},
		{name: "a list no lists row declares is written whole", path: plainLeaf, elems: []any{"x"}, want: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ToolList(b, written, mustPath(t, tc.path), tc.elems); got != tc.want {
				t.Errorf("ToolList = %v, want %v", got, tc.want)
			}
		})
	}
}
