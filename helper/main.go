// KitsuRay helper — Native Messaging host для расширения.
// Принимает команды start/stop/status, управляет выбранным proxy-core.
//
// Протокол Native Messaging: 4 байта длины (little-endian) + JSON.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/evangelion3131/vless-extension/helper/sysproxy"
	"github.com/evangelion3131/vless-extension/helper/traycatalog"
)

type request struct {
	ID                  int             `json:"id"`
	ProtocolVersion     int             `json:"protocolVersion,omitempty"`
	Cmd                 string          `json:"cmd"`
	Core                string          `json:"core,omitempty"`
	Link                string          `json:"link,omitempty"`   // proxy URI
	Config              json.RawMessage `json:"config,omitempty"` // готовый Xray JSON-конфиг
	URL                 string          `json:"url,omitempty"`    // адрес подписки для fetchSub
	Version             string          `json:"version,omitempty"`
	ClientID            string          `json:"clientId,omitempty"`
	Server              *serverMetadata `json:"server,omitempty"`
	SpeedTestMB         int             `json:"speedTestMB,omitempty"`
	SpeedTimeoutSeconds int             `json:"speedTimeoutSeconds,omitempty"`
	SpeedTestWorkers    int             `json:"speedTestWorkers,omitempty"`
	ThemeName           string          `json:"themeName,omitempty"`
	ThemeMode           string          `json:"themeMode,omitempty"`
	Language            string          `json:"language,omitempty"`
	Host                string          `json:"host,omitempty"`
	Port                int             `json:"port,omitempty"`
	Profile             json.RawMessage `json:"profile,omitempty"`
}

type serverMetadata struct {
	Name          string `json:"name"`
	Host          string `json:"host"`
	Port          int    `json:"port"`
	Protocol      string `json:"protocol"`
	OutboundTag   string `json:"outboundTag,omitempty"`
	OutboundIndex *int   `json:"outboundIndex,omitempty"`
	NodeKey       string `json:"nodeKey,omitempty"`
	NodeIndex     *int   `json:"nodeIndex,omitempty"`
	ConfigProfile bool   `json:"configProfile,omitempty"`
}

type response struct {
	ID              int                  `json:"id"`
	ProtocolVersion int                  `json:"protocolVersion,omitempty"`
	OK              bool                 `json:"ok"`
	Version         string               `json:"version,omitempty"`
	Port            int                  `json:"port,omitempty"`
	Error           string               `json:"error,omitempty"`
	State           string               `json:"state,omitempty"`
	ClientConnected bool                 `json:"clientConnected"`
	Server          *serverMetadata      `json:"server,omitempty"`
	Body            string               `json:"body,omitempty"` // тело ответа подписки (fetchSub)
	Headers         http.Header          `json:"headers,omitempty"`
	MS              int                  `json:"ms,omitempty"` // задержка через туннель, мс (latency)
	SpeedMbps       float64              `json:"speedMbps,omitempty"`
	SpeedStatus     string               `json:"speedStatus,omitempty"`
	SpeedCategory   string               `json:"speedCategory,omitempty"`
	SpeedReason     string               `json:"speedReason,omitempty"`
	ErrorCode       string               `json:"errorCode,omitempty"`
	SysproxyState   *sysproxy.State      `json:"sysproxyState,omitempty"`
	CatalogServers  []traycatalog.Server `json:"catalogServers,omitempty"`
}

var appVersion = "dev"

type coreSession struct {
	cmd         *exec.Cmd
	port        int
	portRelease func()
	done        chan struct{} // закрывается, когда cmd.Wait() для cmd завершился
	configPath  string
	runtimeDir  string
	server      *serverMetadata
	key         string
	lastSeen    time.Time
}

