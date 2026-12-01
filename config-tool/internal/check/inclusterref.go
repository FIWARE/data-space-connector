package check

import (
	"maps"
	"regexp"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// A host matches as a hostname only between these bounds, so <release>-keycloak-postgres is not <release>-keycloak,
// while a URL with a port or path, a user@host and a .svc.cluster.local form are.
const (
	hostBefore = `(?:^|[/@"'\s])`
	hostAfter  = `(?:$|[:/."'\s])`
)

// inClusterReference returns one finding per final-values location naming one of r's resolved hosts: a string
// leaf, a map key, or a JSON-encoded string, which the bounds cover since a quote bounds a host. Locations sort by
// path; the first matching host in rule order names each.
func inClusterReference(b model.Bundle, r model.CheckRule, p profile.Profile, answers map[string]any, v chartValues) ([]Finding, error) {
	k := r.InClusterReference
	hosts, err := k.Resolve(r.ID, answers, reservedValues(p.Target))
	if err != nil || len(hosts) == 0 {
		return nil, err
	}
	patterns := make([]*regexp.Regexp, len(hosts))
	for i, h := range hosts {
		patterns[i] = regexp.MustCompile(`(?i)` + hostBefore + regexp.QuoteMeta(h) + hostAfter)
	}
	skip := make([]roundtrip.Path, len(k.Skip))
	for i, s := range k.Skip {
		// The bundle validated every path.
		skip[i], _ = roundtrip.ParsePath(s)
	}
	found := map[string]string{}
	visit := func(at roundtrip.Path, s string) {
		key := at.String()
		if _, seen := found[key]; seen || slices.ContainsFunc(skip, func(q roundtrip.Path) bool { return hasPrefix(at, q) }) {
			return
		}
		for i, re := range patterns {
			if re.MatchString(s) {
				found[key] = hosts[i]
				return
			}
		}
	}
	v.walkFinal(b, visit)
	var out []Finding
	for _, path := range slices.Sorted(maps.Keys(found)) {
		msg, err := r.RenderMessage(map[string]string{model.MessagePath: path, model.MessageHost: found[path]})
		if err != nil {
			return nil, err
		}
		out = append(out, finding(r, r.Field, "", msg))
	}
	return out, nil
}

// reservedValues are the reserved refs seeded from t, as the render seeds them.
func reservedValues(t profile.Target) map[string]string {
	out := map[string]string{}
	for ref, val := range map[string]string{
		model.FieldTargetEnvironment: string(t.Environment),
		model.RefTargetRelease:       t.ReleaseName,
		model.RefTargetNamespace:     t.Namespace,
	} {
		if val != "" {
			out[ref] = val
		}
	}
	return out
}

// walkFinal calls visit with every string leaf and every map key of the final values and its path: the rendered
// leaves, then the loaded nodes the render does not replace. A list the render writes by keyed elements replaces
// the loaded list whole, except below a pinned leaf without a kept value, where the loaded node stays final. A loaded
// element past the end of a list the render shortened is not final.
func (v chartValues) walkFinal(b model.Bundle, visit func(roundtrip.Path, string)) {
	var deferred, paths []roundtrip.Path
	written := map[string]bool{}
	for _, l := range v.Leaves() {
		if l.Provenance.Pinned && !l.Provenance.Kept {
			deferred = append(deferred, l.Path)
			continue
		}
		written[l.Path.String()] = true
		paths = append(paths, l.Path)
		visitKeys(l.Path, visit)
		walkValue(l.Path, l.Value, visit)
	}
	var lists []roundtrip.Path
	for _, list := range b.ListTable() {
		if slices.ContainsFunc(paths, func(p roundtrip.Path) bool { return len(p) > len(list.Path) && hasPrefix(p, list.Path) }) {
			lists = append(lists, list.Path)
		}
	}
	replaced := func(p roundtrip.Path) bool {
		if v.Cut(p) {
			return true
		}
		if slices.ContainsFunc(deferred, func(q roundtrip.Path) bool { return hasPrefix(p, q) }) {
			return false
		}
		for i := len(p); i >= 0; i-- {
			if written[p[:i].String()] {
				return true
			}
		}
		return slices.ContainsFunc(lists, func(q roundtrip.Path) bool { return len(p) > len(q) && hasPrefix(p, q) })
	}
	if n, ok := v.Loaded(nil); ok {
		walkNode(nil, n, func(p roundtrip.Path, s string) {
			if !replaced(p) {
				visit(p, s)
			}
		})
	}
}

// visitKeys calls visit with each key segment of p, at the path it ends; a rendered map key is a path segment.
func visitKeys(p roundtrip.Path, visit func(roundtrip.Path, string)) {
	for i, seg := range p {
		if k, ok := seg.Key(); ok {
			visit(p[:i+1], k)
		}
	}
}

// walkValue calls visit with every string and map key below the decoded value val at p.
func walkValue(p roundtrip.Path, val any, visit func(roundtrip.Path, string)) {
	switch val := val.(type) {
	case string:
		visit(p, val)
	case []any:
		for i, e := range val {
			walkValue(appendSeg(p, roundtrip.Index(i)), e, visit)
		}
	case map[string]any:
		for k, e := range val {
			q := appendSeg(p, roundtrip.Key(k))
			visit(q, k)
			walkValue(q, e, visit)
		}
	}
}

// walkNode calls visit with every scalar and map key below the loaded node n at p; an alias is followed.
func walkNode(p roundtrip.Path, n *yaml.Node, visit func(roundtrip.Path, string)) {
	switch n.Kind {
	case yaml.AliasNode:
		walkNode(p, n.Alias, visit)
	case yaml.ScalarNode:
		visit(p, n.Value)
	case yaml.SequenceNode:
		for i, e := range n.Content {
			walkNode(appendSeg(p, roundtrip.Index(i)), e, visit)
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			q := appendSeg(p, roundtrip.Key(n.Content[i].Value))
			visit(q, n.Content[i].Value)
			walkNode(q, n.Content[i+1], visit)
		}
	}
}

// appendSeg returns p extended by s without sharing p's backing array.
func appendSeg(p roundtrip.Path, s roundtrip.Segment) roundtrip.Path {
	return append(slices.Clip(p), s)
}

// hasPrefix reports whether q is a segment prefix of p, p itself included.
func hasPrefix(p, q roundtrip.Path) bool {
	return len(p) >= len(q) && slices.Equal(p[:len(q)], q)
}
