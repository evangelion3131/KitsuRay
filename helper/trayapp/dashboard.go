package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/evangelion3131/vless-extension/helper/sysproxy"
	"github.com/evangelion3131/vless-extension/helper/traycatalog"
)

const dashboardWorkerAddress = "127.0.0.1:17837"

type dashboardMeasurement struct {
	PingMS    int       `json:"pingMs,omitempty"`
	SpeedMbps float64   `json:"speedMbps,omitempty"`
	UpdatedAt time.Time `json:"updatedAt,omitempty"`
	Error     string    `json:"error,omitempty"`
}

type dashboardTestStatus struct {
	Running   bool   `json:"running"`
	Completed int    `json:"completed"`
	Total     int    `json:"total"`
	Error     string `json:"error,omitempty"`
}

type dashboardPreferences struct {
	ClientID        string                          `json:"clientId"`
	SelectedKey     string                          `json:"selectedKey"`
	Enabled         bool                            `json:"enabled"`
	AutoTest        bool                            `json:"autoTest"`
	IntervalMinutes int                             `json:"intervalMinutes"`
	Results         map[string]dashboardMeasurement `json:"results"`
}

type dashboardServerOption struct {
	Key      string `json:"key"`
	LooseKey string `json:"looseKey"`
	Name     string `json:"name"`
}

type dashboardController struct {
	mu          sync.Mutex
	dataDir     string
	stateDir    string
	state       dashboardPreferences
	test        dashboardTestStatus
	proxy       sysproxy.Manager
	workerError string
	exitFn      func()
	actionFn    func(string) error
	language    string
	theme       uiThemePreference
	loopStop    chan struct{}
	loopOnce    sync.Once
}

type dashboardWorkerResponse struct {
	OK              bool    `json:"ok"`
	Error           string  `json:"error,omitempty"`
	Port            int     `json:"port,omitempty"`
	MS              int     `json:"ms,omitempty"`
	SpeedMbps       float64 `json:"speedMbps,omitempty"`
	SpeedStatus     string  `json:"speedStatus,omitempty"`
	SpeedReason     string  `json:"speedReason,omitempty"`
	ClientConnected bool    `json:"clientConnected"`
}

func newDashboardController(dataDir string, onExit func(), actionFn func(string) error) (*dashboardController, error) {
	stateDir, err := resolvedConfigDirectory()
	if err != nil {
		return nil, fmt.Errorf("resolve tray state directory: %w", err)
	}
	if err := sysproxy.Recover(stateDir); err != nil {
		return nil, fmt.Errorf("restore stale system proxy state: %w", err)
	}
	proxy, err := sysproxy.New(stateDir)
	if err != nil {
		return nil, fmt.Errorf("initialize system proxy manager: %w", err)
	}
	state, err := loadDashboardPreferences(filepath.Join(stateDir, "tray-dashboard.json"))
	if err != nil {
		return nil, err
	}
	language, err := readUILanguagePreference()
	if err != nil {
		return nil, err
	}
	theme, err := readUIThemePreference()
	if err != nil {
		return nil, err
	}
	if err := os.Remove(filepath.Join(stateDir, "shutdown-latch")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("clear shutdown latch: %w", err)
	}
	controller := &dashboardController{
		dataDir: dataDir, stateDir: stateDir, state: state, proxy: proxy, exitFn: onExit, actionFn: actionFn,
		language: language, theme: theme,
		loopStop: make(chan struct{}),
	}
	if err := startDashboardWorker(dataDir); err != nil {
		controller.workerError = err.Error()
	}
	return controller, nil
}

func startDashboardServer(dataDir string, onExit func(), actionFn func(string) error) (string, *dashboardController, func() error, error) {
	controller, err := newDashboardController(dataDir, onExit, actionFn)
	if err != nil {
		return "", nil, nil, err
	}
	return serveDashboard(controller)
}

func serveDashboard(controller *dashboardController) (string, *dashboardController, func() error, error) {
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return "", nil, nil, fmt.Errorf("create dashboard session token: %w", err)
	}
	token := hex.EncodeToString(secret[:])
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, nil, fmt.Errorf("listen for dashboard: %w", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-KitsuRay-Token")), []byte(token)) != 1 {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		controller.serveAPI(w, r)
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = server.Serve(listener) }()
	go controller.autoTestLoop()
	go controller.keepSessionAlive()
	closeServer := func() error {
		controller.loopOnce.Do(func() { close(controller.loopStop) })
		return server.Close()
	}
	return "http://" + listener.Addr().String() + "/#t=" + token, controller, closeServer, nil
}

