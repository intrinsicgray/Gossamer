package serve

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

type watcher struct {
	fw       *fsnotify.Watcher
	debounce time.Duration
	trigger  func()
	logf     func(format string, args ...any)

	mu     sync.Mutex
	timer  *time.Timer
	closed bool
}

// newWatcher watches the given directories recursively (including
// subdirectories created later) and calls trigger after a debounce interval
// following filesystem changes.
func newWatcher(paths []string, debounce time.Duration, trigger func(), logf func(string, ...any)) (*watcher, error) {
	fw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, fmt.Errorf("serve: watcher: %w", err)
	}

	w := &watcher{
		fw:       fw,
		debounce: debounce,
		trigger:  trigger,
		logf:     logf,
	}

	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			_ = fw.Close()
			return nil, fmt.Errorf("serve: watch %s: %w", p, err)
		}
		if !info.IsDir() {
			_ = fw.Close()
			return nil, fmt.Errorf("serve: watch %s: not a directory", p)
		}
		if err := w.addTree(p); err != nil {
			_ = fw.Close()
			return nil, fmt.Errorf("serve: watch %s: %w", p, err)
		}
	}

	go w.loop()
	return w, nil
}

func (w *watcher) addTree(root string) error {
	return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		return w.fw.Add(path)
	})
}

func (w *watcher) loop() {
	for {
		select {
		case event, ok := <-w.fw.Events:
			if !ok {
				return
			}
			if w.logf != nil {
				w.logf("[Gossamer] Changed: %s", event.Name)
			}
			if event.Has(fsnotify.Create) {
				if info, err := os.Stat(event.Name); err == nil && info.IsDir() {
					_ = w.addTree(event.Name)
				}
			}
			w.schedule()
		case err, ok := <-w.fw.Errors:
			if !ok {
				return
			}
			if w.logf != nil {
				w.logf("[Gossamer] Watcher error: %v", err)
			}
		}
	}
}

func (w *watcher) schedule() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	if w.timer != nil {
		w.timer.Stop()
	}
	w.timer = time.AfterFunc(w.debounce, func() {
		w.mu.Lock()
		closed := w.closed
		w.mu.Unlock()
		if closed {
			return
		}
		w.trigger()
	})
}

func (w *watcher) close() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	w.mu.Unlock()
	_ = w.fw.Close()
}
