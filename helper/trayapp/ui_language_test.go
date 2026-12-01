package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadUILanguagePreferenceDefaultsToEnglishAndLoadsSelection(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configDir)

	language, err := readUILanguagePreference()
	if err != nil || language != "en" {
		t.Fatalf("readUILanguagePreference() = %q, %v; want en", language, err)
	}
	preferenceDir := filepath.Join(configDir, "kitsuray")
	if err := os.MkdirAll(preferenceDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(preferenceDir, "ui-language.json"), []byte(`{"language":"ru"}`), 0600); err != nil {
		t.Fatal(err)
	}
	language, err = readUILanguagePreference()
	if err != nil || language != "ru" {
		t.Fatalf("readUILanguagePreference() = %q, %v; want ru", language, err)
	}
}
