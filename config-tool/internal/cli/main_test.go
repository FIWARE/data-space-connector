package cli

import (
	"os"
	"testing"
)

// renderSkippedPrefix starts the info block of an L3 that had no chart to render.
const renderSkippedPrefix = "info    [render] Stage 7 Review\n  template render skipped"

// noChart is a chart finder that finds none.
func noChart(string) string { return "" }

// TestMain makes --chart-dir the only chart generate renders, so no test depends on the checkout's built subcharts.
func TestMain(m *testing.M) {
	chartFinder = func(dir string) func(string) string { return func(string) string { return dir } }
	os.Exit(m.Run())
}
