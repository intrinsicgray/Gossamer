package build

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/intrinsicgray/gossamer/pack"
)

const (
	testConfig = `{"title":"My App","author":"Studio"}`
	testTarget = "linux-x64"
	fakeBinary = "FAKE-RUNTIME"
)

func writeWebApp(t *testing.T, configJSON string, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if configJSON != "" {
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(configJSON), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func fakeRuntimeFS() fstest.MapFS {
	return fstest.MapFS{
		"embedded/gossamer-runtime-linux-x64": {Data: []byte(fakeBinary)},
	}
}

func openPackAt(t *testing.T, path string) *pack.Pack {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	t.Cleanup(func() { f.Close() })
	p, err := pack.OpenPack(f)
	if err != nil {
		t.Fatalf("OpenPack(%s): %v", path, err)
	}
	return p
}

func TestWebCopiesTree(t *testing.T) {
	src := writeWebApp(t, testConfig, map[string]string{
		"index.html":  "home",
		"js/app.js":   "console.log(1);",
		"css/app.css": "body{}",
	})
	out := t.TempDir()
	if err := Web(src, out); err != nil {
		t.Fatalf("Web: %v", err)
	}

	for name, want := range map[string]string{
		"config.json": testConfig,
		"index.html":  "home",
		"js/app.js":   "console.log(1);",
		"css/app.css": "body{}",
	} {
		got, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(name)))
		if err != nil {
			t.Errorf("read %q: %v", name, err)
			continue
		}
		if string(got) != want {
			t.Errorf("%q = %q, want %q", name, got, want)
		}
	}
}

func TestWebErrors(t *testing.T) {
	if err := Web("", t.TempDir()); err == nil {
		t.Error("Web with empty source succeeded, want error")
	}
	if err := Web(t.TempDir(), ""); err == nil {
		t.Error("Web with empty output succeeded, want error")
	}
	if err := Web(filepath.Join(t.TempDir(), "missing"), t.TempDir()); err == nil {
		t.Error("Web with missing source succeeded, want error")
	}

	file := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Web(file, t.TempDir()); err == nil {
		t.Error("Web with file source succeeded, want error")
	}
}

func TestDesktopSidecar(t *testing.T) {
	src := writeWebApp(t, testConfig, map[string]string{
		"index.html": "home",
		"js/app.js":  "console.log('sidecar');",
	})
	out := t.TempDir()
	err := desktopFrom(fakeRuntimeFS(), DesktopOptions{
		SrcDir: src,
		OutDir: out,
		Name:   "myapp",
		Target: testTarget,
	})
	if err != nil {
		t.Fatalf("desktopFrom: %v", err)
	}

	exe := filepath.Join(out, "myapp")
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatalf("read exe: %v", err)
	}
	if string(data) != fakeBinary {
		t.Errorf("exe = %q, want %q", data, fakeBinary)
	}
	info, err := os.Stat(exe)
	if err != nil {
		t.Fatalf("stat exe: %v", err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Errorf("exe mode = %v, want executable", info.Mode().Perm())
	}

	p := openPackAt(t, filepath.Join(out, "myapp"+pack.Extension))
	got, err := p.GetAsset("index.html")
	if err != nil {
		t.Fatalf("GetAsset(index.html): %v", err)
	}
	if string(got) != "home" {
		t.Errorf("index.html = %q, want %q", got, "home")
	}
	if _, err := p.GetAsset("js/app.js"); err != nil {
		t.Errorf("GetAsset(js/app.js): %v", err)
	}
}

func TestDesktopOneFile(t *testing.T) {
	src := writeWebApp(t, testConfig, map[string]string{"index.html": "onefile"})
	out := t.TempDir()
	err := desktopFrom(fakeRuntimeFS(), DesktopOptions{
		SrcDir:  src,
		OutDir:  out,
		Name:    "myapp",
		Target:  testTarget,
		OneFile: true,
	})
	if err != nil {
		t.Fatalf("desktopFrom: %v", err)
	}

	exe := filepath.Join(out, "myapp")
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatalf("read exe: %v", err)
	}
	if !bytes.HasPrefix(data, []byte(fakeBinary)) {
		t.Fatalf("exe does not start with runtime binary: %q", data)
	}

	entries, err := os.ReadDir(out)
	if err != nil {
		t.Fatalf("read out dir: %v", err)
	}
	if len(entries) != 1 {
		t.Errorf("out dir has %d entries, want only the executable", len(entries))
	}

	p := openPackAt(t, exe)
	got, err := p.GetAsset("index.html")
	if err != nil {
		t.Fatalf("GetAsset(index.html): %v", err)
	}
	if string(got) != "onefile" {
		t.Errorf("index.html = %q, want %q", got, "onefile")
	}
}

func TestDesktopCustomPackName(t *testing.T) {
	src := writeWebApp(t, testConfig, map[string]string{"index.html": "x"})
	out := t.TempDir()
	err := desktopFrom(fakeRuntimeFS(), DesktopOptions{
		SrcDir:   src,
		OutDir:   out,
		Name:     "myapp",
		Target:   testTarget,
		PackName: "custom.pack",
	})
	if err != nil {
		t.Fatalf("desktopFrom: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "custom.pack")); err != nil {
		t.Errorf("custom pack not written: %v", err)
	}
}

func TestDesktopErrors(t *testing.T) {
	src := writeWebApp(t, testConfig, map[string]string{"index.html": "x"})
	out := t.TempDir()

	tests := []struct {
		name string
		fsys fstest.MapFS
		opts DesktopOptions
	}{
		{
			name: "missing SrcDir",
			fsys: fakeRuntimeFS(),
			opts: DesktopOptions{OutDir: out, Name: "n", Target: testTarget},
		},
		{
			name: "missing Name",
			fsys: fakeRuntimeFS(),
			opts: DesktopOptions{SrcDir: src, OutDir: out, Target: testTarget},
		},
		{
			name: "missing Target",
			fsys: fakeRuntimeFS(),
			opts: DesktopOptions{SrcDir: src, OutDir: out, Name: "n"},
		},
		{
			name: "unsupported target",
			fsys: fakeRuntimeFS(),
			opts: DesktopOptions{SrcDir: src, OutDir: out, Name: "n", Target: "darwin-arm64"},
		},
		{
			name: "missing runtime binary",
			fsys: fstest.MapFS{},
			opts: DesktopOptions{SrcDir: src, OutDir: out, Name: "n", Target: testTarget},
		},
		{
			name: "missing runtime binary onefile",
			fsys: fstest.MapFS{},
			opts: DesktopOptions{SrcDir: src, OutDir: out, Name: "n", Target: testTarget, OneFile: true},
		},
		{
			name: "invalid config",
			fsys: fakeRuntimeFS(),
			opts: DesktopOptions{SrcDir: writeWebApp(t, `{"title":""}`, nil), OutDir: out, Name: "n", Target: testTarget},
		},
		{
			name: "missing config",
			fsys: fakeRuntimeFS(),
			opts: DesktopOptions{SrcDir: writeWebApp(t, "", map[string]string{"index.html": "x"}), OutDir: out, Name: "n", Target: testTarget},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := desktopFrom(tc.fsys, tc.opts); err == nil {
				t.Fatal("desktopFrom succeeded, want error")
			}
		})
	}
}
