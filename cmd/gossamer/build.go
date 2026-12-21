package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/intrinsicgray/gossamer/build"
	"github.com/intrinsicgray/gossamer/config"
	"github.com/intrinsicgray/gossamer/filesystem"
	"github.com/intrinsicgray/gossamer/pack"
	"github.com/intrinsicgray/gossamer/runtime"
)

func newBuildCmd() *cobra.Command {
	var (
		dir     string
		out     string
		name    string
		target  string
		onefile bool
		webOnly bool
	)

	cmd := &cobra.Command{
		Use:   "build",
		Short: "Package a web directory for distribution",
		Long: "Copy the compiled web assets for static hosting (--web), or package\n" +
			"them with the Gossamer desktop runtime as a sidecar or onefile executable.",
		Example: `  gossamer build --web
  gossamer build --target linux-x64
  gossamer build --target windows-x64 --onefile --name myapp`,
		RunE: func(cmd *cobra.Command, args []string) error {
			info, err := os.Stat(dir)
			if err != nil {
				return fmt.Errorf("build: %w", err)
			}
			if !info.IsDir() {
				return fmt.Errorf("build: %q is not a directory", dir)
			}

			if webOnly {
				webOut := filepath.Join(out, "web")
				if err := build.Web(dir, webOut); err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "Web assets copied to %s\n", webOut)
				return nil
			}

			cfg, err := config.Load(filepath.Join(dir, config.FileName))
			if err != nil {
				return fmt.Errorf("build: %w", err)
			}
			if name == "" {
				name = deriveName(cfg.Title)
			}
			if target == "" {
				t, err := runtime.CurrentTarget()
				if err != nil {
					return fmt.Errorf("build: %w", err)
				}
				target = t.Name
			}
			ti, err := runtime.Lookup(target)
			if err != nil {
				return fmt.Errorf("build: %w (supported: %s)", err, targetList())
			}

			opts := build.DesktopOptions{
				SrcDir:  dir,
				OutDir:  out,
				Name:    name,
				Target:  target,
				OneFile: onefile,
			}
			if err := build.Desktop(opts); err != nil {
				return err
			}

			exe := filepath.Join(out, name+ti.OutputSuffix)
			if onefile {
				fmt.Fprintf(cmd.OutOrStdout(), "Built %s (onefile, %s)\n", exe, target)
			} else {
				fmt.Fprintf(cmd.OutOrStdout(), "Built %s (%s) with %s\n", exe, target, filepath.Join(out, name+pack.Extension))
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&dir, "dir", ".", "web directory containing the built frontend")
	cmd.Flags().StringVar(&out, "out", "dist", "output directory")
	cmd.Flags().StringVar(&name, "name", "", "output executable base name (defaults to a name derived from config.json title)")
	cmd.Flags().StringVar(&target, "target", "", "runtime target: linux-x64, linux-arm64, windows-x64 (defaults to current platform)")
	cmd.Flags().BoolVar(&onefile, "onefile", false, "append the resource pack to the executable instead of a sidecar file")
	cmd.Flags().BoolVar(&webOnly, "web", false, "only copy the web assets to <out>/web")
	return cmd
}

func deriveName(title string) string {
	s := strings.ToLower(strings.TrimSpace(title))
	s = strings.ReplaceAll(s, " ", "-")
	return filesystem.SafeName(s)
}

func targetList() string {
	targets := runtime.SupportedTargets()
	names := make([]string, len(targets))
	for i, t := range targets {
		names[i] = t.Name
	}
	return strings.Join(names, ", ")
}
