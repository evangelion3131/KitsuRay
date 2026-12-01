package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type uiLanguagePreference struct {
	Language string `json:"language"`
}

func saveUILanguagePreference(language string) error {
	if !validUILanguage(language) {
		return fmt.Errorf("invalid UI language %q", language)
	}
	configDir, err := uiThemeConfigDirectory()
	if err != nil {
		return fmt.Errorf("get UI language config directory: %w", err)
	}
	configDir, err = appDirectory(filepath.Join(configDir, appDirectoryName))
	if err != nil {
		return fmt.Errorf("create UI language config directory: %w", err)
	}
	return writeUILanguagePreference(filepath.Join(configDir, "ui-language.json"), language)
}

func readUILanguagePreference() (string, error) {
	configDir, err := uiThemeConfigDirectory()
	if err != nil {
		return "", fmt.Errorf("get UI language config directory: %w", err)
	}
	path := filepath.Join(configDir, appDirectoryName, "ui-language.json")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "en", nil
	}
	if err != nil {
		return "", fmt.Errorf("read UI language preference: %w", err)
	}
	var preference uiLanguagePreference
	if err := json.Unmarshal(data, &preference); err != nil {
		return "", fmt.Errorf("decode UI language preference: %w", err)
	}
	if !validUILanguage(preference.Language) {
		return "", fmt.Errorf("invalid saved UI language %q", preference.Language)
	}
	return preference.Language, nil
}

func writeUILanguagePreference(path, language string) error {
	if !validUILanguage(language) {
		return fmt.Errorf("invalid UI language %q", language)
	}
	contents, err := json.Marshal(uiLanguagePreference{Language: language})
	if err != nil {
		return fmt.Errorf("encode UI language preference: %w", err)
	}
	if err := os.WriteFile(path, contents, 0600); err != nil {
		return fmt.Errorf("save UI language preference: %w", err)
	}
	return nil
}

func validUILanguage(language string) bool {
	return language == "en" || language == "ru"
}
