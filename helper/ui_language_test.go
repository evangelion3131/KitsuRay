package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUILanguagePreferenceDefaultsToEnglishAndPersists(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configDir)

	language, err := readUILanguagePreference()
	if err != nil || language != "en" {
		t.Fatalf("readUILanguagePreference() = %q, %v; want en", language, err)
	}
	if err := saveUILanguagePreference("ru"); err != nil {
		t.Fatal(err)
	}
	language, err = readUILanguagePreference()
	if err != nil || language != "ru" {
		t.Fatalf("readUILanguagePreference() = %q, %v; want ru", language, err)
	}
}

func TestSaveUILanguagePreferenceRejectsUnsupportedLanguage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "language.json")
	if err := writeUILanguagePreference(path, "fr"); err == nil {
		t.Fatal("writeUILanguagePreference accepted unsupported language")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("unexpected preference file state: %v", err)
	}
}

func TestHandleUILanguageCommand(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	result := handle(request{Cmd: "uiLanguage", Language: "ru"})
	if !result.OK {
		t.Fatalf("uiLanguage command failed: %s", result.Error)
	}
	language, err := readUILanguagePreference()
	if err != nil || language != "ru" {
		t.Fatalf("saved language = %q, %v; want ru", language, err)
	}
}
