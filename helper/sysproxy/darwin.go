//go:build darwin

package sysproxy

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

type macProxySetting struct {
	Enabled bool
	Server  string
	Port    int
	Auth    bool
}

type macOriginalService struct {
	Service string          `json:"service"`
	Web     macProxySetting `json:"web"`
	Secure  macProxySetting `json:"secure"`
	Socks   macProxySetting `json:"socks"`
}

type macOriginal struct {
	Services []macOriginalService `json:"services"`
}

type darwinManager struct {
	statePath string
	original  macOriginal
}

func newPlatformManager(dataDir string) (Manager, error) {
	manager := &darwinManager{statePath: filepath.Join(dataDir, "sysproxy-state.json")}
	if state, err := loadState(manager.statePath); err == nil {
		_ = json.Unmarshal(state.Original, &manager.original)
	}
	return manager, nil
}

func (m *darwinManager) activeServices() ([]string, error) {
	output, err := runCommand(context.Background(), "networksetup", "-listallnetworkservices")
	if err != nil {
		return nil, err
	}
	lines := strings.Split(output, "\n")
	var services []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "*") || strings.HasPrefix(line, "An asterisk") {
			continue
		}
		services = append(services, line)
	}
	if len(services) == 0 {
		return nil, fmt.Errorf("no active network services found")
	}
	return services, nil
}

func parseMacSetting(output string) macProxySetting {
	setting := macProxySetting{}
	for _, line := range strings.Split(output, "\n") {
		fields := strings.SplitN(strings.TrimSpace(line), ":", 2)
		if len(fields) != 2 {
			continue
		}
		key, value := strings.TrimSpace(fields[0]), strings.TrimSpace(fields[1])
		switch key {
		case "Enabled":
			setting.Enabled = strings.EqualFold(value, "yes")
		case "Server":
			setting.Server = value
		case "Port":
			_, _ = fmt.Sscanf(value, "%d", &setting.Port)
		case "Authenticated Proxy Enabled":
			setting.Auth = strings.EqualFold(value, "yes")
		}
	}
	return setting
}

func (m *darwinManager) capture(service string) (macOriginalService, error) {
	result := macOriginalService{Service: service}
	for _, item := range []struct {
		arg string
		dst *macProxySetting
	}{
		{"-getwebproxy", &result.Web},
		{"-getsecurewebproxy", &result.Secure},
		{"-getsocksfirewallproxy", &result.Socks},
	} {
		output, err := runCommand(context.Background(), "networksetup", item.arg, service)
		if err != nil {
			return result, fmt.Errorf("capture %s for %s: %w", item.arg, service, err)
		}
		*item.dst = parseMacSetting(output)
	}
	return result, nil
}

func (m *darwinManager) Enable(host string, port int) error {
	services, err := m.activeServices()
	if err != nil {
		return err
	}
	m.original = macOriginal{}
	for _, service := range services {
		original, err := m.capture(service)
		if err != nil {
			return err
		}
		m.original.Services = append(m.original.Services, original)
		for _, args := range [][]string{
			{"-setwebproxy", service, host, fmt.Sprintf("%d", port), "off"},
			{"-setsecurewebproxy", service, host, fmt.Sprintf("%d", port), "off"},
			{"-setsocksfirewallproxy", service, host, fmt.Sprintf("%d", port), "off"},
		} {
			if _, err := runCommand(context.Background(), "networksetup", args...); err != nil {
				_ = m.Disable()
				return fmt.Errorf("enable proxy on %s: %w", service, err)
			}
		}
		for _, args := range [][]string{
			{"-setwebproxystate", service, "on"},
			{"-setsecurewebproxystate", service, "on"},
			{"-setsocksfirewallproxystate", service, "on"},
		} {
			if _, err := runCommand(context.Background(), "networksetup", args...); err != nil {
				_ = m.Disable()
				return fmt.Errorf("activate proxy on %s: %w", service, err)
			}
		}
	}
	return nil
}

func applyMacSetting(service string, kind string, setting macProxySetting) error {
	setArgs := []string{}
	stateArgs := []string{}
	switch kind {
	case "web":
		setArgs = []string{"-setwebproxy", service, setting.Server, fmt.Sprintf("%d", setting.Port), "off"}
		stateArgs = []string{"-setwebproxystate", service, map[bool]string{true: "on", false: "off"}[setting.Enabled]}
	case "secure":
		setArgs = []string{"-setsecurewebproxy", service, setting.Server, fmt.Sprintf("%d", setting.Port), "off"}
		stateArgs = []string{"-setsecurewebproxystate", service, map[bool]string{true: "on", false: "off"}[setting.Enabled]}
	case "socks":
		setArgs = []string{"-setsocksfirewallproxy", service, setting.Server, fmt.Sprintf("%d", setting.Port), "off"}
		stateArgs = []string{"-setsocksfirewallproxystate", service, map[bool]string{true: "on", false: "off"}[setting.Enabled]}
	}
	if _, err := runCommand(context.Background(), "networksetup", setArgs...); err != nil {
		return err
	}
	_, err := runCommand(context.Background(), "networksetup", stateArgs...)
	return err
}

func (m *darwinManager) Disable() error {
	if len(m.original.Services) == 0 {
		if state, err := loadState(m.statePath); err == nil {
			_ = json.Unmarshal(state.Original, &m.original)
		}
	}
	for _, service := range m.original.Services {
		if err := applyMacSetting(service.Service, "web", service.Web); err != nil {
			return fmt.Errorf("restore web proxy for %s: %w", service.Service, err)
		}
		if err := applyMacSetting(service.Service, "secure", service.Secure); err != nil {
			return fmt.Errorf("restore secure proxy for %s: %w", service.Service, err)
		}
		if err := applyMacSetting(service.Service, "socks", service.Socks); err != nil {
			return fmt.Errorf("restore SOCKS proxy for %s: %w", service.Service, err)
		}
	}
	return nil
}

func (m *darwinManager) Status() (State, error) {
	services, err := m.activeServices()
	if err != nil {
		return State{}, err
	}
	if len(m.original.Services) == 0 {
		for _, service := range services {
			original, err := m.capture(service)
			if err != nil {
				return State{}, err
			}
			m.original.Services = append(m.original.Services, original)
		}
	}
	enabled := false
	for _, service := range services {
		output, err := runCommand(context.Background(), "networksetup", "-getsocksfirewallproxystate", service)
		if err != nil {
			continue
		}
		if strings.Contains(strings.ToLower(output), "enabled") {
			enabled = true
			break
		}
	}
	state := State{Enabled: enabled, Platform: "darwin"}
	if original, err := json.Marshal(m.original); err == nil {
		state.Original = original
	}
	return state, nil
}
