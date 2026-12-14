package sysproxy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type ownerTestPlatform struct {
	disableCalls int
	enableHost   string
	enablePort   int
}

func (p *ownerTestPlatform) Enable(host string, port int) error {
	p.enableHost, p.enablePort = host, port
	return nil
}
func (p *ownerTestPlatform) Disable() error {
	p.disableCalls++
	return nil
}
func (p *ownerTestPlatform) Status() (State, error) {
	return State{Enabled: true, Platform: "test"}, nil
}

func TestDisableProtectsProxyOwnedByAnotherLiveProcess(t *testing.T) {
	ownerPID := os.Getppid()
	if ownerPID <= 0 || !processAlive(ownerPID) {
		t.Skip("parent process cannot be used as a live owner in this environment")
	}

	path := filepath.Join(t.TempDir(), "sysproxy-state.json")
	original, _ := json.Marshal(State{Platform: "test"})
	if err := saveState(path, State{Enabled: true, OwnerPID: ownerPID, Original: original}); err != nil {
		t.Fatal(err)
	}
	platform := &ownerTestPlatform{}
	manager := &manager{platform: platform, path: path}
	if err := manager.Disable(); err == nil {
		t.Fatal("Disable restored a proxy owned by another live process")
	}
	if platform.disableCalls != 0 {
		t.Fatalf("platform Disable called %d times, want 0", platform.disableCalls)
	}
	if err := manager.disableLocked(true); err != nil {
		t.Fatalf("forced shutdown restore: %v", err)
	}
	if platform.disableCalls != 1 {
		t.Fatalf("forced shutdown platform Disable calls = %d, want 1", platform.disableCalls)
	}
}

func TestSharedEnableReplacesLiveOwnerAndKeepsOriginalSettings(t *testing.T) {
	ownerPID := os.Getppid()
	if ownerPID <= 0 || !processAlive(ownerPID) {
		t.Skip("parent process cannot be used as a live owner in this environment")
	}
	path := filepath.Join(t.TempDir(), "sysproxy-state.json")
	original, _ := json.Marshal(State{Platform: "test", Host: "original"})
	previous := State{
		Enabled: true, OwnerPID: ownerPID, Host: "127.0.0.1", Port: 1080,
		Platform: "test", Original: original,
	}
	if err := saveState(path, previous); err != nil {
		t.Fatal(err)
	}
	platform := &ownerTestPlatform{}
	manager := &manager{platform: platform, path: path}
	if err := manager.enableLocked("127.0.0.1", 2080, true); err != nil {
		t.Fatalf("shared enable: %v", err)
	}
	got, err := loadState(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Host != "127.0.0.1" || got.Port != 2080 || got.OwnerPID != os.Getpid() {
		t.Fatalf("shared proxy state = %+v", got)
	}
	var gotOriginal State
	if err := json.Unmarshal(got.Original, &gotOriginal); err != nil {
		t.Fatal(err)
	}
	if gotOriginal.Platform != "test" || gotOriginal.Host != "original" {
		t.Fatalf("shared enable replaced original proxy settings: %+v", gotOriginal)
	}
	if platform.enableHost != "127.0.0.1" || platform.enablePort != 2080 || platform.disableCalls != 0 {
		t.Fatalf("platform calls = enable %s:%d, disable %d", platform.enableHost, platform.enablePort, platform.disableCalls)
	}
}
