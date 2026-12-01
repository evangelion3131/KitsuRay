package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const appDirectoryName = "kitsuray"
const legacyAppDirectoryName = "vless-eevee"

func appConfigDir() (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config directory: %w", err)
	}
	return appDirectory(filepath.Join(configDir, appDirectoryName))
}

func appDirectory(directory string) (string, error) {
	if err := migrateLegacyAppDirectory(directory); err != nil {
		return "", err
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", fmt.Errorf("create app directory %s: %w", directory, err)
	}
	return directory, nil
}

func migrateLegacyAppDirectory(directory string) error {
	if !strings.EqualFold(filepath.Base(directory), appDirectoryName) {
		return nil
	}
	legacyDirectory := filepath.Join(filepath.Dir(directory), legacyAppDirectoryName)
	if _, err := os.Stat(directory); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect app directory %s: %w", directory, err)
	}
	if _, err := os.Stat(legacyDirectory); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return fmt.Errorf("inspect legacy app directory %s: %w", legacyDirectory, err)
	}
	if err := os.Rename(legacyDirectory, directory); err != nil {
		return fmt.Errorf("migrate app directory %s to %s: %w", legacyDirectory, directory, err)
	}
	return nil
}
