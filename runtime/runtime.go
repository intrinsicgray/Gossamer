package runtime

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	goruntime "runtime"
)

// Supported target identifiers.
const (
	LinuxX64   = "linux-x64"
	LinuxArm64 = "linux-arm64"
	WindowsX64 = "windows-x64"
)

// TargetInfo describes a supported desktop runtime target.
type TargetInfo struct {
	Name         string
	OS           string
	Arch         string
	BinaryName   string
	OutputSuffix string
}

var targets = []TargetInfo{
	{
		Name:         LinuxX64,
		OS:           "linux",
		Arch:         "amd64",
		BinaryName:   "gossamer-runtime-linux-x64",
		OutputSuffix: "",
	},
	{
		Name:         LinuxArm64,
		OS:           "linux",
		Arch:         "arm64",
		BinaryName:   "gossamer-runtime-linux-arm64",
		OutputSuffix: "",
	},
	{
		Name:         WindowsX64,
		OS:           "windows",
		Arch:         "amd64",
		BinaryName:   "gossamer-runtime-windows-x64.exe",
		OutputSuffix: ".exe",
	},
}

//go:embed embedded/*
var embeddedFS embed.FS

// SupportedTargets returns the supported runtime targets in stable order.
func SupportedTargets() []TargetInfo {
	out := make([]TargetInfo, len(targets))
	copy(out, targets)
	return out
}

// Lookup returns the target info for name (e.g. "linux-x64").
func Lookup(name string) (TargetInfo, error) {
	for _, t := range targets {
		if t.Name == name {
			return t, nil
		}
	}
	return TargetInfo{}, fmt.Errorf("runtime: unsupported target %q", name)
}

// CurrentTarget returns the target matching the running GOOS/GOARCH.
func CurrentTarget() (TargetInfo, error) {
	for _, t := range targets {
		if t.OS == goruntime.GOOS && t.Arch == goruntime.GOARCH {
			return t, nil
		}
	}
	return TargetInfo{}, fmt.Errorf("runtime: unsupported platform %s/%s", goruntime.GOOS, goruntime.GOARCH)
}

// Files returns the embedded runtime binaries filesystem.
func Files() fs.FS {
	return embeddedFS
}

// Read returns the embedded runtime binary for target.
func Read(target string) ([]byte, error) {
	return readFrom(embeddedFS, target)
}

// ReadFrom returns the runtime binary for target from fsys.
func ReadFrom(fsys fs.FS, target string) ([]byte, error) {
	return readFrom(fsys, target)
}

func readFrom(fsys fs.FS, target string) ([]byte, error) {
	info, err := Lookup(target)
	if err != nil {
		return nil, err
	}
	data, err := fs.ReadFile(fsys, path.Join("embedded", info.BinaryName))
	if err != nil {
		return nil, fmt.Errorf("runtime: embedded binary for %s not available: %w", target, err)
	}
	return data, nil
}

// Extract writes the embedded runtime binary for target to dest, creating parent directories and marking the file executable.
func Extract(target, dest string) error {
	return extractFrom(embeddedFS, target, dest)
}

// ExtractFrom writes the runtime binary for target from fsys to dest, creating parent directories and marking the file executable.
func ExtractFrom(fsys fs.FS, target, dest string) error {
	return extractFrom(fsys, target, dest)
}

func extractFrom(fsys fs.FS, target, dest string) error {
	data, err := readFrom(fsys, target)
	if err != nil {
		return err
	}
	if dir := filepath.Dir(dest); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("runtime: create %s: %w", dir, err)
		}
	}
	if err := os.WriteFile(dest, data, 0o755); err != nil {
		return fmt.Errorf("runtime: write %s: %w", dest, err)
	}
	if err := os.Chmod(dest, 0o755); err != nil {
		return fmt.Errorf("runtime: chmod %s: %w", dest, err)
	}
	return nil
}
