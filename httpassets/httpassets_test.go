package httpassets

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/intrinsicgray/gossamer/pack"
)

func writeAssets(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("mkdir for %q: %v", name, err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatalf("write %q: %v", name, err)
		}
	}
	return dir
}

func TestDirHandler(t *testing.T) {
	dir := writeAssets(t, map[string]string{
		"index.html":       "<html><body>home</body></html>",
		"js/app.js":        "console.log('ok');",
		"css/style.css":    "body { margin: 0; }",
		"sub/index.html":   "<html>sub</html>",
		"noindex/file.txt": "no index here",
	})
	handler := Dir(dir, Options{NoCache: true})

	t.Run("root serves index", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if got := rec.Body.String(); got != "<html><body>home</body></html>" {
			t.Errorf("body = %q", got)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("Content-Type = %q, want text/html", ct)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("Cache-Control = %q, want no-store", got)
		}
		if got, want := rec.Header().Get("Access-Control-Allow-Origin"), "http://"+req.Host; got != want {
			t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, want)
		}
		if got := rec.Header().Get("Cross-Origin-Resource-Policy"); got != "same-origin" {
			t.Errorf("Cross-Origin-Resource-Policy = %q, want same-origin", got)
		}
	})

	t.Run("nested javascript MIME", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/js/app.js", nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if got := rec.Body.String(); got != "console.log('ok');" {
			t.Errorf("body = %q", got)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
			t.Errorf("Content-Type = %q, want text/javascript", ct)
		}
	})

	t.Run("directory URL serves index", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sub/", nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if got := rec.Body.String(); got != "<html>sub</html>" {
			t.Errorf("body = %q", got)
		}
	})

	t.Run("directory URL without slash redirects", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sub?theme=dark", nil))

		if rec.Code != http.StatusMovedPermanently {
			t.Fatalf("status = %d, want 301", rec.Code)
		}
		if got, want := rec.Header().Get("Location"), "/sub/?theme=dark"; got != want {
			t.Errorf("Location = %q, want %q", got, want)
		}
	})

	t.Run("HEAD directory redirect has no body", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/sub", nil))

		if rec.Code != http.StatusMovedPermanently {
			t.Fatalf("status = %d, want 301", rec.Code)
		}
		if rec.Body.Len() != 0 {
			t.Errorf("HEAD body length = %d, want 0", rec.Body.Len())
		}
	})

	t.Run("directory without index is 404", func(t *testing.T) {
		for _, target := range []string{"/noindex", "/noindex/"} {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
			if rec.Code != http.StatusNotFound {
				t.Errorf("GET %s = %d, want 404", target, rec.Code)
			}
		}
	})

	t.Run("HEAD returns headers without body", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/css/style.css", nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if rec.Body.Len() != 0 {
			t.Errorf("HEAD body length = %d, want 0", rec.Body.Len())
		}
		if got, want := rec.Header().Get("Content-Length"), "19"; got != want {
			t.Errorf("Content-Length = %q, want %q", got, want)
		}
	})

	t.Run("missing asset is 404", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/missing.txt", nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("status = %d, want 404", rec.Code)
		}
	})

	t.Run("path traversal cannot escape root", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/../index.html", nil))
		if rec.Code == http.StatusOK && strings.Contains(rec.Body.String(), "home") {
			// Cleaning "/../index.html" yields "/index.html" inside the asset
			// root, which is acceptable; escaping to an external file is not.
		}
		outside := filepath.Join(filepath.Dir(dir), "outside.txt")
		if err := os.WriteFile(outside, []byte("SECRET"), 0o644); err != nil {
			t.Fatalf("write outside: %v", err)
		}
		t.Cleanup(func() { os.Remove(outside) })

		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/../outside.txt", nil))
		if strings.Contains(rec.Body.String(), "SECRET") {
			t.Error("path traversal leaked file outside asset root")
		}
	})

	t.Run("non GET/HEAD is 405", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("status = %d, want 405", rec.Code)
		}
		if got := rec.Header().Get("Allow"); got != "GET, HEAD" {
			t.Errorf("Allow = %q, want GET, HEAD", got)
		}
	})
}