func (c *dashboardController) serveAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/api/state":
		if r.Method != http.MethodGet {
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
			return
		}
		state, err := c.viewState()
		if err != nil {
			writeDashboardError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(state)
	case "/api/select":
		var input struct {
			LooseKey string `json:"looseKey"`
		}
		if !decodeDashboardPost(w, r, &input) {
			return
		}
		if err := c.selectServer(input.LooseKey); err != nil {
			writeDashboardError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	case "/api/proxy":
		var input struct {
			Enabled bool `json:"enabled"`
		}
		if !decodeDashboardPost(w, r, &input) {
			return
		}
		if err := c.setProxy(input.Enabled); err != nil {
			writeDashboardError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	case "/api/test":
		var input struct {
			All bool `json:"all"`
		}
		if !decodeDashboardPost(w, r, &input) {
			return
		}
		if err := c.startTest(input.All); err != nil {
			writeDashboardError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	case "/api/preferences":
		var input struct {
			AutoTest        *bool `json:"autoTest"`
			IntervalMinutes *int  `json:"intervalMinutes"`
		}
		if !decodeDashboardPost(w, r, &input) {
			return
		}
		if err := c.setPreferences(input.AutoTest, input.IntervalMinutes); err != nil {
			writeDashboardError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	case "/api/action":
		var input struct {
			Action string `json:"action"`
		}
		if !decodeDashboardPost(w, r, &input) {
			return
		}
		if c.actionFn == nil {
			writeDashboardError(w, fmt.Errorf("tray action is unavailable"))
			return
		}
		if err := c.actionFn(input.Action); err != nil {
			writeDashboardError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	case "/api/exit":
		if !decodeDashboardPost(w, r, &struct{}{}) {
			return
		}
		if err := c.exitAll(); err != nil {
			writeDashboardError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
		if c.exitFn != nil {
			go c.exitFn()
		}
	default:
		http.NotFound(w, r)
	}
}

func decodeDashboardPost(w http.ResponseWriter, r *http.Request, target any) bool {
	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(target); err != nil {
		http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
		return false
	}
	return true
}

func writeDashboardError(w http.ResponseWriter, err error) {
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func (c *dashboardController) viewState() (map[string]any, error) {
	servers, err := traycatalog.Servers(c.stateDir)
	if err != nil {
		return nil, fmt.Errorf("load tray server catalog: %w", err)
	}
	proxyState, err := c.proxy.Status()
	if err != nil {
		return nil, fmt.Errorf("read system proxy status: %w", err)
	}
	workerStatus, workerErr := callDashboardWorker(context.Background(), map[string]any{
		"cmd": "status", "clientId": c.currentClientID(),
	})
	ownedProxy := proxyState.OwnerPID == os.Getpid()
	if proxyState.Enabled && ownedProxy &&
		(workerErr != nil || !workerStatus.OK || !workerStatus.ClientConnected || workerStatus.Port < 1) {
		if err := sysproxy.DisableAnyOwner(c.stateDir); err != nil {
			return nil, fmt.Errorf("tray core is unavailable and system proxy could not be restored: %w", err)
		}
		proxyState.Enabled = false
	}
	c.mu.Lock()
	if workerErr == nil {
		c.workerError = ""
	} else {
		c.workerError = workerErr.Error()
	}
	options := make([]dashboardServerOption, 0, len(servers))
	for _, server := range servers {
		options = append(options, dashboardServerOption{Key: server.Key, LooseKey: server.LooseKey, Name: server.Name})
	}
	results := make(map[string]dashboardMeasurement, len(c.state.Results))
	for key, measurement := range c.state.Results {
		results[key] = measurement
	}
	enabled := proxyState.Enabled && proxyState.OwnerPID != 0
	wasEnabled := c.state.Enabled
	if c.state.Enabled != enabled {
		c.state.Enabled = enabled
		if err := saveDashboardPreferences(filepath.Join(c.stateDir, "tray-dashboard.json"), c.state); err != nil {
			c.mu.Unlock()
			return nil, err
		}
	}
	test := c.test
	if workerErr != nil && !enabled {
		test.Error = workerErr.Error()
	}
	view := map[string]any{
		"servers": options, "selectedKey": c.state.SelectedKey, "enabled": enabled,
		"autoTest": c.state.AutoTest, "intervalMinutes": c.state.IntervalMinutes,
		"results": results, "test": test, "language": c.language,
		"theme": c.theme, "version": appVersion,
		"workerAvailable": workerErr == nil, "workerError": c.workerError,
	}
	clientID := c.state.ClientID
	c.mu.Unlock()
	if wasEnabled && !enabled && workerStatus.ClientConnected {
		if err := stopDashboardWorker(clientID); err != nil {
			return nil, fmt.Errorf("stop tray session after system proxy was disabled elsewhere: %w", err)
		}
	}
	return view, nil
}

func (c *dashboardController) currentClientID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state.ClientID
}

func (c *dashboardController) requestOpenDashboard(url string) error {
	launch := gtkWindowLaunch{Mode: "dashboard", URL: url}
	x, y, err := dashboardWindowPlacement()
	if err != nil {
		log.Printf("tray dashboard placement unavailable; using desktop placement: %v", err)
	} else {
		launch.Position = &windowPosition{X: x, Y: y}
	}
	if err := launchGTKWindow(launch); err != nil {
		return err
	}
	return nil
}

func (c *dashboardController) selectServer(key string) error {
	servers, err := traycatalog.Servers(c.stateDir)
	if err != nil {
		return err
	}
	var chosen *traycatalog.Server
	for index := range servers {
		if servers[index].LooseKey == key {
			chosen = &servers[index]
			break
		}
	}
	if chosen == nil {
		return fmt.Errorf("selected server is no longer in the catalog")
	}
	proxyState, err := c.proxy.Status()
	if err != nil {
		return fmt.Errorf("read system proxy status before selecting server: %w", err)
	}
	c.mu.Lock()
	c.state.Enabled = proxyState.Enabled && proxyState.OwnerPID != 0
	if c.state.Enabled {
		port, err := c.startCore(*chosen)
		if err != nil {
			c.mu.Unlock()
			return err
		}
		if err := sysproxy.EnableAnyOwner(c.stateDir, "127.0.0.1", port); err != nil {
			stopErr := stopDashboardWorker(c.state.ClientID)
			c.mu.Unlock()
			if stopErr != nil {
				return fmt.Errorf("update system proxy for selected server: %w; stop replacement tray core: %v", err, stopErr)
			}
			return fmt.Errorf("update system proxy for selected server: %w", err)
		}
	}
	c.state.SelectedKey = key
	autoTest := c.state.AutoTest
	err = saveDashboardPreferences(filepath.Join(c.stateDir, "tray-dashboard.json"), c.state)
	c.mu.Unlock()
	if err != nil {
		return err
	}
	if autoTest {
		return c.startTest(false)
	}
	return nil
}

func (c *dashboardController) setProxy(enabled bool) error {
	proxyState, err := c.proxy.Status()
	if err != nil {
		return fmt.Errorf("read system proxy status before changing it: %w", err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.state.Enabled = proxyState.Enabled && proxyState.OwnerPID != 0
	if enabled == c.state.Enabled {
		return nil
	}
	if enabled {
		server, err := c.selectedServer()
		if err != nil {
			return err
		}
		port, err := c.startCore(*server)
		if err != nil {
			return err
		}
		if err := sysproxy.EnableAnyOwner(c.stateDir, "127.0.0.1", port); err != nil {
			if stopErr := stopDashboardWorker(c.state.ClientID); stopErr != nil {
				return fmt.Errorf("enable system proxy: %w; stop tray core: %v", err, stopErr)
			}
			return fmt.Errorf("enable system proxy: %w", err)
		}
		c.state.Enabled = true
		if err := saveDashboardPreferences(filepath.Join(c.stateDir, "tray-dashboard.json"), c.state); err != nil {
			restoreErr := sysproxy.DisableAnyOwner(c.stateDir)
			stopErr := stopDashboardWorker(c.state.ClientID)
			c.state.Enabled = false
			if restoreErr != nil || stopErr != nil {
				return fmt.Errorf("save enabled state: %w; rollback errors: restore proxy=%v, stop tray core=%v", err, restoreErr, stopErr)
			}
			return err
		}
		return nil
	}
	if err := sysproxy.DisableAnyOwner(c.stateDir); err != nil {
		return fmt.Errorf("restore original system proxy: %w", err)
	}
	c.state.Enabled = false
	saveErr := saveDashboardPreferences(filepath.Join(c.stateDir, "tray-dashboard.json"), c.state)
	stopErr := stopDashboardWorker(c.state.ClientID)
	if saveErr != nil && stopErr != nil {
		return fmt.Errorf("save disabled state: %w; stop tray core: %v", saveErr, stopErr)
	}
	if saveErr != nil {
		return saveErr
	}
	if stopErr != nil {
		return fmt.Errorf("system proxy restored, but tray core could not stop: %w", stopErr)
	}
	return nil
}

func (c *dashboardController) selectedServer() (*traycatalog.Server, error) {
	servers, err := traycatalog.Servers(c.stateDir)
	if err != nil {
		return nil, fmt.Errorf("load tray server catalog: %w", err)
	}
	for index := range servers {
		if servers[index].LooseKey == c.state.SelectedKey {
			return &servers[index], nil
		}
	}
	return nil, fmt.Errorf("select a server in the tray catalog first")
}

func (c *dashboardController) startCore(server traycatalog.Server) (int, error) {
	var metadata map[string]any
	if err := json.Unmarshal(server.Metadata, &metadata); err != nil {
		return 0, fmt.Errorf("decode server metadata: %w", err)
	}
	payload := map[string]any{
		"cmd": "start", "core": server.Core, "clientId": c.state.ClientID,
		"server":              metadata,
		"speedTestMB":         server.SpeedTestMB,
		"speedTimeoutSeconds": server.SpeedTimeoutSeconds,
		"speedTestWorkers":    server.SpeedTestWorkers,
	}
	if server.Kind == "link" {
		payload["link"] = server.Raw
	} else {
		payload["config"] = server.Config
	}
	response, err := callDashboardWorker(context.Background(), payload)
	if err != nil {
		return 0, fmt.Errorf("start selected core: %w", err)
	}
	if !response.OK || !response.ClientConnected || response.Port < 1 {
		if response.Error == "" {
			response.Error = "core did not report a ready SOCKS5 port"
		}
		return 0, fmt.Errorf("start selected core: %s", response.Error)
	}
	return response.Port, nil
}

func (c *dashboardController) setPreferences(autoTest *bool, interval *int) error {
	if interval != nil && (*interval < 5 || *interval > 240) {
		return fmt.Errorf("automatic check interval must be between 5 and 240 minutes")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if autoTest != nil {
		c.state.AutoTest = *autoTest
	}
	if interval != nil {
		c.state.IntervalMinutes = *interval
	}
	return saveDashboardPreferences(filepath.Join(c.stateDir, "tray-dashboard.json"), c.state)
}

func (c *dashboardController) startTest(all bool) error {
	c.mu.Lock()
	if c.test.Running {
		c.mu.Unlock()
		return fmt.Errorf("a server test is already running")
	}
	servers, err := traycatalog.Servers(c.stateDir)
	if err != nil {
		c.mu.Unlock()
		return err
	}
	if !all {
		server, selectErr := c.selectedServer()
		if selectErr != nil {
			c.mu.Unlock()
			return selectErr
		}
		servers = []traycatalog.Server{*server}
	}
	if len(servers) == 0 {
		c.mu.Unlock()
		return fmt.Errorf("no servers are available to test")
	}
	c.test = dashboardTestStatus{Running: true, Total: len(servers)}
	c.mu.Unlock()
	go c.runTests(servers, !all)
	return nil
}

func (c *dashboardController) runTests(servers []traycatalog.Server, withLatency bool) {
	for _, server := range servers {
		c.mu.Lock()
		result := c.state.Results[server.LooseKey]
		c.mu.Unlock()
		result.Error = ""
		if withLatency {
			response, err := c.measure(server, "latency")
			if err != nil {
				result.Error = err.Error()
			} else {
				result.PingMS = response.MS
			}
		}
		response, err := c.measure(server, "speed")
		if err != nil {
			result.Error = err.Error()
		} else if response.OK && response.SpeedStatus == "ok" {
			result.SpeedMbps = response.SpeedMbps
		} else {
			result.Error = response.SpeedReason
		}
		result.UpdatedAt = time.Now()
		c.mu.Lock()
		c.state.Results[server.LooseKey] = result
		c.test.Completed++
		if err := saveDashboardPreferences(filepath.Join(c.stateDir, "tray-dashboard.json"), c.state); err != nil && c.test.Error == "" {
			c.test.Error = err.Error()
		}
		c.mu.Unlock()
	}
	c.mu.Lock()
	c.test.Running = false
	c.mu.Unlock()
}

func (c *dashboardController) measure(server traycatalog.Server, command string) (dashboardWorkerResponse, error) {
	var metadata map[string]any
	if err := json.Unmarshal(server.Metadata, &metadata); err != nil {
		return dashboardWorkerResponse{}, fmt.Errorf("decode server metadata: %w", err)
	}
	payload := map[string]any{
		"cmd": command, "core": server.Core, "clientId": c.currentClientID(), "server": metadata,
		"speedTestMB": server.SpeedTestMB, "speedTimeoutSeconds": server.SpeedTimeoutSeconds,
		"speedTestWorkers": server.SpeedTestWorkers,
	}
	if server.Kind == "link" {
		payload["link"] = server.Raw
	} else {
		payload["config"] = server.Config
	}
	response, err := callDashboardWorker(context.Background(), payload)
	if err != nil {
		return response, err
	}
	if !response.OK {
		return response, fmt.Errorf("%s", response.Error)
	}
	return response, nil
}

func (c *dashboardController) autoTestLoop() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-c.loopStop:
			return
		case <-ticker.C:
			c.mu.Lock()
			auto, key, interval := c.state.AutoTest, c.state.SelectedKey, c.state.IntervalMinutes
			running := c.test.Running
			measurement := c.state.Results[key]
			c.mu.Unlock()
			if !auto || key == "" || running || (!measurement.UpdatedAt.IsZero() && time.Since(measurement.UpdatedAt) < time.Duration(interval)*time.Minute) {
				continue
			}
			_ = c.startTest(false)
		}
	}
}

func (c *dashboardController) keepSessionAlive() {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-c.loopStop:
			return
		case <-ticker.C:
			c.mu.Lock()
			clientID := c.state.ClientID
			c.mu.Unlock()
			proxyState, err := c.proxy.Status()
			if err != nil {
				c.mu.Lock()
				c.workerError = fmt.Sprintf("read system proxy status: %v", err)
				c.mu.Unlock()
				continue
			}
			if !proxyState.Enabled || proxyState.OwnerPID != os.Getpid() {
				continue
			}
			status, err := callDashboardWorker(context.Background(), map[string]string{"cmd": "status", "clientId": clientID})
			if err == nil && status.OK && status.ClientConnected && status.Port > 0 {
				continue
			}
			if err := sysproxy.DisableAnyOwner(c.stateDir); err != nil {
				c.mu.Lock()
				c.workerError = fmt.Sprintf("tray core stopped; system proxy restore failed: %v", err)
				c.mu.Unlock()
				continue
			}
			c.mu.Lock()
			c.state.Enabled = false
			if err != nil {
				c.workerError = err.Error()
			} else {
				c.workerError = "tray core stopped unexpectedly"
			}
			if saveErr := saveDashboardPreferences(filepath.Join(c.stateDir, "tray-dashboard.json"), c.state); saveErr != nil {
				c.workerError = fmt.Sprintf("%s; save state: %v", c.workerError, saveErr)
			}
			c.mu.Unlock()
		}
	}
}

func (c *dashboardController) exitAll() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := sysproxy.DisableAnyOwner(c.stateDir); err != nil {
		return fmt.Errorf("restore original system proxy: %w", err)
	}
	c.state.Enabled = false
	if err := saveDashboardPreferences(filepath.Join(c.stateDir, "tray-dashboard.json"), c.state); err != nil {
		return err
	}
	latch := filepath.Join(c.stateDir, "shutdown-latch")
	if err := os.WriteFile(latch, []byte(time.Now().Format(time.RFC3339Nano)+"\n"), 0600); err != nil {
		return fmt.Errorf("write shutdown latch: %w", err)
	}
	if workerIsAvailable() {
		if err := stopDashboardWorker(c.state.ClientID); err != nil {
			return fmt.Errorf("stop tray core: %w", err)
		}
	}
	if err := stopDashboardService(); err != nil {
		return fmt.Errorf("stop worker daemon: %w", err)
	}
	return nil
}

func stopTrayServicesWithoutDashboard() error {
	stateDir, err := resolvedConfigDirectory()
	if err != nil {
		return fmt.Errorf("resolve tray state directory: %w", err)
	}
	if err := sysproxy.DisableAnyOwner(stateDir); err != nil {
		return fmt.Errorf("restore original system proxy: %w", err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "shutdown-latch"), []byte(time.Now().Format(time.RFC3339Nano)+"\n"), 0600); err != nil {
		return fmt.Errorf("write shutdown latch: %w", err)
	}
	return stopDashboardService()
}

func callDashboardWorker(ctx context.Context, payload any) (dashboardWorkerResponse, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return dashboardWorkerResponse{}, err
	}
	timeout := 25 * time.Second
	if strings.Contains(string(data), `"cmd":"speed"`) {
		timeout = 6 * time.Minute
	} else if strings.Contains(string(data), `"cmd":"latency"`) {
		timeout = 35 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+dashboardWorkerAddress+"/api", bytes.NewReader(data))
	if err != nil {
		return dashboardWorkerResponse{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := (&http.Client{Timeout: timeout}).Do(request)
	if err != nil {
		return dashboardWorkerResponse{}, fmt.Errorf("worker daemon unavailable: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return dashboardWorkerResponse{}, fmt.Errorf("worker daemon returned HTTP %d", response.StatusCode)
	}
	var result dashboardWorkerResponse
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return dashboardWorkerResponse{}, fmt.Errorf("decode worker response: %w", err)
	}
	return result, nil
}

func stopDashboardWorker(clientID string) error {
	response, err := callDashboardWorker(context.Background(), map[string]string{"cmd": "stop", "clientId": clientID})
	if err != nil {
		return err
	}
	if !response.OK {
		return fmt.Errorf("%s", response.Error)
	}
	return nil
}

func workerIsAvailable() bool {
	connection, err := net.DialTimeout("tcp", dashboardWorkerAddress, 250*time.Millisecond)
	if err != nil {
		return false
	}
	_ = connection.Close()
	return true
}

func startDashboardWorker(dataDir string) error {
	if workerIsAvailable() {
		return nil
	}
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve tray executable: %w", err)
	}
	helperName := "helper"
	if runtime.GOOS == "windows" {
		helperName += ".exe"
	}
	helperPath := filepath.Join(filepath.Dir(executable), helperName)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	switch runtime.GOOS {
	case "linux":
		if fileExists("/lib/systemd/system/kitsuray-worker.service", "/usr/lib/systemd/system/kitsuray-worker.service", "/etc/systemd/system/kitsuray-worker.service") {
			if err := runDashboardCommand(ctx, "systemctl", "start", "kitsuray-worker.service"); err != nil {
				if err = runDashboardCommand(ctx, "pkexec", "systemctl", "start", "kitsuray-worker.service"); err != nil {
					return err
				}
			}
			return waitForDashboardWorker(ctx, true)
		}
	case "darwin":
		if _, err := os.Stat("/Library/LaunchDaemons/com.kitsuray.worker.plist"); err == nil {
			if err := runDashboardCommand(ctx, "launchctl", "bootstrap", "system", "/Library/LaunchDaemons/com.kitsuray.worker.plist"); err != nil {
				command := `do shell script "launchctl bootstrap system /Library/LaunchDaemons/com.kitsuray.worker.plist" with administrator privileges`
				if err = runDashboardCommand(ctx, "osascript", "-e", command); err != nil {
					return err
				}
			}
			return waitForDashboardWorker(ctx, true)
		}
	}
	command := exec.Command(helperPath, "-daemon", "-data-dir", dataDir)
	if err := command.Start(); err != nil {
		return fmt.Errorf("start worker daemon: %w", err)
	}
	if err := command.Process.Release(); err != nil {
		return fmt.Errorf("detach worker daemon: %w", err)
	}
	return waitForDashboardWorker(ctx, true)
}

func stopDashboardService() error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	switch runtime.GOOS {
	case "linux":
		if fileExists("/lib/systemd/system/kitsuray-worker.service", "/usr/lib/systemd/system/kitsuray-worker.service", "/etc/systemd/system/kitsuray-worker.service") {
			if err := runDashboardCommand(ctx, "systemctl", "stop", "kitsuray-worker.service"); err != nil {
				if err = runDashboardCommand(ctx, "pkexec", "systemctl", "stop", "kitsuray-worker.service"); err != nil {
					return err
				}
			}
			return waitForDashboardWorker(ctx, false)
		}
	case "darwin":
		if _, err := os.Stat("/Library/LaunchDaemons/com.kitsuray.worker.plist"); err == nil {
			if err := runDashboardCommand(ctx, "launchctl", "bootout", "system/com.kitsuray.worker"); err != nil {
				command := `do shell script "launchctl bootout system/com.kitsuray.worker" with administrator privileges`
				if err = runDashboardCommand(ctx, "osascript", "-e", command); err != nil {
					return err
				}
			}
			return waitForDashboardWorker(ctx, false)
		}
	}
	if !workerIsAvailable() {
		return nil
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+dashboardWorkerAddress+"/shutdown", nil)
	if err != nil {
		return err
	}
	response, err := (&http.Client{Timeout: 5 * time.Second}).Do(request)
	if err != nil {
		return fmt.Errorf("request worker shutdown: %w", err)
	}
	response.Body.Close()
	return waitForDashboardWorker(ctx, false)
}

func runDashboardCommand(ctx context.Context, name string, args ...string) error {
	output, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err == nil {
		return nil
	}
	detail := strings.TrimSpace(string(output))
	if detail == "" {
		detail = err.Error()
	}
	return fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), detail)
}

