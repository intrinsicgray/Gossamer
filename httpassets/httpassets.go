package httpassets

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const DefaultIndex = "index.html"

// CORS policy values for Options.CORS.
const (
	// CORSOwnOrigin is the default: Access-Control-Allow-Origin is set to the
	// server's own origin derived from the request Host, so only pages served
	// by this server can read assets cross-origin.
	CORSOwnOrigin = ""
	// CORSDisabled omits the Access-Control-Allow-Origin header.
	CORSDisabled = "none"
	// CORSAny allows every origin.
	CORSAny = "*"
)

// Options configures the asset handler.
type Options struct {
	// Index is the index file used for directory URLs (default "index.html").
	Index string
	// NoCache disables client caching with Cache-Control: no-store.
	NoCache bool
	// CORS controls the Access-Control-Allow-Origin header. The zero value
	// (CORSOwnOrigin) reflects the request's own origin (http://<Host>); set a
	// concrete origin (e.g. "https://example.com"), CORSAny or CORSDisabled to
	// override it.
	CORS string
	// CrossOriginResourcePolicy sets the Cross-Origin-Resource-Policy header.
	// Empty defaults to "same-origin"; set "cross-origin" to allow embedding
	// assets from other origins.
	CrossOriginResourcePolicy string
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
		switch opts.CORS {
		case CORSOwnOrigin:
			if r.Host != "" {
				header.Set("Access-Control-Allow-Origin", "http://"+r.Host)
			}
		case CORSDisabled:
		default:
			header.Set("Access-Control-Allow-Origin", opts.CORS)
		}
		corp := opts.CrossOriginResourcePolicy
		if corp == "" {
			corp = "same-origin"
		}
		header.Set("Cross-Origin-Resource-Policy", corp)
		if opts.NoCache {
			header.Set("Cache-Control", "no-store")
		}

		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			header.Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		name := resolveName(r.URL.Path, opts.Index)
		f, err := fsys.Open(name)
		if err != nil {
			if redirectToDirectory(w, r, fsys, opts.Index) {
				return
			}
			if isDirectory(fsys, name) {
				http.NotFound(w, r)
				return
			}
			if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrInvalid) {
				http.NotFound(w, r)
				return
			}
			http.Error(w, "cannot read asset", http.StatusInternalServerError)
			return
		}

		info, err := f.Stat()
		if err != nil {
			_ = f.Close()
			http.Error(w, "cannot read asset", http.StatusInternalServerError)
			return
		}
		if info.IsDir() {
			_ = f.Close()
			if redirectToDirectory(w, r, fsys, opts.Index) {
				return
			}
			http.NotFound(w, r)
			return
		}
		defer func() { _ = f.Close() }()

		header.Set("Content-Type", contentType(name))
		if rs, ok := f.(io.ReadSeeker); ok {
			http.ServeContent(w, r, name, info.ModTime(), rs)
			return
		}

		data, err := io.ReadAll(f)
		if err != nil {
			http.Error(w, "cannot read asset", http.StatusInternalServerError)
			return
		}
		http.ServeContent(w, r, name, info.ModTime(), bytes.NewReader(data))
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

// redirectToDirectory redirects a directory URL without a trailing slash
// (e.g. "/sub") to its canonical "/sub/" form when the directory contains the
// index file, preserving the query string. It reports whether it wrote a
// redirect.
func redirectToDirectory(w http.ResponseWriter, r *http.Request, fsys fs.FS, index string) bool {
	if strings.HasSuffix(r.URL.Path, "/") {
		return false
	}
	cleaned := path.Clean("/" + r.URL.Path)
	if cleaned == "/" {
		return false
	}
	dir := strings.TrimPrefix(cleaned, "/")
	if _, err := fs.Stat(fsys, path.Join(dir, index)); err != nil {
		return false
	}
	target := &url.URL{Path: cleaned + "/", RawQuery: r.URL.RawQuery}
	http.Redirect(w, r, target.String(), http.StatusMovedPermanently)
	return true
}

// isDirectory reports whether name exists and is a directory in fsys.
func isDirectory(fsys fs.FS, name string) bool {
	info, err := fs.Stat(fsys, name)
	return err == nil && info.IsDir()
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
