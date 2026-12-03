package model

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
)

// featuresTextFile holds the UI's group titles, which the core does not ship (ADR 0018).
const featuresTextFile = "stages/featuresText.ts"

var (
	groupTitlesBlock = regexp.MustCompile(`(?s)const GROUP_TITLES\b[^=]*=\s*\{(.*?)\}`)
	groupTitleKey    = regexp.MustCompile(`(?m)^\s*['"]?([\w.-]+)['"]?\s*:`)
)

// TestGroupsHaveUITitles keeps GROUP_TITLES in step with Groups, so no group shows its bare id as a heading.
func TestGroupsHaveUITitles(t *testing.T) {
	src, err := os.ReadFile(filepath.Join(uiSrcDir, featuresTextFile))
	if err != nil {
		t.Fatal(err)
	}
	block := groupTitlesBlock.FindSubmatch(src)
	if block == nil {
		t.Fatalf("%s: no GROUP_TITLES object", featuresTextFile)
	}
	var titled []Group
	for _, m := range groupTitleKey.FindAllSubmatch(block[1], -1) {
		titled = append(titled, Group(m[1]))
	}
	for _, g := range Groups() {
		if !slices.Contains(titled, g) {
			t.Errorf("group %s has no title in GROUP_TITLES (%s)", g, featuresTextFile)
		}
	}
	for _, g := range titled {
		if !slices.Contains(groups, g) {
			t.Errorf("GROUP_TITLES (%s) titles %s, which is not a group of model.Groups", featuresTextFile, g)
		}
	}
}
