package runtime

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"testing/fstest"
)

func TestSupportedTargets(t *testing.T) {
	got := SupportedTargets()
	if len(got) != 3 {
		t.Fatalf("len(SupportedTargets()) = %d, want 3", len(got))
	}
	want := []TargetInfo{
		{Name: LinuxX64, OS: "linux", Arch: "amd64", BinaryName: "gossamer-runtime-linux-x64", OutputSuffix: ""},
		{Name: LinuxArm64, OS: "linux", Arch: "arm64", BinaryName: "gossamer-runtime-linux-arm64", OutputSuffix: ""},
		{Name: WindowsX64, OS: "windows", Arch: "amd64", BinaryName: "gossamer-runtime-windows-x64.exe", OutputSuffix: ".exe"},
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("target[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}

	// Returned slice must be a copy.
	got[0].Name = "mutated"
	if SupportedTargets()[0].Name != LinuxX64 {
		t.Error("SupportedTargets returned shared backing array")
	}
}

func TestLookup(t *testing.T) {
	for _, name := range []string{LinuxX64, LinuxArm64, WindowsX64} {
		info, err := Lookup(name)
		if err != nil {
			t.Errorf("Lookup(%q): %v", name, err)
			continue
		}
		if info.Name != name {
			t.Errorf("Lookup(%q).Name = %q", name, info.Name)
		}
	}
	if _, err := Lookup("darwin-arm64"); err == nil {
		t.Error("Lookup(darwin-arm64) succeeded, want error")
	}
}

func TestCurrentTarget(t *testing.T) {
	info, err := CurrentTarget()
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "linux/amd64", "linux/arm64", "windows/amd64":
		if err != nil {
			t.Fatalf("CurrentTarget: %v", err)
		}
		if info.OS != runtime.GOOS || info.Arch != runtime.GOARCH {
			t.Errorf("CurrentTarget = %+v, runtime = %s/%s", info, runtime.GOOS, runtime.GOARCH)
		}
	default:
		if err == nil {
			t.Errorf("CurrentTarget = %+v, want error on %s/%s", info, runtime.GOOS, runtime.GOARCH)
		}
	}
}

func TestReadFromFS(t *testing.T) {
	fsys := fstest.MapFS{
		"embedded/gossamer-runtime-linux-x64":       {Data: []byte("linux-x64")},
		"embedded/gossamer-runtime-linux-arm64":     {Data: []byte("linux-arm64")},
		"embedded/gossamer-runtime-windows-x64.exe": {Data: []byte("windows-x64")},
	}

	for target, want := range map[string]string{
		LinuxX64:   "linux-x64",
		LinuxArm64: "linux-arm64",
		WindowsX64: "windows-x64",
	} {
		got, err := readFrom(fsys, target)
		if err != nil {
			t.Errorf("readFrom(%q): %v", target, err)
			continue
		}
		if string(got) != want {
			t.Errorf("readFrom(%q) = %q, want %q", target, got, want)
		}
	}

	if _, err := readFrom(fsys, "darwin-arm64"); err == nil {
		t.Error("readFrom(darwin-arm64) succeeded, want error")
	}

	empty := fstest.MapFS{}
	if _, err := readFrom(empty, LinuxX64); err == nil {
		t.Error("readFrom with missing binary succeeded, want error")
	}
}

func TestExtractFromFS(t *testing.T) {
	fsys := fstest.MapFS{
		"embedded/gossamer-runtime-linux-x64": {Data: []byte("binary-bytes")},
	}
	dest := filepath.Join(t.TempDir(), "nested", "app")

	if err := extractFrom(fsys, LinuxX64, dest); err != nil {
		t.Fatalf("extractFrom: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("read extracted: %v", err)
	}
	if !bytes.Equal(got, []byte("binary-bytes")) {
		t.Errorf("extracted = %q, want binary-bytes", got)
	}
	info, err := os.Stat(dest)
	if err != nil {
		t.Fatalf("stat extracted: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		t.Errorf("extracted mode = %v, want executable", info.Mode().Perm())
	}

	if err := extractFrom(fsys, WindowsX64, dest); err == nil {
		t.Error("extractFrom with missing binary succeeded, want error")
	}
}

func TestEmbeddedFiles(t *testing.T) {
	fsys := Files()
	if _, err := fs.ReadFile(fsys, "embedded/README.md"); err != nil {
		t.Fatalf("embedded FS does not include embedded/README.md: %v", err)
	}
	entries, err := fs.ReadDir(fsys, "embedded")
	if err != nil {
		t.Fatalf("read embedded dir: %v", err)
	}
	present := make(map[string]bool, len(entries))
	for _, e := range entries {
		present[e.Name()] = true
	}
	for _, target := range SupportedTargets() {
		if !present[target.BinaryName] {
			continue
		}
		if _, err := Read(target.Name); err != nil {
			t.Errorf("Read(%q): %v", target.Name, err)
		}
	}
}

func TestPublicReadAndExtractRejectUnsupportedTarget(t *testing.T) {
	if _, err := Read("darwin-arm64"); err == nil {
		t.Error("Read(darwin-arm64) succeeded, want error")
	}
	if err := Extract("darwin-arm64", filepath.Join(t.TempDir(), "out")); err == nil {
		t.Error("Extract(darwin-arm64) succeeded, want error")
	}
}