func TestCORSOptions(t *testing.T) {
	fsys := fstest.MapFS{"index.html": {Data: []byte("hi")}}
	tests := []struct {
		name       string
		opts       Options
		host       string
		wantOrigin string
		wantCORP   string
	}{
		{
			name:       "default reflects own origin",
			host:       "127.0.0.1:4321",
			wantOrigin: "http://127.0.0.1:4321",
			wantCORP:   "same-origin",
		},
		{
			name:       "custom origin",
			opts:       Options{CORS: "https://example.com"},
			host:       "127.0.0.1:4321",
			wantOrigin: "https://example.com",
			wantCORP:   "same-origin",
		},
		{
			name:       "any origin",
			opts:       Options{CORS: CORSAny},
			host:       "127.0.0.1:4321",
			wantOrigin: "*",
			wantCORP:   "same-origin",
		},
		{
			name:       "disabled",
			opts:       Options{CORS: CORSDisabled},
			host:       "127.0.0.1:4321",
			wantOrigin: "",
			wantCORP:   "same-origin",
		},
		{
			name:       "custom cross-origin resource policy",
			opts:       Options{CrossOriginResourcePolicy: "cross-origin"},
			host:       "127.0.0.1:4321",
			wantOrigin: "http://127.0.0.1:4321",
			wantCORP:   "cross-origin",
		},
		{
			name:       "custom resource policy value",
			opts:       Options{CrossOriginResourcePolicy: "same-site"},
			host:       "127.0.0.1:4321",
			wantOrigin: "http://127.0.0.1:4321",
			wantCORP:   "same-site",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			handler := New(fsys, tc.opts)
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Host = tc.host
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != tc.wantOrigin {
				t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, tc.wantOrigin)
			}
			if got := rec.Header().Get("Cross-Origin-Resource-Policy"); got != tc.wantCORP {
				t.Errorf("Cross-Origin-Resource-Policy = %q, want %q", got, tc.wantCORP)
			}
		})
	}
}

func TestRangeRequests(t *testing.T) {
	const content = "0123456789"

	check := func(t *testing.T, handler http.Handler, urlPath string) {
		t.Helper()

		t.Run("closed range", func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, urlPath, nil)
			req.Header.Set("Range", "bytes=2-5")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusPartialContent {
				t.Fatalf("status = %d, want 206", rec.Code)
			}
			if got := rec.Body.String(); got != content[2:6] {
				t.Errorf("body = %q, want %q", got, content[2:6])
			}
			if got, want := rec.Header().Get("Content-Range"), fmt.Sprintf("bytes 2-5/%d", len(content)); got != want {
				t.Errorf("Content-Range = %q, want %q", got, want)
			}
			if got, want := rec.Header().Get("Content-Length"), "4"; got != want {
				t.Errorf("Content-Length = %q, want %q", got, want)
			}
			if got := rec.Header().Get("Accept-Ranges"); got != "bytes" {
				t.Errorf("Accept-Ranges = %q, want bytes", got)
			}
		})

		t.Run("suffix range", func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, urlPath, nil)
			req.Header.Set("Range", "bytes=-3")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusPartialContent {
				t.Fatalf("status = %d, want 206", rec.Code)
			}
			if got := rec.Body.String(); got != content[len(content)-3:] {
				t.Errorf("body = %q, want %q", got, content[len(content)-3:])
			}
		})

		t.Run("unsatisfiable range", func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, urlPath, nil)
			req.Header.Set("Range", "bytes=50-60")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusRequestedRangeNotSatisfiable {
				t.Errorf("status = %d, want 416", rec.Code)
			}
			if got, want := rec.Header().Get("Content-Range"), fmt.Sprintf("bytes */%d", len(content)); got != want {
				t.Errorf("Content-Range = %q, want %q", got, want)
			}
		})

		t.Run("HEAD", func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, urlPath, nil))

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			if rec.Body.Len() != 0 {
				t.Errorf("HEAD body length = %d, want 0", rec.Body.Len())
			}
			if got, want := rec.Header().Get("Content-Length"), fmt.Sprint(len(content)); got != want {
				t.Errorf("Content-Length = %q, want %q", got, want)
			}
		})
	}

	t.Run("dir", func(t *testing.T) {
		dir := writeAssets(t, map[string]string{"data.txt": content})
		check(t, Dir(dir, Options{}), "/data.txt")
	})

	t.Run("pack", func(t *testing.T) {
		dir := writeAssets(t, map[string]string{"data.txt": content})
		var buf bytes.Buffer
		if err := pack.Write(dir, &buf); err != nil {
			t.Fatalf("pack.Write: %v", err)
		}
		p, err := pack.OpenPack(bytes.NewReader(buf.Bytes()))
		if err != nil {
			t.Fatalf("pack.OpenPack: %v", err)
		}
		check(t, New(p, Options{}), "/data.txt")
	})
}

