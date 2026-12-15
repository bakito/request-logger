package e2e

import (
	"bytes"
	"context"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestVersion(t *testing.T) {
	name := fmt.Sprintf("request-logger-e2e-%d-version", os.Getpid())
	out, err := dockerRun(t.Context(), t, name, "", "--version").CombinedOutput()
	if err != nil {
		t.Error(err)
	}
	// the version is passed as build argument in the Makefile
	expectContains(t, string(out), "request-logger version e2e")
}

func TestDefaultMode(t *testing.T) {
	s := start(t, "http", "")

	t.Run("void", func(t *testing.T) {
		for i := 1; i <= 2; i++ {
			resp := s.request(t, http.MethodPost, "/any/path", "row 1\nrow 2")
			resp.expect(t, http.StatusOK, "")
			resp.expectHeader(t, "Request-No", strconv.Itoa(i))
			resp.expectHeader(t, "Current-Request-Rows", "2")
			resp.expectHeader(t, "Total-Request-Rows", strconv.Itoa(2*i))
		}
		s.expectLog(t, "POST /any/path HTTP/1.1")
		s.expectLog(t, "row 1\nrow 2")
	})

	t.Run("echo", func(t *testing.T) {
		resp := s.request(t, http.MethodPost, "/echo/foo?q=1", "echo body", "X-Test", "echo header")
		if resp.code != http.StatusOK {
			t.Errorf("unexpected code %d", resp.code)
		}
		expectContains(t, resp.body, "POST /echo/foo?q=1 HTTP/1.1", "X-Test: echo header", "RemoteAddr: ", "echo body")
	})

	t.Run("body", func(t *testing.T) {
		resp := s.request(t, http.MethodPost, "/body", "hi\nyou",
			"Content-Type", "text/custom", "Log-Body-Length", "true", "Log-Body-As-String", "true")
		resp.expect(t, http.StatusOK, "")
		resp.expectHeader(t, "Content-Type", "text/custom")
		s.expectLog(t, "         6 | hi\n           | you\n")

		s.request(t, http.MethodPost, "/body/bytes", "hi").expect(t, http.StatusOK, "")
		s.expectLog(t, "[104 105]\n")
	})

	t.Run("code", func(t *testing.T) {
		s.get(t, "/code/204").expect(t, http.StatusNoContent, "")
		s.get(t, "/code/404").expect(t, http.StatusNotFound, "")
		s.get(t, "/code/503/foo").expect(t, http.StatusServiceUnavailable, "")
	})

	t.Run("random code", func(t *testing.T) {
		for range 20 {
			s.get(t, "/random/code/502/1").expect(t, http.StatusBadGateway, "")
			s.get(t, "/random/code/502/0/foo").expect(t, http.StatusOK, "")
		}
	})

	t.Run("random sleep", func(t *testing.T) {
		s.get(t, "/random/sleep/0").expect(t, http.StatusOK, "")
		s.get(t, "/random/sleep/50/foo").expect(t, http.StatusOK, "")
		s.expectLog(t, "Sleep: done")
	})

	t.Run("replay", func(t *testing.T) {
		s.get(t, "/replay/foo").expect(t, http.StatusOK, "")
		s.request(t, http.MethodPost, "/replay/foo", `{"a":1}`, "Content-Type", "application/json", "Train-Replay", "true")

		resp := s.get(t, "/replay/foo")
		resp.expect(t, http.StatusOK, `{"a":1}`)
		resp.expectHeader(t, "Content-Type", "application/json")
		s.get(t, "/replay/other").expect(t, http.StatusOK, "")
	})

	t.Run("metrics", func(t *testing.T) {
		s.request(t, http.MethodPost, "/measured?q=1", "1\n2\n3")
		s.request(t, http.MethodPost, "/measured?q=2", "1")
		expectContains(t, s.get(t, "/metrics").body,
			`request_logger_request_count_total{path="/measured"} 2`,
			`request_logger_request_body_row_count_total{path="/measured"} 4`,
		)
	})
}

func TestDisabledFeatures(t *testing.T) {
	s := start(t, "http", "", "--disableLogger", "--metrics=false", "--countRequestRows=false")

	resp := s.request(t, http.MethodPost, "/not-logged", "row")
	resp.expect(t, http.StatusOK, "")
	resp.expectHeader(t, "Request-No", "1")
	resp.expectHeader(t, "Current-Request-Rows", "")
	// handled like any other path
	s.get(t, "/metrics").expect(t, http.StatusOK, "")

	// stop first, to get the complete output
	s.stop()
	if strings.Contains(s.out.String(), "/not-logged") {
		t.Error("request is logged")
	}
}

func TestConfigMode(t *testing.T) {
	dir := t.TempDir()
	bodyFile := filepath.Join(dir, "body.json")
	configFile := filepath.Join(dir, "config.yaml")
	writeFile(t, bodyFile, []byte(`{"from":"file"}`))
	// the wildcards are first, to verify that the specific paths are still reachable
	writeFile(t, configFile, fmt.Appendf(nil, `
echo:
  - /{path:.*}
  - /custom/echo
logBody:
  - path: /custom/body
    lineLength: true
    asString: true
    responseCode: 202
replay:
  - path: /custom/{path:.*}
    body: wildcard
  - path: /custom/replay
    body: <a/>
    contentType: application/xml
  - path: /custom/file
    bodyFile: %s
    contentType: application/json
void:
  - /custom/void
`, bodyFile))

	s := start(t, "http", dir, "--config", configFile)
	s.expectLog(t, "Serving custom config from '"+configFile+"'")

	expectContains(t, s.get(t, "/anything").body, "GET /anything HTTP/1.1")
	expectContains(t, s.get(t, "/custom/echo").body, "GET /custom/echo HTTP/1.1")
	s.get(t, "/custom/void").expect(t, http.StatusOK, "")
	s.get(t, "/custom/other").expect(t, http.StatusOK, "wildcard")

	resp := s.get(t, "/custom/replay")
	resp.expect(t, http.StatusOK, "<a/>")
	resp.expectHeader(t, "Content-Type", "application/xml")

	resp = s.get(t, "/custom/file")
	resp.expect(t, http.StatusOK, `{"from":"file"}`)
	resp.expectHeader(t, "Content-Type", "application/json")

	resp = s.request(t, http.MethodPost, "/custom/body", "hi\nyou", "Content-Type", "text/custom")
	resp.expect(t, http.StatusAccepted, "")
	resp.expectHeader(t, "Content-Type", "text/custom")
	s.expectLog(t, "         6 | hi\n           | you\n")
}

func TestForwardMode(t *testing.T) {
	for name, newUpstream := range map[string]func(http.Handler) *httptest.Server{
		"http upstream":  httptest.NewServer,
		"https upstream": httptest.NewTLSServer,
	} {
		t.Run(name, func(t *testing.T) {
			upstream := newUpstream(upstreamHandler())
			defer upstream.Close()
			s := start(t, "http", "", "forward", upstream.URL+"/base")

			resp := s.request(t, http.MethodPut, "/a%2Fb/?q=1", "request body", "X-Test", "request header")
			resp.expect(t, http.StatusTeapot, "PUT /base/a%2Fb/?q=1 http request header request body")
			resp.expectHeader(t, "X-Upstream", "response header")
			resp.expectHeader(t, "Request-No", "1")
			s.expectLog(t, "PUT /a%2Fb/?q=1 HTTP/1.1")
			s.expectLog(t, "Request-No (Response): 1\nHTTP/1.1 418 I'm a teapot")

			resp = s.get(t, "/redirect")
			if resp.code != http.StatusFound {
				t.Errorf("unexpected code %d", resp.code)
			}
			resp.expectHeader(t, "Location", "/login?from=redirect")

			expectContains(t, s.get(t, "/metrics").body, `request_logger_request_count_total{path="/redirect"} 1`)

			upstream.Close()
			if resp := s.get(t, "/down"); resp.code != http.StatusBadGateway {
				t.Errorf("unexpected code %d", resp.code)
			}
		})
	}
}

func TestForwardModeDisabledLogger(t *testing.T) {
	upstream := httptest.NewServer(upstreamHandler())
	defer upstream.Close()
	s := start(t, "http", "", "forward", upstream.URL, "--disableLogger")

	s.get(t, "/not-logged").expect(t, http.StatusTeapot, "GET /not-logged http  ")
	s.stop()
	if out := s.out.String(); strings.Contains(out, "/not-logged") || strings.Contains(out, "(Response)") {
		t.Error("request or response is logged")
	}
}

func TestTLS(t *testing.T) {
	dir := t.TempDir()
	key, cert := filepath.Join(dir, "localhost.key"), filepath.Join(dir, "localhost.crt")
	for _, file := range []string{key, cert} {
		data, err := os.ReadFile(filepath.Join("..", "testdata", filepath.Base(file)))
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, file, data)
	}

	t.Run("default mode", func(t *testing.T) {
		s := start(t, "https", dir, "--tlsKey", key, "--tlsCert", cert)
		resp := s.get(t, "/code/404")
		resp.expect(t, http.StatusNotFound, "")

		data, err := os.ReadFile(cert)
		if err != nil {
			t.Fatal(err)
		}
		block, _ := pem.Decode(data)
		if block == nil || !bytes.Equal(resp.tls.PeerCertificates[0].Raw, block.Bytes) {
			t.Error("the configured certificate is not used")
		}
	})

	t.Run("forward mode", func(t *testing.T) {
		upstream := httptest.NewServer(upstreamHandler())
		defer upstream.Close()
		s := start(t, "https", dir, "forward", upstream.URL, "--tlsKey", key, "--tlsCert", cert)
		s.get(t, "/foo").expect(t, http.StatusTeapot, "GET /foo https  ")
	})

	t.Run("missing certificate", func(t *testing.T) {
		name := fmt.Sprintf("request-logger-e2e-%d-tls", os.Getpid())
		// do not wait forever if the server starts anyway
		ctx, cancel := context.WithTimeout(t.Context(), timeout)
		defer cancel()
		cmd := dockerRun(ctx, t, name, dir, "--tlsKey", key)
		defer removeContainer(name)
		out, err := cmd.CombinedOutput()
		if err == nil || ctx.Err() != nil {
			t.Errorf("expected the server to exit with an error, got %v", err)
		}
		expectContains(t, string(out), "missing [tlsCert]")
	})
}

// upstreamHandler answers with the details of the received request.
func upstreamHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/redirect") {
			w.Header().Set("Location", strings.TrimSuffix(r.URL.Path, "redirect")+"login?from=redirect")
			w.WriteHeader(http.StatusFound)
			return
		}
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Upstream", "response header")
		w.WriteHeader(http.StatusTeapot)
		_, _ = fmt.Fprintf(w, "%s %s %s %s %s",
			r.Method, r.RequestURI, r.Header.Get("X-Forwarded-Proto"), r.Header.Get("X-Test"), body)
	})
}

// writeFile writes a file that is readable by the user of the container.
func writeFile(t *testing.T, name string, data []byte) {
	t.Helper()
	if err := os.WriteFile(name, data, 0o600); err != nil {
		t.Fatal(err)
	}
	for path, mode := range map[string]os.FileMode{name: 0o644, filepath.Dir(name): 0o755} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
}
