package serve

import (
	"bytes"
	"net/http"
	"strconv"
	"strings"
)

// reloadScript is the client-side live reload snippet. It is injected in
// memory into HTML responses only; it is never written to disk.
const reloadScript = `<script>
(function () {
  if (window.__GOSSAMER_RELOAD__) return;
  window.__GOSSAMER_RELOAD__ = true;
  var es = new EventSource("` + SSEPath + `");
  es.addEventListener("reload", function () {
    console.log("[Gossamer] Reloading...");
    location.reload();
  });
  es.onerror = function () {
    console.warn("[Gossamer] SSE connection lost, retrying...");
  };
})();
</script>
`

func serveWithInjection(w http.ResponseWriter, r *http.Request, next http.Handler) {
	if r.Method == http.MethodHead {
		// HEAD responses have no body to inject; passing them through keeps
		// the handler's Content-Length intact.
		next.ServeHTTP(w, r)
		return
	}
	iw := &injectWriter{ResponseWriter: w}
	next.ServeHTTP(iw, r)
	iw.finish()
}

// injectWriter buffers HTML document responses so the reload client can be
// injected in memory before writing them to the client. Non-HTML responses
// and responses without an explicit HTML Content-Type pass through unchanged.
type injectWriter struct {
	http.ResponseWriter
	wroteHeader bool
	status      int
	passthrough bool
	buffer      bytes.Buffer
}

func (w *injectWriter) shouldBuffer(status int) bool {
	if status == http.StatusNoContent || status == http.StatusNotModified || status == http.StatusPartialContent || status < 200 {
		return false
	}
	if w.Header().Get("Content-Range") != "" {
		return false
	}
	if w.Header().Get("Content-Encoding") != "" {
		return false
	}
	ct := strings.ToLower(strings.TrimSpace(w.Header().Get("Content-Type")))
	return strings.HasPrefix(ct, "text/html")
}

func (w *injectWriter) WriteHeader(status int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	w.status = status
	if w.shouldBuffer(status) {
		return
	}
	w.passthrough = true
	w.ResponseWriter.WriteHeader(status)
}

func (w *injectWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		if w.Header().Get("Content-Type") == "" {
			// Preserve net/http content sniffing by passing through.
			w.wroteHeader = true
			w.status = http.StatusOK
			w.passthrough = true
			return w.ResponseWriter.Write(p)
		}
		w.WriteHeader(http.StatusOK)
	}
	if w.passthrough {
		return w.ResponseWriter.Write(p)
	}
	return w.buffer.Write(p)
}

func (w *injectWriter) finish() {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	if w.passthrough {
		return
	}

	body := injectReloadScript(w.buffer.Bytes())
	header := w.ResponseWriter.Header()
	header.Del("Content-Length")
	header.Set("Content-Length", strconv.Itoa(len(body)))
	w.ResponseWriter.WriteHeader(w.status)
	if len(body) > 0 {
		_, _ = w.ResponseWriter.Write(body)
	}
	w.buffer.Reset()
	w.passthrough = true
}

func (w *injectWriter) Flush() {
	if !w.passthrough && w.wroteHeader {
		w.finish()
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// asciiLower returns a copy of b with ASCII uppercase letters converted to
// lowercase. Unlike bytes.ToLower it never changes the length or the
// non-ASCII bytes, so byte offsets in the result index the original body.
func asciiLower(b []byte) []byte {
	out := make([]byte, len(b))
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		out[i] = c
	}
	return out
}

// injectReloadScript inserts the reload client into full HTML documents only,
// before </head> when present, otherwise before </body>, otherwise at the end.
// HTML fragments (for example panels snippets) are left untouched.
func injectReloadScript(body []byte) []byte {
	if len(body) == 0 {
		return body
	}
	lower := asciiLower(body)
	if !bytes.Contains(lower, []byte("<html")) && !bytes.Contains(lower, []byte("<!doctype html")) {
		return body
	}

	insertAt := func(idx int) []byte {
		out := make([]byte, 0, len(body)+len(reloadScript)+1)
		out = append(out, body[:idx]...)
		out = append(out, '\n')
		out = append(out, reloadScript...)
		out = append(out, body[idx:]...)
		return out
	}

	if idx := bytes.Index(lower, []byte("</head>")); idx >= 0 {
		return insertAt(idx)
	}
	if idx := bytes.Index(lower, []byte("</body>")); idx >= 0 {
		return insertAt(idx)
	}
	return insertAt(len(body))
}
