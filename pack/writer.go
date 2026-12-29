package pack

import (
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

type fileEntry struct {
	path string
	name string
	size uint64
}

// WriteOptions configures WriteWithOptions.
type WriteOptions struct {
	// Exclude lists paths relative to the packaged directory to omit. A path
	// excludes itself and everything beneath it. Both OS separators and "/"
	// are accepted.
	Exclude []string
	// ExcludeFunc, when non-nil, is called for every discovered path with its
	// slash-separated path relative to the packaged directory and whether it
	// is a directory. Returning true omits the path; excluded directories are
	// not descended into.
	ExcludeFunc func(rel string, isDir bool) bool
}

// Write packages every regular file under dir into w. Symbolic links and other
// non-regular files are rejected.
//
// Paths are slash-separated and relative to dir; files are stored in sorted order so builds are deterministic.
func Write(dir string, w io.Writer) error {
	return WriteWithOptions(dir, w, WriteOptions{})
}

// WriteWithOptions is like Write but applies the configured options.
func WriteWithOptions(dir string, w io.Writer, opts WriteOptions) error {
	excludes, err := normalizeExcludes(opts.Exclude)
	if err != nil {
		return err
	}
	entries, err := collectFiles(dir, excludes, opts.ExcludeFunc)
	if err != nil {
		return fmt.Errorf("collecting files: %w", err)
	}
	if len(entries) > math.MaxUint16 {
		return fmt.Errorf("too many assets: %d (pack format max is %d)", len(entries), math.MaxUint16)
	}

	header, toc, footer := buildLayout(entries)

	if err := binary.Write(w, Endian, header); err != nil {
		return fmt.Errorf("writing header: %w", err)
	}
	if err := binary.Write(w, Endian, toc); err != nil {
		return fmt.Errorf("writing TOC: %w", err)
	}
	if err := writeBlobs(w, entries); err != nil {
		return fmt.Errorf("writing blobs: %w", err)
	}
	if err := binary.Write(w, Endian, footer); err != nil {
		return fmt.Errorf("writing footer: %w", err)
	}

	return nil
}

func normalizeExcludes(excludes []string) ([]string, error) {
	out := make([]string, 0, len(excludes))
	for _, exclude := range excludes {
		if exclude == "" {
			continue
		}
		if filepath.IsAbs(exclude) || filepath.VolumeName(exclude) != "" {
			return nil, fmt.Errorf("invalid exclude path %q", exclude)
		}
		cleaned := path.Clean(filepath.ToSlash(exclude))
		if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
			return nil, fmt.Errorf("invalid exclude path %q", exclude)
		}
		out = append(out, cleaned)
	}
	return out, nil
}

func isExcluded(rel string, excludes []string) bool {
	for _, exclude := range excludes {
		if rel == exclude || strings.HasPrefix(rel, exclude+"/") {
			return true
		}
	}
	return false
}

func collectFiles(dir string, excludes []string, excludeFunc func(string, bool) bool) ([]fileEntry, error) {
	var entries []fileEntry

	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return fmt.Errorf("relative path of %q: %w", path, err)
		}
		relSlash := filepath.ToSlash(rel)
		if rel != "." {
			excluded := isExcluded(relSlash, excludes)
			if !excluded && excludeFunc != nil {
				excluded = excludeFunc(relSlash, d.IsDir())
			}
			if excluded {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return fmt.Errorf("collecting stats of %q: %w", path, err)
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("symlink %q is not allowed", path)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%q is not a regular file (%s)", path, info.Mode().Type())
		}
		if info.Size() < 0 {
			return fmt.Errorf("collecting stats of %q: negative size %d", path, info.Size())
		}
		entries = append(entries, fileEntry{
			path: path,
			name: relSlash,
			size: uint64(info.Size()),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].name < entries[j].name
	})

	return entries, nil
}

func buildLayout(entries []fileEntry) (Header, []TOCEntry, Footer) {
	numEntries := uint16(len(entries))

	// Physical layout (start -> end of file): [Header 16B][TOC N*36B][Blob_0]...[Blob_N-1][Footer 12B]
	//
	// All offsets are negative from EOF (io.SeekEnd).
	//
	//   Footer   @ EOF - footerSize
	//   Blob_N-1 @ EOF - footerSize - size[N-1]
	//   ...
	//   Blob_0   @ EOF - footerSize - blobTotal
	//   TOC      @ EOF - footerSize - blobTotal - tocSize
	//   Header   @ EOF - footerSize - blobTotal - tocSize - headerSize

	footerSize := uint64(FooterSize)
	tocSize := uint64(numEntries) * uint64(TOCEntrySize)
	headerSize := uint64(HeaderSize)

	var blobTotal uint64
	for _, e := range entries {
		blobTotal += e.size
	}

	// tocOffset: distance of TOC from EOF.
	tocOffset := footerSize + blobTotal + tocSize

	// headerOffset: distance of Header from EOF.
	headerOffset := tocOffset + headerSize

	// blobCursor starts at Blob_0 and moves toward the footer for each entry.
	blobCursor := footerSize + blobTotal
	toc := make([]TOCEntry, numEntries)
	for i, e := range entries {
		toc[i] = TOCEntry{
			Hash:   sha1.Sum([]byte(e.name)),
			Offset: blobCursor,
			Size:   e.size,
		}
		blobCursor -= e.size
	}

	header := Header{
		Magic:      [4]byte{'R', 'E', 'S', 'H'},
		Version:    Version,
		Flags:      0,
		NumEntries: numEntries,
		TOCOffset:  tocOffset,
	}

	footer := Footer{
		Magic:        [4]byte{'R', 'E', 'S', 'F'},
		HeaderOffset: headerOffset,
	}

	return header, toc, footer
}

func writeBlobs(w io.Writer, entries []fileEntry) error {
	for _, e := range entries {
		if err := writeBlob(w, e); err != nil {
			return err
		}
	}
	return nil
}

func writeBlob(w io.Writer, e fileEntry) (err error) {
	f, err := os.Open(e.path)
	if err != nil {
		return fmt.Errorf("opening %q: %w", e.path, err)
	}
	defer func() {
		if cerr := f.Close(); err == nil && cerr != nil {
			err = fmt.Errorf("closing %q: %w", e.path, cerr)
		}
	}()

	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("stating %q: %w", e.path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("reading %q: not a regular file (%s)", e.path, info.Mode().Type())
	}
	if info.Size() < 0 || uint64(info.Size()) != e.size {
		return fmt.Errorf("reading %q: size changed (expected %d, got %d)", e.path, e.size, info.Size())
	}
	if e.size > math.MaxInt64 {
		return fmt.Errorf("reading %q: file too large: %d bytes", e.path, e.size)
	}

	n, err := io.CopyN(w, f, int64(e.size))
	if err != nil {
		return fmt.Errorf("copying %q: %w", e.path, err)
	}
	if n != int64(e.size) {
		return fmt.Errorf("copying %q: wrote %d of %d bytes", e.path, n, e.size)
	}

	var extra [1]byte
	for {
		n, readErr := f.Read(extra[:])
		if n > 0 {
			return fmt.Errorf("copying %q: file grew while reading", e.path)
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return fmt.Errorf("reading %q: %w", e.path, readErr)
		}
	}
	return nil
}
