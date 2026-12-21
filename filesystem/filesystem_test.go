package filesystem

import (
	"path/filepath"
	"runtime"
	"testing"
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

	got, err := SafePath(base, "saves/slot1.json")
	if err != nil {
		t.Fatalf("SafePath valid: %v", err)
	}
	want := filepath.Join(base, "saves", "slot1.json")
	if got != want {
		t.Errorf("SafePath = %q, want %q", got, want)
	}

	got, err = SafePath(base, "..hidden/file")
	if err != nil {
		t.Errorf("SafePath(%q) rejected a path inside base: %v", "..hidden/file", err)
	}
	if want := filepath.Join(base, "..hidden", "file"); got != want {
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
}

func TestKeyFilename(t *testing.T) {
	tests := []struct {
		title, key, want string
	}{
		{"My Game", "_settings", "My Game._settings.dat"},
		{"My:Game", "save/slot", "My_Game.save_slot.dat"},
		{"", "", "_._.dat"},
	}
	for _, tc := range tests {
		if got := KeyFilename(tc.title, tc.key); got != tc.want {
			t.Errorf("KeyFilename(%q, %q) = %q, want %q", tc.title, tc.key, got, tc.want)
		}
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

func TestSafeName(t *testing.T) {
	if got, want := SafeName(`A/B:C`), "A_B_C"; got != want {
		t.Errorf("SafeName = %q, want %q", got, want)
	}
	if got, want := SafeName(""), "_"; got != want {
		t.Errorf("SafeName(\"\") = %q, want %q", got, want)
	}
}
