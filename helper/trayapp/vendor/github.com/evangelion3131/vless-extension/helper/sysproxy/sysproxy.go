package sysproxy

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type State struct {
	Enabled  bool            `json:"enabled"`
	OwnerPID int             `json:"ownerPid,omitempty"`
	Host     string          `json:"host,omitempty"`
	Port     int             `json:"port,omitempty"`
	Platform string          `json:"platform,omitempty"`
	Original json.RawMessage `json:"original,omitempty"`
}

type Manager interface {
	Enable(host string, port int) error
	Disable() error
	Status() (State, error)
}

type manager struct {
	platform Manager
	path     string
	mu       sync.Mutex
}

var defaultTimeout = 8 * time.Second

func New(dataDir string) (Manager, error) {
	if dataDir == "" {
		return nil, fmt.Errorf("sysproxy data directory is empty")
	}
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return nil, fmt.Errorf("create sysproxy data directory: %w", err)
	}
	platform, err := newPlatformManager(dataDir)
	if err != nil {
		return nil, err
	}
	return &manager{platform: platform, path: filepath.Join(dataDir, "sysproxy-state.json")}, nil
}

func DefaultBypass() []string {
	return []string{"localhost", "127.0.0.0/8", "::1", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"}
}

func (m *manager) Enable(host string, port int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.enableLocked(host, port, false)
}

func EnableAnyOwner(dataDir, host string, port int) error {
	instance, err := New(dataDir)
	if err != nil {
		return err
	}
	manager := instance.(*manager)
	manager.mu.Lock()
	defer manager.mu.Unlock()
	return manager.enableLocked(host, port, true)
}

func (m *manager) enableLocked(host string, port int, replaceOwner bool) error {
	if host == "" || port < 1 || port > 65535 {
		return fmt.Errorf("invalid proxy endpoint %s:%d", host, port)
	}

	if previous, err := loadState(m.path); err == nil {
		if previous.Enabled && replaceOwner {
			if previous.Host == "" || previous.Port < 1 || previous.Port > 65535 {
				return fmt.Errorf("cannot safely replace the active system proxy endpoint")
			}
			updated := previous
			updated.OwnerPID = os.Getpid()
			updated.Host = host
			updated.Port = port
			if err := saveState(m.path, updated); err != nil {
				return fmt.Errorf("save shared system proxy state: %w", err)
			}
			if err := m.platform.Enable(host, port); err != nil {
				restoreErr := m.platform.Enable(previous.Host, previous.Port)
				saveErr := saveState(m.path, previous)
				if restoreErr != nil || saveErr != nil {
					return fmt.Errorf("enable shared system proxy: %w; rollback errors: restore endpoint=%v, restore state=%v", err, restoreErr, saveErr)
				}
				return fmt.Errorf("enable shared system proxy: %w", err)
			}
			return nil
		}
		if !replaceOwner && previous.OwnerPID != 0 && previous.OwnerPID != os.Getpid() && processAlive(previous.OwnerPID) {
			return fmt.Errorf("system proxy is controlled by another KitsuRay process")
		}
		if err := m.disableLocked(replaceOwner); err != nil {
			return fmt.Errorf("restore previous system proxy before enabling: %w", err)
		}
	} else if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("read previous sysproxy state: %w", err)
	}

	before, beforeErr := m.platform.Status()
	if beforeErr != nil {
		return fmt.Errorf("read original proxy state: %w", beforeErr)
	}
	state := State{
		Enabled:  true,
		OwnerPID: os.Getpid(),
		Host:     host,
		Port:     port,
		Platform: before.Platform,
		Original: before.Original,
	}
	if len(state.Original) == 0 {
		original, err := json.Marshal(before)
		if err != nil {
			return fmt.Errorf("encode original proxy state: %w", err)
		}
		state.Original = original
	}
	if err := saveState(m.path, state); err != nil {
		return fmt.Errorf("save original sysproxy state before enabling: %w", err)
	}
	if err := m.platform.Enable(host, port); err != nil {
		if restoreErr := m.platform.Disable(); restoreErr != nil {
			return fmt.Errorf("%w; restore original system proxy: %v", err, restoreErr)
		}
		_ = os.Remove(m.path)
		return err
	}
	state.Enabled = true
	if err := saveState(m.path, state); err != nil {
		restoreErr := m.platform.Disable()
		if restoreErr != nil {
			return fmt.Errorf("save enabled sysproxy state: %w; restore original system proxy: %v", err, restoreErr)
		}
		_ = os.Remove(m.path)
		return fmt.Errorf("save enabled sysproxy state: %w", err)
	}
	return nil
}

func (m *manager) Disable() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.disableLocked(false)
}

func (m *manager) DisableLocked() error {
	return m.disableLocked(false)
}

func (m *manager) disableLocked(force bool) error {
	state, err := loadState(m.path)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("load sysproxy state: %w", err)
	}
	if os.IsNotExist(err) {
		return nil
	}
	if !force && state.OwnerPID != 0 && state.OwnerPID != os.Getpid() && processAlive(state.OwnerPID) {
		return fmt.Errorf("system proxy is controlled by another KitsuRay process")
	}
	if err := m.platform.Disable(); err != nil {
		return err
	}
	removeErr := os.Remove(m.path)
	if removeErr != nil && !os.IsNotExist(removeErr) {
		return fmt.Errorf("remove sysproxy state: %w", removeErr)
	}
	return nil
}

func DisableAnyOwner(dataDir string) error {
	instance, err := New(dataDir)
	if err != nil {
		return err
	}
	manager := instance.(*manager)
	manager.mu.Lock()
	defer manager.mu.Unlock()
	return manager.disableLocked(true)
}

func (m *manager) Status() (State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, err := m.platform.Status()
	if err != nil {
		return State{}, err
	}
	saved, savedErr := loadState(m.path)
	if savedErr == nil {
		state.Original = saved.Original
		state.Host = saved.Host
		state.Port = saved.Port
		state.OwnerPID = saved.OwnerPID
	}
	return state, nil
}

func Recover(dataDir string) error {
	instance, err := New(dataDir)
	if err != nil {
		return err
	}
	state, err := loadState(instance.(*manager).path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !state.Enabled {
		return nil
	}
	if state.OwnerPID != 0 && processAlive(state.OwnerPID) {
		return nil
	}
	return instance.Disable()
}

func loadState(path string) (State, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return State{}, err
	}
	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		return State{}, err
	}
	return state, nil
}

func saveState(path string, state State) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(path), ".sysproxy-state-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

func runCommand(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	cmd := commandContext(ctx, name, args...)
	output, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return string(output), fmt.Errorf("command timed out: %s", name)
	}
	if err != nil {
		detail := string(output)
		if detail != "" {
			return detail, fmt.Errorf("%s: %w: %s", name, err, detail)
		}
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return string(output), nil
}
