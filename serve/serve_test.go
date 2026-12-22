package serve

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/intrinsicgray/gossamer/httpassets"
)

func startTestServer(t *testing.T, handler http.Handler, opts Options) *Server {
	t.Helper()
	srv := New(handler, opts)
	if err := srv.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			t.Errorf("Shutdown: %v", err)
		}
	})
	return srv
}

func getBody(t *testing.T, url string) (*http.Response, string) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s: %v", url, err)
	}
	return resp, string(body)
}

func openSSE(t *testing.T, baseURL string) (*http.Response, *bufio.Reader, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+SSEPath, nil)
	if err != nil {
		cancel()
		t.Fatalf("new SSE request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatalf("SSE request: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		cancel()
		t.Fatalf("SSE status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		resp.Body.Close()
		cancel()
		t.Fatalf("SSE Content-Type = %q, want text/event-stream", ct)
	}

	br := bufio.NewReader(resp.Body)
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			resp.Body.Close()
			cancel()
			t.Fatalf("reading SSE greeting: %v", err)
		}
		if strings.TrimSpace(line) == ": connected" {
			return resp, br, cancel
		}
	}
}

func waitForReload(t *testing.T, br *bufio.Reader) {
	t.Helper()
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("waiting for reload event: %v", err)
		}
		if strings.TrimSpace(line) != "event: reload" {
			continue
		}
		data, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("reading reload data: %v", err)
		}
		if strings.TrimSpace(data) != "data: {}" {
			t.Fatalf("reload data = %q, want data: {}", strings.TrimSpace(data))
		}
		return
	}
}

