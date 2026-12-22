package filesystem

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

func TestUserDataDir(t *testing.T) {
	base := t.TempDir()
	wantBase := base

	switch runtime.GOOS {
	case "windows":
		t.Setenv("LOCALAPPDATA", base)
	case "darwin":
		t.Setenv("HOME", base)
		wantBase = filepath.Join(base, "Library", "Application Support")
	default:
		t.Setenv("XDG_DATA_HOME", base)
	}

	got, err := UserDataDir("Studio", "My Game")
	if err != nil {
		t.Fatalf("UserDataDir: %v", err)
	}
	want := filepath.Join(wantBase, "Studio", "My Game")
	if got != want {
		t.Errorf("UserDataDir = %q, want %q", got, want)
	}
}

func TestUserDataDirSanitizesComponents(t *testing.T) {
	base := t.TempDir()
	switch runtime.GOOS {
	case "windows":
		t.Setenv("LOCALAPPDATA", base)
	case "darwin":
		t.Setenv("HOME", base)
		base = filepath.Join(base, "Library", "Application Support")
	default:
		t.Setenv("XDG_DATA_HOME", base)
	}

	got, err := UserDataDir(`A/B:C`, `  `)
	if err != nil {
		t.Fatalf("UserDataDir: %v", err)
	}
	want := filepath.Join(base, "A_B_C", "_")
	if got != want {
		t.Errorf("UserDataDir = %q, want %q", got, want)
	}
}

func TestSafePath(t *testing.T) {
	base := t.TempDir()
	realBase := realPath(t, base)

	got, err := SafePath(base, "saves/slot1.json")
	if err != nil {
		t.Fatalf("SafePath valid: %v", err)
	}
	want := filepath.Join(realBase, "saves", "slot1.json")
	if got != want {
		t.Errorf("SafePath = %q, want %q", got, want)
	}

	got, err = SafePath(base, "..hidden/file")
	if err != nil {
		t.Errorf("SafePath(%q) rejected a path inside base: %v", "..hidden/file", err)
	}
	if want := filepath.Join(realBase, "..hidden", "file"); got != want {
		t.Errorf("SafePath = %q, want %q", got, want)
	}

	for _, rel := range []string{
		"..",
		"../outside",
		"a/../../outside",
		filepath.Join("..", filepath.Base(base)+"2", "file"),
	} {
		if got, err := SafePath(base, rel); err == nil {
			t.Errorf("SafePath(%q) = %q, want error", rel, got)
		}
	}

	for _, rel := range []string{"/etc/passwd", filepath.Join(base, "file")} {
		if got, err := SafePath(base, rel); err == nil {
			t.Errorf("SafePath(%q) = %q, want error for an absolute path", rel, got)
		}
	}
}

func realPath(t *testing.T, path string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", path, err)
	}
	return real
}

func TestSafePathAllowsNewPaths(t *testing.T) {
	base := t.TempDir()
	got, err := SafePath(base, filepath.Join("new", "dir", "file.json"))
	if err != nil {
		t.Fatalf("SafePath: %v", err)
	}
	want := filepath.Join(realPath(t, base), "new", "dir", "file.json")
	if got != want {
		t.Errorf("SafePath = %q, want %q", got, want)
	}
}

func TestSafePathMissingBase(t *testing.T) {
	base := filepath.Join(t.TempDir(), "missing")
	got, err := SafePath(base, filepath.Join("a", "b"))
	if err != nil {
		t.Fatalf("SafePath: %v", err)
	}
	if want := filepath.Join(base, "a", "b"); got != want {
		t.Errorf("SafePath = %q, want %q", got, want)
	}
}

func TestSafePathRejectsSymlinkEscape(t *testing.T) {
	base := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("file symlink", func(t *testing.T) {
		if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(base, "secret-link")); err != nil {
			t.Skipf("symlinks not supported: %v", err)
		}
		if got, err := SafePath(base, "secret-link"); err == nil {
			t.Errorf("SafePath = %q, want error for a symlink escaping the sandbox", got)
		}
	})

	t.Run("directory symlink", func(t *testing.T) {
		if err := os.Symlink(outside, filepath.Join(base, "outside-dir")); err != nil {
			t.Skipf("symlinks not supported: %v", err)
		}
		if got, err := SafePath(base, filepath.Join("outside-dir", "secret.txt")); err == nil {
			t.Errorf("SafePath = %q, want error for a symlinked directory escaping the sandbox", got)
		}
	})

	t.Run("nested directory symlink", func(t *testing.T) {
		sub := filepath.Join(base, "sub")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(sub, "link")); err != nil {
			t.Skipf("symlinks not supported: %v", err)
		}
		if got, err := SafePath(base, filepath.Join("sub", "link", "secret.txt")); err == nil {
			t.Errorf("SafePath = %q, want error for a nested symlink escaping the sandbox", got)
		}
	})

	t.Run("dangling symlink", func(t *testing.T) {
		if err := os.Symlink(filepath.Join(base, "missing"), filepath.Join(base, "dangling")); err != nil {
			t.Skipf("symlinks not supported: %v", err)
		}
		if got, err := SafePath(base, filepath.Join("dangling", "file")); err == nil {
			t.Errorf("SafePath = %q, want error for a dangling symlink", got)
		}
	})
}

