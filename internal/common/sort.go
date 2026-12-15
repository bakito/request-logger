package common

import (
	"cmp"
	"slices"
	"strings"
)

// SortPaths sort the path string slice, from the most to the least specific path.
// The router uses the first matching path, so literals must come before variables like {path:.*}.
func SortPaths(paths []string) {
	slices.SortStableFunc(paths, func(a, b string) int {
		return slices.CompareFunc(strings.Split(a, "/"), strings.Split(b, "/"), compareSegment)
	})
}

// compareSegment compares two path segments by their first difference.
func compareSegment(a, b string) int {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	if c := cmp.Compare(weight(a[i:]), weight(b[i:])); c != 0 {
		return c
	}
	return strings.Compare(a[i:], b[i:])
}

// weight orders literal characters before the end of the segment, and variables last.
func weight(rest string) int {
	switch {
	case rest == "":
		return 1
	case rest[0] == '{':
		return 2
	default:
		return 0
	}
}
