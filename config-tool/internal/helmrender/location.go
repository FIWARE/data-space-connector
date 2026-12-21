package helmrender

import (
	"regexp"
	"strconv"
)

// locations are the forms in which Helm's errors name a template, most specific first; group 1 is the template
// path as Helm prints it (<chart>/templates/<f>, a subchart's under <chart>/charts/<sub>/), group 2 the line.
var locations = []*regexp.Regexp{
	// A fail or other function error during execution (engine.reformatExecErrorMsg).
	regexp.MustCompile(`execution error at \(([^():\s]+):(\d+)(?::\d+)?\)`),
	// A template that does not parse (engine.cleanupParseError).
	regexp.MustCompile(`parse error at \(([^():\s]+):(\d+)(?::\d+)?\)`),
	// text/template's own execution error, e.g. a nil pointer.
	regexp.MustCompile(`template: ([^():\s]+):(\d+)(?::\d+)?:`),
	// A rendered manifest that is not YAML (releaseutil.SortManifests); it has no template line.
	regexp.MustCompile(`YAML parse error on ([^:\s]+):()`),
}

// locate returns the template and line a Helm render error names; empty and 0 when it names none.
func locate(msg string) (string, int) {
	for _, re := range locations {
		m := re.FindStringSubmatch(msg)
		if m == nil {
			continue
		}
		line, _ := strconv.Atoi(m[2])
		return m[1], line
	}
	return "", 0
}
