package traycatalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSyncReplacesProfileAndDeduplicatesAcrossProfiles(t *testing.T) {
	dir := t.TempDir()
	server := Server{Key: "exact-1", LooseKey: "same-server", Name: "One", Kind: "link", Raw: "vless://secret@host:443"}
	if err := Sync(dir, Snapshot{ProfileID: "chrome-profile", Browser: "Chrome", Servers: []Server{server}}); err != nil {
		t.Fatal(err)
	}
	server.Key = "exact-2"
	server.Name = "Renamed"
	if err := Sync(dir, Snapshot{ProfileID: "brave-profile", Browser: "Brave", Servers: []Server{server}}); err != nil {
		t.Fatal(err)
	}
	servers, err := Servers(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(servers) != 1 || servers[0].Name != "One" {
		t.Fatalf("deduplicated servers = %+v", servers)
	}

	if err := Sync(dir, Snapshot{ProfileID: "chrome-profile", Browser: "Chrome"}); err != nil {
		t.Fatal(err)
	}
	catalog, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Profiles) != 2 || len(catalog.Profiles[0].Servers) != 0 {
		t.Fatalf("profile replacement did not update full snapshot: %+v", catalog.Profiles)
	}
}

func TestSyncRejectsInvalidServerAndKeepsExistingSnapshot(t *testing.T) {
	dir := t.TempDir()
	valid := Server{LooseKey: "lk", Name: "Valid", Kind: "link", Raw: "vless://id@host:443"}
	if err := Sync(dir, Snapshot{ProfileID: "p", Servers: []Server{valid}}); err != nil {
		t.Fatal(err)
	}
	if err := Sync(dir, Snapshot{ProfileID: "p", Servers: []Server{{LooseKey: "bad", Name: "Bad", Kind: "link"}}}); err == nil {
		t.Fatal("Sync accepted a link server without raw link")
	}
	catalog, err := Load(dir)
	if err != nil || len(catalog.Profiles) != 1 || len(catalog.Profiles[0].Servers) != 1 {
		t.Fatalf("invalid update changed snapshot: %+v, err=%v", catalog, err)
	}
}

func TestCatalogStateUsesPrivateAtomicFile(t *testing.T) {
	dir := t.TempDir()
	if err := Sync(dir, Snapshot{ProfileID: "p"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, fileName)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("catalog permissions = %o", info.Mode().Perm())
	}
	var decoded Catalog
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(contents, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Profiles) != 1 {
		t.Fatalf("profiles = %d, want 1", len(decoded.Profiles))
	}
}
