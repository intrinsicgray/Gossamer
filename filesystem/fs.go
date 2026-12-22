package filesystem

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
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
//
// Author and title are sanitized with SafeName and the result is guaranteed to
// stay inside the base data directory.
func UserDataDir(author, title string) (string, error) {
	base, err := getUserDataBase(runtime.GOOS)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, SafeName(author), SafeName(title))
	rel, err := filepath.Rel(filepath.Clean(base), filepath.Clean(dir))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("user data directory %q escapes base %q", dir, base)
	}
	return dir, nil
}

// SafePath joins base and rel and verifies that the result stays inside base.
//
// rel must be relative: absolute paths and paths that traverse outside base
// are rejected. Symlinks inside base are resolved and rejected when they point
// outside base, so a link cannot be used to escape the sandbox. base is
// trusted and is itself resolved with EvalSymlinks when it exists.
func SafePath(base, rel string) (string, error) {
	absBase, err := filepath.Abs(base)
	if err != nil {
		return "", fmt.Errorf("resolve sandbox %q: %w", base, err)
	}
	if filepath.IsAbs(rel) || filepath.VolumeName(rel) != "" {
		return "", fmt.Errorf("path %q must be relative to sandbox %q", rel, base)
	}
	joined := filepath.Clean(filepath.Join(absBase, rel))
	if !within(absBase, joined) {
		return "", fmt.Errorf("path %q escapes sandbox %q", rel, base)
	}

	resolvedBase := absBase
	if real, err := filepath.EvalSymlinks(absBase); err == nil {
		resolvedBase = real
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("resolve sandbox %q: %w", base, err)
	}

	return resolveWithin(resolvedBase, rel)
}

// within reports whether path is base or a path inside it.
func within(base, path string) bool {
	rel, err := filepath.Rel(base, path)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// resolveWithin resolves every existing component of rel under base, following
// symlinks but rejecting any that point outside base. Components that do not
// exist yet are appended lexically, since they cannot be symlinks.
func resolveWithin(base, rel string) (string, error) {
	cleaned := filepath.Clean(rel)
	if cleaned == "." {
		return base, nil
	}
	parts := strings.Split(cleaned, string(filepath.Separator))
	current := base
	for i, part := range parts {
		if part == "" || part == "." {
			continue
		}
		next := filepath.Join(current, part)
		info, err := os.Lstat(next)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return filepath.Join(append([]string{current}, parts[i:]...)...), nil
			}
			return "", fmt.Errorf("path %q: %w", rel, err)
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			resolved, err := filepath.EvalSymlinks(next)
			if err != nil {
				return "", fmt.Errorf("path %q: resolve symlink %q: %w", rel, next, err)
			}
			if !within(base, resolved) {
				return "", fmt.Errorf("path %q escapes sandbox %q through symlink %q", rel, base, next)
			}
			current = resolved
			continue
		}
		current = next
	}
	return current, nil
}

// KeyFilename returns a stable, filesystem-safe filename for a (title, key)
// pair, used to persist individual values on disk.
//
// Format: <sanitized-title>.<hash>.dat, where hash is derived from the exact
// title and key. Distinct pairs never share a filename, even when sanitization
// would make them collide (e.g. "a/b" and "a_b"), and long keys stay within
// filesystem filename limits.
func KeyFilename(title, key string) string {
	titleHash := sha256.Sum256([]byte(title))
	keyHash := sha256.Sum256([]byte(key))
	pair := sha256.New()
	pair.Write(titleHash[:])
	pair.Write(keyHash[:])
	hash := hex.EncodeToString(pair.Sum(nil)[:16])

	prefix := SafeName(title)
	if runes := []rune(prefix); len(runes) > 32 {
		prefix = strings.TrimRight(string(runes[:32]), " .")
	}
	if prefix == "" {
		prefix = "_"
	}
	return prefix + "." + hash + ".dat"
}

// WriteFileAtomic writes data to path atomically: it creates a temporary file
// in the same directory, writes and syncs the data, applies perm, and renames
// the temporary file over path. Readers therefore see either the previous
// content or the complete new content, never a partial write.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) (err error) {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".gossamer-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary file in %q: %w", dir, err)
	}
	tmp := f.Name()
	closed := false
	defer func() {
		if err != nil {
			if !closed {
				_ = f.Close()
			}
			_ = os.Remove(tmp)
		}
	}()

	if _, err = f.Write(data); err != nil {
		return fmt.Errorf("write %q: %w", tmp, err)
	}
	if err = f.Chmod(perm); err != nil {
		return fmt.Errorf("chmod %q: %w", tmp, err)
	}
	if err = f.Sync(); err != nil {
		return fmt.Errorf("sync %q: %w", tmp, err)
	}
	closed = true
	if err = f.Close(); err != nil {
		return fmt.Errorf("close %q: %w", tmp, err)
	}
	if err = os.Rename(tmp, path); err != nil {
		return fmt.Errorf("rename %q to %q: %w", tmp, path, err)
	}
	return nil
}

// SafeName returns s with characters that are invalid or awkward in filenames
// on any supported OS replaced by underscores. It trims surrounding whitespace
// and trailing dots/spaces, maps empty results, "." and ".." to "_", and avoids
// Windows reserved device names. The result is always a single path component.
func SafeName(s string) string {
	s = unsafeChars.ReplaceAllString(s, "_")
	s = strings.TrimSpace(s)
	s = strings.TrimRight(s, " .")
	if s == "" || s == "." || s == ".." {
		return "_"
	}
	if isReservedWindowsName(s) {
		return "_" + s
	}
	return s
}

// isReservedWindowsName reports whether name is a Windows reserved device name,
// also when an extension follows the device name (e.g. "CON.txt").
func isReservedWindowsName(name string) bool {
	if i := strings.IndexByte(name, '.'); i >= 0 {
		name = name[:i]
	}
	name = strings.ToUpper(name)
	switch name {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if len(name) == 4 && (strings.HasPrefix(name, "COM") || strings.HasPrefix(name, "LPT")) {
		return name[3] >= '1' && name[3] <= '9'
	}
	return false
}
