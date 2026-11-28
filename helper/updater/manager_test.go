package main

import (
	"context"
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
		Helper: "1.2.3", Extension: "1.2.3",
		Cores: map[string]string{"xray": "1.8.0", "sing-box": "1.11.0", "mihomo": "1.19.0"},
		Geo:   map[string]string{"geoip": "1.8.0", "geosite": "1.8.0"},
	}
	if err := compareComponentVersions(components, components); err != nil {
		t.Fatalf("matching metadata rejected: %v", err)
	}
	components.Extension = ""
	if err := compareComponentVersions(components, ComponentVersions{
		Helper: "1.2.3", Extension: "1.2.3",
		Cores: map[string]string{"xray": "1.8.0", "sing-box": "1.11.0", "mihomo": "1.19.0"},
		Geo:   map[string]string{"geoip": "1.8.0", "geosite": "1.8.0"},
	}); err != nil {
		t.Fatalf("extension version should be read separately from its manifest: %v", err)
	}
	components.Cores["mihomo"] = "1.18.0"
	if err := compareComponentVersions(components, ComponentVersions{
		Helper: "1.2.3", Extension: "1.2.3",
		Cores: map[string]string{"xray": "1.8.0", "sing-box": "1.11.0", "mihomo": "1.19.0"},
		Geo:   map[string]string{"geoip": "1.8.0", "geosite": "1.8.0"},
	}); err == nil {
		t.Fatal("mismatched portable component versions accepted")
	}
}

func TestWorkerPermissionFailureDoesNotBlockExtensionUpdate(t *testing.T) {
	appDir := t.TempDir()
	extensionDir := t.TempDir()
	archiveDir := t.TempDir()
	writeTestFile(t, filepath.Join(extensionDir, "manifest.json"), `{"version":"1.0.0"}`)
	writeTestFile(t, filepath.Join(extensionDir, "background.js"), "old")
	writeTestFile(t, filepath.Join(extensionDir, "removed-from-release.js"), "stale")
	writeTestFile(t, filepath.Join(archiveDir, "extension", "manifest.json"), `{"version":"1.0.1"}`)
	writeTestFile(t, filepath.Join(archiveDir, "extension", "background.js"), "new")

	controller := &testWorkerController{stopErr: errPermissionDenied}
	result := UpdateResult{
		Current: ComponentVersions{Extension: "1.0.0"},
		Components: map[string]ComponentStatus{
			"helper":    {Status: "update_available", Current: "1.0.0", Latest: "1.0.1"},
			"cores":     {Status: "up_to_date"},
			"extension": {Status: "update_available", Current: "1.0.0", Latest: "1.0.1"},
		},
	}
	latest := ComponentVersions{Helper: "1.0.1", Extension: "1.0.1"}
	code, err := applyRelease(context.Background(), operationOptions{
		GOOS:       runtime.GOOS,
		Controller: controller,
	}, appDir, t.TempDir(), extensionDir, archiveDir, ComponentVersions{Helper: "1.0.0"}, true, latest, &result)
	if err != nil {
		t.Fatal(err)
	}
	if code != exitPermission {
		t.Fatalf("exit code = %d, want permission failure (%d)", code, exitPermission)
	}
	if result.Components["helper"].Status != "permission_denied" {
		t.Fatalf("helper status = %q", result.Components["helper"].Status)
	}
	if result.Components["extension"].Status != "updated" || !result.ExtensionReloadRequired {
		t.Fatalf("extension update was not applied: %+v", result.Components["extension"])
	}
	content, err := os.ReadFile(filepath.Join(extensionDir, "background.js"))
	if err != nil || string(content) != "new" {
		t.Fatalf("extension file = %q, err = %v", content, err)
	}
	if _, err := os.Stat(filepath.Join(extensionDir, "removed-from-release.js")); !os.IsNotExist(err) {
		t.Fatalf("stale extension file remains after update: %v", err)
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
			"helper":    {Status: "update_available", Current: "1.0.0", Latest: "1.0.1"},
			"cores":     {Status: "up_to_date"},
			"extension": {Status: "extension_dir_not_set"},
		},
	}
	code, err := applyRelease(context.Background(), operationOptions{
		GOOS:       runtime.GOOS,
		Controller: controller,
	}, appDir, t.TempDir(), "", archiveDir, ComponentVersions{Helper: "1.0.0"}, true, ComponentVersions{Helper: "1.0.1"}, &result)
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

func writeTestFile(t *testing.T, path, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value), 0644); err != nil {
		t.Fatal(err)
	}
}
