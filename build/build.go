package build

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/intrinsicgray/gossamer/config"
	"github.com/intrinsicgray/gossamer/pack"
	"github.com/intrinsicgray/gossamer/runtime"
)

// Web copies srcDir into outDir, recreating the directory tree and preserving file modes.
// It does not build the frontend: srcDir must already contain the final web assets.
func Web(srcDir, outDir string) error {
	if srcDir == "" || outDir == "" {
		return errors.New("build: source and output directories must not be empty")
	}
	info, err := os.Stat(srcDir)
	if err != nil {
		return fmt.Errorf("build: source %q: %w", srcDir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("build: source %q is not a directory", srcDir)
	}

	return copyTree(srcDir, outDir)
}

// copyTree recursively copies srcDir into destDir, recreating the directory
// tree and preserving file modes.
func copyTree(srcDir, destDir string) error {
	return filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return fmt.Errorf("build: relative path of %q: %w", path, err)
		}
		dest := filepath.Join(destDir, rel)
		if d.IsDir() {
			if err := os.MkdirAll(dest, 0o755); err != nil {
				return fmt.Errorf("build: create %s: %w", dest, err)
			}
			return nil
		}
		return copyFile(path, dest)
	})
}

func copyFile(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("build: open %s: %w", src, err)
	}
	defer in.Close()

	info, err := in.Stat()
	if err != nil {
		return fmt.Errorf("build: stat %s: %w", src, err)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return fmt.Errorf("build: create %s: %w", filepath.Dir(dest), err)
	}
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return fmt.Errorf("build: create %s: %w", dest, err)
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return fmt.Errorf("build: copy %s: %w", dest, err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("build: close %s: %w", dest, err)
	}
	return nil
}

// DesktopOptions configures a desktop distribution.
type DesktopOptions struct {
	// SrcDir is the built web directory; it must contain config.json.
	SrcDir string
	// OutDir is the output directory (created if needed).
	OutDir string
	// Name is the output executable base name, without OS suffix.
	Name string
	// Target is a runtime target identifier, e.g. "linux-x64".
	Target string
	// PackName is the sidecar pack file name. It defaults to Name+pack.Extension.
	PackName string
	// OneFile appends the pack to the runtime executable instead of writing a
	// sidecar file.
	OneFile bool
}

// Desktop produces a desktop distribution for the requested target.
// The frontend in SrcDir is packed into a resource pack and placed next to the runtime launcher (sidecar) or appended to it (onefile).
func Desktop(opts DesktopOptions) error {
	return desktopFrom(runtime.Files(), opts)
}

func desktopFrom(fsys fs.FS, opts DesktopOptions) error {
	if opts.SrcDir == "" || opts.OutDir == "" || opts.Name == "" || opts.Target == "" {
		return errors.New("build: SrcDir, OutDir, Name and Target are required")
	}
	if _, err := config.Load(filepath.Join(opts.SrcDir, config.FileName)); err != nil {
		return fmt.Errorf("build: %w", err)
	}
	target, err := runtime.Lookup(opts.Target)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(opts.OutDir, 0o755); err != nil {
		return fmt.Errorf("build: create %s: %w", opts.OutDir, err)
	}

	exePath := filepath.Join(opts.OutDir, opts.Name+target.OutputSuffix)
	if opts.OneFile {
		return writeOneFile(fsys, opts, exePath)
	}

	if err := runtime.ExtractFrom(fsys, opts.Target, exePath); err != nil {
		return fmt.Errorf("build: %w", err)
	}
	packName := opts.PackName
	if packName == "" {
		packName = opts.Name + pack.Extension
	}
	return writePack(opts.SrcDir, filepath.Join(opts.OutDir, packName))
}

func writePack(srcDir, dest string) error {
	f, err := os.Create(dest)
	if err != nil {
		return fmt.Errorf("build: create %s: %w", dest, err)
	}
	if err := pack.Write(srcDir, f); err != nil {
		f.Close()
		return fmt.Errorf("build: write %s: %w", dest, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("build: close %s: %w", dest, err)
	}
	return nil
}

func writeOneFile(fsys fs.FS, opts DesktopOptions, exePath string) error {
	data, err := runtime.ReadFrom(fsys, opts.Target)
	if err != nil {
		return fmt.Errorf("build: %w", err)
	}
	f, err := os.OpenFile(exePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return fmt.Errorf("build: create %s: %w", exePath, err)
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return fmt.Errorf("build: write %s: %w", exePath, err)
	}
	if err := pack.Write(opts.SrcDir, f); err != nil {
		f.Close()
		return fmt.Errorf("build: append pack to %s: %w", exePath, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("build: close %s: %w", exePath, err)
	}
	if err := os.Chmod(exePath, 0o755); err != nil {
		return fmt.Errorf("build: chmod %s: %w", exePath, err)
	}
	return nil
}
