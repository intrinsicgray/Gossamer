package serve

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInjectReloadScript(t *testing.T) {
	t.Run("before closing head case-insensitive", func(t *testing.T) {
		body := []byte(`<!DOCTYPE html><HTML><HEAD><TITLE>X</TITLE></HEAD><BODY>hi</BODY></HTML>`)
		got := string(injectReloadScript(body))
		if !strings.Contains(got, "__GOSSAMER_RELOAD__") {
			t.Fatalf("script not injected: %s", got)
		}
		if strings.Index(got, "__GOSSAMER_RELOAD__") > strings.Index(strings.ToLower(got), "</head>") {
			t.Errorf("script after </head>: %s", got)
		}
	})

	t.Run("before closing body when no head", func(t *testing.T) {
		body := []byte(`<!doctype html><html><body>hi</body></html>`)
		got := string(injectReloadScript(body))
		if !strings.Contains(got, "__GOSSAMER_RELOAD__") {
			t.Fatalf("script not injected: %s", got)
		}
		if strings.Index(got, "__GOSSAMER_RELOAD__") > strings.Index(got, "</body>") {
			t.Errorf("script after </body>: %s", got)
		}
	})

	t.Run("appended when no head or body close", func(t *testing.T) {
		body := []byte(`<html><div>x</div></html>`)
		got := string(injectReloadScript(body))
		if !strings.HasPrefix(got, `<html><div>x</div></html>`) || !strings.Contains(got, "__GOSSAMER_RELOAD__") {
			t.Errorf("unexpected output: %s", got)
		}
	})

	t.Run("fragment untouched", func(t *testing.T) {
		body := []byte(`<div class="panel">content</div>`)
		got := string(injectReloadScript(body))
		if got != string(body) {
			t.Errorf("fragment modified: %s", got)
		}
	})

	t.Run("empty untouched", func(t *testing.T) {
		if got := injectReloadScript(nil); got != nil {
			t.Errorf("nil body returned %q", got)
		}
	})

	t.Run("non-ASCII uppercase does not shift tag offsets", func(t *testing.T) {
		// bytes.ToLower would shorten İ to i and misalign </head>.
		body := []byte("<!DOCTYPE html><HTML><HEAD><TITLE>İ</TITLE></HEAD><BODY>hi</BODY></HTML>")
		got := injectReloadScript(body)
		if !strings.Contains(string(got), "__GOSSAMER_RELOAD__") {
			t.Fatalf("script not injected: %s", got)
		}
		if !strings.HasPrefix(string(got), "<!DOCTYPE html><HTML><HEAD><TITLE>İ</TITLE>") {
			t.Errorf("original HTML altered: %s", got)
		}
		if strings.Index(string(got), "__GOSSAMER_RELOAD__") > strings.Index(strings.ToLower(string(got)), "</head>") {
			t.Errorf("script after </head>: %s", got)
		}
		if !strings.Contains(string(got), "</HEAD><BODY>hi</BODY></HTML>") {
			t.Errorf("closing tags altered: %s", got)
		}
	})

	t.Run("skips injection when content encoding set", func(t *testing.T) {
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "text/html")
		rec.Header().Set("Content-Encoding", "gzip")
		iw := &injectWriter{ResponseWriter: rec}
		if iw.shouldBuffer(200) {
			t.Error("shouldBuffer true with Content-Encoding set")
		}
	})

	t.Run("partial content not buffered", func(t *testing.T) {
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "text/html")
		iw := &injectWriter{ResponseWriter: rec}
		if iw.shouldBuffer(http.StatusPartialContent) {
			t.Error("shouldBuffer true for 206 Partial Content")
		}
		rec.Header().Set("Content-Range", "bytes 0-1/10")
		if iw.shouldBuffer(http.StatusOK) {
			t.Error("shouldBuffer true with Content-Range set")
		}
	})
}
