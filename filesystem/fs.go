package filesystem

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// unsafeChars matches characters that are invalid or awkward in filenames on any of the supported OSes.
var unsafeChars = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`)

// getUserDataBase returns the OS-specific base directory used for per-user
// application data.
func getUserDataBase(goos string) (string, error) {
	switch goos {
	case "linux":
		if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
			return xdg, nil
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot determine home dir: %w", err)
		}
		return filepath.Join(home, ".local", "share"), nil
	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot determine home dir: %w", err)
		}
		return filepath.Join(home, "Library", "Application Support"), nil
	case "windows":
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			return "", fmt.Errorf("%%LOCALAPPDATA%% not set")
		}
		return base, nil
	default:
		return "", fmt.Errorf("unsupported platform %q", goos)
	}
}

// UserDataDir returns the OS-specific user data directory for the given author/title pair, e.g.:
//   - macOS:   ~/Library/Application Support/<author>/<title>
//   - Linux:   $XDG_DATA_HOME/<author>/<title>  (or ~/.local/share/...)
//   - Windows: %LOCALAPPDATA%\<author>\<title>
func UserDataDir(author, title string) (string, error) {
	base, err := getUserDataBase(runtime.GOOS)
	if err != nil {
		return "", err
	}
	return filepath.Join(base, SafeName(author), SafeName(title)), nil
}

// SafePath joins base and rel, then verifies the result is still inside base.
// Returns an error if rel contains path traversal (e.g. "../../etc/passwd").
func SafePath(base, rel string) (string, error) {
	absBase := filepath.Clean(base)
	joined := filepath.Clean(filepath.Join(absBase, rel))

	rel2, err := filepath.Rel(absBase, joined)
	if err != nil || rel2 == ".." || strings.HasPrefix(rel2, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q escapes sandbox %q", rel, base)
	}
	return joined, nil
}

// KeyFilename returns a stable, filesystem-safe filename for a (title, key) pair, used to persist individual values on disk.
// Format: <sanitized-title>.<sanitized-key>.dat
func KeyFilename(title, key string) string {
	return SafeName(title) + "." + SafeName(key) + ".dat"
}

// SafeName returns s with characters that are invalid or awkward in filenames
// on any supported OS replaced by underscores; an empty result becomes "_".
func SafeName(s string) string {
	s = unsafeChars.ReplaceAllString(s, "_")
	s = strings.TrimSpace(s)
	if s == "" {
		s = "_"
	}
	return s
}
