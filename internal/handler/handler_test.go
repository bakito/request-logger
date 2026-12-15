package handler

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/gorilla/mux"

	"github.com/bakito/request-logger/internal/conf"
)

func TestForwardFor(t *testing.T) {
	var got *http.Request
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		w.Header().Set("Set-Cookie", "c=d; Domain=127.0.0.1")
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte("short and stout"))
	}))
	defer upstream.Close()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://proxy.local/a%2Fb/?q=1&q=2", http.NoBody)
	req.Header.Set("Cookie", "a=1; b=2")
	req.RemoteAddr = "10.0.0.1:1234"
	rec := httptest.NewRecorder()
	ForwardFor(upstream.URL+"/base/", true, false)(rec, req)

	if rec.Code != http.StatusTeapot || rec.Body.String() != "short and stout" {
		t.Errorf("unexpected response %d %q", rec.Code, rec.Body)
	}
	if want := "/base/a%2Fb/?q=1&q=2"; got.RequestURI != want {
		t.Errorf("got URI %q, want %q", got.RequestURI, want)
	}
	if c := got.Header.Values("Cookie"); len(c) != 1 || c[0] != "a=1; b=2" {
		t.Errorf("unexpected cookies %q", c)
	}
	if ip := got.Header.Get("X-Forwarded-For"); ip != "10.0.0.1" {
		t.Errorf("unexpected X-Forwarded-For %q", ip)
	}
	if c := rec.Header().Get("Set-Cookie"); c != "c=d; Domain=proxy.local" {
		t.Errorf("unexpected Set-Cookie %q", c)
	}
}

func TestReplayConcurrent(t *testing.T) {
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			uri, body := fmt.Sprintf("/replay/%d", i), fmt.Sprintf("body %d", i)
			train := httptest.NewRequestWithContext(t.Context(), http.MethodPost, uri, strings.NewReader(body))
			train.Header.Set(headerTrainReplay, "true")
			train.Header.Set("Content-Type", "text/custom")
			Replay(httptest.NewRecorder(), train)

			rec := httptest.NewRecorder()
			Replay(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, uri, http.NoBody))
			if rec.Body.String() != body || rec.Header().Get("Content-Type") != "text/custom" {
				t.Errorf("unexpected replay %q %v", rec.Body, rec.Header())
			}
		})
	}
	wg.Wait()
}

func TestRandomCode(t *testing.T) {
	for perc, want := range map[string]int{"0": http.StatusOK, "1": http.StatusBadGateway} {
		for range 1000 {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
			rec := httptest.NewRecorder()
			RandomCode(rec, mux.SetURLVars(req, map[string]string{"code": "502", "perc": perc}))
			if rec.Code != want {
				t.Fatalf("percentage %s: got %d, want %d", perc, rec.Code, want)
			}
		}
	}
}

func TestRandomSleep(t *testing.T) {
	for sleep, want := range map[string]int{
		"0":                   http.StatusOK,
		"08":                  http.StatusOK,
		"9223372036854775807": http.StatusBadRequest,
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
		rec := httptest.NewRecorder()
		RandomSleep(rec, mux.SetURLVars(req, map[string]string{"sleep": sleep}))
		if rec.Code != want {
			t.Errorf("sleep %s: got %d, want %d", sleep, rec.Code, want)
		}
	}
}

func TestLogBodyAsStringIsPerRequest(t *testing.T) {
	h := LogBody(false)
	out := captureStdout(t, func() {
		for _, asString := range []string{"false", "true", "false"} {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader("hi\r\n"))
			req.Header.Set(headerBodyAsString, asString)
			h(httptest.NewRecorder(), req)
		}
	})
	if want := "[104 105]\nhi\n[104 105]\n"; out != want {
		t.Errorf("got %q, want %q", out, want)
	}
}

func TestConfigLogBody(t *testing.T) {
	long := strings.Repeat("a", 10_000)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(long+"\nb"))
	req.Header.Set("Content-Type", "text/custom")
	rec := httptest.NewRecorder()
	out := captureStdout(t, func() {
		ConfigLogBody(conf.LogBody{AsString: true, LineLength: true, ResponseCode: http.StatusAccepted})(rec, req)
	})

	if want := "     10002 | " + long + "\n           | b\n"; out != want {
		t.Errorf("unexpected output %q", out)
	}
	if ct := rec.Result().Header.Get("Content-Type"); rec.Code != http.StatusAccepted || ct != "text/custom" {
		t.Errorf("unexpected response %d %q", rec.Code, ct)
	}
}

func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()

	stdout := os.Stdout
	os.Stdout = file
	defer func() { os.Stdout = stdout }()
	f()

	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestForwardForRedirect(t *testing.T) {
	var location string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", location)
		w.WriteHeader(http.StatusFound)
	}))
	defer upstream.Close()

	for _, tc := range []struct{ location, want string }{
		{upstream.URL + "/base/a%2Fb?q=1#f", "/a%2Fb?q=1#f"},
		{upstream.URL + "/base", "/"},
		{"/base/login", "/login"},
		{"login", "/dir/login"},
		{upstream.URL + "/base//evil.example", "/evil.example"},
		{upstream.URL + "/basement", upstream.URL + "/basement"},
		{"https://example.com/base/x", "https://example.com/base/x"},
	} {
		location = tc.location
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/dir/page", http.NoBody)
		ForwardFor(upstream.URL+"/base/", true, false)(rec, req)
		if got := rec.Header().Get("Location"); rec.Code != http.StatusFound || got != tc.want {
			t.Errorf("%s: got %d %q, want %q", tc.location, rec.Code, got, tc.want)
		}
	}
}
