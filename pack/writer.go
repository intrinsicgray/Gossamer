package pack

import (
	"crypto/sha1"
	"encoding/binary"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
)

type fileEntry struct {
	path string
	name string
	size uint64
}

// Write packages every regular file under dir into w.
//
// Paths are slash-separated and relative to dir; files are stored in sorted order so builds are deterministic.
func Write(dir string, w io.Writer) error {
	entries, err := collectFiles(dir)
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

func collectFiles(dir string) ([]fileEntry, error) {
	var entries []fileEntry

	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return fmt.Errorf("collecting stats of %q: %w", path, err)
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return fmt.Errorf("relative path of %q: %w", path, err)
		}
		entries = append(entries, fileEntry{
			path: path,
			name: filepath.ToSlash(rel),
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
		f, err := os.Open(e.path)
		if err != nil {
			return fmt.Errorf("opening %q: %w", e.path, err)
		}
		if _, err := io.Copy(w, f); err != nil {
			f.Close()
			return fmt.Errorf("copying %q: %w", e.path, err)
		}
		if err := f.Close(); err != nil {
			return fmt.Errorf("closing %q: %w", e.path, err)
		}
	}
	return nil
}
