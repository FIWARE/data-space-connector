// Package doclink checks a repo-relative doc link (path, optional #anchor) against the repository's Markdown.
package doclink

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

const (
	// anchorSep separates a doc path from its anchor.
	anchorSep = "#"
	// fence opens and closes a fenced code block, whose lines are no headings.
	fence = "```"
	// headingMark starts an ATX heading.
	headingMark = "#"
)

// Check returns an error when doc's file is missing under root or its anchor names no heading of that file.
func Check(root, doc string) error {
	file, anchor, _ := strings.Cut(doc, anchorSep)
	data, err := os.ReadFile(filepath.Join(root, file))
	if err != nil {
		return err
	}
	if anchor != "" && !slices.Contains(HeadingSlugs(string(data)), anchor) {
		return fmt.Errorf("%s: no heading has the anchor %q", file, anchor)
	}
	return nil
}

// HeadingSlugs returns the GitHub anchor of every ATX heading in markdown, outside fenced code blocks.
func HeadingSlugs(markdown string) []string {
	var slugs []string
	seen := map[string]int{}
	fenced := false
	for _, line := range strings.Split(markdown, "\n") {
		if strings.HasPrefix(line, fence) {
			fenced = !fenced
			continue
		}
		title, ok := strings.CutPrefix(strings.TrimLeft(line, headingMark), " ")
		if fenced || !ok || !strings.HasPrefix(line, headingMark) {
			continue
		}
		slug := githubSlug(title)
		if n := seen[slug]; n > 0 {
			slugs = append(slugs, fmt.Sprintf("%s-%d", slug, n))
		} else {
			slugs = append(slugs, slug)
		}
		seen[slug]++
	}
	return slugs
}

// githubSlug lowercases title, keeps letters, digits, '-' and '_', and turns spaces into '-', as GitHub does.
func githubSlug(title string) string {
	var sb strings.Builder
	for _, c := range strings.ToLower(strings.TrimSpace(title)) {
		switch {
		case unicode.IsLetter(c) || unicode.IsDigit(c) || c == '-' || c == '_':
			sb.WriteRune(c)
		case c == ' ':
			sb.WriteByte('-')
		}
	}
	return sb.String()
}
