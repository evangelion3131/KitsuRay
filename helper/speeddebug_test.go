package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSpeedDebugLoggingWritesUserConfigLog(t *testing.T) {
	configRoot := t.TempDir()
	switch runtime.GOOS {
	case "windows":
		t.Setenv("APPDATA", configRoot)
	case "darwin":
		t.Setenv("HOME", configRoot)
	default:
		t.Setenv("XDG_CONFIG_HOME", configRoot)
	}
	t.Setenv("KITSURAY_DEBUG", "1")

	speedDebug.Lock()
	previousLogger, previousFile := speedDebug.logger, speedDebug.file
	speedDebug.logger, speedDebug.file = nil, nil
	speedDebug.Unlock()
	t.Cleanup(func() {
		speedDebug.Lock()
		testFile := speedDebug.file
		speedDebug.logger, speedDebug.file = previousLogger, previousFile
		speedDebug.Unlock()
		if testFile != nil && testFile != previousFile {
			_ = testFile.Close()
		}
	})

	initSpeedDebugLogging()
	debugSpeedf("test event port=%d", 23456)
	configDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(configDir, appDirectoryName, "helper-debug.log")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "test event port=23456") {
		t.Fatalf("debug log %s does not contain test event: %s", path, data)
	}
}