func TestSafePathAllowsSymlinkInsideSandbox(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(real, "file.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(base, "link")); err != nil {
		t.Skipf("symlinks not supported: %v", err)
	}

	got, err := SafePath(base, filepath.Join("link", "file.txt"))
	if err != nil {
		t.Fatalf("SafePath: %v", err)
	}
	want := filepath.Join(realPath(t, base), "real", "file.txt")
	if got != want {
		t.Errorf("SafePath = %q, want %q", got, want)
	}
	data, err := os.ReadFile(got)
	if err != nil || string(data) != "ok" {
		t.Errorf("ReadFile(%q) = %q, %v; want %q", got, data, err, "ok")
	}
}

func TestSafePathResolvesSymlinkedBase(t *testing.T) {
	realBase := realPath(t, t.TempDir())
	linkBase := filepath.Join(t.TempDir(), "sandbox")
	if err := os.Symlink(realBase, linkBase); err != nil {
		t.Skipf("symlinks not supported: %v", err)
	}

	got, err := SafePath(linkBase, filepath.Join("saves", "slot.json"))
	if err != nil {
		t.Fatalf("SafePath: %v", err)
	}
	want := filepath.Join(realBase, "saves", "slot.json")
	if got != want {
		t.Errorf("SafePath = %q, want %q", got, want)
	}
}

func TestKeyFilename(t *testing.T) {
	name := KeyFilename("My Game", "_settings")
	if !strings.HasPrefix(name, "My Game.") {
		t.Errorf("KeyFilename = %q, want prefix %q", name, "My Game.")
	}
	if !strings.HasSuffix(name, ".dat") {
		t.Errorf("KeyFilename = %q, want suffix %q", name, ".dat")
	}
	if strings.ContainsAny(name, `/\<>:"|?*`) {
		t.Errorf("KeyFilename = %q, contains path-unsafe characters", name)
	}
	if name == "." || name == ".." {
		t.Errorf("KeyFilename = %q, want a usable filename", name)
	}

	for _, tc := range []struct{ title, key string }{
		{"", ""},
		{"..", ".."},
		{"CON", "NUL"},
		{".", "."},
	} {
		got := KeyFilename(tc.title, tc.key)
		if got == "" || got == "." || got == ".." || strings.ContainsAny(got, `/\`) {
			t.Errorf("KeyFilename(%q, %q) = %q, want a usable filename", tc.title, tc.key, got)
		}
	}
}

func TestKeyFilenameIsInjective(t *testing.T) {
	pairs := [][2]string{
		{"My Game", "a/b"},
		{"My Game", "a_b"},
		{"My Game", "a.b"},
		{"My Game", "a b"},
		{"a/b", "key"},
		{"a_b", "key"},
		{"My Game", "save/slot"},
		{"My Game", "save_slot"},
		{"My Game", ""},
		{"", "My Game"},
		{"..", "k"},
		{"_", "k"},
	}

	titles := []string{"t", "T", "t.", "t ", "..", "_", "a/b", "a_b"}
	keys := []string{"k", "K", "k.", "k ", "..", "_", "a/b", "a_b", ""}
	for _, title := range titles {
		for _, key := range keys {
			pairs = append(pairs, [2]string{title, key})
		}
	}

	seen := make(map[string][2]string, len(pairs))
	seenPairs := make(map[[2]string]bool, len(pairs))
	for _, p := range pairs {
		if seenPairs[p] {
			continue
		}
		seenPairs[p] = true
		name := KeyFilename(p[0], p[1])
		if prev, ok := seen[name]; ok {
			t.Errorf("KeyFilename(%q, %q) == KeyFilename(%q, %q) == %q", prev[0], prev[1], p[0], p[1], name)
		}
		seen[name] = p
	}
}

func TestKeyFilenameBounded(t *testing.T) {
	name := KeyFilename(strings.Repeat("あ", 500), strings.Repeat("k", 5000))
	if !utf8.ValidString(name) {
		t.Errorf("KeyFilename = %q, want valid UTF-8", name)
	}
	if len(name) > 200 {
		t.Errorf("KeyFilename length = %d, want <= 200", len(name))
	}
	if strings.ContainsAny(name, `/\<>:"|?*`) {
		t.Errorf("KeyFilename = %q, contains path-unsafe characters", name)
	}
	prefix, _, _ := strings.Cut(name, ".")
	if strings.HasSuffix(prefix, " ") || strings.HasSuffix(prefix, ".") {
		t.Errorf("KeyFilename = %q, prefix ends with a space or dot", name)
	}
}

func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "value.dat")

	if err := WriteFileAtomic(path, []byte("first"), 0o600); err != nil {
		t.Fatalf("WriteFileAtomic: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "first" {
		t.Fatalf("ReadFile = %q, %v; want %q", got, err, "first")
	}

	if err := WriteFileAtomic(path, []byte("second"), 0o600); err != nil {
		t.Fatalf("WriteFileAtomic overwrite: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "second" {
		t.Fatalf("ReadFile = %q, %v; want %q", got, err, "second")
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "value.dat" {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("directory contains %v, want only value.dat", names)
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Errorf("permissions = %o, want 600", perm)
		}
	}
}

func TestWriteFileAtomicMissingDirLeavesNoFiles(t *testing.T) {
	dir := t.TempDir()
	if err := WriteFileAtomic(filepath.Join(dir, "missing", "value.dat"), []byte("x"), 0o600); err == nil {
		t.Fatal("WriteFileAtomic succeeded with a missing directory, want error")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("directory contains %d entries after failed write, want 0", len(entries))
	}
}

func TestWriteFileAtomicConcurrentReadersSeeCompleteValues(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "value.dat")
	values := [][]byte{
		bytes.Repeat([]byte("a"), 1<<12),
		bytes.Repeat([]byte("b"), 1<<13),
		bytes.Repeat([]byte("c"), 1<<14),
	}
	if err := WriteFileAtomic(path, values[0], 0o600); err != nil {
		t.Fatalf("initial write: %v", err)
	}

	stop := make(chan struct{})
	errCh := make(chan error, 1)
	report := func(err error) {
		select {
		case errCh <- err:
		default:
		}
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(stop)
		for i := 0; i < 100; i++ {
			if err := WriteFileAtomic(path, values[i%len(values)], 0o600); err != nil {
				report(fmt.Errorf("write %d: %w", i, err))
				return
			}
		}
	}()

	for r := 0; r < 4; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				data, err := os.ReadFile(path)
				if err != nil {
					report(fmt.Errorf("read: %w", err))
					return
				}
				ok := false
				for _, want := range values {
					if bytes.Equal(data, want) {
						ok = true
						break
					}
				}
				if !ok {
					report(fmt.Errorf("read a partial value of %d bytes", len(data)))
					return
				}
			}
		}()
	}

	wg.Wait()
	select {
	case err := <-errCh:
		t.Fatal(err)
	default:
	}
}

