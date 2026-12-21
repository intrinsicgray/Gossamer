// Command gossamer-runtime is the desktop launcher for packaged Gossamer
// applications. It opens the resource pack (appended to the executable or a
// .gsres sidecar), serves the assets over localhost and opens the native
// webview window.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/intrinsicgray/gossamer/config"
	"github.com/intrinsicgray/gossamer/desktop"
	"github.com/intrinsicgray/gossamer/filesystem"
	"github.com/intrinsicgray/gossamer/httpassets"
	"github.com/intrinsicgray/gossamer/pack"
	"github.com/intrinsicgray/gossamer/serve"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "gossamer-runtime: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	debug := flag.Bool("debug", false, "enable webview developer tools")
	flag.Parse()
	if flag.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %v", flag.Args())
	}

	p, err := pack.OpenAuto()
	if err != nil {
		return fmt.Errorf("open resource pack: %w", err)
	}
	defer p.Close()

	configData, err := p.GetAsset(config.FileName)
	if err != nil {
		return fmt.Errorf("read %s from pack: %w", config.FileName, err)
	}
	cfg, err := config.Parse(configData)
	if err != nil {
		return err
	}

	sandboxDir, err := filesystem.UserDataDir(cfg.Author, cfg.Title)
	if err != nil {
		return fmt.Errorf("determine user data dir: %w", err)
	}

	srv := serve.New(
		httpassets.New(p, httpassets.Options{NoCache: true}),
		serve.Options{
			Host: "127.0.0.1",
			Port: 0,
		},
	)
	if err := srv.Start(); err != nil {
		return err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "gossamer-runtime: shutdown server: %v\n", err)
		}
	}()

	return desktop.Run(desktop.Options{
		Config:     cfg,
		Assets:     p,
		SandboxDir: sandboxDir,
		URL:        srv.URL() + "/",
		Debug:      *debug,
	})
}
