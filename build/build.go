package build

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/intrinsicgray/gossamer/config"
	"github.com/intrinsicgray/gossamer/ignore"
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

	matcher, err := ignore.Load(srcDir)
	if err != nil {
		return fmt.Errorf("build: %w", err)
	}
	return copyTree(srcDir, outDir, matcher)
}

// copyTree recursively copies srcDir into destDir, recreating the directory
// tree and preserving file modes. Paths excluded by matcher are skipped.
func copyTree(srcDir, destDir string, matcher *ignore.Matcher) error {
	return filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return fmt.Errorf("build: relative path of %q: %w", path, err)
		}
		if rel != "." && matcher.Excluded(filepath.ToSlash(rel), d.IsDir()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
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
	exclude, err := outputExclude(opts.SrcDir, opts.OutDir)
	if err != nil {
		return err
	}
	matcher, err := ignore.Load(opts.SrcDir)
	if err != nil {
		return fmt.Errorf("build: %w", err)
	}
	if err := os.MkdirAll(opts.OutDir, 0o755); err != nil {
		return fmt.Errorf("build: create %s: %w", opts.OutDir, err)
	}

	exePath := filepath.Join(opts.OutDir, opts.Name+target.OutputSuffix)
	if opts.OneFile {
		return writeOneFile(fsys, opts, exePath, exclude, matcher)
	}

	if err := writeRuntimeAtomic(fsys, opts.Target, exePath); err != nil {
		return err
	}
	packName := opts.PackName
	if packName == "" {
		packName = opts.Name + pack.Extension
	}
	return writePack(opts.SrcDir, filepath.Join(opts.OutDir, packName), exclude, matcher)
}

// outputExclude returns the source-relative path of outDir when it is inside
// srcDir, so the pack writer skips output files and temporary files. It
// rejects outDir equal to srcDir.
func outputExclude(srcDir, outDir string) ([]string, error) {
	srcAbs, err := filepath.Abs(srcDir)
	if err != nil {
		return nil, fmt.Errorf("build: resolve source directory: %w", err)
	}
	outAbs, err := filepath.Abs(outDir)
	if err != nil {
		return nil, fmt.Errorf("build: resolve output directory: %w", err)
	}
	if srcInfo, srcErr := os.Stat(srcAbs); srcErr == nil {
		if outInfo, outErr := os.Stat(outAbs); outErr == nil && os.SameFile(srcInfo, outInfo) {
			return nil, errors.New("build: output directory must not be the source directory")
		}
	}
	rel, err := filepath.Rel(srcAbs, outAbs)
	if err != nil {
		// Different volumes on Windows: the output is outside the source tree.
		return nil, nil
	}
	if rel == "." {
		return nil, errors.New("build: output directory must not be the source directory")
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return nil, nil
	}
	return []string{rel}, nil
}

// writeFileAtomic writes to a temporary file in the destination directory and
// renames it over dest only after the write succeeds.
func writeFileAtomic(dest string, perm os.FileMode, write func(*os.File) error) (err error) {
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("build: create %s: %w", dir, err)
	}
	f, err := os.CreateTemp(dir, ".gossamer-*.tmp")
	if err != nil {
		return fmt.Errorf("build: create temporary file in %s: %w", dir, err)
	}
	tmp := f.Name()
	closed := false
	defer func() {
		if err != nil {
			if !closed {
				_ = f.Close()
			}
			_ = os.Remove(tmp)
		}
	}()
	if err = write(f); err != nil {
		return err
	}
	if err = f.Chmod(perm); err != nil {
		return fmt.Errorf("build: chmod %s: %w", tmp, err)
	}
	closed = true
	if err = f.Close(); err != nil {
		return fmt.Errorf("build: close %s: %w", tmp, err)
	}
	if err = os.Rename(tmp, dest); err != nil {
		return fmt.Errorf("build: rename %s to %s: %w", tmp, dest, err)
	}
	return nil
}

func writeRuntimeAtomic(fsys fs.FS, target, dest string) error {
	return writeFileAtomic(dest, 0o755, func(f *os.File) error {
		data, err := runtime.ReadFrom(fsys, target)
		if err != nil {
			return fmt.Errorf("build: %w", err)
		}
		if _, err := f.Write(data); err != nil {
			return fmt.Errorf("build: write %s: %w", dest, err)
		}
		return nil
	})
}

func writePack(srcDir, dest string, exclude []string, matcher *ignore.Matcher) error {
	return writeFileAtomic(dest, 0o644, func(f *os.File) error {
		if err := pack.WriteWithOptions(srcDir, f, pack.WriteOptions{
			Exclude:     exclude,
			ExcludeFunc: matcher.Excluded,
		}); err != nil {
			return fmt.Errorf("build: write %s: %w", dest, err)
		}
		return nil
	})
}

func writeOneFile(fsys fs.FS, opts DesktopOptions, exePath string, exclude []string, matcher *ignore.Matcher) error {
	return writeFileAtomic(exePath, 0o755, func(f *os.File) error {
		data, err := runtime.ReadFrom(fsys, opts.Target)
		if err != nil {
			return fmt.Errorf("build: %w", err)
		}
		if _, err := f.Write(data); err != nil {
			return fmt.Errorf("build: write %s: %w", exePath, err)
		}
		if err := pack.WriteWithOptions(opts.SrcDir, f, pack.WriteOptions{
			Exclude:     exclude,
			ExcludeFunc: matcher.Excluded,
		}); err != nil {
			return fmt.Errorf("build: append pack to %s: %w", exePath, err)
		}
		return nil
	})
}