func waitForDashboardWorker(ctx context.Context, running bool) error {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		if workerIsAvailable() == running {
			return nil
		}
		select {
		case <-ctx.Done():
			if running {
				return fmt.Errorf("worker did not start before timeout")
			}
			return fmt.Errorf("worker did not stop before timeout")
		case <-ticker.C:
		}
	}
}

func fileExists(paths ...string) bool {
	for _, path := range paths {
		if _, err := os.Stat(path); err == nil {
			return true
		}
	}
	return false
}

func loadDashboardPreferences(path string) (dashboardPreferences, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		var state dashboardPreferences
		if err := json.Unmarshal(data, &state); err != nil {
			return dashboardPreferences{}, fmt.Errorf("decode tray dashboard preferences: %w", err)
		}
		if state.ClientID == "" || len(state.ClientID) > 128 {
			return dashboardPreferences{}, fmt.Errorf("tray dashboard client ID is invalid")
		}
		if state.IntervalMinutes < 5 || state.IntervalMinutes > 240 {
			state.IntervalMinutes = 15
		}
		if state.Results == nil {
			state.Results = make(map[string]dashboardMeasurement)
		}
		return state, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return dashboardPreferences{}, fmt.Errorf("read tray dashboard preferences: %w", err)
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return dashboardPreferences{}, fmt.Errorf("create tray client ID: %w", err)
	}
	state := dashboardPreferences{
		ClientID: hex.EncodeToString(id[:]), AutoTest: true, IntervalMinutes: 15,
		Results: make(map[string]dashboardMeasurement),
	}
	if err := saveDashboardPreferences(path, state); err != nil {
		return dashboardPreferences{}, err
	}
	return state, nil
}

func saveDashboardPreferences(path string, state dashboardPreferences) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("create tray preferences directory: %w", err)
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode tray dashboard preferences: %w", err)
	}
	data = append(data, '\n')
	file, err := os.CreateTemp(filepath.Dir(path), ".tray-dashboard-*")
	if err != nil {
		return fmt.Errorf("create tray preference snapshot: %w", err)
	}
	tmpPath := file.Name()
	defer os.Remove(tmpPath)
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("save tray dashboard preferences: %w", err)
	}
	return nil
}

func openDashboard(url string) error {
	return launchGTKWindow(gtkWindowLaunch{Mode: "dashboard", URL: url})
}
