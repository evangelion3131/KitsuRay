//go:build windows

package sysproxy

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"syscall"
)

type windowsOriginal struct {
	Enable   string `json:"enable"`
	Server   string `json:"server"`
	Override string `json:"override"`
}

type windowsManager struct {
	statePath string
	original  windowsOriginal
}

func newPlatformManager(dataDir string) (Manager, error) {
	manager := &windowsManager{statePath: filepath.Join(dataDir, "sysproxy-state.json")}
	if state, err := loadState(manager.statePath); err == nil {
		_ = json.Unmarshal(state.Original, &manager.original)
	}
	return manager, nil
}

const internetSettingsKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings`

func (m *windowsManager) query(name string) (string, error) {
	output, err := runCommand(context.Background(), "reg.exe", "query", internetSettingsKey, "/v", name)
	if err != nil {
		if strings.Contains(strings.ToLower(output), "unable to find") {
			return "", nil
		}
		return "", err
	}
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 3 && strings.EqualFold(fields[0], name) {
			return strings.Join(fields[2:], " "), nil
		}
	}
	return "", nil
}

func (m *windowsManager) capture() error {
	var err error
	m.original.Enable, err = m.query("ProxyEnable")
	if err != nil {
		return err
	}
	m.original.Server, err = m.query("ProxyServer")
	if err != nil {
		return err
	}
	m.original.Override, err = m.query("ProxyOverride")
	return err
}

func (m *windowsManager) set(name, kind, value string) error {
	_, err := runCommand(context.Background(), "reg.exe", "add", internetSettingsKey, "/v", name, "/t", kind, "/d", value, "/f")
	return err
}

func refreshInternetSettings() error {
	wininet := syscall.NewLazyDLL("wininet.dll")
	settingsChanged := wininet.NewProc("InternetSetOptionW")
	const internetOptionSettingsChanged = 39
	const internetOptionRefresh = 37
	for _, option := range []uintptr{internetOptionSettingsChanged, internetOptionRefresh} {
		r1, _, callErr := settingsChanged.Call(0, option, 0, 0)
		if r1 == 0 {
			return fmt.Errorf("InternetSetOption option %d failed: %w", option, callErr)
		}
	}
	return nil
}

func (m *windowsManager) Enable(host string, port int) error {
	if err := m.capture(); err != nil {
		return fmt.Errorf("capture Windows proxy settings: %w", err)
	}
	overrides := strings.Join(DefaultBypass(), ";")
	if err := m.set("ProxyEnable", "REG_DWORD", "1"); err != nil {
		return err
	}
	if err := m.set("ProxyServer", "REG_SZ", fmt.Sprintf("socks=%s:%d", host, port)); err != nil {
		_ = m.Disable()
		return err
	}
	if err := m.set("ProxyOverride", "REG_SZ", overrides); err != nil {
		_ = m.Disable()
		return err
	}
	if err := refreshInternetSettings(); err != nil {
		_ = m.Disable()
		return err
	}
	return nil
}

func (m *windowsManager) Disable() error {
	if m.original.Enable == "" && m.original.Server == "" && m.original.Override == "" {
		if state, err := loadState(m.statePath); err == nil {
			_ = json.Unmarshal(state.Original, &m.original)
		}
	}
	enable := "0"
	if m.original.Enable != "" {
		enable = m.original.Enable
		fields := strings.Fields(m.original.Enable)
		if len(fields) > 0 {
			enable = fields[len(fields)-1]
		}
	}
	if err := m.set("ProxyEnable", "REG_DWORD", enable); err != nil {
		return err
	}
	if m.original.Server != "" {
		if err := m.set("ProxyServer", "REG_SZ", m.original.Server); err != nil {
			return err
		}
	} else {
		_, _ = runCommand(context.Background(), "reg.exe", "delete", internetSettingsKey, "/v", "ProxyServer", "/f")
	}
	if m.original.Override != "" {
		if err := m.set("ProxyOverride", "REG_SZ", m.original.Override); err != nil {
			return err
		}
	} else {
		_, _ = runCommand(context.Background(), "reg.exe", "delete", internetSettingsKey, "/v", "ProxyOverride", "/f")
	}
	return refreshInternetSettings()
}

func (m *windowsManager) Status() (State, error) {
	if m.original.Enable == "" && m.original.Server == "" && m.original.Override == "" {
		if err := m.capture(); err != nil {
			return State{}, fmt.Errorf("capture Windows proxy settings: %w", err)
		}
	}
	value, err := m.query("ProxyEnable")
	if err != nil {
		return State{}, err
	}
	enabled := strings.Contains(strings.ToLower(value), "0x1") || strings.TrimSpace(value) == "1"
	state := State{Enabled: enabled, Platform: "windows"}
	if original, err := json.Marshal(m.original); err == nil {
		state.Original = original
	}
	return state, nil
}
