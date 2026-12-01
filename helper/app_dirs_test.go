package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAppDirectoryMigratesLegacyData(t *testing.T) {
	parent := t.TempDir()
	legacy := filepath.Join(parent, legacyAppDirectoryName)
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "settings.json"), []byte("saved"), 0600); err != nil {
		t.Fatal(err)
	}

	got, err := appDirectory(filepath.Join(parent, appDirectoryName))
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(parent, appDirectoryName) {
		t.Fatalf("appDirectory() = %q", got)
	}
	if contents, err := os.ReadFile(filepath.Join(got, "settings.json")); err != nil || string(contents) != "saved" {
		t.Fatalf("migrated settings = %q, err = %v", contents, err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("legacy directory still exists: %v", err)
	}
}

func TestAppDirectoryKeepsExistingNewData(t *testing.T) {
	parent := t.TempDir()
	legacy := filepath.Join(parent, legacyAppDirectoryName)
	current := filepath.Join(parent, appDirectoryName)
	for directory, contents := range map[string]string{legacy: "old", current: "new"} {
		if err := os.MkdirAll(directory, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(directory, "settings.json"), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := appDirectory(current); err != nil {
		t.Fatal(err)
	}
	if contents, err := os.ReadFile(filepath.Join(current, "settings.json")); err != nil || string(contents) != "new" {
		t.Fatalf("current settings = %q, err = %v", contents, err)
	}
	if contents, err := os.ReadFile(filepath.Join(legacy, "settings.json")); err != nil || string(contents) != "old" {
		t.Fatalf("legacy settings were not preserved = %q, err = %v", contents, err)
	}
}
