package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type ComponentVersions struct {
	Helper    string            `json:"helper"`
	Cores     map[string]string `json:"cores"`
	Geo       map[string]string `json:"geo"`
	Extension string            `json:"extension,omitempty"`
}

type ReleaseManifest struct {
	Version    string            `json:"version"`
	Components ComponentVersions `json:"components"`
}

type UpdaterConfig struct {
	ExtensionDir string `json:"extension_dir,omitempty"`
}

type ComponentStatus struct {
	Status  string            `json:"status"`
	Current string            `json:"current,omitempty"`
	Latest  string            `json:"latest,omitempty"`
	Details map[string]string `json:"details,omitempty"`
	Error   string            `json:"error,omitempty"`
}

type UpdateResult struct {
	Current                 ComponentVersions          `json:"current"`
	Latest                  ComponentVersions          `json:"latest"`
	UpdateAvailable         bool                       `json:"update_available"`
	ReleaseSource           string                     `json:"release_source,omitempty"`
	ExtensionReloadRequired bool                       `json:"extension_reload_required,omitempty"`
	ReleaseNotes            string                     `json:"-"`
	Components              map[string]ComponentStatus `json:"components"`
	Error                   string                     `json:"error,omitempty"`
}

func readComponents(directory string) (ComponentVersions, bool, error) {
	data, err := os.ReadFile(filepath.Join(directory, "components.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return ComponentVersions{}, false, nil
		}
		return ComponentVersions{}, false, fmt.Errorf("read components.json: %w", err)
	}
	var versions ComponentVersions
	if err := json.Unmarshal(data, &versions); err != nil {
		return ComponentVersions{}, false, fmt.Errorf("decode components.json: %w", err)
	}
	return versions, true, nil
}

func writeJSONAtomic(directory, name string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", name, err)
	}
	file, err := os.CreateTemp(directory, "."+name+"-*")
	if err != nil {
		return fmt.Errorf("create temporary %s: %w", name, err)
	}
	tempPath := file.Name()
	defer os.Remove(tempPath)
	if _, err := file.Write(append(data, '\n')); err != nil {
		file.Close()
		return fmt.Errorf("write %s: %w", name, err)
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return fmt.Errorf("sync %s: %w", name, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close %s: %w", name, err)
	}
	if err := replaceFile(tempPath, filepath.Join(directory, name)); err != nil {
		return fmt.Errorf("activate %s: %w", name, err)
	}
	return nil
}

func loadUpdaterConfig(dataDir string) (UpdaterConfig, error) {
	var config UpdaterConfig
	if dataDir == "" {
		configDir, err := os.UserConfigDir()
		if err != nil {
			return config, fmt.Errorf("resolve user config directory: %w", err)
		}
		dataDir = filepath.Join(configDir, "vless-eevee")
	}
	data, err := os.ReadFile(filepath.Join(dataDir, "updater.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return config, nil
		}
		return config, fmt.Errorf("read updater.json: %w", err)
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return config, fmt.Errorf("decode updater.json: %w", err)
	}
	return config, nil
}

func replacementTarget(extensionDir, explicitExtensionDir string, config UpdaterConfig) string {
	if explicitExtensionDir != "" {
		return explicitExtensionDir
	}
	if config.ExtensionDir != "" {
		return config.ExtensionDir
	}
	return extensionDir
}