var (
	handleMu     sync.Mutex
	coreSessions = make(map[string]*coreSession)
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "-cleanup-legacy" {
		if err := cleanupLegacyProcesses(); err != nil {
			fmt.Fprintln(os.Stderr, "stop legacy KitsuRay processes:", err)
			os.Exit(1)
		}
		return
	}
	initSpeedDebugLogging()
	if err := cleanupOldExecutable(); err != nil {
		fmt.Fprintln(os.Stderr, "cleanup previous helper binary:", err)
	}
	if len(os.Args) > 1 && os.Args[1] == "-sysproxy-disable" {
		dir, err := workDir()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		manager, err := sysproxy.New(dir)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := manager.Disable(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "-stop" {
		client := &http.Client{Timeout: 2 * time.Second}
		req, err := http.NewRequest(http.MethodPost, "http://"+workerAddress+"/shutdown", nil)
		if err == nil {
			resp, err := client.Do(req)
			if err == nil {
				resp.Body.Close()
			}
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "-daemon" {
		for i := 2; i < len(os.Args); i++ {
			if os.Args[i] == "-data-dir" && i+1 < len(os.Args) {
				workerDataDir = os.Args[i+1]
				i++
			}
		}
		if err := runDaemon(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if dir, err := workDir(); err == nil {
		if err := sysproxy.Recover(dir); err != nil {
			fmt.Fprintln(os.Stderr, "recover stale system proxy:", err)
		}
	}
	clientID, err := newClientID()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	var usingDaemon atomic.Bool
	var localCoreUsed atomic.Bool
	var requests sync.WaitGroup
	connectionContext, cancelConnection := context.WithCancel(context.Background())
	if dir, dirErr := workDir(); dirErr == nil {
		go watchShutdownLatch(connectionContext, filepath.Join(dir, "shutdown-latch"), 500*time.Millisecond, func() {
			if usingDaemon.Load() {
				_, _ = callDaemon(context.Background(), request{Cmd: "release", ClientID: clientID})
			}
			if localCoreUsed.Load() {
				handleContext(context.Background(), request{Cmd: "release", ClientID: clientID})
			}
			cleanupSystemProxy()
		})
	}
	for {
		req, err := readMessage(os.Stdin)
		if err != nil {
			if err == io.EOF {
				cancelConnection()
				requests.Wait()
				cleanupSystemProxy()
				if usingDaemon.Load() {
					_, _ = callDaemon(context.Background(), request{Cmd: "release", ClientID: clientID})
				}
				if localCoreUsed.Load() {
					handleContext(context.Background(), request{Cmd: "release", ClientID: clientID})
				}
				return
			}
			continue
		}
		req.ClientID = clientID
		if req.Cmd == "start" || req.Cmd == "sysproxy.enable" {
			if latchErr := checkShutdownLatch(); latchErr != nil {
				writeMessage(os.Stdout, response{ID: req.ID, OK: false, Error: latchErr.Error(), ProtocolVersion: 1})
				continue
			}
		}
		if isLongRunningCommand(req.Cmd) {
			requests.Add(1)
			go func(req request) {
				defer requests.Done()
				resp, ok := callDaemon(connectionContext, req)
				if ok {
					usingDaemon.Store(true)
				} else {
					resp = handleContext(connectionContext, req)
					if req.Cmd == "start" && resp.OK {
						localCoreUsed.Store(true)
					}
				}
				writeMessage(os.Stdout, resp)
			}(req)
			continue
		}
		var resp response
		var ok bool
		if strings.HasPrefix(req.Cmd, "sysproxy.") || strings.HasPrefix(req.Cmd, "trayCatalog.") {
			resp = handleContext(connectionContext, req)
		} else {
			resp, ok = callDaemon(connectionContext, req)
			if ok {
				usingDaemon.Store(true)
			} else {
				resp = handleContext(connectionContext, req)
			}
		}
		if (req.Cmd == "stop" || req.Cmd == "release") && resp.OK {
			cleanupSystemProxy()
		}
		writeMessage(os.Stdout, resp)
	}
}

func watchShutdownLatch(ctx context.Context, path string, interval time.Duration, onShutdown func()) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if _, err := os.Stat(path); err == nil || !errors.Is(err, os.ErrNotExist) {
			onShutdown()
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func checkShutdownLatch() error {
	dir, err := workDir()
	if err != nil {
		return fmt.Errorf("cannot verify KitsuRay shutdown state: %w", err)
	}
	_, err = os.Stat(filepath.Join(dir, "shutdown-latch"))
	if err == nil {
		return fmt.Errorf("KitsuRay was exited from the tray; start the tray app before connecting")
	}
	if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("cannot verify KitsuRay shutdown state: %w", err)
	}
	return nil
}

func isLongRunningCommand(cmd string) bool {
	switch cmd {
	case "fetchSub", "latency", "speed":
		return true
	default:
		return false
	}
}

var workerDataDir string

const workerAddress = "127.0.0.1:17837"
const clientTimeout = 30 * time.Second

func daemonTimeout(cmd string) time.Duration {
	switch cmd {
	case "latency":
		return 30 * time.Second
	case "speed":
		return 360 * time.Second
	default:
		return 20 * time.Second
	}
}

func newClientID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", fmt.Errorf("создание идентификатора клиента: %w", err)
	}
	return hex.EncodeToString(id[:]), nil
}

func callDaemon(ctx context.Context, req request) (response, bool) {
	// Theme preferences belong to the desktop user, not the system worker daemon.
	if req.Cmd == "version" || req.Cmd == "uiTheme" || req.Cmd == "uiLanguage" {
		return response{}, false
	}
	data, err := json.Marshal(req)
	if err != nil {
		return response{}, false
	}
	client := &http.Client{Timeout: daemonTimeout(req.Cmd)}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+workerAddress+"/api", bytes.NewReader(data))
	if err != nil {
		return response{}, false
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(httpReq)
	if err != nil {
		return response{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return response{}, false
	}
	var out response
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return response{}, false
	}
	return out, true
}

func runDaemon() error {
	listener, err := net.Listen("tcp", workerAddress)
	if err != nil {
		return fmt.Errorf("worker уже запущен или адрес занят: %w", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(handleContext(r.Context(), req))
	})
	mux.HandleFunc("/extension/version", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		dir, err := workDir()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		http.ServeFile(w, r, filepath.Join(dir, "installed-extension-version.txt"))
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	mux.HandleFunc("/shutdown", func(w http.ResponseWriter, r *http.Request) {
		host, _, addressErr := net.SplitHostPort(r.RemoteAddr)
		if r.Method != http.MethodPost || addressErr != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusOK)
		go func() {
			stopAllCoreSessions()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = server.Shutdown(ctx)
		}()
	})
	shutdownSignals := make(chan os.Signal, 1)
	signal.Notify(shutdownSignals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(shutdownSignals)
	go func() {
		<-shutdownSignals
		stopAllCoreSessions()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	}()
	err = server.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func stopAllCoreSessions() {
	cancelAllSpeedTests()
	handleMu.Lock()
	defer handleMu.Unlock()
	for clientID, session := range coreSessions {
		session.stopCore()
		delete(coreSessions, clientID)
	}
}

func handle(req request) response {
	return handleContext(context.Background(), req)
}

func handleSysproxyRequest(req request) response {
	dir, err := workDir()
	if err != nil {
		return response{ID: req.ID, OK: false, Error: err.Error(), ErrorCode: "data_directory_unavailable"}
	}
	manager, err := sysproxy.New(dir)
	if err != nil {
		return response{ID: req.ID, OK: false, Error: err.Error(), ErrorCode: "unsupported_platform"}
	}
	switch req.Cmd {
	case "sysproxy.enable":
		host := req.Host
		if host == "" {
			host = "127.0.0.1"
		}
		if err := sysproxy.EnableAnyOwner(dir, host, req.Port); err != nil {
			return response{ID: req.ID, OK: false, Error: err.Error(), ErrorCode: "permission_or_command_failed"}
		}
		state, err := manager.Status()
		if err != nil {
			return response{ID: req.ID, OK: false, Error: err.Error(), ErrorCode: "status_failed"}
		}
		return response{ID: req.ID, OK: true, SysproxyState: &state}
	case "sysproxy.disable":
		if err := sysproxy.DisableAnyOwner(dir); err != nil {
			return response{ID: req.ID, OK: false, Error: err.Error(), ErrorCode: "permission_or_command_failed"}
		}
		state, err := manager.Status()
		if err != nil {
			return response{ID: req.ID, OK: false, Error: err.Error(), ErrorCode: "status_failed"}
		}
		return response{ID: req.ID, OK: true, SysproxyState: &state}
	case "sysproxy.status":
		state, err := manager.Status()
		if err != nil {
			return response{ID: req.ID, OK: false, Error: err.Error(), ErrorCode: "status_failed"}
		}
		return response{ID: req.ID, OK: true, SysproxyState: &state}
	default:
		return response{ID: req.ID, OK: false, Error: "unknown sysproxy command", ErrorCode: "unknown_command"}
	}
}

func cleanupSystemProxy() {
	dir, err := workDir()
	if err != nil {
		return
	}
	manager, err := sysproxy.New(dir)
	if err != nil {
		return
	}
	_ = manager.Disable()
}

func handleContext(ctx context.Context, req request) (result response) {
	defer func() {
		result.ProtocolVersion = 1
	}()
	if req.Cmd == "start" || req.Cmd == "sysproxy.enable" {
		if err := checkShutdownLatch(); err != nil {
			return response{ID: req.ID, OK: false, Error: err.Error()}
		}
	}
	switch req.Cmd {
	case "version":
		return response{ID: req.ID, OK: true, Version: appVersion}
	case "sysproxy.enable", "sysproxy.disable", "sysproxy.status":
		return handleSysproxyRequest(req)
	case "trayCatalog.sync":
		dir, err := workDir()
		if err != nil {
			return response{ID: req.ID, OK: false, Error: err.Error(), ErrorCode: "data_directory_unavailable"}
		}
		var profile traycatalog.Snapshot
		if err := json.Unmarshal(req.Profile, &profile); err != nil {
			return response{ID: req.ID, OK: false, Error: "invalid profile catalog: " + err.Error(), ErrorCode: "invalid_catalog"}
		}
		if err := traycatalog.Sync(dir, profile); err != nil {
			return response{ID: req.ID, OK: false, Error: err.Error(), ErrorCode: "catalog_sync_failed"}
		}
		return response{ID: req.ID, OK: true}
	case "trayCatalog.list":
		dir, err := workDir()
		if err != nil {
			return response{ID: req.ID, OK: false, Error: err.Error(), ErrorCode: "data_directory_unavailable"}
		}
		servers, err := traycatalog.Servers(dir)
		if err != nil {
			return response{ID: req.ID, OK: false, Error: err.Error(), ErrorCode: "catalog_load_failed"}
		}
		return response{ID: req.ID, OK: true, CatalogServers: servers}
	case "start", "stop", "status", "release":
		handleMu.Lock()
		defer handleMu.Unlock()
		expireClients()
		return handleConnectionRequest(req)
	case "fetchSub":
		body, headers, err := fetchSub(req.URL)
		if err != nil {
			return response{ID: req.ID, OK: false, Error: err.Error()}
		}
		return response{ID: req.ID, OK: true, Body: body, Headers: headers}
	case "latency":
		ms, err := measureLatency(req.Core, req.Link, req.Config, req.Server)
		if err != nil {
			return response{ID: req.ID, OK: false, Error: err.Error()}
		}
		return response{ID: req.ID, OK: true, MS: ms}
	case "speed":
		speedContext, cancel := context.WithCancel(ctx)
		unregister := registerSpeedTest(req.ClientID, req.ID, cancel)
		defer func() {
			cancel()
			unregister()
		}()
		speed := measureSpeed(speedContext, req.Core, req.Link, req.Config, req.Server,
			req.SpeedTestMB, req.SpeedTimeoutSeconds, req.SpeedTestWorkers)
		return response{
			ID: req.ID, OK: speed.Status == "ok", SpeedMbps: speed.Mbps,
			SpeedStatus: speed.Status, SpeedCategory: speed.Category,
			SpeedReason: speed.Reason, Error: speed.Reason,
		}
	case "cancelSpeed":
		cancelSpeedTests(req.ClientID)
		return response{ID: req.ID, OK: true}
	case "extensionVersion":
		if err := recordExtensionVersion(req.Version); err != nil {
			return response{ID: req.ID, OK: false, Error: err.Error()}
		}
		return response{ID: req.ID, OK: true}
	case "uiTheme":
		if err := saveUIThemePreference(req.ThemeName, req.ThemeMode); err != nil {
			return response{ID: req.ID, OK: false, Error: err.Error()}
		}
		return response{ID: req.ID, OK: true}
	case "uiLanguage":
		if err := saveUILanguagePreference(req.Language); err != nil {
			return response{ID: req.ID, OK: false, Error: err.Error()}
		}
		return response{ID: req.ID, OK: true}
	default:
		return response{ID: req.ID, OK: false, Error: "unknown command: " + req.Cmd}
	}
}

func recordExtensionVersion(version string) error {
	parts := strings.Split(version, ".")
	if len(parts) != 3 {
		return fmt.Errorf("invalid extension version %q", version)
	}
	for _, part := range parts {
		if part == "" {
			return fmt.Errorf("invalid extension version %q", version)
		}
		for _, digit := range part {
			if digit < '0' || digit > '9' {
				return fmt.Errorf("invalid extension version %q", version)
			}
		}
		value, err := strconv.Atoi(part)
		if err != nil || value < 0 {
			return fmt.Errorf("invalid extension version %q", version)
		}
	}
	dir, err := workDir()
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "installed-extension-version-*")
	if err != nil {
		return fmt.Errorf("create extension version file: %w", err)
	}
	tmpPath := file.Name()
	defer os.Remove(tmpPath)
	if _, err := fmt.Fprintln(file, version); err != nil {
		file.Close()
		return fmt.Errorf("write extension version: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close extension version: %w", err)
	}
	if err := os.Rename(tmpPath, filepath.Join(dir, "installed-extension-version.txt")); err != nil {
		return fmt.Errorf("activate extension version: %w", err)
	}
	return nil
}

func handleConnectionRequest(req request) response {
	clientID := req.ClientID
	if clientID == "" {
		clientID = "local"
	}

	switch req.Cmd {
	case "start":
		session := coreSessions[clientID]
		if session == nil {
			session = &coreSession{}
			coreSessions[clientID] = session
		}
		key := connectionKey(req)
		if session.port == 0 || key != session.key {
			session.stopCore()
			_, err := session.startCore(clientID, req.Core, req.Link, req.Config, req.Server)
			if err != nil {
				session.stopCore()
				delete(coreSessions, clientID)
				return response{ID: req.ID, OK: false, Error: err.Error()}
			}
			session.key = key
		}
		if req.Server != nil {
			server := *req.Server
			session.server = &server
		}
		session.lastSeen = time.Now()
		return connectionStatus(req.ID, session, true)
	case "stop", "release":
		if session := coreSessions[clientID]; session != nil {
			session.stopCore()
			delete(coreSessions, clientID)
		}
		return connectionStatus(req.ID, nil, true)
	case "status":
		session := coreSessions[clientID]
		if session != nil {
			session.lastSeen = time.Now()
		}
		return connectionStatus(req.ID, session, true)
	default:
		return response{ID: req.ID, OK: false, Error: "unknown connection command: " + req.Cmd}
	}
}

func connectionStatus(id int, session *coreSession, ok bool) response {
	state := "stopped"
	port := 0
	var server *serverMetadata
	if session != nil && session.port > 0 {
		state = "running"
		port = session.port
		server = session.server
	}
	return response{
		ID:              id,
		OK:              ok,
		Port:            port,
		State:           state,
		ClientConnected: session != nil && session.port > 0,
		Server:          server,
	}
}

func expireClients() {
	now := time.Now()
	for id, session := range coreSessions {
		if now.Sub(session.lastSeen) > clientTimeout || session.coreExited() {
			session.stopCore()
			delete(coreSessions, id)
		}
	}
}

func connectionKey(req request) string {
	prefix := []byte(normalizeCoreName(req.Core) + "\x00")
	var data []byte
	if len(req.Config) > 0 {
		data = append([]byte(nil), req.Config...)
		var config any
		if json.Unmarshal(data, &config) == nil {
			if normalized, err := json.Marshal(config); err == nil {
				data = normalized
			}
		}
	} else {
		data = []byte(strings.TrimSpace(req.Link))
	}
	data = append(prefix, data...)
	var selected any
	if req.Server != nil {
		selected = struct {
			OutboundTag   string `json:"outboundTag,omitempty"`
			OutboundIndex *int   `json:"outboundIndex,omitempty"`
			NodeKey       string `json:"nodeKey,omitempty"`
			NodeIndex     *int   `json:"nodeIndex,omitempty"`
			Host          string `json:"host,omitempty"`
			Port          int    `json:"port,omitempty"`
			ConfigProfile bool   `json:"configProfile,omitempty"`
		}{
			OutboundTag:   req.Server.OutboundTag,
			OutboundIndex: req.Server.OutboundIndex,
			NodeKey:       req.Server.NodeKey,
			NodeIndex:     req.Server.NodeIndex,
			Host:          req.Server.Host,
			Port:          req.Server.Port,
			ConfigProfile: req.Server.ConfigProfile,
		}
	}
	identity, _ := json.Marshal(selected)
	data = append(data, identity...)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// --- subscription fetch ---

// fetchSub скачивает подписку по URL обычным HTTP-клиентом. В отличие от
// браузера, антибот-прокси провайдера (DDoS-Guard/Cloudflare) пропускает такой
// запрос — helper для него неотличим от curl. Тело и заголовки возвращаются
// как есть, разбором формата занимается расширение.
func fetchSub(subURL string) (string, http.Header, error) {
	if subURL == "" {
		return "", nil, fmt.Errorf("пустой URL подписки")
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Get(subURL)
	if err != nil {
		// В URL зашит секретный токен подписки — не тащим его в текст ошибки,
		// оставляем только суть (таймаут / DNS / отказ соединения).
		var uerr *url.Error
		if errors.As(err, &uerr) {
			err = uerr.Err
		}
		return "", nil, fmt.Errorf("не удалось скачать подписку: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", nil, fmt.Errorf("сервер подписки ответил: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20)) // до 8 МБ
	if err != nil {
		return "", nil, fmt.Errorf("ошибка чтения ответа подписки: %v", err)
	}
	return string(data), resp.Header.Clone(), nil
}

// --- latency (пинг через туннель) ---

// measureLatency поднимает выбранное ядро на временном порту для сервера,
// делает GET через его SOCKS до лёгкого эндпоинта и возвращает задержку в мс.
// Работает независимо от активного подключения (свой порт, свой конфиг,
// глобальный процесс подключения не трогает).
func measureLatency(core, link string, raw json.RawMessage, selected *serverMetadata) (int, error) {
	port, cleanup, err := startTestProxy(core, link, raw, selected, "latency")
	if err != nil {
		return 0, err
	}
	defer cleanup()
	return socks5Get(port, "cp.cloudflare.com", 80, "/generate_204", 6*time.Second)
}

// socks5Get открывает соединение к локальному SOCKS5 (без аутентификации),
// делает CONNECT к host:port и HTTP GET, возвращая время round-trip до первой
// строки ответа. Только стандартная библиотека — без x/net/proxy.
func socks5Get(socksPort int, host string, port int, path string, timeout time.Duration) (int, error) {
	conn, start, err := socks5Connect(socksPort, host, port, timeout)
	if err != nil {
		return 0, err
	}
	defer conn.Close()

	httpReq := fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\nUser-Agent: KitsuRay\r\nConnection: close\r\n\r\n", path, host)
	if _, err := conn.Write([]byte(httpReq)); err != nil {
		return 0, err
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return 0, fmt.Errorf("нет ответа через туннель: %v", err)
	}
	elapsed := time.Since(start)

	// "HTTP/1.1 204 No Content"
	fields := strings.Fields(line)
	if len(fields) < 2 || !strings.HasPrefix(fields[0], "HTTP/") {
		return 0, fmt.Errorf("некорректный ответ эндпоинта")
	}
	if code, _ := strconv.Atoi(fields[1]); code >= 400 {
		return 0, fmt.Errorf("эндпоинт вернул %d", code)
	}
	return int(elapsed.Milliseconds()), nil
}

func socks5Connect(socksPort int, host string, port int, timeout time.Duration) (net.Conn, time.Time, error) {
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", socksPort), 2*time.Second)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("нет соединения с прокси: %v", err)
	}
	fail := func(err error) (net.Conn, time.Time, error) {
		_ = conn.Close()
		return nil, time.Time{}, err
	}
	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		return fail(err)
	}

	if _, err := conn.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		return fail(err)
	}
	sel := make([]byte, 2)
	if _, err := io.ReadFull(conn, sel); err != nil {
		return fail(err)
	}
	if sel[0] != 0x05 || sel[1] != 0x00 {
		return fail(fmt.Errorf("socks5: метод аутентификации отклонён"))
	}

	start := time.Now()
	hostBytes := []byte(host)
	req := append([]byte{0x05, 0x01, 0x00, 0x03, byte(len(hostBytes))}, hostBytes...)
	req = append(req, byte(port>>8), byte(port))
	if _, err := conn.Write(req); err != nil {
		return fail(err)
	}
	head := make([]byte, 4)
	if _, err := io.ReadFull(conn, head); err != nil {
		return fail(err)
	}
	if head[0] != 0x05 || head[1] != 0x00 {
		return fail(fmt.Errorf("socks5: соединение отклонено (код %d)", head[1]))
	}
	switch head[3] {
	case 0x01:
		_, err = io.ReadFull(conn, make([]byte, 4+2))
	case 0x04:
		_, err = io.ReadFull(conn, make([]byte, 16+2))
	case 0x03:
		length := make([]byte, 1)
		if _, err = io.ReadFull(conn, length); err == nil {
			_, err = io.ReadFull(conn, make([]byte, int(length[0])+2))
		}
	default:
		return fail(fmt.Errorf("socks5: неизвестный тип адреса"))
	}
	if err != nil {
		return fail(err)
	}
	return conn, start, nil
}

// shortTail — короткий хвост вывода ядра для компактных ошибок (latency).
func shortTail(log *coreOutputLog) string {
	s := strings.TrimSpace(log.String())
	if r := []rune(s); len(r) > 160 {
		s = "…" + string(r[len(r)-160:])
	}
	if s == "" {
		s = "нет вывода"
	}
	return s
}

// --- proxy core lifecycle ---

func (session *coreSession) startCore(clientID, name, link string, raw json.RawMessage, selected *serverMetadata) (int, error) {
	adapter, err := getCoreAdapter(name)
	if err != nil {
		return 0, err
	}
	port, releasePort, err := reserveTestPort()
	if err != nil {
		return 0, fmt.Errorf("не найден свободный порт: %w", err)
	}
	keepPortLease := false
	defer func() {
		if !keepPortLease {
			releasePort()
		}
	}()
	dir, err := workDir()
	if err != nil {
		return 0, err
	}
	runtimeDir, err := os.MkdirTemp(dir, "core-instance-*")
	if err != nil {
		return 0, fmt.Errorf("создание каталога экземпляра ядра: %w", err)
	}
	keepRuntimeDir := false
	defer func() {
		if !keepRuntimeDir {
			_ = os.RemoveAll(runtimeDir)
		}
	}()
	cfgPath, err := writeCoreConfig(adapter, link, raw, selected, port, runtimeDir, "active-config")
	if err != nil {
		return 0, fmt.Errorf("конфиг %s: %w", adapter.Name(), err)
	}
	instanceHash := sha256.Sum256([]byte(clientID))
	coreLogPath := filepath.Join(dir, "logs", fmt.Sprintf("%s-%x.log", adapter.Name(), instanceHash[:6]))
	cmd, coreLog, err := startCoreProcessWithLog(adapter, cfgPath, runtimeDir, coreLogPath)
	if err != nil {
		_ = os.Remove(cfgPath)
		return 0, err
	}

	// cmd.Wait() в фоне: реапит процесс, дописывает вывод в буфер и закрывает
	// канал. Он — единственный владелец Wait; stopCore ждёт этот канал.
	done := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = cmd.Wait()
		if err := coreLog.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "%s\n", err)
		}
		close(done)
	}()

	readyContext, cancelReady := context.WithTimeout(context.Background(), coreReadyTimeout)
	defer cancelReady()
	if err := waitForSOCKSReady(readyContext, port, done); err != nil {
		select {
		case <-done:
			_ = os.Remove(cfgPath)
			return 0, coreStartError(adapter.Name(), waitErr, coreLog)
		default:
		}
		_ = terminateCoreProcess(cmd)
		<-done
		_ = os.Remove(cfgPath)
		return 0, fmt.Errorf("%s не поднял локальный SOCKS за %s: %s",
			adapter.Name(), coreReadyTimeout, shortTail(coreLog))
	}

	session.cmd = cmd
	session.port = port
	session.portRelease = releasePort
	keepPortLease = true
	session.done = done
	session.configPath = cfgPath
	session.runtimeDir = runtimeDir
	keepRuntimeDir = true
	return port, nil
}

func (session *coreSession) stopCore() {
	if session.cmd != nil && session.cmd.Process != nil {
		_ = terminateCoreProcess(session.cmd)
		if session.done != nil {
			<-session.done
		}
	}
	session.cmd = nil
	session.port = 0
	session.done = nil
	if session.portRelease != nil {
		session.portRelease()
		session.portRelease = nil
	}
	if session.configPath != "" {
		_ = os.Remove(session.configPath)
		session.configPath = ""
	}
	if session.runtimeDir != "" {
		_ = os.RemoveAll(session.runtimeDir)
		session.runtimeDir = ""
	}
	session.server = nil
	session.key = ""
}

func (session *coreSession) coreExited() bool {
	if session.cmd == nil || session.done == nil {
		return false
	}
	select {
	case <-session.done:
		return true
	default:
		return false
	}
}

func workDir() (string, error) {
	if workerDataDir != "" {
		if err := migrateLegacyAppDirectory(workerDataDir); err != nil {
			return "", fmt.Errorf("миграция каталога настроек: %w", err)
		}
		return appDirectory(workerDataDir)
	}
	if dir := os.Getenv("KITSURAY_DATA_DIR"); dir != "" {
		return appDirectory(dir)
	}
	if dir := os.Getenv("VLESS_EEVEE_DATA_DIR"); dir != "" {
		return appDirectory(dir)
	}
	return appConfigDir()
}

// --- native messaging framing ---

func readMessage(r io.Reader) (request, error) {
	var length uint32
	if err := binary.Read(r, binary.LittleEndian, &length); err != nil {
		return request{}, err
	}
	if length == 0 || length > 1<<20 {
		return request{}, fmt.Errorf("bad length")
	}
	buf := make([]byte, length)
	if _, err := io.ReadFull(r, buf); err != nil {
		return request{}, err
	}
	var req request
	if err := json.Unmarshal(buf, &req); err != nil {
		return request{}, err
	}
	return req, nil
}

var nativeWriteMu sync.Mutex

func writeMessage(w io.Writer, v any) {
	nativeWriteMu.Lock()
	defer nativeWriteMu.Unlock()
	data, _ := json.Marshal(v)
	_ = binary.Write(w, binary.LittleEndian, uint32(len(data)))
	_, _ = w.Write(data)
}
