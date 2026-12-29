package pack

import (
	"bytes"
	"crypto/sha1"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func writeTestPack(t *testing.T, files map[string]string) []byte {
	t.Helper()

	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir for %q: %v", name, err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("write %q: %v", name, err)
		}
	}

	var buf bytes.Buffer
	if err := Write(dir, &buf); err != nil {
		t.Fatalf("Write: %v", err)
	}
	return append([]byte(nil), buf.Bytes()...)
}

func TestWriteOpenAndGetAsset(t *testing.T) {
	files := map[string]string{
		"index.html":    "<html><body>hello</body></html>",
		"assets/app.js": "console.log('ok');",
		"css/style.css": "body { margin: 0; }",
	}
	raw := writeTestPack(t, files)

	p, err := OpenPack(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("OpenPack: %v", err)
	}

	if p.Header.Magic != [4]byte{'R', 'E', 'S', 'H'} {
		t.Fatalf("unexpected header magic %q", p.Header.Magic)
	}
	if p.Footer.Magic != [4]byte{'R', 'E', 'S', 'F'} {
		t.Fatalf("unexpected footer magic %q", p.Footer.Magic)
	}
	if p.Header.Version != Version {
		t.Fatalf("version = %d, want %d", p.Header.Version, Version)
	}
	if p.Header.NumEntries != uint16(len(files)) || len(p.Entries) != len(files) {
		t.Fatalf("entries: header=%d toc=%d want=%d", p.Header.NumEntries, len(p.Entries), len(files))
	}

	for name, want := range files {
		got, err := p.GetAsset(name)
		if err != nil {
			t.Errorf("GetAsset(%q): %v", name, err)
			continue
		}
		if string(got) != want {
			t.Errorf("GetAsset(%q) = %q, want %q", name, got, want)
		}
	}

	if _, err := p.GetAsset("missing.txt"); err == nil {
		t.Error("GetAsset(missing.txt) succeeded, want error")
	}
	if err := p.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
}

