package cmd

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDefaultRoutes(t *testing.T) {
	r := router()
	defaultRoutes(r)

	for path, want := range map[string]int{
		"/":                   http.StatusOK,
		"/echo/foo":           http.StatusOK,
		"/code/404":           http.StatusNotFound,
		"/code/503/foo":       http.StatusServiceUnavailable,
		"/random/code/502/1":  http.StatusBadGateway,
		"/random/code/,00/1":  http.StatusOK, // not a valid code, handled by void
		"/random/sleep/0/foo": http.StatusOK,
	} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody))
		if rec.Code != want {
			t.Errorf("%s: got %d, want %d", path, rec.Code, want)
		}
	}
}
