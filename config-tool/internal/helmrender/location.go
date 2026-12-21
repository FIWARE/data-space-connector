package helmrender

import (
	"regexp"
	"strconv"
	"strings"
)

// locations are the forms in which Helm's errors name a template, most specific first; group 1 is the template
// path as Helm prints it (<chart>/templates/<f>, a subchart's under <chart>/charts/<sub>/), group 2 the line.
var locations = []*regexp.Regexp{
	// A fail or other function error during execution (engine.reformatExecErrorMsg).
	regexp.MustCompile(`execution error at \(([^():\s]+):(\d+)(?::\d+)?\)`),
	// A template that does not parse (engine.cleanupParseError).
	regexp.MustCompile(`parse error at \(([^():\s]+):(\d+)(?::\d+)?\)`),
	// Helm 4's traceable form of text/template's execution error, e.g. a nil pointer (engine.TraceableError).
	regexp.MustCompile(`(?m)^\s*([^():\s]+):(\d+)(?::\d+)?\n\s+executing "`),
	// text/template's own execution error, which Helm passes on when it cannot reformat it.
	regexp.MustCompile(`template: ([^():\s]+):(\d+)(?::\d+)?:`),
	// A rendered manifest that is not YAML (releaseutil.SortManifests); it has no template line.
	regexp.MustCompile(`YAML parse error on ([^:\s]+):()`),
}

var (
	// executing is one frame of an execution error in either form: group 1 the template, group 2 the action.
	executing = regexp.MustCompile(`([^():\s]+):\d+(?::\d+)?:?\s+executing "[^"]*" at <([^>]*)>`)
	// valuesRef is a .Values chain in an action; group 1 is the dotted path after .Values.
	valuesRef = regexp.MustCompile(`\.Values((?:\.[A-Za-z_]\w*)+)`)
)

const (
	// chartsSegment is the directory a chart vendors its subcharts in.
	chartsSegment = "charts"
	// pathSep separates the segments of a values path.
	pathSep = "."
)

// location is where a Helm render error points: the template and line, and the values path the failing action read.
type location struct {
	template string
	line     int
	// path is relative to the chart's root values, so a subchart's path starts with its alias; empty when none.
	path string
}

// locate returns where a Helm render error points; the zero location when it names nothing.
func locate(msg string) location {
	var loc location
	for _, re := range locations {
		if m := re.FindStringSubmatch(msg); m != nil {
			loc.line, _ = strconv.Atoi(m[2])
			loc.template = m[1]
			break
		}
	}
	loc.path = valuesPath(msg)
	return loc
}

// valuesPath is the values path of the innermost frame whose action reads .Values, prefixed with the subchart
// aliases of the outermost frame's template, the one being rendered: a helper's .Values is its caller's context,
// whichever chart defines it. A helper called with another dict, or via `template`, which leaves no outer frame,
// is a known limit. Empty when no frame reads .Values.
func valuesPath(msg string) string {
	frames := executing.FindAllStringSubmatch(msg, -1)
	for i := len(frames) - 1; i >= 0; i-- {
		m := valuesRef.FindStringSubmatch(frames[i][2])
		if m == nil {
			continue
		}
		return strings.Join(append(subcharts(frames[0][1]), strings.TrimPrefix(m[1], pathSep)), pathSep)
	}
	return ""
}

// subcharts are the aliases a template path nests under: <chart>/charts/<a>/charts/<b>/templates/... gives a, b.
func subcharts(template string) []string {
	parts := strings.Split(template, "/")
	var out []string
	for i := 1; i+2 < len(parts) && parts[i] == chartsSegment; i += 2 {
		out = append(out, parts[i+1])
	}
	return out
}
