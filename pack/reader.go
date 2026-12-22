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
	"strings"
	"sync"
)

// Open opens a pack either appended to the running executable or located as a sidecar file named filename next to it.
func Open(filename string) (*Pack, error) {
	if strings.TrimSpace(filename) == "" {
		return nil, fmt.Errorf("filename must not be empty")
	}

	exePath, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("cannot determine executable path: %w", err)
	}

	if p, err := openFromExecutable(exePath); err == nil {
		return p, nil
	}

	resPath := filepath.Join(filepath.Dir(exePath), filename)
	p, err := openPackFile(resPath)
	if err != nil {
		return nil, fmt.Errorf("no pack found: not embedded in executable, and %q not accessible: %w", resPath, err)
	}
	return p, nil
}

// OpenAuto opens a pack appended to the running executable or the sidecar next to it: <exe>Extension when present, otherwise the only *Extension file in the executable directory.
func OpenAuto() (*Pack, error) {
	exePath, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("cannot determine executable path: %w", err)
	}
	return openAuto(exePath, filepath.Dir(exePath))
}

func openAuto(exePath, dir string) (*Pack, error) {
	if p, err := openFromExecutable(exePath); err == nil {
		return p, nil
	}

	base := strings.TrimSuffix(filepath.Base(exePath), ".exe")
	sidecar := filepath.Join(dir, base+Extension)
	if p, err := openPackFile(sidecar); err == nil {
		return p, nil
	}

	matches, err := filepath.Glob(filepath.Join(dir, "*"+Extension))
	if err != nil {
		return nil, fmt.Errorf("error scanning %q: %w", dir, err)
	}
	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("no pack found: not embedded in executable, no %q sidecar, and no %s file in %q", sidecar, Extension, dir)
	case 1:
		return openPackFile(matches[0])
	default:
		return nil, fmt.Errorf("multiple %s files found in %q: %v", Extension, dir, matches)
	}
}

func openFromExecutable(exePath string) (*Pack, error) {
	f, err := os.Open(exePath)
	if err != nil {
		return nil, err
	}
	p, err := OpenPack(f)
	if err != nil {
		f.Close()
		return nil, err
	}
	p.closer = f
	return p, nil
}

func openPackFile(path string) (*Pack, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	p, err := OpenPack(f)
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("invalid pack in %q: %w", path, err)
	}
	p.closer = f
	return p, nil
}

// OpenPack parses a pack from an existing reader. The reader must remain open
// until the Pack and every file returned by Open are no longer used.
func OpenPack(r io.ReadSeeker) (*Pack, error) {
	total, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, fmt.Errorf("error determining pack size: %w", err)
	}
	if total < 0 {
		return nil, fmt.Errorf("invalid pack size %d", total)
	}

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
		if e.Offset > uint64(total) {
			return nil, fmt.Errorf("entry %d offset %d exceeds pack size %d", i, e.Offset, total)
		}
		if e.Size > e.Offset {
			return nil, fmt.Errorf("entry %d size %d exceeds offset %d", i, e.Size, e.Offset)
		}
		if _, dup := index[e.Hash]; dup {
			return nil, fmt.Errorf("duplicate hash in TOC at entry %d (corrupt pack or hash collision)", i)
		}
		index[e.Hash] = i
	}

	var at io.ReaderAt = &lockedReaderAt{r: r}
	if direct, ok := r.(io.ReaderAt); ok {
		at = direct
	}

	return &Pack{
		Header:  *header,
		Entries: entries,
		Footer:  *footer,
		index:   index,
		at:      at,
		size:    total,
	}, nil
}

// Close releases the underlying file, if the pack was opened with Open.
func (p *Pack) Close() error {
	if p.closer != nil {
		return p.closer.Close()
	}
	return nil
}

func (p *Pack) find(name string) (TOCEntry, bool) {
	h := sha1.Sum([]byte(name))
	i, present := p.index[h]
	if !present {
		return TOCEntry{}, false
	}
	return p.Entries[i], true
}

// GetAsset returns the raw bytes of the named asset. The name is the slash-separated path relative to the packaged root.
func (p *Pack) GetAsset(name string) ([]byte, error) {
	e, present := p.find(name)
	if !present {
		return nil, fmt.Errorf("asset %q not found", name)
	}
	if e.Size > uint64(math.MaxInt) {
		return nil, fmt.Errorf("asset %q is too large: %d bytes", name, e.Size)
	}

	buf := make([]byte, e.Size)
	if len(buf) == 0 {
		return buf, nil
	}
	offset := p.size - int64(e.Offset)
	if _, err := p.at.ReadAt(buf, offset); err != nil {
		return nil, fmt.Errorf("error reading asset %q: %w", name, err)
	}
	return buf, nil
}

// lockedReaderAt adapts an io.ReadSeeker that is not safe for concurrent use
// into an io.ReaderAt by serializing seek and read.
type lockedReaderAt struct {
	mu sync.Mutex
	r  io.ReadSeeker
}

func (a *lockedReaderAt) ReadAt(p []byte, off int64) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, err := a.r.Seek(off, io.SeekStart); err != nil {
		return 0, err
	}
	n, err := io.ReadFull(a.r, p)
	if errors.Is(err, io.ErrUnexpectedEOF) {
		err = io.EOF
	}
	return n, err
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
