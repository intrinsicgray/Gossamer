package httpassets

import (
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

const DefaultIndex = "index.html"

// Options configures the asset handler.
type Options struct {
	// Index is the index file used for directory URLs (default "index.html").
	Index string
	// NoCache disables client caching with Cache-Control: no-store.
	NoCache bool
}

// New returns an http.Handler that serves assets from fsys.
func New(fsys fs.FS, opts Options) http.Handler {
	if fsys == nil {
		panic("httpassets: nil fs.FS")
	}
	if opts.Index == "" {
		opts.Index = DefaultIndex
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Access-Control-Allow-Origin", "*")
		header.Set("Cross-Origin-Resource-Policy", "cross-origin")
		if opts.NoCache {
			header.Set("Cache-Control", "no-store")
		}

		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			header.Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		name := resolveName(r.URL.Path, opts.Index)
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrInvalid) {
				http.NotFound(w, r)
				return
			}
			http.Error(w, "cannot read asset", http.StatusInternalServerError)
			return
		}

		header.Set("Content-Type", contentType(name))
		header.Set("Content-Length", strconv.Itoa(len(data)))
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write(data)
	})
}

// Dir returns an asset handler serving files from root on disk.
func Dir(root string, opts Options) http.Handler {
	return New(os.DirFS(root), opts)
}

// resolveName maps a URL path to a slash-separated fs.FS asset name.
func resolveName(urlPath, index string) string {
	cleaned := strings.TrimPrefix(path.Clean("/"+urlPath), "/")
	if strings.HasSuffix(urlPath, "/") || cleaned == "" {
		return path.Join(cleaned, index)
	}
	return cleaned
}

func contentType(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if ct, ok := mimeTypes[ext]; ok {
		return ct
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

// mimeTypes keeps web asset types deterministic across operating systems.
// Types not listed here fall back to mime.TypeByExtension and then to
// application/octet-stream.
var mimeTypes = map[string]string{
	// HTML and stylesheets
	".html":  "text/html; charset=utf-8",
	".htm":   "text/html; charset=utf-8",
	".xhtml": "application/xhtml+xml",
	".css":   "text/css; charset=utf-8",

	// JavaScript and data
	".js":          "text/javascript; charset=utf-8",
	".mjs":         "text/javascript; charset=utf-8",
	".json":        "application/json; charset=utf-8",
	".map":         "application/json; charset=utf-8",
	".webmanifest": "application/manifest+json",
	".txt":         "text/plain; charset=utf-8",
	".md":          "text/markdown; charset=utf-8",
	".xml":         "application/xml",
	".csv":         "text/csv; charset=utf-8",

	// Images
	".svg":  "image/svg+xml",
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".avif": "image/avif",
	".ico":  "image/x-icon",
	".bmp":  "image/bmp",
	".tiff": "image/tiff",

	// Fonts
	".woff":  "font/woff",
	".woff2": "font/woff2",
	".ttf":   "font/ttf",
	".otf":   "font/otf",
	".eot":   "application/vnd.ms-fontobject",

	// Audio
	".mp3":  "audio/mpeg",
	".m4a":  "audio/mp4",
	".aac":  "audio/aac",
	".ogg":  "audio/ogg",
	".oga":  "audio/ogg",
	".opus": "audio/opus",
	".wav":  "audio/wav",
	".flac": "audio/flac",

	// Video and streaming
	".mp4":  "video/mp4",
	".m4v":  "video/mp4",
	".webm": "video/webm",
	".ogv":  "video/ogg",
	".mov":  "video/quicktime",
	".m3u8": "application/vnd.apple.mpegurl",
	".mpd":  "application/dash+xml",

	// WebAssembly
	".wasm": "application/wasm",

	// Documents
	".pdf": "application/pdf",
}
