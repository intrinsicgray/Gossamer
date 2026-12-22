// Package serve implements the HTTP development server, optional browser
// opening and watch/SSE live reload. It is pure Go.
package serve

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Options configures the server.
type Options struct {
	// Host is the bind address (default "127.0.0.1").
	Host string
	// AllowedHosts lists additional hostnames accepted in the Host header, in
	// addition to the bind host and loopback names (localhost, 127.0.0.1, ::1).
	// IP literals are always accepted. Other hostnames are rejected with 403
	// to prevent DNS rebinding.
	AllowedHosts []string
	// Port is the bind port; 0 lets the OS choose a free port.
	Port int
	// OpenBrowser opens the default browser at the server URL after start.
	OpenBrowser bool
	// LiveReload enables the SSE endpoint, in-memory HTML reload script
	// injection and filesystem watching of WatchPaths.
	LiveReload bool
	// WatchPaths lists directories to watch recursively when LiveReload is
	// on. Every path must be an existing directory.
	WatchPaths []string
	// Debounce is the quiet period before broadcasting a reload (default 150ms).
	Debounce time.Duration
	// Logf receives log messages; nil disables logging.
	Logf func(format string, args ...any)
}

// Server is an HTTP server with optional browser opening and live reload.
type Server struct {
	opts    Options
	handler http.Handler
	broker  *sseBroker
	ctx     context.Context
	cancel  context.CancelFunc

	mu         sync.Mutex
	started    bool
	stopping   bool
	ln         net.Listener
	httpServer *http.Server
	watcher    *watcher
	url        string
	serveErr   error
	done       chan struct{}
}

// New returns a Server serving handler. When LiveReload is enabled, HTML
// responses get the SSE reload client injected in memory and SSEPath is
// handled by the server.
func New(handler http.Handler, opts Options) *Server {
	if handler == nil {
		handler = http.NotFoundHandler()
	}
	if opts.Host == "" {
		opts.Host = "127.0.0.1"
	}
	if opts.Debounce <= 0 {
		opts.Debounce = 150 * time.Millisecond
	}

	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		opts:   opts,
		ctx:    ctx,
		cancel: cancel,
	}

	inner := handler
	if opts.LiveReload {
		s.broker = newSSEBroker()
		inner = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == SSEPath {
				s.handleSSE(w, r)
				return
			}
			serveWithInjection(w, r, handler)
		})
	}
	s.handler = validateHost(inner, opts.Host, opts.AllowedHosts)

	return s
}

// Start binds the listener, starts watching WatchPaths when live reload is
// enabled and starts serving in the background. Use URL to get the actual
// address (useful with Port 0).
func (s *Server) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.started {
		return errors.New("serve: server already started")
	}
	if s.stopping {
		return errors.New("serve: server closed")
	}

	addr := net.JoinHostPort(s.opts.Host, strconv.Itoa(s.opts.Port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("serve: listen on %s: %w", addr, err)
	}

	port := ln.Addr().(*net.TCPAddr).Port
	displayHost := s.opts.Host
	switch displayHost {
	case "", "0.0.0.0", "::":
		displayHost = "127.0.0.1"
	}
	url := "http://" + net.JoinHostPort(displayHost, strconv.Itoa(port))

	if s.opts.LiveReload && len(s.opts.WatchPaths) > 0 {
		w, err := newWatcher(s.opts.WatchPaths, s.opts.Debounce, func() {
			if s.broker != nil {
				s.broker.broadcast()
			}
		}, s.opts.Logf)
		if err != nil {
			_ = ln.Close()
			return err
		}
		s.watcher = w
	}

	s.ln = ln
	s.url = url
	s.httpServer = &http.Server{
		Handler:           s.handler,
		ReadHeaderTimeout: 5 * time.Second,
	}
	s.done = make(chan struct{})
	s.started = true

	server := s.httpServer
	done := s.done
	go func() {
		err := server.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		s.mu.Lock()
		s.serveErr = err
		s.mu.Unlock()
		close(done)
	}()

	if s.opts.OpenBrowser {
		go func() {
			time.Sleep(150 * time.Millisecond)
			openURL(url)
		}()
	}

	return nil
}

// URL returns the base URL of the server, or "" before Start.
func (s *Server) URL() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.url
}

// Reload broadcasts a reload event to all connected SSE clients.
func (s *Server) Reload() {
	if s.broker != nil {
		s.broker.broadcast()
	}
}

// Wait blocks until the serving goroutine exits and returns its error.
func (s *Server) Wait() error {
	s.mu.Lock()
	done := s.done
	s.mu.Unlock()
	if done == nil {
		return errors.New("serve: server not started")
	}
	<-done
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.serveErr
}

// Shutdown gracefully stops the server and its watcher. It is idempotent.
func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	if !s.started {
		s.stopping = true
		s.cancel()
		s.mu.Unlock()
		return nil
	}
	done := s.done
	if s.stopping {
		s.mu.Unlock()
		select {
		case <-done:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	s.stopping = true
	server := s.httpServer
	watcher := s.watcher
	s.mu.Unlock()

	s.cancel()
	if watcher != nil {
		watcher.close()
	}
	err := server.Shutdown(ctx)
	select {
	case <-done:
	case <-ctx.Done():
		if err == nil {
			err = ctx.Err()
		}
	}
	return err
}

// Run starts the server and blocks until ctx is canceled or the server stops.
// Canceling ctx triggers a graceful Shutdown.
func (s *Server) Run(ctx context.Context) error {
	if err := s.Start(); err != nil {
		return err
	}

	s.mu.Lock()
	done := s.done
	s.mu.Unlock()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.Shutdown(shutdownCtx); err != nil {
			return err
		}
		_ = s.Wait()
		return nil
	case <-done:
		s.mu.Lock()
		watcher := s.watcher
		s.mu.Unlock()
		s.cancel()
		if watcher != nil {
			watcher.close()
		}
		return s.Wait()
	}
}
