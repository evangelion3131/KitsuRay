package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
)

type uiThemePreference struct {
	Name string `json:"name"`
	Mode string `json:"mode"`
}

func saveUIThemePreference(name, mode string) error {
	if !validUITheme(name, mode) {
		return fmt.Errorf("invalid UI theme %q with mode %q", name, mode)
	}
	configDir, err := uiThemeConfigDirectory()
	if err != nil {
		return fmt.Errorf("get UI theme config directory: %w", err)
	}
	configDir = filepath.Join(configDir, "vless-eevee")
	if err := os.MkdirAll(configDir, 0700); err != nil {
		return fmt.Errorf("create UI theme config directory: %w", err)
	}
	return writeUIThemePreference(filepath.Join(configDir, "ui-theme.json"), uiThemePreference{Name: name, Mode: mode})
}

func uiThemeConfigDirectory() (string, error) {
	configDir, err := os.UserConfigDir()
	if err == nil {
		return configDir, nil
	}
	currentUser, userErr := user.Current()
	if userErr != nil {
		return "", fmt.Errorf("resolve user config directory (%v); resolve current user: %w", err, userErr)
	}
	if currentUser.HomeDir == "" {
		return "", fmt.Errorf("resolve user config directory (%v); current user has no home directory", err)
	}
	switch runtime.GOOS {
	case "windows":
		if appData := os.Getenv("APPDATA"); appData != "" {
			return appData, nil
		}
		return filepath.Join(currentUser.HomeDir, "AppData", "Roaming"), nil
	case "darwin":
		return filepath.Join(currentUser.HomeDir, "Library", "Application Support"), nil
	default:
		if configDir := os.Getenv("XDG_CONFIG_HOME"); configDir != "" {
			return configDir, nil
		}
		return filepath.Join(currentUser.HomeDir, ".config"), nil
	}
}

func writeUIThemePreference(path string, preference uiThemePreference) error {
	if !validUITheme(preference.Name, preference.Mode) {
		return fmt.Errorf("invalid UI theme %q with mode %q", preference.Name, preference.Mode)
	}
	contents, err := json.Marshal(preference)
	if err != nil {
		return fmt.Errorf("encode UI theme preference: %w", err)
	}
	if err := os.WriteFile(path, contents, 0600); err != nil {
		return fmt.Errorf("save UI theme preference: %w", err)
	}
	return nil
}

func validUITheme(name, mode string) bool {
	if mode != "system" && mode != "light" && mode != "dark" {
		return false
	}
	switch name {
	case "classic":
		return mode == "dark"
	case "macos", "mono":
		return true
	case "gamer-neon":
		return mode == "dark"
	case "anime":
		return mode == "light"
	default:
		return false
	}
}
