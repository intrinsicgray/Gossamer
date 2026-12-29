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

func TestWebRespectsIgnoreFile(t *testing.T) {
	src := writeWebApp(t, testConfig, map[string]string{
		".gossamerignore": "secret.txt\nprivate/\ndir/*\n!dir/keep.txt\n",
		"index.html":      "home",
		"secret.txt":      "secret",
		"private/a.txt":   "a",
		"dir/drop.log":    "drop",
		"dir/keep.txt":    "keep",
	})
	out := t.TempDir()
	if err := Web(src, out); err != nil {
		t.Fatalf("Web: %v", err)
	}

	for name, want := range map[string]string{
		"config.json":  testConfig,
		"index.html":   "home",
		"dir/keep.txt": "keep",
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
	for _, name := range []string{".gossamerignore", "secret.txt", "private", "private/a.txt", "dir/drop.log"} {
		if _, err := os.Stat(filepath.Join(out, filepath.FromSlash(name))); err == nil {
			t.Errorf("%q was copied, want excluded", name)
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

func TestDesktopOutDirInsideSrcDir(t *testing.T) {
	for _, tc := range []struct {
		name    string
		onefile bool
	}{
		{name: "sidecar"},
		{name: "onefile", onefile: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := writeWebApp(t, testConfig, map[string]string{
				"index.html": "home",
				"js/app.js":  "console.log('inside');",
			})
			out := filepath.Join(src, "dist")
			opts := DesktopOptions{
				SrcDir:  src,
				OutDir:  out,
				Name:    "myapp",
				Target:  testTarget,
				OneFile: tc.onefile,
			}

			if err := desktopFrom(fakeRuntimeFS(), opts); err != nil {
				t.Fatalf("first build: %v", err)
			}
			unpack := func() (*pack.Pack, []byte) {
				path := filepath.Join(out, "myapp"+pack.Extension)
				if tc.onefile {
					path = filepath.Join(out, "myapp")
				}
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("read output %s: %v", path, err)
				}
				if tc.onefile {
					p, err := pack.OpenPack(bytes.NewReader(data))
					if err != nil {
						t.Fatalf("OpenPack(%s): %v", path, err)
					}
					return p, data
				}
				return openPackAt(t, path), data
			}

			first, firstBytes := unpack()
			if got, want := len(first.Entries), 3; got != want {
				t.Fatalf("pack entries = %d, want %d (only source files)", got, want)
			}
			for name, want := range map[string]string{
				"config.json": testConfig,
				"index.html":  "home",
				"js/app.js":   "console.log('inside');",
			} {
				got, err := first.GetAsset(name)
				if err != nil {
					t.Errorf("GetAsset(%q): %v", name, err)
					continue
				}
				if string(got) != want {
					t.Errorf("GetAsset(%q) = %q, want %q", name, got, want)
				}
			}
			if _, err := first.GetAsset("dist/myapp"); err == nil {
				t.Error("pack contains dist/myapp, want output directory excluded")
			}

			if err := desktopFrom(fakeRuntimeFS(), opts); err != nil {
				t.Fatalf("second build: %v", err)
			}
			second, secondBytes := unpack()
			if got, want := len(second.Entries), 3; got != want {
				t.Fatalf("second build pack entries = %d, want %d", got, want)
			}
			if !bytes.Equal(firstBytes, secondBytes) {
				t.Error("second build output differs; previous output may have been packed")
			}
		})
	}
}

func TestDesktopRespectsIgnoreFile(t *testing.T) {
	for _, tc := range []struct {
		name    string
		onefile bool
	}{
		{name: "sidecar"},
		{name: "onefile", onefile: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := writeWebApp(t, testConfig, map[string]string{
				".gossamerignore": "secret.txt\nprivate/\ndir/*\n!dir/keep.txt\n",
				"index.html":      "home",
				"secret.txt":      "secret",
				"private/a.txt":   "a",
				"dir/drop.log":    "drop",
				"dir/keep.txt":    "keep",
			})
			out := t.TempDir()
			err := desktopFrom(fakeRuntimeFS(), DesktopOptions{
				SrcDir:  src,
				OutDir:  out,
				Name:    "myapp",
				Target:  testTarget,
				OneFile: tc.onefile,
			})
			if err != nil {
				t.Fatalf("desktopFrom: %v", err)
			}

			path := filepath.Join(out, "myapp"+pack.Extension)
			if tc.onefile {
				path = filepath.Join(out, "myapp")
			}
			p := openPackAt(t, path)
			if got, want := len(p.Entries), 3; got != want {
				t.Fatalf("pack entries = %d, want %d", got, want)
			}
			for name, want := range map[string]string{
				"config.json":  testConfig,
				"index.html":   "home",
				"dir/keep.txt": "keep",
			} {
				got, err := p.GetAsset(name)
				if err != nil {
					t.Errorf("GetAsset(%q): %v", name, err)
					continue
				}
				if string(got) != want {
					t.Errorf("GetAsset(%q) = %q, want %q", name, got, want)
				}
			}
			for _, name := range []string{".gossamerignore", "secret.txt", "private/a.txt", "dir/drop.log"} {
				if _, err := p.GetAsset(name); err == nil {
					t.Errorf("GetAsset(%q) succeeded, want excluded", name)
				}
			}
		})
	}
}

func TestBuildIgnoreLoadError(t *testing.T) {
	src := writeWebApp(t, testConfig, map[string]string{"index.html": "home"})
	if err := os.Mkdir(filepath.Join(src, ".gossamerignore"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := Web(src, t.TempDir()); err == nil {
		t.Error("Web succeeded with unreadable .gossamerignore, want error")
	}
	err := desktopFrom(fakeRuntimeFS(), DesktopOptions{
		SrcDir: src,
		OutDir: t.TempDir(),
		Name:   "myapp",
		Target: testTarget,
	})
	if err == nil {
		t.Error("desktopFrom succeeded with unreadable .gossamerignore, want error")
	}
}

func TestDesktopRejectsOutDirEqualToSrcDir(t *testing.T) {
	src := writeWebApp(t, testConfig, map[string]string{"index.html": "x"})
	err := desktopFrom(fakeRuntimeFS(), DesktopOptions{
		SrcDir: src,
		OutDir: src,
		Name:   "myapp",
		Target: testTarget,
	})
	if err == nil {
		t.Fatal("desktopFrom succeeded with OutDir equal to SrcDir, want error")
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