// noReadFileFS implements fs.ReadFileFS but rejects ReadFile so tests ensure
// the handler streams assets through Open instead of loading them.
type noReadFileFS struct {
	fsys fs.FS
}

func (n noReadFileFS) Open(name string) (fs.File, error) { return n.fsys.Open(name) }

func (n noReadFileFS) ReadFile(name string) ([]byte, error) {
	return nil, errors.New("ReadFile must not be called")
}

func TestHandlerUsesOpenNotReadFile(t *testing.T) {
	fsys := noReadFileFS{fsys: fstest.MapFS{
		"index.html": {Data: []byte("<html>streamed</html>")},
	}}
	handler := New(fsys, Options{})

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Body.String(); got != "<html>streamed</html>" {
		t.Errorf("body = %q", got)
	}
}

// plainFile hides optional methods of the wrapped fs.File, such as io.Seeker.
type plainFile struct {
	fs.File
}

type nonSeekableFS struct {
	fsys fs.FS
}

func (n nonSeekableFS) Open(name string) (fs.File, error) {
	f, err := n.fsys.Open(name)
	if err != nil {
		return nil, err
	}
	return plainFile{f}, nil
}

func TestHandlerNonSeekableFallback(t *testing.T) {
	fsys := nonSeekableFS{fsys: fstest.MapFS{
		"data.txt": {Data: []byte("0123456789")},
	}}
	handler := New(fsys, Options{})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/data.txt", nil)
	req.Header.Set("Range", "bytes=2-5")
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusPartialContent {
		t.Fatalf("status = %d, want 206", rec.Code)
	}
	if got := rec.Body.String(); got != "2345" {
		t.Errorf("body = %q, want %q", got, "2345")
	}
	if got, want := rec.Header().Get("Content-Range"), "bytes 2-5/10"; got != want {
		t.Errorf("Content-Range = %q, want %q", got, want)
	}
}

func TestNoCacheDisabled(t *testing.T) {
	dir := writeAssets(t, map[string]string{"index.html": "hi"})
	rec := httptest.NewRecorder()
	Dir(dir, Options{}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if got := rec.Header().Get("Cache-Control"); got != "" {
		t.Errorf("Cache-Control = %q, want empty", got)
	}
}

func TestPackHandler(t *testing.T) {
	dir := writeAssets(t, map[string]string{
		"index.html":     "<html>packed</html>",
		"js/app.js":      "console.log('pack');",
		"sub/index.html": "<html>packed sub</html>",
	})
	var buf bytes.Buffer
	if err := pack.Write(dir, &buf); err != nil {
		t.Fatalf("pack.Write: %v", err)
	}
	p, err := pack.OpenPack(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("pack.OpenPack: %v", err)
	}

	var _ fs.FS = p
	handler := New(p, Options{NoCache: true})

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/index.html", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "<html>packed</html>" {
		t.Fatalf("GET /index.html = %d %q", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/js/app.js", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "console.log('pack');" {
		t.Fatalf("GET /js/app.js = %d %q", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("GET /missing = %d, want 404", rec.Code)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sub?x=1", nil))
	if rec.Code != http.StatusMovedPermanently {
		t.Fatalf("GET /sub = %d, want 301", rec.Code)
	}
	if got, want := rec.Header().Get("Location"), "/sub/?x=1"; got != want {
		t.Errorf("Location = %q, want %q", got, want)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sub/", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "<html>packed sub</html>" {
		t.Fatalf("GET /sub/ = %d %q", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/nodir", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("GET /nodir = %d, want 404", rec.Code)
	}
}
