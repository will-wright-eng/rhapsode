package paths

import (
	"os"
	"path/filepath"
)

// Dir ignores os.UserConfigDir because it returns ~/Library/Application Support on macOS.
func Dir() (string, error) {
	if base := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(base) {
		return filepath.Join(base, "rhapsode"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "rhapsode"), nil
}
