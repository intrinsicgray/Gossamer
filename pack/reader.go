package pack

import (
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
)

// Open opens a pack either appended to the running executable or located as a file sidecar next to it.
func Open(filename string) (*Pack, error) {
	if filename == nil {
		return nil, fmtErrorf("filename must not be nil")
	}
	if strings.TrimSpace(filename) == "" {
		return nil, fmt.Errorf("%s: title must not be empty", filename)
	}

	exePath, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("cannot determine executable path: %w", err)
	}

	if f, err := os.Open(exePath); err == nil {
		if p, err := OpenPack(f); err == nil {
			p.closer = f
			return p, nil
		}
		f.Close()
	}

	resPath := filepath.Join(filepath.Dir(exePath), filename)
	f, err := os.Open(resPath)
	if err != nil {
		return nil, fmt.Errorf("no pack found: not embedded in executable, and %q not accessible: %w", resPath, err)
	}
	p, err := OpenPack(f)
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("invalid pack in %q: %w", resPath, err)
	}
	p.closer = f
	return p, nil
}

// OpenPack parses a pack from an existing reader. The reader must remain open until Pack.GetAsset is no longer used.
func OpenPack(r io.ReadSeeker) (*Pack, error) {
	footer, err := readFooter(r)
	if err != nil {
		return nil, err
	}

	header, err := readHeader(r, footer.HeaderOffset)
	if err != nil {
		return nil, err
	}

	entries, err := readTOC(r, header.TOCOffset, header.NumEntries)
	if err != nil {
		return nil, err
	}

	index := make(map[[20]byte]int, len(entries))
	for i, e := range entries {
		if _, dup := index[e.Hash]; dup {
			return nil, fmt.Errorf("duplicate hash in TOC at entry %d (corrupt pack or hash collision)", i)
		}
		index[e.Hash] = i
	}

	return &Pack{
		Header:  *header,
		Entries: entries,
		Footer:  *footer,
		index:   index,
		reader:  r,
	}, nil
}

// Close releases the underlying file, if the pack was opened with Open.
func (p *Pack) Close() error {
	if p.closer != nil {
		return p.closer.Close()
	}
	return nil
}

// GetAsset returns the raw bytes of the named asset. The name is the slash-separated path relative to the packaged root.
func (p *Pack) GetAsset(name string) ([]byte, error) {
	h := sha1.Sum([]byte(name))

	i, present := p.index[h]
	if !present {
		return nil, fmt.Errorf("asset %q not found", name)
	}
	e := p.Entries[i]

	p.mutex.Lock()
	defer p.mutex.Unlock()

	if _, err := safeNegativeSeek(p.reader, e.Offset); err != nil {
		return nil, fmt.Errorf("error seeking asset %q: %w", name, err)
	}
	if e.Size > uint64(math.MaxInt) {
		return nil, fmt.Errorf("asset %q is too large: %d bytes", name, e.Size)
	}
	buf := make([]byte, e.Size)
	if _, err := io.ReadFull(p.reader, buf); err != nil {
		return nil, fmt.Errorf("error reading asset %q: %w", name, err)
	}
	return buf, nil
}

func safeNegativeSeek(r io.ReadSeeker, offset uint64) (int64, error) {
	if offset > math.MaxInt64 {
		return 0, fmt.Errorf("offset %d overflows int64", offset)
	}
	pos, err := r.Seek(-int64(offset), io.SeekEnd)
	if err != nil {
		return 0, fmt.Errorf("seek failed: %w", err)
	}
	return pos, nil
}

func readFooter(r io.ReadSeeker) (*Footer, error) {
	if _, err := safeNegativeSeek(r, uint64(FooterSize)); err != nil {
		return nil, fmt.Errorf("error seeking footer: %w", err)
	}

	var f Footer
	if err := binary.Read(r, Endian, &f); err != nil {
		return nil, fmt.Errorf("error reading footer: %w", err)
	}

	if string(f.Magic[:]) != MagicFooter {
		return nil, errors.New("invalid footer magic")
	}

	return &f, nil
}

func readHeader(r io.ReadSeeker, offset uint64) (*Header, error) {
	if _, err := safeNegativeSeek(r, offset); err != nil {
		return nil, fmt.Errorf("error seeking header: %w", err)
	}

	var h Header
	if err := binary.Read(r, Endian, &h); err != nil {
		return nil, fmt.Errorf("error reading header: %w", err)
	}

	if string(h.Magic[:]) != MagicHeader {
		return nil, errors.New("invalid header magic")
	}
	if h.Version != Version {
		return nil, fmt.Errorf("unsupported pack version %d (expected %d)", h.Version, Version)
	}

	return &h, nil
}

func readTOC(r io.ReadSeeker, offset uint64, numEntries uint16) ([]TOCEntry, error) {
	if _, err := safeNegativeSeek(r, offset); err != nil {
		return nil, fmt.Errorf("error seeking TOC: %w", err)
	}

	entries := make([]TOCEntry, numEntries)
	for i := range entries {
		if err := binary.Read(r, Endian, &entries[i]); err != nil {
			return nil, fmt.Errorf("error reading TOC entry %d: %w", i, err)
		}
	}

	return entries, nil
}
