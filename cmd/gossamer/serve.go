package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/intrinsicgray/gossamer/httpassets"
	"github.com/intrinsicgray/gossamer/ignore"
	"github.com/intrinsicgray/gossamer/serve"
)

func newServeCmd() *cobra.Command {
	var (
		dir           string
		host          string
		allowedHosts  []string
		port          int
		noBrowserOpen bool
		noReload      bool
		verbose       bool
	)

	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Serve a web directory with live reload",
		Long:  "Serve the static web assets in --dir on a local HTTP server.\nHTML responses get a live-reload client injected unless --no-reload is set.",
		Example: `  gossamer serve
  gossamer serve --dir examples/minimal-web --port 8080
  gossamer serve --no-browser-open --no-reload`,
		RunE: func(cmd *cobra.Command, args []string) error {
			info, err := os.Stat(dir)
			if err != nil {
				return fmt.Errorf("serve: %w", err)
			}
			if !info.IsDir() {
				return fmt.Errorf("serve: %q is not a directory", dir)
			}

			opts := serve.Options{
				Host:         host,
				AllowedHosts: allowedHosts,
				Port:         port,
				OpenBrowser:  !noBrowserOpen,
				LiveReload:   !noReload,
				WatchPaths:   []string{dir},
			}
			if verbose {
				opts.Logf = func(format string, args ...any) {
					fmt.Fprintf(cmd.ErrOrStderr(), format+"\n", args...)
				}
			}

			handler, err := newServeHandler(dir)
			if err != nil {
				return err
			}
			srv := serve.New(handler, opts)
			if err := srv.Start(); err != nil {
				return fmt.Errorf("serve: %w", err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Serving %s at %s\n", dir, srv.URL())

			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()

			serveErr := make(chan error, 1)
			go func() { serveErr <- srv.Wait() }()

			select {
			case err := <-serveErr:
				return err
			case <-ctx.Done():
				shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if err := srv.Shutdown(shutdownCtx); err != nil {
					return fmt.Errorf("serve: shutdown: %w", err)
				}
				fmt.Fprintln(cmd.OutOrStdout(), "Stopped")
				return nil
			}
		},
	}

	cmd.Flags().StringVar(&dir, "dir", ".", "web directory to serve")
	cmd.Flags().StringVar(&host, "host", "127.0.0.1", "bind address")
	cmd.Flags().StringSliceVar(&allowedHosts, "allowed-host", nil, "additional hostname accepted in the Host header (repeatable)")
	cmd.Flags().IntVar(&port, "port", 0, "bind port (0 picks a free port)")
	cmd.Flags().BoolVar(&noBrowserOpen, "no-browser-open", false, "do not open the browser automatically")
	cmd.Flags().BoolVar(&noReload, "no-reload", false, "disable live reload")
	cmd.Flags().BoolVar(&verbose, "verbose", false, "enable watcher logging")
	return cmd
}

// newServeHandler builds the asset handler for dir, hiding paths excluded by
// .gossamerignore.
func newServeHandler(dir string) (http.Handler, error) {
	matcher, err := ignore.Load(dir)
	if err != nil {
		return nil, fmt.Errorf("serve: %w", err)
	}
	return httpassets.New(ignore.FilterFS(os.DirFS(dir), matcher), httpassets.Options{NoCache: true}), nil
}
