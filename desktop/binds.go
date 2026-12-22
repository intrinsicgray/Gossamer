package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/intrinsicgray/gossamer/desktop/fullscreen"
	"github.com/intrinsicgray/gossamer/desktop/icon"
	"github.com/intrinsicgray/gossamer/filesystem"
	webview "github.com/intrinsicgray/webview_go"
)

func registerBinds(w webview.WebView, opts Options, configJSON json.RawMessage, isFullscreen *atomic.Bool) error {
	cfg := opts.Config
	sandboxDir := opts.SandboxDir

	var titleMu sync.RWMutex
	currentTitle := cfg.Title

	bindings := []struct {
		name string
		fn   any
	}{
		// getConfig returns the raw config.json JSON as-is, including the
		// opaque data payload.
		{"getConfig", func() (json.RawMessage, error) {
			return configJSON, nil
		}},

		{"setTitle", func(title string) {
			w.Dispatch(func() {
				titleMu.Lock()
				currentTitle = title
				titleMu.Unlock()
				w.SetTitle(title)
			})
		}},
		{"getTitle", func() string {
			titleMu.RLock()
			defer titleMu.RUnlock()
			return currentTitle
		}},

		{"setFullscreen", func(enable bool) {
			w.Dispatch(func() {
				fullscreen.Set(w.Window(), enable)
				isFullscreen.Store(enable)
			})
		}},
		{"toggleFullscreen", func() {
			w.Dispatch(func() {
				next := !isFullscreen.Load()
				isFullscreen.Store(next)
				fullscreen.Set(w.Window(), next)
			})
		}},
		{"getFullscreen", func() bool {
			return isFullscreen.Load()
		}},

		{"setKey", func(key, value string) error {
			path := filepath.Join(sandboxDir, filesystem.KeyFilename(cfg.Title, key))
			return filesystem.WriteFileAtomic(path, []byte(value), 0o600)
		}},
		{"getKey", func(key string) (any, error) {
			path := filepath.Join(sandboxDir, filesystem.KeyFilename(cfg.Title, key))
			data, err := os.ReadFile(path)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					return nil, nil
				}
				return nil, err
			}
			return string(data), nil
		}},

		{"readFile", func(relPath string) (string, error) {
			safe, err := filesystem.SafePath(sandboxDir, relPath)
			if err != nil {
				return "", err
			}
			data, err := os.ReadFile(safe)
			if err != nil {
				return "", err
			}
			return string(data), nil
		}},
		{"writeFile", func(relPath, content string) error {
			safe, err := filesystem.SafePath(sandboxDir, relPath)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(safe), 0o755); err != nil {
				return err
			}
			perm := os.FileMode(0o644)
			if info, err := os.Stat(safe); err == nil {
				perm = info.Mode().Perm()
			}
			return filesystem.WriteFileAtomic(safe, []byte(content), perm)
		}},
		{"listFiles", func(relDir string) ([]string, error) {
			safe, err := filesystem.SafePath(sandboxDir, relDir)
			if err != nil {
				return nil, err
			}
			entries, err := os.ReadDir(safe)
			if err != nil {
				return nil, err
			}
			names := make([]string, 0, len(entries))
			for _, e := range entries {
				names = append(names, e.Name())
			}
			return names, nil
		}},

		{"setIcon", func(relPath string) error {
			data, err := fs.ReadFile(opts.Assets, relPath)
			if err != nil {
				return err
			}
			w.Dispatch(func() {
				icon.Set(w.Window(), data)
			})
			return nil
		}},

		{"quit", func() {
			w.Dispatch(func() {
				w.Terminate()
			})
		}},
	}

	for _, b := range bindings {
		if err := w.Bind(b.name, b.fn); err != nil {
			return fmt.Errorf("desktop: bind %s: %w", b.name, err)
		}
	}
	return nil
}
