package middleware

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCountRows(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		want float64
	}{
		"empty":               {"", 0},
		"no trailing newline": {"a\nb", 2},
		"trailing newline":    {"a\nb\n", 2},
		"empty rows":          {"\n\n", 2},
		"very long row":       {strings.Repeat("a", 100_000) + "\nb", 2},
	} {
		t.Run(name, func(t *testing.T) {
			if got := countRows([]byte(tc.body)); got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPathLabels(t *testing.T) {
	p := pathLabels{known: map[string]struct{}{}}
	label := func(uri string) string {
		return p.label(httptest.NewRequestWithContext(t.Context(), http.MethodGet, uri, http.NoBody))
	}

	for i := range maxPaths {
		path := fmt.Sprintf("/%d", i)
		if got := label(path + "?q=1"); got != path {
			t.Fatalf("got %q, want %q", got, path)
		}
	}
	for uri, want := range map[string]string{
		"/0?q=2":                                 "/0",
		"/new":                                   otherPaths,
		"/" + strings.Repeat("a", maxPathLength): otherPaths,
	} {
		if got := label(uri); got != want {
			t.Errorf("%s: got %q, want %q", uri, got, want)
		}
	}
	if len(p.known) != maxPaths {
		t.Errorf("got %d known paths, want %d", len(p.known), maxPaths)
	}
}
