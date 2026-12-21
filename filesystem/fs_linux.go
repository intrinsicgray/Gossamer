//go:build linux

package filesystem

import (
	"fmt"
	"os"
	"path/filepath"
)

func osUserDataBase() (string, error) {
	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
		return xdg, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot determine home dir: %w", err)
	}
	return filepath.Join(home, ".local", "share"), nil
}