func TestLiveReloadInjection(t *testing.T) {
	const page = `<!DOCTYPE html><html><head><title>Home</title></head><body>hello</body></html>`
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Content-Length", fmt.Sprint(len(page)))
			io.WriteString(w, page)
		case "/nohead":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<!DOCTYPE html><html><body>no head</body></html>`)
		case "/fragment":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<div class="panel">fragment</div>`)
		case "/data":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"ok":true}`)
		default:
			http.NotFound(w, r)
		}
	})
	srv := startTestServer(t, handler, Options{LiveReload: true})

	resp, body := getBody(t, srv.URL()+"/")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if !strings.Contains(body, `EventSource("/__gossamer_sse")`) {
		t.Errorf("index missing injected reload client:\n%s", body)
	}
	if !strings.Contains(body, "<title>Home</title>") {
		t.Errorf("index content altered:\n%s", body)
	}
	scriptPos := strings.Index(body, "__GOSSAMER_RELOAD__")
	headPos := strings.Index(body, "</head>")
	if scriptPos < 0 || headPos < 0 || scriptPos > headPos {
		t.Errorf("reload script not injected before </head>:\n%s", body)
	}
	if resp.ContentLength != int64(len(body)) {
		t.Errorf("Content-Length = %d, actual body = %d", resp.ContentLength, len(body))
	}

	_, body = getBody(t, srv.URL()+"/nohead")
	if !strings.Contains(body, "__GOSSAMER_RELOAD__") || !strings.Contains(body, "</body></html>") {
		t.Errorf("nohead body not injected properly:\n%s", body)
	}
	if strings.Index(body, "__GOSSAMER_RELOAD__") > strings.Index(body, "</body>") {
		t.Errorf("reload script not injected before </body>:\n%s", body)
	}

	_, body = getBody(t, srv.URL()+"/fragment")
	if body != `<div class="panel">fragment</div>` {
		t.Errorf("HTML fragment was modified: %q", body)
	}

	_, body = getBody(t, srv.URL()+"/data")
	if body != `{"ok":true}` {
		t.Errorf("JSON response was modified: %q", body)
	}
}

func TestLiveReloadDisabled(t *testing.T) {
	const page = `<!DOCTYPE html><html><head></head><body>plain</body></html>`
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, page)
	})
	srv := startTestServer(t, handler, Options{})

	resp, body := getBody(t, srv.URL()+"/")
	if body != page {
		t.Errorf("HTML modified with LiveReload off: %q", body)
	}
	if strings.Contains(body, "__GOSSAMER_RELOAD__") {
		t.Error("reload script injected with LiveReload off")
	}
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}

	resp, _ = getBody(t, srv.URL()+SSEPath)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("SSE path status = %d, want 404 when LiveReload is off", resp.StatusCode)
	}
}

func TestSSEAndReload(t *testing.T) {
	srv := startTestServer(t, http.NotFoundHandler(), Options{LiveReload: true})

	req, err := http.NewRequest(http.MethodPost, srv.URL()+SSEPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST SSE: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST SSE status = %d, want 405", resp.StatusCode)
	}

	resp, br, cancel := openSSE(t, srv.URL())
	defer func() {
		cancel()
		resp.Body.Close()
	}()

	srv.Reload()
	waitForReload(t, br)

	// Shutdown must not hang while an SSE client is still connected.
	done := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		done <- srv.Shutdown(ctx)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Shutdown hung with an active SSE client")
	}
	if err := srv.Wait(); err != nil {
		t.Errorf("Wait: %v", err)
	}
}

func TestWatcherTriggersReload(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "index.html")
	if err := os.WriteFile(file, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}

	srv := startTestServer(t, http.NotFoundHandler(), Options{
		LiveReload: true,
		WatchPaths: []string{dir},
		Debounce:   40 * time.Millisecond,
		Logf:       func(format string, args ...any) {},
	})

	resp, br, cancel := openSSE(t, srv.URL())
	defer func() {
		cancel()
		resp.Body.Close()
	}()

	if err := os.WriteFile(file, []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitForReload(t, br)

	// Newly created directories must be watched too.
	newDir := filepath.Join(dir, "nested")
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		t.Fatal(err)
	}
	time.Sleep(250 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(newDir, "file.txt"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitForReload(t, br)
}

func TestHTTPAssetsHandler(t *testing.T) {
	fsys := fstest.MapFS{
		"index.html": {Data: []byte(`<!DOCTYPE html><html><head></head><body>static</body></html>`)},
		"js/app.js":  {Data: []byte(`console.log("static");`)},
	}
	handler := httpassets.New(fsys, httpassets.Options{NoCache: true})
	srv := startTestServer(t, handler, Options{LiveReload: true})

	resp, body := getBody(t, srv.URL()+"/")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET / = %d", resp.StatusCode)
	}
	if !strings.Contains(body, "__GOSSAMER_RELOAD__") || !strings.Contains(body, "static") {
		t.Errorf("index = %q", body)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != srv.URL() {
		t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, srv.URL())
	}
	if got := resp.Header.Get("Cross-Origin-Resource-Policy"); got != "same-origin" {
		t.Errorf("Cross-Origin-Resource-Policy = %q, want same-origin", got)
	}

	resp, body = getBody(t, srv.URL()+"/js/app.js")
	if resp.StatusCode != http.StatusOK || body != `console.log("static");` {
		t.Errorf("GET js/app.js = %d %q", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
		t.Errorf("Content-Type = %q, want text/javascript", ct)
	}
}

func TestLiveReloadRangeAndHead(t *testing.T) {
	const page = `<!DOCTYPE html><html><head><title>x</title></head><body>body</body></html>`
	fsys := fstest.MapFS{
		"index.html": {Data: []byte(page)},
		"data.txt":   {Data: []byte("0123456789")},
	}
	handler := httpassets.New(fsys, httpassets.Options{})
	srv := startTestServer(t, handler, Options{LiveReload: true})

	t.Run("HEAD keeps Content-Length", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodHead, srv.URL()+"/", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("HEAD /: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		if resp.ContentLength != int64(len(page)) {
			t.Errorf("Content-Length = %d, want %d", resp.ContentLength, len(page))
		}
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if len(body) != 0 {
			t.Errorf("HEAD body length = %d, want 0", len(body))
		}
	})

	t.Run("206 is not injected", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodGet, srv.URL()+"/", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Range", "bytes=10-19")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET / range: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusPartialContent {
			t.Fatalf("status = %d, want 206", resp.StatusCode)
		}
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if string(body) != page[10:20] {
			t.Errorf("body = %q, want %q", body, page[10:20])
		}
		if strings.Contains(string(body), "__GOSSAMER_RELOAD__") {
			t.Error("reload script injected into a partial response")
		}
		if got, want := resp.Header.Get("Content-Range"), fmt.Sprintf("bytes 10-19/%d", len(page)); got != want {
			t.Errorf("Content-Range = %q, want %q", got, want)
		}
	})

	t.Run("full response is still injected", func(t *testing.T) {
		resp, body := getBody(t, srv.URL()+"/")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		if !strings.Contains(body, "__GOSSAMER_RELOAD__") {
			t.Errorf("full HTML response missing reload script: %q", body)
		}
	})
}

func TestHostGuard(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ok")
	})
	srv := startTestServer(t, handler, Options{})

	status := func(host string) int {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, srv.URL()+"/", nil)
		if err != nil {
			t.Fatal(err)
		}
		if host != "" {
			req.Host = host
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET with Host %q: %v", host, err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	for _, host := range []string{
		"",
		"127.0.0.1:4321",
		"localhost",
		"localhost:4321",
		"LOCALHOST.",
		"[::1]:4321",
		"[::1]",
		"192.168.1.10:8080",
	} {
		if got := status(host); got != http.StatusOK {
			t.Errorf("Host %q status = %d, want 200", host, got)
		}
	}
	for _, host := range []string{"evil.example", "evil.example:4321"} {
		if got := status(host); got != http.StatusForbidden {
			t.Errorf("Host %q status = %d, want 403", host, got)
		}
	}
}

func TestHostGuardAllowedHosts(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ok")
	})
	srv := startTestServer(t, handler, Options{AllowedHosts: []string{"myapp.local", "Ignored:8080"}})

	status := func(host string) int {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, srv.URL()+"/", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET with Host %q: %v", host, err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	for _, host := range []string{"myapp.local:9999", "IGNORED:1", "MyApp.Local."} {
		if got := status(host); got != http.StatusOK {
			t.Errorf("Host %q status = %d, want 200", host, got)
		}
	}
	if got := status("other.local"); got != http.StatusForbidden {
		t.Errorf("Host %q status = %d, want 403", "other.local", got)
	}
}

func TestRunStopsOnContextCancel(t *testing.T) {
	srv := New(http.NotFoundHandler(), Options{})
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Run(ctx) }()

	deadline := time.Now().Add(2 * time.Second)
	for srv.URL() == "" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if srv.URL() == "" {
		cancel()
		t.Fatal("server did not start")
	}
	if !strings.HasPrefix(srv.URL(), "http://127.0.0.1:") {
		t.Errorf("URL = %q", srv.URL())
	}

	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop after context cancellation")
	}
}

func TestStartErrors(t *testing.T) {
	srv := New(http.NotFoundHandler(), Options{WatchPaths: []string{filepath.Join(t.TempDir(), "missing")}, LiveReload: true})
	if err := srv.Start(); err == nil {
		t.Fatal("Start with missing watch path succeeded, want error")
	}

	notDir := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(notDir, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv = New(http.NotFoundHandler(), Options{WatchPaths: []string{notDir}, LiveReload: true})
	if err := srv.Start(); err == nil {
		t.Fatal("Start with file watch path succeeded, want error")
	}

	srv = New(http.NotFoundHandler(), Options{})
	if err := srv.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := srv.Start(); err == nil {
		t.Error("second Start succeeded, want error")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		t.Errorf("Shutdown: %v", err)
	}
}
