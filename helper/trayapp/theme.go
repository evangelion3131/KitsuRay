package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
)

type uiThemePreference struct {
	Name string `json:"name"`
	Mode string `json:"mode"`
}

func readUIThemePreference() (uiThemePreference, error) {
	configDir, err := resolvedConfigDirectory()
	if err != nil {
		return uiThemePreference{}, fmt.Errorf("get UI theme config directory: %w", err)
	}
	path := filepath.Join(configDir, "ui-theme.json")
	contents, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return uiThemePreference{Name: "classic", Mode: "dark"}, nil
	}
	if err != nil {
		return uiThemePreference{}, fmt.Errorf("read UI theme preference: %w", err)
	}
	var preference uiThemePreference
	if err := json.Unmarshal(contents, &preference); err != nil {
		return uiThemePreference{}, fmt.Errorf("decode UI theme preference: %w", err)
	}
	if !validUITheme(preference.Name, preference.Mode) {
		return uiThemePreference{}, fmt.Errorf("invalid UI theme %q with mode %q", preference.Name, preference.Mode)
	}
	return preference, nil
}

func resolvedConfigDirectory() (string, error) {
	configDir, err := uiThemeConfigDirectory()
	if err != nil {
		return "", err
	}
	directory := filepath.Join(configDir, "kitsuray")
	legacyDirectory := filepath.Join(configDir, "vless-eevee")
	if _, err := os.Stat(directory); os.IsNotExist(err) {
		if _, legacyErr := os.Stat(legacyDirectory); legacyErr == nil {
			if err := os.Rename(legacyDirectory, directory); err != nil {
				return "", fmt.Errorf("migrate UI theme config directory: %w", err)
			}
		} else if !os.IsNotExist(legacyErr) {
			return "", fmt.Errorf("inspect legacy UI theme config directory: %w", legacyErr)
		}
	} else if err != nil {
		return "", fmt.Errorf("inspect UI theme config directory: %w", err)
	}
	return directory, nil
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
	case "midnight", "aurora", "sunset":
		return mode == "dark"
	default:
		return false
	}
}

func addThemeQuery(rawURL string, theme uiThemePreference) (string, error) {
	if !validUITheme(theme.Name, theme.Mode) {
		return "", fmt.Errorf("invalid UI theme %q with mode %q", theme.Name, theme.Mode)
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("parse UI URL: %w", err)
	}
	query := parsed.Query()
	query.Set("theme", theme.Name)
	query.Set("mode", theme.Mode)
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func addLanguageQuery(rawURL, language string) (string, error) {
	if language != "en" && language != "ru" {
		return "", fmt.Errorf("invalid UI language %q", language)
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("parse UI URL: %w", err)
	}
	query := parsed.Query()
	query.Set("lang", language)
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}
