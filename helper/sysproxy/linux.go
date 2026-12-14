//go:build linux

package sysproxy

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type linuxManager struct {
	backend   string
	statePath string
	original  linuxOriginal
}

type linuxOriginal struct {
	Mode        string   `json:"mode"`
	HttpHost    string   `json:"httpHost"`
	HttpPort    int      `json:"httpPort"`
	HttpsHost   string   `json:"httpsHost"`
	HttpsPort   int      `json:"httpsPort"`
	SocksHost   string   `json:"socksHost"`
	SocksPort   int      `json:"socksPort"`
	IgnoreHosts []string `json:"ignoreHosts"`
	ProxyType   string   `json:"proxyType,omitempty"`
	HttpProxy   string   `json:"httpProxy,omitempty"`
	HttpsProxy  string   `json:"httpsProxy,omitempty"`
	SocksProxy  string   `json:"socksProxy,omitempty"`
}

func newPlatformManager(dataDir string) (Manager, error) {
	statePath := filepath.Join(dataDir, "sysproxy-state.json")
	manager := &linuxManager{statePath: statePath}
	if state, err := loadState(statePath); err == nil && len(state.Original) > 0 {
		_ = json.Unmarshal(state.Original, &manager.original)
	}

	gsettingsPath, gsettingsErr := exec.LookPath("gsettings")
	if gsettingsErr == nil && gsettingsPath != "" {
		manager.backend = "gnome"
		return manager, nil
	}
	for _, name := range []string{"kwriteconfig6", "kwriteconfig5"} {
		if path, err := exec.LookPath(name); err == nil && path != "" {
			manager.backend = "kde"
			return manager, nil
		}
	}
	desktop := strings.ToLower(os.Getenv("XDG_CURRENT_DESKTOP") + " " + os.Getenv("DESKTOP_SESSION"))
	if strings.Contains(desktop, "gnome") || strings.Contains(desktop, "ubuntu") {
		return nil, fmt.Errorf("GNOME detected, but gsettings is unavailable")
	}
	if strings.Contains(desktop, "kde") || strings.Contains(desktop, "plasma") {
		return nil, fmt.Errorf("KDE detected, but kwriteconfig5/6 is unavailable")
	}
	return nil, fmt.Errorf("could not detect GNOME or KDE desktop environment")
}

