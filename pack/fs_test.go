package pack

import (
	"bytes"
	"errors"
	"io/fs"
	"testing"
)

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
