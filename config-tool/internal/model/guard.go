package model

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

const (
	// globAny matches any run of characters in a key name, or one whole key segment on its own.
	globAny = "*"
	// globDeep matches any number of segments, none included.
	globDeep = "**"
	// globElement matches any list element.
	globElement = "[*]"
	// globPathChars mark a guard entry as a path glob rather than a key name.
	globPathChars = ".["
	// envValueKey holds the literal value of an env-style list element ({name, value}).
	envValueKey = "value"
)

// errGlob is the base of every guard entry that does not parse.
var errGlob = errors.New("overrideGuard: invalid glob")

// OverrideGuard names the leaves no hand override may set, because they hold secret material (ADR 0047 §8).
// A referenceKeys match wins over the other two lists.
type OverrideGuard struct {
	// SecretKeyPatterns match a leaf's final key name; `*` stands for any run of characters.
	SecretKeyPatterns []string `yaml:"secretKeyPatterns"`
	// SecretPaths are path globs over the chart-relative leaf path: `*` one segment, `**` any number, `[*]` any element.
	SecretPaths []string `yaml:"secretPaths"`
	// ReferenceKeys name a Secret, a key in one, or a look-alike: key names, or path globs when they hold `.` or `[`.
	ReferenceKeys []string `yaml:"referenceKeys"`
	// SecretEnvNames match, case-insensitively, the name of an env-style list element whose literal value is guarded,
	// or a key of a map-style env block (SecretEnvMaps).
	SecretEnvNames []string `yaml:"secretEnvNames"`
	// SecretEnvMaps are path globs of map-style env blocks, whose keys are env names and whose values are literals.
	SecretEnvMaps []string `yaml:"secretEnvMaps"`
}

// Guard is a compiled OverrideGuard; the zero value refuses nothing.
type Guard struct {
	secretKeys []string
	secretPaths,
	refPaths [][]globSegment
	refKeys []string
	// secretEnv are SecretEnvNames upper-cased.
	secretEnv []string
	envMaps   [][]globSegment
}

// globSegment is one segment of a path glob: a key-name pattern, any element, or any number of segments.
type globSegment struct {
	key     string
	element bool
	deep    bool
}

// Guard returns the bundle's compiled override guard.
func (b Bundle) Guard() Guard {
	return b.guard
}

// Refuses reports whether a hand override may not set the leaf at the chart-relative path p.
func (g Guard) Refuses(p roundtrip.Path) bool {
	last := lastKey(p)
	for _, k := range g.refKeys {
		if matchName(k, last) {
			return false
		}
	}
	for _, r := range g.refPaths {
		if matchPath(r, p) {
			return false
		}
	}
	for _, s := range g.secretPaths {
		if matchPath(s, p) {
			return true
		}
	}
	if g.refusesEnvMapKey(p) {
		return true
	}
	for _, k := range g.secretKeys {
		if matchName(k, last) {
			return true
		}
	}
	return false
}

// RefusesEnv reports whether the leaf at the chart-relative path p is the literal `value` of an env-style list element
// whose name is guarded. A valueFrom reference is never refused; name is the element's sibling `name` scalar.
func (g Guard) RefusesEnv(p roundtrip.Path, name string) bool {
	if len(p) < 2 || name == "" {
		return false
	}
	if k, ok := p[len(p)-1].Key(); !ok || k != envValueKey {
		return false
	}
	if _, ok := p[len(p)-2].Index(); !ok {
		return false
	}
	return g.secretEnvName(name)
}

// refusesEnvMapKey reports whether p is a key of a map-style env block whose name is guarded.
func (g Guard) refusesEnvMapKey(p roundtrip.Path) bool {
	if len(p) == 0 {
		return false
	}
	name, ok := p[len(p)-1].Key()
	if !ok || !g.secretEnvName(name) {
		return false
	}
	return slices.ContainsFunc(g.envMaps, func(m []globSegment) bool { return matchPath(m, p[:len(p)-1]) })
}

// secretEnvName reports whether the env name matches a SecretEnvNames entry, case-insensitively.
func (g Guard) secretEnvName(name string) bool {
	name = strings.ToUpper(name)
	return slices.ContainsFunc(g.secretEnv, func(pat string) bool { return matchName(pat, name) })
}

