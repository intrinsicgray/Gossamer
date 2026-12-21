//go:build darwin

package filesystem

import (
	"fmt"
	"os"
	"path/filepath"
)

func osUserDataBase() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot determine home dir: %w", err)
	}
	return filepath.Join(home, "Library", "Application Support"), nil
}