func formatIgnoreHosts() string {
	quoted := make([]string, 0, len(DefaultBypass()))
	for _, host := range DefaultBypass() {
		quoted = append(quoted, fmt.Sprintf("'%s'", host))
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

func (m *linuxManager) captureGNOME() error {
	read := func(schema, key string) (string, error) {
		output, err := runCommand(context.Background(), "gsettings", "get", schema, key)
		if err != nil {
			return "", err
		}
		return strings.Trim(strings.TrimSpace(output), "'\""), nil
	}
	var err error
	if m.original.Mode, err = read("org.gnome.system.proxy", "mode"); err != nil {
		return err
	}
	if m.original.HttpHost, err = read("org.gnome.system.proxy.http", "host"); err != nil {
		return err
	}
	if port, err := read("org.gnome.system.proxy.http", "port"); err != nil {
		return err
	} else {
		_, _ = fmt.Sscanf(port, "%d", &m.original.HttpPort)
	}
	if m.original.HttpsHost, err = read("org.gnome.system.proxy.https", "host"); err != nil {
		return err
	}
	if port, err := read("org.gnome.system.proxy.https", "port"); err != nil {
		return err
	} else {
		_, _ = fmt.Sscanf(port, "%d", &m.original.HttpsPort)
	}
	if m.original.SocksHost, err = read("org.gnome.system.proxy.socks", "host"); err != nil {
		return err
	}
	if port, err := read("org.gnome.system.proxy.socks", "port"); err != nil {
		return err
	} else {
		_, _ = fmt.Sscanf(port, "%d", &m.original.SocksPort)
	}
	if output, err := runCommand(context.Background(), "gsettings", "get", "org.gnome.system.proxy", "ignore-hosts"); err == nil {
		m.original.IgnoreHosts = parseGSettingsStringList(output)
	}
	return nil
}

func parseGSettingsStringList(output string) []string {
	output = strings.TrimSpace(output)
	output = strings.TrimPrefix(output, "[")
	output = strings.TrimSuffix(output, "]")
	var values []string
	for _, item := range strings.Split(output, ",") {
		item = strings.TrimSpace(item)
		item = strings.Trim(item, "'\"")
		if item != "" {
			values = append(values, item)
		}
	}
	return values
}

func (m *linuxManager) Enable(host string, port int) error {
	if m.backend == "gnome" {
		if err := m.captureGNOME(); err != nil {
			return fmt.Errorf("capture GNOME proxy settings: %w", err)
		}
		commands := [][3]string{
			{"org.gnome.system.proxy", "mode", "manual"},
			{"org.gnome.system.proxy.http", "host", host},
			{"org.gnome.system.proxy.http", "port", fmt.Sprintf("%d", port)},
			{"org.gnome.system.proxy.https", "host", host},
			{"org.gnome.system.proxy.https", "port", fmt.Sprintf("%d", port)},
			{"org.gnome.system.proxy.socks", "host", host},
			{"org.gnome.system.proxy.socks", "port", fmt.Sprintf("%d", port)},
			{"org.gnome.system.proxy", "ignore-hosts", formatIgnoreHosts()},
		}
		for _, command := range commands {
			schema, key, value := command[0], command[1], command[2]
			var arg string
			if key == "port" {
				arg = value
			} else if key == "ignore-hosts" {
				arg = value
			} else {
				arg = fmt.Sprintf("'%s'", value)
			}
			if _, err := runCommand(context.Background(), "gsettings", "set", schema, key, arg); err != nil {
				_ = m.Disable()
				return fmt.Errorf("GNOME set proxy %s.%s: %w", schema, key, err)
			}
		}
		return nil
	}
	if err := m.captureKDE(); err != nil {
		return err
	}
	for _, name := range []string{"kwriteconfig6", "kwriteconfig5"} {
		if _, err := runCommand(context.Background(), name, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", "ProxyType", "1"); err == nil {
			pairs := [][2]string{
				{"httpProxy", fmt.Sprintf("http://%s:%d", host, port)},
				{"httpsProxy", fmt.Sprintf("http://%s:%d", host, port)},
				{"socksProxy", fmt.Sprintf("socks://%s:%d", host, port)},
			}
			for _, pair := range pairs {
				if _, err := runCommand(context.Background(), name, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", pair[0], pair[1]); err != nil {
					_ = m.Disable()
					return fmt.Errorf("KDE set proxy %s: %w", pair[0], err)
				}
			}
			return nil
		}
	}
	return fmt.Errorf("KDE proxy command failed")
}

func (m *linuxManager) captureKDE() error {
	read := func(key string) (string, error) {
		for _, name := range []string{"kreadconfig6", "kreadconfig5"} {
			output, err := runCommand(context.Background(), name, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", key)
			if err == nil {
				return strings.TrimSpace(output), nil
			}
		}
		return "", fmt.Errorf("read KDE proxy setting %s", key)
	}
	var err error
	m.original.ProxyType, err = read("ProxyType")
	if err != nil {
		return err
	}
	m.original.HttpProxy, _ = read("httpProxy")
	m.original.HttpsProxy, _ = read("httpsProxy")
	m.original.SocksProxy, _ = read("socksProxy")
	return nil
}

func (m *linuxManager) Disable() error {
	if m.backend == "gnome" {
		original := m.original
		if original.Mode == "" {
			if state, err := loadState(m.statePath); err == nil {
				_ = json.Unmarshal(state.Original, &original)
			}
		}
		if original.Mode == "" {
			original.Mode = "none"
		}
		if _, err := runCommand(context.Background(), "gsettings", "set", "org.gnome.system.proxy", "mode", fmt.Sprintf("'%s'", original.Mode)); err != nil {
			return fmt.Errorf("restore GNOME proxy mode: %w", err)
		}
		quoted := make([]string, 0, len(original.IgnoreHosts))
		for _, host := range original.IgnoreHosts {
			quoted = append(quoted, fmt.Sprintf("'%s'", host))
		}
		ignore := "[" + strings.Join(quoted, ", ") + "]"
		if _, err := runCommand(context.Background(), "gsettings", "set", "org.gnome.system.proxy", "ignore-hosts", ignore); err != nil {
			return fmt.Errorf("restore GNOME proxy ignore hosts: %w", err)
		}
		restores := [][3]string{
			{"org.gnome.system.proxy.http", "host", fmt.Sprintf("'%s'", original.HttpHost)},
			{"org.gnome.system.proxy.http", "port", fmt.Sprintf("%d", original.HttpPort)},
			{"org.gnome.system.proxy.https", "host", fmt.Sprintf("'%s'", original.HttpsHost)},
			{"org.gnome.system.proxy.https", "port", fmt.Sprintf("%d", original.HttpsPort)},
			{"org.gnome.system.proxy.socks", "host", fmt.Sprintf("'%s'", original.SocksHost)},
			{"org.gnome.system.proxy.socks", "port", fmt.Sprintf("%d", original.SocksPort)},
		}
		for _, restore := range restores {
			if _, err := runCommand(context.Background(), "gsettings", "set", restore[0], restore[1], restore[2]); err != nil {
				return fmt.Errorf("restore GNOME proxy %s.%s: %w", restore[0], restore[1], err)
			}
		}
		return nil
	}
	original := m.original
	if state, err := loadState(m.statePath); err == nil {
		_ = json.Unmarshal(state.Original, &original)
	}
	for _, name := range []string{"kwriteconfig6", "kwriteconfig5"} {
		if _, err := runCommand(context.Background(), name, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", "ProxyType", firstNonEmpty(original.ProxyType, "0")); err == nil {
			for _, pair := range [][2]string{{"httpProxy", original.HttpProxy}, {"httpsProxy", original.HttpsProxy}, {"socksProxy", original.SocksProxy}} {
				_, _ = runCommand(context.Background(), name, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", pair[0], pair[1])
			}
			return nil
		}
	}
	return fmt.Errorf("restore KDE proxy failed")
}

func firstNonEmpty(value, fallback string) string {
	if strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}

func (m *linuxManager) Status() (State, error) {
	if m.backend == "gnome" {
		if m.original.Mode == "" {
			if err := m.captureGNOME(); err != nil {
				return State{}, fmt.Errorf("capture GNOME proxy settings: %w", err)
			}
		}
		output, err := runCommand(context.Background(), "gsettings", "get", "org.gnome.system.proxy", "mode")
		if err != nil {
			return State{}, err
		}
		state := State{Enabled: strings.Trim(strings.TrimSpace(output), "'\"") == "manual", Platform: "linux-gnome"}
		if original, err := json.Marshal(m.original); err == nil {
			state.Original = original
		}
		return state, nil
	}
	if m.original.ProxyType == "" {
		if err := m.captureKDE(); err != nil {
			return State{}, err
		}
	}
	output, err := runCommand(context.Background(), "kreadconfig6", "--file", "kioslaverc", "--group", "Proxy Settings", "--key", "ProxyType")
	if err != nil {
		output, err = runCommand(context.Background(), "kreadconfig5", "--file", "kioslaverc", "--group", "Proxy Settings", "--key", "ProxyType")
	}
	if err != nil {
		return State{}, err
	}
	state := State{Enabled: strings.TrimSpace(output) == "1", Platform: "linux-kde"}
	if original, err := json.Marshal(m.original); err == nil {
		state.Original = original
	}
	return state, nil
}
