package model

import (
	"cmp"
	"slices"

	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// WritablePaths are the chart values paths the bundle can write (ADR 0051 §2): every compiled target's path, every
// feature render path and every lists-table list, sorted and without duplicates. A path at or below one is writable.
func (b Bundle) WritablePaths() []roundtrip.Path {
	var out []roundtrip.Path
	for _, f := range b.foundations {
		for _, t := range f.Targets {
			out = append(out, t.Path)
		}
	}
	for _, f := range b.Features {
		for _, r := range f.Renders {
			// checkRenders has parsed every render path already.
			if p, err := roundtrip.ParsePath(r.Path); err == nil {
				out = append(out, p)
			}
		}
	}
	for _, l := range b.lists {
		out = append(out, l.Path)
	}
	slices.SortFunc(out, func(a, c roundtrip.Path) int { return cmp.Compare(a.String(), c.String()) })
	return slices.CompactFunc(out, func(a, c roundtrip.Path) bool { return slices.Equal(a, c) })
}

// Writable reports whether p lies at or below one of paths.
func Writable(paths []roundtrip.Path, p roundtrip.Path) bool {
	return slices.ContainsFunc(paths, func(w roundtrip.Path) bool {
		return len(p) >= len(w) && slices.Equal(p[:len(w)], w)
	})
}
