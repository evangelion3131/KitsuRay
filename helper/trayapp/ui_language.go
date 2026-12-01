package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type uiLanguagePreference struct {
	Language string `json:"language"`
}

func readUILanguagePreference() (string, error) {
	configDir, err := resolvedConfigDirectory()
	if err != nil {
		return "", fmt.Errorf("get UI language config directory: %w", err)
	}
	contents, err := os.ReadFile(filepath.Join(configDir, "ui-language.json"))
	if errors.Is(err, os.ErrNotExist) {
		return "en", nil
	}
	if err != nil {
		return "", fmt.Errorf("read UI language preference: %w", err)
	}
	var preference uiLanguagePreference
	if err := json.Unmarshal(contents, &preference); err != nil {
		return "", fmt.Errorf("decode UI language preference: %w", err)
	}
	if preference.Language != "en" && preference.Language != "ru" {
		return "", fmt.Errorf("invalid UI language %q", preference.Language)
	}
	return preference.Language, nil
}
