package traycatalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

const fileName = "tray-catalog.json"

type Snapshot struct {
	ProfileID string   `json:"profileId"`
	Browser   string   `json:"browser"`
	UpdatedAt int64    `json:"updatedAt"`
	Servers   []Server `json:"servers"`
}

type Server struct {
	Key                 string          `json:"key"`
	LooseKey            string          `json:"looseKey"`
	Source              string          `json:"source,omitempty"`
	Name                string          `json:"name"`
	Kind                string          `json:"kind"`
	Raw                 string          `json:"raw,omitempty"`
	Config              json.RawMessage `json:"config,omitempty"`
	Core                string          `json:"core"`
	Metadata            json.RawMessage `json:"metadata,omitempty"`
	SpeedTestMB         int             `json:"speedTestMB,omitempty"`
	SpeedTimeoutSeconds int             `json:"speedTimeoutSeconds,omitempty"`
	SpeedTestWorkers    int             `json:"speedTestWorkers,omitempty"`
}

type Catalog struct {
	Profiles []Snapshot `json:"profiles"`
}

func Sync(dataDir string, snapshot Snapshot) error {
	if snapshot.ProfileID == "" {
		return fmt.Errorf("profileId is required")
	}
	if dataDir == "" {
		return fmt.Errorf("catalog data directory is empty")
	}
	if snapshot.UpdatedAt == 0 {
		snapshot.UpdatedAt = time.Now().UnixMilli()
	}
	for _, server := range snapshot.Servers {
		if server.LooseKey == "" || server.Name == "" {
			return fmt.Errorf("catalog server is missing identity or name")
		}
		if server.Kind != "link" && server.Kind != "config" {
			return fmt.Errorf("unsupported server kind %q", server.Kind)
		}
		if server.Kind == "link" && server.Raw == "" {
			return fmt.Errorf("server %q has no raw link", server.Name)
		}
		if server.Kind == "config" && len(server.Config) == 0 {
			return fmt.Errorf("server %q has no Xray config", server.Name)
		}
	}
	catalog, err := Load(dataDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	profiles := make([]Snapshot, 0, len(catalog.Profiles)+1)
	replaced := false
	for _, current := range catalog.Profiles {
		if current.ProfileID == snapshot.ProfileID {
			profiles = append(profiles, snapshot)
			replaced = true
		} else {
			profiles = append(profiles, current)
		}
	}
	if !replaced {
		profiles = append(profiles, snapshot)
	}
	return save(dataDir, Catalog{Profiles: profiles})
}

func Load(dataDir string) (Catalog, error) {
	contents, err := os.ReadFile(filepath.Join(dataDir, fileName))
	if err != nil {
		return Catalog{}, err
	}
	var catalog Catalog
	if err := json.Unmarshal(contents, &catalog); err != nil {
		return Catalog{}, fmt.Errorf("decode tray catalog: %w", err)
	}
	return catalog, nil
}

func Servers(dataDir string) ([]Server, error) {
	catalog, err := Load(dataDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []Server{}, nil
		}
		return nil, err
	}
	unique := make(map[string]Server)
	for _, profile := range catalog.Profiles {
		for _, server := range profile.Servers {
			if _, exists := unique[server.LooseKey]; !exists {
				unique[server.LooseKey] = server
			}
		}
	}
	keys := make([]string, 0, len(unique))
	for key := range unique {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]Server, 0, len(keys))
	for _, key := range keys {
		result = append(result, unique[key])
	}
	return result, nil
}

func save(dataDir string, catalog Catalog) error {
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return fmt.Errorf("create catalog directory: %w", err)
	}
	contents, err := json.MarshalIndent(catalog, "", "  ")
	if err != nil {
		return fmt.Errorf("encode tray catalog: %w", err)
	}
	contents = append(contents, '\n')
	file, err := os.CreateTemp(dataDir, ".tray-catalog-*")
	if err != nil {
		return fmt.Errorf("create catalog snapshot: %w", err)
	}
	tmp := file.Name()
	defer os.Remove(tmp)
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return err
	}
	if _, err := file.Write(contents); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dataDir, fileName)); err != nil {
		return fmt.Errorf("activate tray catalog: %w", err)
	}
	return nil
}