// compileGuard checks every entry of g; nil compiles to the zero Guard.
func compileGuard(g *OverrideGuard) (Guard, error) {
	var out Guard
	if g == nil {
		return out, nil
	}
	for _, k := range g.SecretKeyPatterns {
		if k == "" || strings.ContainsAny(k, globPathChars) {
			return Guard{}, fmt.Errorf("%w: secretKeyPatterns entry %q is not a key name", errGlob, k)
		}
		out.secretKeys = append(out.secretKeys, k)
	}
	for _, e := range g.SecretEnvNames {
		if e == "" || strings.ContainsAny(e, globPathChars) {
			return Guard{}, fmt.Errorf("%w: secretEnvNames entry %q is not a name", errGlob, e)
		}
		out.secretEnv = append(out.secretEnv, strings.ToUpper(e))
	}
	for _, s := range g.SecretPaths {
		segs, err := parseGlob(s)
		if err != nil {
			return Guard{}, err
		}
		out.secretPaths = append(out.secretPaths, segs)
	}
	for _, m := range g.SecretEnvMaps {
		segs, err := parseGlob(m)
		if err != nil {
			return Guard{}, err
		}
		out.envMaps = append(out.envMaps, segs)
	}
	for _, r := range g.ReferenceKeys {
		if r != "" && !strings.ContainsAny(r, globPathChars) {
			out.refKeys = append(out.refKeys, r)
			continue
		}
		segs, err := parseGlob(r)
		if err != nil {
			return Guard{}, err
		}
		out.refPaths = append(out.refPaths, segs)
	}
	return out, nil
}

// parseGlob reads a dotted path glob; each part is a key pattern, `**`, or either followed by `[*]` suffixes.
func parseGlob(s string) ([]globSegment, error) {
	if s == "" {
		return nil, fmt.Errorf("%w: empty path", errGlob)
	}
	var out []globSegment
	for _, part := range strings.Split(s, ".") {
		name, elements := part, 0
		for strings.HasSuffix(name, globElement) {
			name, elements = strings.TrimSuffix(name, globElement), elements+1
		}
		if name == "" || strings.ContainsAny(name, "[]") {
			return nil, fmt.Errorf("%w: %q: bad segment %q", errGlob, s, part)
		}
		out = append(out, globSegment{key: name, deep: name == globDeep})
		for range elements {
			out = append(out, globSegment{element: true})
		}
	}
	return out, nil
}

// matchPath reports whether the glob g matches the whole path p.
func matchPath(g []globSegment, p roundtrip.Path) bool {
	if len(g) == 0 {
		return len(p) == 0
	}
	if g[0].deep {
		for i := 0; i <= len(p); i++ {
			if matchPath(g[1:], p[i:]) {
				return true
			}
		}
		return false
	}
	if len(p) == 0 {
		return false
	}
	_, isIndex := p[0].Index()
	switch {
	case g[0].element:
		if !isIndex {
			return false
		}
	case isIndex:
		return false
	case g[0].key == globAny:
	default:
		k, _ := p[0].Key()
		if !matchName(g[0].key, k) {
			return false
		}
	}
	return matchPath(g[1:], p[1:])
}

// matchName matches a key name against a pattern in which `*` stands for any run of characters.
func matchName(pattern, name string) bool {
	parts := strings.Split(pattern, globAny)
	if len(parts) == 1 {
		return pattern == name
	}
	if !strings.HasPrefix(name, parts[0]) {
		return false
	}
	name = name[len(parts[0]):]
	for _, mid := range parts[1 : len(parts)-1] {
		i := strings.Index(name, mid)
		if i < 0 {
			return false
		}
		name = name[i+len(mid):]
	}
	return strings.HasSuffix(name, parts[len(parts)-1])
}

// lastKey is the final key segment of p, "" when p holds none.
func lastKey(p roundtrip.Path) string {
	for i := len(p) - 1; i >= 0; i-- {
		if k, ok := p[i].Key(); ok {
			return k
		}
	}
	return ""
}
