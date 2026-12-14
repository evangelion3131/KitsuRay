package sysproxy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveAndLoadState(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sysproxy-state.json")
	original, _ := json.Marshal(State{Enabled: false, Platform: "test"})
	want := State{Enabled: true, Host: "127.0.0.1", Port: 32145, Platform: "test", Original: original}
	if err := saveState(path, want); err != nil {
		t.Fatalf("saveState: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("state permissions = %o, want no group/other access", info.Mode().Perm())
	}
	got, err := loadState(path)
	if err != nil {
		t.Fatalf("loadState: %v", err)
	}
	var gotOriginal, wantOriginal State
	if err := json.Unmarshal(got.Original, &gotOriginal); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(want.Original, &wantOriginal); err != nil {
		t.Fatal(err)
	}
	if got.Enabled != want.Enabled || got.Host != want.Host || got.Port != want.Port ||
		got.Platform != want.Platform || gotOriginal.Enabled != wantOriginal.Enabled || gotOriginal.Platform != wantOriginal.Platform {
		t.Fatalf("loaded state = %+v, want %+v", got, want)
	}
}

func TestLoadInvalidState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte("{not-json"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadState(path); err == nil {
		t.Fatal("loadState accepted invalid JSON")
	}
}

func TestDefaultBypassIncludesLoopbackAndLocalNetworks(t *testing.T) {
	bypass := DefaultBypass()
	want := map[string]bool{
		"localhost": true, "127.0.0.0/8": true, "::1": true,
		"10.0.0.0/8": true, "172.16.0.0/12": true, "192.168.0.0/16": true,
	}
	for _, value := range bypass {
		delete(want, value)
	}
	if len(want) != 0 {
		t.Fatalf("missing default bypass entries: %+v", want)
	}
}
