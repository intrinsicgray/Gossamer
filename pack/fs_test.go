package pack

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"sync"
	"testing"
)

type countingReadSeeker struct {
	r    *bytes.Reader
	read int64
}

func (c *countingReadSeeker) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.read += int64(n)
	return n, err
}

func (c *countingReadSeeker) Seek(offset int64, whence int) (int64, error) {
	return c.r.Seek(offset, whence)
}

func (c *countingReadSeeker) ReadAt(p []byte, off int64) (int, error) {
	n, err := c.r.ReadAt(p, off)
	c.read += int64(n)
	return n, err
}

func TestPackOpenReadsLazily(t *testing.T) {
	big := strings.Repeat("0123456789abcdef", 1<<16) // 1 MiB
	raw := writeTestPack(t, map[string]string{"big.bin": big, "small.txt": "hello"})
	src := &countingReadSeeker{r: bytes.NewReader(raw)}
	p, err := OpenPack(src)
	if err != nil {
		t.Fatalf("OpenPack: %v", err)
	}
	src.read = 0

	f, err := p.Open("big.bin")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer f.Close()

	if src.read != 0 {
		t.Errorf("Open read %d bytes, want 0", src.read)
	}

	buf := make([]byte, 16)
	if _, err := io.ReadFull(f, buf); err != nil {
		t.Fatalf("Read: %v", err)
	}
	if string(buf) != big[:16] {
		t.Errorf("read = %q, want %q", buf, big[:16])
	}
	if src.read > 64 {
		t.Errorf("reading 16 bytes read %d bytes from the pack, want at most 64", src.read)
	}

	rs, ok := f.(io.ReadSeeker)
	if !ok {
		t.Fatal("pack file does not implement io.ReadSeeker")
	}
	off, err := rs.Seek(int64(len(big)-4), io.SeekStart)
	if err != nil || off != int64(len(big)-4) {
		t.Fatalf("Seek = %d, %v; want %d, nil", off, err, len(big)-4)
	}
	tail := make([]byte, 4)
	if _, err := io.ReadFull(f, tail); err != nil {
		t.Fatalf("Read tail: %v", err)
	}
	if string(tail) != big[len(big)-4:] {
		t.Errorf("tail = %q, want %q", tail, big[len(big)-4:])
	}
}

// seekOnlyReader hides io.ReaderAt so OpenPack must use its locked adapter.
type seekOnlyReader struct {
	r *bytes.Reader
}

func (s *seekOnlyReader) Read(p []byte) (int, error) { return s.r.Read(p) }
func (s *seekOnlyReader) Seek(offset int64, whence int) (int64, error) {
	return s.r.Seek(offset, whence)
}

func TestPackOpenConcurrentWithSeekOnlyReader(t *testing.T) {
	files := map[string]string{
		"index.html":   "<html>hi</html>",
		"js/app.js":    "console.log('ok');",
		"assets/a.bin": strings.Repeat("a", 4096),
		"assets/b.bin": strings.Repeat("b", 8192),
		"assets/c.bin": strings.Repeat("c", 16384),
	}
	raw := writeTestPack(t, files)
	p, err := OpenPack(&seekOnlyReader{r: bytes.NewReader(raw)})
	if err != nil {
		t.Fatalf("OpenPack: %v", err)
	}

	names := []string{"index.html", "js/app.js", "assets/a.bin", "assets/b.bin", "assets/c.bin"}
	errCh := make(chan error, len(names))
	var wg sync.WaitGroup
	for _, name := range names {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				f, err := p.Open(name)
				if err != nil {
					errCh <- fmt.Errorf("Open(%q): %w", name, err)
					return
				}
				data, err := io.ReadAll(f)
				_ = f.Close()
				if err != nil {
					errCh <- fmt.Errorf("read %q: %w", name, err)
					return
				}
				if string(data) != files[name] {
					errCh <- fmt.Errorf("read %q = %d bytes, want %d", name, len(data), len(files[name]))
					return
				}
				got, err := p.GetAsset(name)
				if err != nil {
					errCh <- fmt.Errorf("GetAsset(%q): %w", name, err)
					return
				}
				if string(got) != files[name] {
					errCh <- fmt.Errorf("GetAsset(%q) mismatch", name)
					return
				}
			}
		}(name)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}
}

func TestPackImplementsFS(t *testing.T) {
	files := map[string]string{
		"index.html":   "<html>hi</html>",
		"js/app.js":    "console.log(1);",
		"css/main.css": "body{}",
	}
	raw := writeTestPack(t, files)
	p, err := OpenPack(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("OpenPack: %v", err)
	}

	for name, want := range files {
		got, err := fs.ReadFile(p, name)
		if err != nil {
			t.Errorf("fs.ReadFile(%q): %v", name, err)
			continue
		}
		if string(got) != want {
			t.Errorf("fs.ReadFile(%q) = %q, want %q", name, got, want)
		}

		f, err := p.Open(name)
		if err != nil {
			t.Errorf("Open(%q): %v", name, err)
			continue
		}
		info, err := f.Stat()
		if err != nil {
			t.Errorf("Stat(%q): %v", name, err)
			continue
		}
		if info.IsDir() || info.Size() != int64(len(want)) {
			t.Errorf("Stat(%q) = dir:%v size:%d, want file size %d", name, info.IsDir(), info.Size(), len(want))
		}
		if info.Name() == "" {
			t.Errorf("Stat(%q).Name() empty", name)
		}
		if err := f.Close(); err != nil {
			t.Errorf("Close(%q): %v", name, err)
		}
	}

	if _, err := fs.ReadFile(p, "missing.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("fs.ReadFile(missing) err = %v, want fs.ErrNotExist", err)
	}
	for _, invalid := range []string{"", "/index.html", "../index.html", "a//b"} {
		if _, err := p.Open(invalid); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("Open(%q) err = %v, want fs.ErrInvalid", invalid, err)
		}
		if _, err := p.ReadFile(invalid); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("ReadFile(%q) err = %v, want fs.ErrInvalid", invalid, err)
		}
	}
}