func TestSafeNameSanitization(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"normal", "normal"},
		{`a<b>c:d"e/f\g|h?i*j`, "a_b_c_d_e_f_g_h_i_j"},
		{"  padded  ", "padded"},
		{"\x00\x01\x1f", "___"},
		{"", "_"},
		{"   ", "_"},
	}
	for _, tc := range tests {
		if got := SafeName(tc.in); got != tc.want {
			t.Errorf("SafeName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSafeNameAvoidsTraversalAndReservedNames(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"..", "_"},
		{".", "_"},
		{"...", "_"},
		{" .. ", "_"},
		{"a..", "a"},
		{"foo. ", "foo"},
		{".hidden", ".hidden"},
		{"CON", "_CON"},
		{"con", "_con"},
		{"CON.txt", "_CON.txt"},
		{"NUL.", "_NUL"},
		{"COM1", "_COM1"},
		{"lpt9.log", "_lpt9.log"},
		{"COM10", "COM10"},
		{"CONSOLE", "CONSOLE"},
	}
	for _, tc := range tests {
		if got := SafeName(tc.in); got != tc.want {
			t.Errorf("SafeName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestUserDataDirTraversalComponentsStayInsideBase(t *testing.T) {
	base := t.TempDir()
	wantBase := base

	switch runtime.GOOS {
	case "windows":
		t.Setenv("LOCALAPPDATA", base)
	case "darwin":
		t.Setenv("HOME", base)
		wantBase = filepath.Join(base, "Library", "Application Support")
	default:
		t.Setenv("XDG_DATA_HOME", base)
	}

	for _, tc := range []struct {
		author, title string
	}{
		{"..", ".."},
		{"..", "game"},
		{"studio", "..."},
		{"CON", ".."},
	} {
		got, err := UserDataDir(tc.author, tc.title)
		if err != nil {
			t.Fatalf("UserDataDir(%q, %q): %v", tc.author, tc.title, err)
		}
		want := filepath.Join(wantBase, SafeName(tc.author), SafeName(tc.title))
		if got != want {
			t.Errorf("UserDataDir(%q, %q) = %q, want %q", tc.author, tc.title, got, want)
		}
		rel, err := filepath.Rel(wantBase, got)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			t.Errorf("UserDataDir(%q, %q) = %q escapes base %q", tc.author, tc.title, got, wantBase)
		}
	}
}

func TestSafeName(t *testing.T) {
	if got, want := SafeName(`A/B:C`), "A_B_C"; got != want {
		t.Errorf("SafeName = %q, want %q", got, want)
	}
	if got, want := SafeName(""), "_"; got != want {
		t.Errorf("SafeName(\"\") = %q, want %q", got, want)
	}
}
