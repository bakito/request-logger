package common

import (
	"slices"
	"testing"
)

func TestSortPaths(t *testing.T) {
	paths := []string{
		"/Foo",
		"/foo/bar",
		"/foo/{id}",
		"/foo-bar",
		"/foo",
		"/foo{rest:.*}",
		"/{path:.*}",
	}

	// the result must not depend on the order in the config
	for i := range paths {
		got := slices.Concat(paths[i:], paths[:i])
		SortPaths(got)
		assertBefore(t, got, "/foo", "/foo{rest:.*}")
		assertBefore(t, got, "/foo/bar", "/foo/{id}")
		for _, p := range paths[:len(paths)-1] {
			assertBefore(t, got, p, "/{path:.*}")
		}

		reversed := slices.Clone(got)
		slices.Reverse(reversed)
		SortPaths(reversed)
		if !slices.Equal(got, reversed) {
			t.Errorf("order depends on input: %v != %v", got, reversed)
		}
	}
}

func assertBefore(t *testing.T, paths []string, a, b string) {
	t.Helper()
	if slices.Index(paths, a) > slices.Index(paths, b) {
		t.Errorf("%q must be before %q in %v", a, b, paths)
	}
}
