// Package e2e tests the container image in all modes.
//
// The tests are skipped unless E2E_IMAGE is set. Use 'make e2e' to build the image and run them.
// The container uses the host network, to be able to reach the upstream servers of the tests.
package e2e

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const timeout = 30 * time.Second

var client = &http.Client{
	Timeout: timeout,
	Transport: &http.Transport{
		// #nosec G402 self-signed test certificate
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	},
	CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// server is a running request-logger container.
type server struct {
	url  string
	out  *syncBuffer
	stop func()
}

type response struct {
	code   int
	header http.Header
	body   string
	tls    *tls.ConnectionState
}

// dockerRun returns the command to run the image. The directory is mounted at the same path as on the host.
func dockerRun(ctx context.Context, t *testing.T, name, dir string, args ...string) *exec.Cmd {
	t.Helper()
	image := os.Getenv("E2E_IMAGE")
	if image == "" {
		t.Skip("E2E_IMAGE is not set")
	}

	run := []string{"run", "--rm", "--name", name, "--network", "host"}
	if dir != "" {
		run = append(run, "--volume", dir+":"+dir+":ro")
	}
	run = append(run, image)
	return exec.CommandContext(ctx, "docker", append(run, args...)...)
}

// start the image with the given arguments and wait until it accepts connections.
func start(t *testing.T, scheme, dir string, args ...string) *server {
	t.Helper()
	port := freePort(t)
	name := fmt.Sprintf("request-logger-e2e-%d-%d", os.Getpid(), port)

	out := &syncBuffer{}
	cmd := dockerRun(context.Background(), t, name, dir, append(args, "--port", strconv.Itoa(port))...)
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()

	s := &server{
		url: fmt.Sprintf("%s://127.0.0.1:%d", scheme, port),
		out: out,
		stop: sync.OnceFunc(func() {
			removeContainer(name)
			select {
			case <-exited:
			case <-time.After(timeout):
				_ = cmd.Process.Kill()
			}
		}),
	}
	t.Cleanup(func() {
		s.stop()
		if t.Failed() {
			t.Logf("output of %v:\n%s", args, out)
		}
	})

	dialer := &net.Dialer{Timeout: time.Second}
	for deadline := time.Now().Add(timeout); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		select {
		case <-exited:
			t.Fatal("container exited before it was ready")
		default:
		}
		conn, err := dialer.DialContext(t.Context(), "tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err == nil {
			_ = conn.Close()
			return s
		}
	}
	t.Fatal("container is not ready")
	return nil
}

// removeContainer does not use the context of the test, as it is already canceled during the cleanup.
func removeContainer(name string) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	_ = exec.CommandContext(ctx, "docker", "rm", "--force", name).Run()
}

// request sends a request, the headers are pairs of name and value.
func (s *server) request(t *testing.T, method, path, body string, headers ...string) response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, s.url+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response{code: resp.StatusCode, header: resp.Header, body: string(data), tls: resp.TLS}
}

func (s *server) get(t *testing.T, path string) response {
	t.Helper()
	return s.request(t, http.MethodGet, path, "")
}

// expectLog waits until the output contains the text, as it arrives asynchronously.
func (s *server) expectLog(t *testing.T, text string) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if strings.Contains(s.out.String(), text) {
			return
		}
	}
	t.Errorf("output does not contain %q", text)
}

func (r response) expect(t *testing.T, code int, body string) {
	t.Helper()
	if r.code != code || r.body != body {
		t.Errorf("got %d %q, want %d %q", r.code, r.body, code, body)
	}
}

func (r response) expectHeader(t *testing.T, name, want string) {
	t.Helper()
	if got := r.header.Get(name); got != want {
		t.Errorf("header %s: got %q, want %q", name, got, want)
	}
}

func expectContains(t *testing.T, s string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(s, part) {
			t.Errorf("%q does not contain %q", s, part)
		}
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	addr, ok := l.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("unexpected address %v", l.Addr())
	}
	return addr.Port
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
