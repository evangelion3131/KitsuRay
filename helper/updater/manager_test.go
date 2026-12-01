package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

type testWorkerController struct {
	stopErr    error
	startErr   error
	startCalls int
}

func TestLoadUpdaterConfigMigratesLegacyDirectory(t *testing.T) {
	configRoot := t.TempDir()
	configEnv := "XDG_CONFIG_HOME"
	if runtime.GOOS == "windows" {
		configEnv = "APPDATA"
	}
	t.Setenv(configEnv, configRoot)
	legacyDirectory := filepath.Join(configRoot, "vless-eevee")
	if err := os.MkdirAll(legacyDirectory, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDirectory, "updater.json"), []byte(`{"use_unpacked_extension":true}`), 0600); err != nil {
		t.Fatal(err)
	}

	config, err := loadUpdaterConfig("")
	if err != nil {
		t.Fatal(err)
	}
	if !config.UseUnpackedExtension {
		t.Fatal("legacy updater settings were not loaded")
	}
	if _, err := os.Stat(legacyDirectory); !os.IsNotExist(err) {
		t.Fatalf("legacy updater directory still exists: %v", err)
	}
}

func (controller *testWorkerController) Stop(context.Context, string, string) error {
	return controller.stopErr
}

func (controller *testWorkerController) Start(context.Context, string, string) error {
	controller.startCalls++
	if controller.startCalls == 1 {
		return controller.startErr
	}
	return nil
}

func TestVersionNeedsUpdate(t *testing.T) {
	tests := []struct {
		current, latest string
		want            bool
	}{
		{"", "1.2.3", true},
		{"1.2.3", "1.2.3", false},
		{"1.2.3", "1.2.4", true},
		{"1.2.4", "1.2.3", false},
	}
	for _, test := range tests {
		got, err := versionNeedsUpdate(test.current, test.latest)
		if err != nil || got != test.want {
			t.Errorf("versionNeedsUpdate(%q, %q) = %t, %v; want %t", test.current, test.latest, got, err, test.want)
		}
	}
}

func TestComponentVersionMetadataMatch(t *testing.T) {
	components := ComponentVersions{
		Helper: "1.2.3",
		Cores:  map[string]string{"xray": "1.8.0", "sing-box": "1.11.0", "mihomo": "1.19.0"},
		Geo:    map[string]string{"geoip": "1.8.0", "geosite": "1.8.0"},
	}
	if err := compareComponentVersions(components, components); err != nil {
		t.Fatalf("matching metadata rejected: %v", err)
	}
	var legacy ComponentVersions
	if err := json.Unmarshal([]byte(`{"helper":"1.2.3","extension":"99.0.0","cores":{"xray":"1.8.0","sing-box":"1.11.0","mihomo":"1.19.0"},"geo":{"geoip":"1.8.0","geosite":"1.8.0"}}`), &legacy); err != nil {
		t.Fatalf("legacy extension component metadata rejected: %v", err)
	}
	if err := compareComponentVersions(legacy, components); err != nil {
		t.Fatalf("legacy extension component must be ignored: %v", err)
	}
	components.Cores["mihomo"] = "1.18.0"
	if err := compareComponentVersions(components, ComponentVersions{
		Helper: "1.2.3",
		Cores:  map[string]string{"xray": "1.8.0", "sing-box": "1.11.0", "mihomo": "1.19.0"},
		Geo:    map[string]string{"geoip": "1.8.0", "geosite": "1.8.0"},
	}); err == nil {
		t.Fatal("mismatched portable component versions accepted")
	}
}

func TestWorkerStartFailureRollsBackFiles(t *testing.T) {
	appDir := t.TempDir()
	archiveDir := t.TempDir()
	helperName := executableName("helper", runtime.GOOS)
	writeTestFile(t, filepath.Join(appDir, helperName), "old helper")
	writeTestFile(t, filepath.Join(archiveDir, helperName), "new helper")

	controller := &testWorkerController{startErr: errors.New("worker failed to restart")}
	result := UpdateResult{
		Components: map[string]ComponentStatus{
			"helper": {Status: "update_available", Current: "1.0.0", Latest: "1.0.1"},
			"cores":  {Status: "up_to_date"},
		},
	}
	code, err := applyRelease(context.Background(), operationOptions{
		GOOS:       runtime.GOOS,
		Controller: controller,
	}, appDir, t.TempDir(), archiveDir, ComponentVersions{Helper: "1.0.0"}, true, ComponentVersions{Helper: "1.0.1"}, &result)
	if err != nil {
		t.Fatal(err)
	}
	if code != exitInstall {
		t.Fatalf("exit code = %d, want install failure (%d)", code, exitInstall)
	}
	content, err := os.ReadFile(filepath.Join(appDir, helperName))
	if err != nil || string(content) != "old helper" {
		t.Fatalf("helper after rollback = %q, err = %v", content, err)
	}
	if controller.startCalls != 2 {
		t.Fatalf("worker start attempts = %d, want failed start plus rollback restart", controller.startCalls)
	}
}

func TestApplyUnpackedExtensionReplacesFiles(t *testing.T) {
	source := t.TempDir()
	target := t.TempDir()
	writeTestFile(t, filepath.Join(source, "manifest.json"), `{"manifest_version":3,"name":"test","version":"2.0.1"}`)
	writeTestFile(t, filepath.Join(source, "background.js"), "new")
	writeTestFile(t, filepath.Join(target, "manifest.json"), `{"manifest_version":3,"name":"test","version":"2.0.0"}`)
	writeTestFile(t, filepath.Join(target, "old.js"), "old")
	if err := applyUnpackedExtension(source, target); err != nil {
		t.Fatal(err)
	}
	if content, err := os.ReadFile(filepath.Join(target, "background.js")); err != nil || string(content) != "new" {
		t.Fatalf("updated extension content = %q, err = %v", content, err)
	}
	if _, err := os.Stat(filepath.Join(target, "old.js")); !os.IsNotExist(err) {
		t.Fatalf("obsolete extension file remains after replacement: %v", err)
	}
}

func TestApplyUnpackedExtensionRejectsInvalidManifest(t *testing.T) {
	source := t.TempDir()
	target := t.TempDir()
	writeTestFile(t, filepath.Join(source, "manifest.json"), `{"manifest_version":3,"name":"test","version":"bad"}`)
	if err := applyUnpackedExtension(source, target); err == nil {
		t.Fatal("invalid extension manifest accepted")
	}
}

func TestPortablePayloadDoesNotRequireOrInspectExtension(t *testing.T) {
	directory := t.TempDir()
	for _, name := range []string{"helper", "xray", "sing-box", "mihomo", "geoip.dat", "geosite.dat", "components.json"} {
		writeTestFile(t, filepath.Join(directory, name), "payload")
	}
	writeTestFile(t, filepath.Join(directory, "extension", "manifest.json"), "not parsed")
	if err := validatePortablePayload(directory, "linux"); err != nil {
		t.Fatalf("portable payload with no updater-owned extension requirement was rejected: %v", err)
	}
}

func writeTestFile(t *testing.T, path, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value), 0644); err != nil {
		t.Fatal(err)
	}
}
