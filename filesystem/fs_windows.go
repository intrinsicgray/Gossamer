//go:build windows

package filesystem

import (
	"fmt"
	"os"
)

func osUserDataBase() (string, error) {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		return "", fmt.Errorf("%%LOCALAPPDATA%% not set")
	}
	return base, nil
}
