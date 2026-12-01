package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type ComponentVersions struct {
	Helper string            `json:"helper"`
	Cores  map[string]string `json:"cores"`
	Geo    map[string]string `json:"geo"`
}

type ReleaseManifest struct {
	Version    string            `json:"version"`
	Components ComponentVersions `json:"components"`
}

type UpdaterConfig struct {
	UseUnpackedExtension bool   `json:"use_unpacked_extension"`
	UnpackedExtensionDir string `json:"unpacked_extension_dir,omitempty"`
}

type ComponentStatus struct {
	Status  string            `json:"status"`
	Current string            `json:"current,omitempty"`
	Latest  string            `json:"latest,omitempty"`
	Details map[string]string `json:"details,omitempty"`
	Error   string            `json:"error,omitempty"`
}

type UpdateResult struct {
	Current         ComponentVersions          `json:"current"`
	Latest          ComponentVersions          `json:"latest"`
	UpdateAvailable bool                       `json:"update_available"`
	ReleaseSource   string                     `json:"release_source,omitempty"`
	ReleaseNotes    string                     `json:"-"`
	Components      map[string]ComponentStatus `json:"components"`
	Error           string                     `json:"error,omitempty"`
}

func defaultAppConfigDir() (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config directory: %w", err)
	}
	directory := filepath.Join(configDir, "kitsuray")
	legacyDirectory := filepath.Join(configDir, "vless-eevee")
	if _, err := os.Stat(directory); os.IsNotExist(err) {
		if _, legacyErr := os.Stat(legacyDirectory); legacyErr == nil {
			if err := os.Rename(legacyDirectory, directory); err != nil {
				return "", fmt.Errorf("migrate updater config directory: %w", err)
			}
		} else if !os.IsNotExist(legacyErr) {
			return "", fmt.Errorf("inspect legacy updater config directory: %w", legacyErr)
		}
	} else if err != nil {
		return "", fmt.Errorf("inspect updater config directory: %w", err)
	}
	return directory, nil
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
		var err error
		dataDir, err = defaultAppConfigDir()
		if err != nil {
			return config, err
		}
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

func saveUpdaterConfig(dataDir string, config UpdaterConfig) error {
	if dataDir == "" {
		var err error
		dataDir, err = defaultAppConfigDir()
		if err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	temp, err := os.CreateTemp(dataDir, ".updater.json-*")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, filepath.Join(dataDir, "updater.json"))
}