func TestPackIsPositionIndependent(t *testing.T) {
	files := map[string]string{
		"index.html":   "hello",
		"nested/a.txt": "nested",
	}
	raw := writeTestPack(t, files)

	prefixed := append([]byte("MZ-prefix-bytes-before-the-pack"), raw...)
	p, err := OpenPack(bytes.NewReader(prefixed))
	if err != nil {
		t.Fatalf("OpenPack with prefix: %v", err)
	}

	for name, want := range files {
		got, err := p.GetAsset(name)
		if err != nil {
			t.Fatalf("GetAsset(%q): %v", name, err)
		}
		if string(got) != want {
			t.Errorf("GetAsset(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestOpenPackRejectsCorruptedPacks(t *testing.T) {
	raw := writeTestPack(t, map[string]string{"index.html": "hello"})
	footerStart := len(raw) - int(FooterSize)

	tests := []struct {
		name   string
		mutate func([]byte)
	}{
		{
			name: "footer magic",
			mutate: func(b []byte) {
				copy(b[footerStart:footerStart+4], "XXXX")
			},
		},
		{
			name: "header magic",
			mutate: func(b []byte) {
				copy(b[0:4], "XXXX")
			},
		},
		{
			name: "unsupported version",
			mutate: func(b []byte) {
				b[4] = Version + 1
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			corrupt := append([]byte(nil), raw...)
			tc.mutate(corrupt)
			if _, err := OpenPack(bytes.NewReader(corrupt)); err == nil {
				t.Fatal("OpenPack succeeded, want error")
			}
		})
	}
}

func TestOpenPackRejectsOutOfBoundsEntries(t *testing.T) {
	raw := writeTestPack(t, map[string]string{"index.html": "hello", "data.bin": "0123456789"})
	p, err := OpenPack(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("OpenPack: %v", err)
	}
	tocStart := len(raw) - int(p.Header.TOCOffset)
	hash := sha1.Sum([]byte("index.html"))
	entryIdx := -1
	for i, e := range p.Entries {
		if e.Hash == hash {
			entryIdx = i
			break
		}
	}
	if entryIdx < 0 {
		t.Fatal("index.html not found in TOC")
	}
	offsetAt := tocStart + entryIdx*int(TOCEntrySize) + 20
	sizeAt := offsetAt + 8

	t.Run("offset beyond pack", func(t *testing.T) {
		corrupt := append([]byte(nil), raw...)
		Endian.PutUint64(corrupt[offsetAt:offsetAt+8], uint64(len(raw))+1)
		if _, err := OpenPack(bytes.NewReader(corrupt)); err == nil {
			t.Fatal("OpenPack accepted an entry with offset beyond the pack, want error")
		}
	})

	t.Run("size larger than offset", func(t *testing.T) {
		corrupt := append([]byte(nil), raw...)
		Endian.PutUint64(corrupt[sizeAt:sizeAt+8], 1<<20)
		if _, err := OpenPack(bytes.NewReader(corrupt)); err == nil {
			t.Fatal("OpenPack accepted an entry whose size exceeds its offset, want error")
		}
	})
}

func TestWriteEmptyDirectory(t *testing.T) {
	var buf bytes.Buffer
	if err := Write(t.TempDir(), &buf); err != nil {
		t.Fatalf("Write: %v", err)
	}

	p, err := OpenPack(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("OpenPack: %v", err)
	}
	if p.Header.NumEntries != 0 || len(p.Entries) != 0 {
		t.Fatalf("entries = %d/%d, want 0", p.Header.NumEntries, len(p.Entries))
	}
	if _, err := p.GetAsset("anything"); err == nil {
		t.Fatal("GetAsset on empty pack succeeded, want error")
	}
}

func TestGetAssetConcurrent(t *testing.T) {
	const (
		assetName = "assets/app.js"
		assetBody = "console.log('shared');"
		workers   = 16
		loops     = 25
	)
	raw := writeTestPack(t, map[string]string{
		"index.html": assetName,
		assetName:    assetBody,
	})

	p, err := OpenPack(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("OpenPack: %v", err)
	}

	errCh := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < loops; j++ {
				got, err := p.GetAsset(assetName)
				if err != nil {
					errCh <- err
					return
				}
				if string(got) != assetBody {
					errCh <- errors.New("unexpected asset content")
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Error(err)
	}
}

func TestBuildLayoutOrdering(t *testing.T) {
	entries := []fileEntry{
		{name: "a.txt", size: 3},
		{name: "b.txt", size: 5},
	}
	header, toc, footer := buildLayout(entries)

	if header.NumEntries != 2 {
		t.Fatalf("NumEntries = %d, want 2", header.NumEntries)
	}
	if got, want := toc[0].Offset, uint64(FooterSize)+8; got != want {
		t.Errorf("toc[0].Offset = %d, want %d", got, want)
	}
	if got, want := toc[1].Offset, uint64(FooterSize)+5; got != want {
		t.Errorf("toc[1].Offset = %d, want %d", got, want)
	}
	if footer.HeaderOffset != header.TOCOffset+uint64(HeaderSize) {
		t.Errorf("HeaderOffset = %d, want TOCOffset+HeaderSize = %d", footer.HeaderOffset, header.TOCOffset+uint64(HeaderSize))
	}
	if header.TOCOffset != uint64(FooterSize)+8+2*uint64(TOCEntrySize) {
		t.Errorf("TOCOffset = %d, unexpected", header.TOCOffset)
	}
	if got, want := toc[0].Hash, sha1.Sum([]byte("a.txt")); got != want {
		t.Errorf("toc[0].Hash = %x, want SHA-1 of \"a.txt\" = %x", got, want)
	}
	if got, want := toc[1].Hash, sha1.Sum([]byte("b.txt")); got != want {
		t.Errorf("toc[1].Hash = %x, want SHA-1 of \"b.txt\" = %x", got, want)
	}
}

func TestOpenSidecarFilename(t *testing.T) {
	raw := writeTestPack(t, map[string]string{"index.html": "sidecar"})

	exePath, err := os.Executable()
	if err != nil {
		t.Skipf("cannot determine executable path: %v", err)
	}

	name := "gossamer-test-resources.jvlres"
	sidecar := filepath.Join(filepath.Dir(exePath), name)
	if err := os.WriteFile(sidecar, raw, 0o644); err != nil {
		t.Skipf("cannot write sidecar next to test binary: %v", err)
	}
	defer os.Remove(sidecar)

	p, err := Open(name)
	if err != nil {
		t.Fatalf("Open(%q): %v", name, err)
	}
	defer p.Close()

	got, err := p.GetAsset("index.html")
	if err != nil {
		t.Fatalf("GetAsset(index.html): %v", err)
	}
	if string(got) != "sidecar" {
		t.Errorf("GetAsset(index.html) = %q, want %q", got, "sidecar")
	}
}

func TestOpenRejectsEmptyFilename(t *testing.T) {
	for _, name := range []string{"", "   "} {
		if _, err := Open(name); err == nil {
			t.Errorf("Open(%q) succeeded, want error", name)
		}
	}
}

func TestOpenAutoConventionSidecar(t *testing.T) {
	raw := writeTestPack(t, map[string]string{"index.html": "convention"})
	dir := t.TempDir()
	exe := filepath.Join(dir, "myapp")
	if err := os.WriteFile(exe, []byte("not-a-pack"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "myapp"+Extension), raw, 0o644); err != nil {
		t.Fatal(err)
	}

	p, err := openAuto(exe, dir)
	if err != nil {
		t.Fatalf("openAuto: %v", err)
	}
	got, err := p.GetAsset("index.html")
	if err != nil {
		t.Fatalf("GetAsset(index.html): %v", err)
	}
	if string(got) != "convention" {
		t.Errorf("GetAsset(index.html) = %q, want %q", got, "convention")
	}
}

func TestOpenAutoConventionStripsExeSuffix(t *testing.T) {
	raw := writeTestPack(t, map[string]string{"index.html": "windows"})
	dir := t.TempDir()
	exe := filepath.Join(dir, "myapp.exe")
	if err := os.WriteFile(exe, []byte("not-a-pack"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "myapp"+Extension), raw, 0o644); err != nil {
		t.Fatal(err)
	}

	p, err := openAuto(exe, dir)
	if err != nil {
		t.Fatalf("openAuto: %v", err)
	}
	if _, err := p.GetAsset("index.html"); err != nil {
		t.Fatalf("GetAsset(index.html): %v", err)
	}
}

func TestOpenAutoDoesNotUseUnrelatedPack(t *testing.T) {
	raw := writeTestPack(t, map[string]string{"index.html": "unrelated"})
	dir := t.TempDir()
	exe := filepath.Join(dir, "myapp")
	if err := os.WriteFile(exe, []byte("not-a-pack"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "custom"+Extension), raw, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := openAuto(exe, dir); err == nil {
		t.Fatal("openAuto selected an unrelated pack, want error")
	}
}

func TestOpenAutoEmbeddedPack(t *testing.T) {
	raw := writeTestPack(t, map[string]string{"index.html": "embedded"})
	dir := t.TempDir()
	exe := filepath.Join(dir, "myapp")
	if err := os.WriteFile(exe, raw, 0o755); err != nil {
		t.Fatal(err)
	}

	p, err := openAuto(exe, dir)
	if err != nil {
		t.Fatalf("openAuto: %v", err)
	}
	got, err := p.GetAsset("index.html")
	if err != nil {
		t.Fatalf("GetAsset(index.html): %v", err)
	}
	if string(got) != "embedded" {
		t.Errorf("GetAsset(index.html) = %q, want %q", got, "embedded")
	}
}

func TestOpenAutoErrors(t *testing.T) {
	raw := writeTestPack(t, map[string]string{"index.html": "x"})

	t.Run("no pack", func(t *testing.T) {
		dir := t.TempDir()
		exe := filepath.Join(dir, "myapp")
		if err := os.WriteFile(exe, []byte("not-a-pack"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := openAuto(exe, dir); err == nil {
			t.Fatal("openAuto with no pack succeeded, want error")
		}
	})

	t.Run("other packs are ignored", func(t *testing.T) {
		dir := t.TempDir()
		exe := filepath.Join(dir, "myapp")
		if err := os.WriteFile(exe, []byte("not-a-pack"), 0o755); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"one" + Extension, "two" + Extension} {
			if err := os.WriteFile(filepath.Join(dir, name), raw, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := openAuto(exe, dir); err == nil {
			t.Fatal("openAuto with other packs succeeded, want error")
		}
	})
}

func TestWriteWithOptionsExcludes(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"index.html":      "home",
		"dist/output.txt": "temp output",
		"dist2/keep.txt":  "kept",
	} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var buf bytes.Buffer
	if err := WriteWithOptions(dir, &buf, WriteOptions{Exclude: []string{"dist"}}); err != nil {
		t.Fatalf("WriteWithOptions: %v", err)
	}
	p, err := OpenPack(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("OpenPack: %v", err)
	}
	if got, want := len(p.Entries), 2; got != want {
		t.Fatalf("entries = %d, want %d", got, want)
	}
	for _, name := range []string{"index.html", "dist2/keep.txt"} {
		if _, err := p.GetAsset(name); err != nil {
			t.Errorf("GetAsset(%q): %v", name, err)
		}
	}
	if _, err := p.GetAsset("dist/output.txt"); err == nil {
		t.Error("GetAsset(dist/output.txt) succeeded, want excluded")
	}

	for _, invalid := range []string{"../outside", "dist/..", "."} {
		if err := WriteWithOptions(dir, &bytes.Buffer{}, WriteOptions{Exclude: []string{invalid}}); err == nil {
			t.Errorf("WriteWithOptions with invalid exclude %q succeeded, want error", invalid)
		}
	}
}

func TestWriteWithOptionsExcludeFunc(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"index.html":      "home",
		"a.tmp":           "tmp",
		"sub/b.tmp":       "tmp",
		"skip/inside.txt": "skip",
		"keep/ok.txt":     "ok",
	} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	seen := map[string]bool{}
	var buf bytes.Buffer
	err := WriteWithOptions(dir, &buf, WriteOptions{
		ExcludeFunc: func(rel string, isDir bool) bool {
			seen[rel] = isDir
			return rel == "skip" || strings.HasSuffix(rel, ".tmp")
		},
	})
	if err != nil {
		t.Fatalf("WriteWithOptions: %v", err)
	}
	if isDir, ok := seen["skip"]; !ok || !isDir {
		t.Errorf("ExcludeFunc skip = (isDir=%v, seen=%v), want directory", isDir, ok)
	}
	if seen["skip/inside.txt"] {
		t.Error("ExcludeFunc visited an excluded directory")
	}

	p, err := OpenPack(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("OpenPack: %v", err)
	}
	if got, want := len(p.Entries), 2; got != want {
		t.Fatalf("entries = %d, want %d", got, want)
	}
	for _, name := range []string{"index.html", "keep/ok.txt"} {
		if _, err := p.GetAsset(name); err != nil {
			t.Errorf("GetAsset(%q): %v", name, err)
		}
	}
	for _, name := range []string{"a.tmp", "sub/b.tmp", "skip/inside.txt"} {
		if _, err := p.GetAsset(name); err == nil {
			t.Errorf("GetAsset(%q) succeeded, want excluded", name)
		}
	}
}

func TestWriteRejectsSymlinks(t *testing.T) {
	t.Run("file symlink", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("hello"), 0o644); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(t.TempDir(), "target.txt")
		if err := os.WriteFile(target, []byte("secret"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(dir, "link.txt")); err != nil {
			t.Skipf("symlink not supported: %v", err)
		}

		var buf bytes.Buffer
		err := Write(dir, &buf)
		if err == nil {
			t.Fatal("Write succeeded with file symlink, want error")
		}
		if !strings.Contains(err.Error(), "symlink") {
			t.Errorf("error = %v, want mention of symlink", err)
		}
	})

	t.Run("directory symlink", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("hello"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(t.TempDir(), filepath.Join(dir, "linkdir")); err != nil {
			t.Skipf("symlink not supported: %v", err)
		}

		var buf bytes.Buffer
		err := Write(dir, &buf)
		if err == nil {
			t.Fatal("Write succeeded with directory symlink, want error")
		}
		if !strings.Contains(err.Error(), "symlink") {
			t.Errorf("error = %v, want mention of symlink", err)
		}
	})
}

func TestWriteBlobsVerifiesRegularFileAndSize(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "asset.txt")
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("size mismatch", func(t *testing.T) {
		var buf bytes.Buffer
		err := writeBlobs(&buf, []fileEntry{{path: path, name: "asset.txt", size: 4}})
		if err == nil {
			t.Fatal("writeBlobs succeeded with wrong size, want error")
		}
		if buf.Len() != 0 {
			t.Errorf("wrote %d bytes before rejecting size mismatch, want 0", buf.Len())
		}
	})

	t.Run("non-regular file", func(t *testing.T) {
		var buf bytes.Buffer
		err := writeBlobs(&buf, []fileEntry{{path: dir, name: "asset.txt", size: 0}})
		if err == nil {
			t.Fatal("writeBlobs succeeded for directory, want error")
		}
		if buf.Len() != 0 {
			t.Errorf("wrote %d bytes for non-regular file, want 0", buf.Len())
		}
	})
}

func ExampleWrite() {
	dir, err := os.MkdirTemp("", "gossamer-pack-example")
	if err != nil {
		fmt.Println(err)
		return
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("hello"), 0o644); err != nil {
		fmt.Println(err)
		return
	}
	var buf bytes.Buffer
	if err := Write(dir, &buf); err != nil {
		fmt.Println(err)
		return
	}
	p, err := OpenPack(bytes.NewReader(buf.Bytes()))
	if err != nil {
		fmt.Println(err)
		return
	}
	data, err := p.GetAsset("index.html")
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(string(data))
	// Output: hello
}
