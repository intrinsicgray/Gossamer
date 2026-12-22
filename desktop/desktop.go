package desktop

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync/atomic"

	"github.com/intrinsicgray/gossamer/config"
	"github.com/intrinsicgray/gossamer/desktop/fullscreen"
	"github.com/intrinsicgray/gossamer/desktop/icon"
	"github.com/intrinsicgray/gossamer/desktop/navguard"
	webview "github.com/intrinsicgray/webview_go"
)

// guardedWebView is implemented by the Intrinsicgray webview_go fork. It is
// checked at runtime so the package still compiles against older revisions.
type guardedWebView interface {
	SetNavigationGuard(fn func(url string) bool)
	SetBindingToken(token string)
}

// DesktopInitScript is the only script injected into the webview.
// It marks the page as running inside the desktop host; Gossamer does not alter frontend files.
const DesktopInitScript = "window.__DESKTOP__ = true;"

// Options configures the desktop window.
type Options struct {
	// Config supplies title, resolution, icon, fullscreen and the opaque config JSON returned by getConfig().
	Config *config.Config
	// Assets is the asset source used for the icon and setIcon(). Packs implement fs.FS.
	Assets fs.FS
	// SandboxDir is the per-application user data directory exposed to the readFile/writeFile/listFiles/setKey/getKey bindings.
	SandboxDir string
	// URL is the local HTTP URL loaded in the webview.
	URL string
	// Debug enables webview developer tools.
	Debug bool
}

// Run creates the native window, registers the JavaScript bridge, navigates to URL and runs the UI loop until the window is closed.
func Run(opts Options) error {
	if opts.Config == nil {
		return errors.New("desktop: nil config")
	}
	if opts.Assets == nil {
		return errors.New("desktop: nil assets")
	}
	if opts.SandboxDir == "" {
		return errors.New("desktop: empty sandbox dir")
	}
	if opts.URL == "" {
		return errors.New("desktop: empty URL")
	}

	guard, err := navguard.New(opts.URL)
	if err != nil {
		return fmt.Errorf("desktop: navigation guard: %w", err)
	}
	token, err := newBindingToken()
	if err != nil {
		return err
	}

	if err := os.MkdirAll(opts.SandboxDir, 0o755); err != nil {
		return fmt.Errorf("desktop: create sandbox dir: %w", err)
	}

	configJSON, err := rawConfigJSON(opts.Config)
	if err != nil {
		return err
	}

	w := webview.New(opts.Debug)
	if w == nil {
		return errors.New("desktop: cannot create webview")
	}
	defer w.Destroy()

	guarded, ok := w.(guardedWebView)
	if !ok {
		return errors.New("desktop: webview_go does not support navigation guards or binding tokens; update the dependency")
	}
	guarded.SetBindingToken(token)
	guarded.SetNavigationGuard(guard)

	w.SetTitle(opts.Config.Title)
	w.SetSize(
		opts.Config.Resolution.Width,
		opts.Config.Resolution.Height,
		webview.HintNone,
	)
	w.Init(DesktopInitScript)

	if opts.Config.Icon != "" {
		if data, err := fs.ReadFile(opts.Assets, opts.Config.Icon); err == nil {
			icon.Set(w.Window(), data)
		}
	}

	var isFullscreen atomic.Bool
	isFullscreen.Store(opts.Config.Fullscreen)
	if opts.Config.Fullscreen {
		fullscreen.Set(w.Window(), true)
	}

	if err := registerBinds(w, opts, configJSON, &isFullscreen); err != nil {
		return err
	}

	w.Navigate(opts.URL)
	w.Run()
	return nil
}

func newBindingToken() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("desktop: generate binding token: %w", err)
	}
	return hex.EncodeToString(buf[:]), nil
}

func rawConfigJSON(cfg *config.Config) (json.RawMessage, error) {
	if raw := cfg.RawJSON(); len(raw) > 0 {
		return raw, nil
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("desktop: marshal config: %w", err)
	}
	return json.RawMessage(data), nil
}
