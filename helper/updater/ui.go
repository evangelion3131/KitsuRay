package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	uiTokenHeader      = "X-Updater-Token"
	uiHeartbeatTimeout = 60 * time.Second
	uiLockFileName     = "updater-ui.lock"
	uiHistoryLimit     = 128
	uiOperationTimeout = 20 * time.Minute
	uiLockWaitAttempts = 30
	uiLockWaitInterval = 50 * time.Millisecond
)

type uiInstanceRecord struct {
	PID   int    `json:"pid"`
	Host  string `json:"host"`
	Token string `json:"token"`
}

type uiStatus struct {
	Directory       string            `json:"directory"`
	DataDirectory   string            `json:"data_directory"`
	ConfigDirectory string            `json:"config_directory"`
	ReleaseSource   string            `json:"release_source,omitempty"`
	ExtensionDir    string            `json:"extension_dir"`
	Installed       map[string]string `json:"installed"`
	Writable        map[string]bool   `json:"writable"`
	Errors          map[string]string `json:"errors,omitempty"`
	ExtensionDirSet bool              `json:"extension_dir_set"`
}

type uiUpdateResult struct {
	UpdateResult
	ReleaseNotes string `json:"release_notes,omitempty"`
}

type uiEvent struct {
	ID   uint64          `json:"id"`
	Name string          `json:"name"`
	Data json.RawMessage `json:"data"`
}

type uiEventHub struct {
	mu          sync.Mutex
	nextID      uint64
	history     []uiEvent
	subscribers map[chan uiEvent]struct{}
}

func newUIEventHub() *uiEventHub {
	return &uiEventHub{subscribers: make(map[chan uiEvent]struct{})}
}

func (hub *uiEventHub) publish(name string, data any) {
	raw, err := json.Marshal(data)
	if err != nil {
		raw = []byte(`{"error":"could not encode event"}`)
		name = "error"
	}
	hub.mu.Lock()
	defer hub.mu.Unlock()
	hub.nextID++
	event := uiEvent{ID: hub.nextID, Name: name, Data: raw}
	hub.history = append(hub.history, event)
	if len(hub.history) > uiHistoryLimit {
		hub.history = append([]uiEvent(nil), hub.history[len(hub.history)-uiHistoryLimit:]...)
	}
	for subscriber := range hub.subscribers {
		select {
		case subscriber <- event:
		default:
		}
	}
}

func (hub *uiEventHub) subscribe(after uint64) ([]uiEvent, <-chan uiEvent, func()) {
	hub.mu.Lock()
	defer hub.mu.Unlock()
	initial := make([]uiEvent, 0, len(hub.history))
	for _, event := range hub.history {
		if event.ID > after {
			initial = append(initial, event)
		}
	}
	channel := make(chan uiEvent, 32)
	hub.subscribers[channel] = struct{}{}
	cancel := func() {
		hub.mu.Lock()
		delete(hub.subscribers, channel)
		hub.mu.Unlock()
	}
	return initial, channel, cancel
}

type uiApplication struct {
	options          operationOptions
	expectedHost     string
	token            string
	heartbeatTimeout time.Duration
	monitorInterval  time.Duration
	picker           func() (string, error)
	runner           func(context.Context, operationOptions) (UpdateResult, int, error)
	events           *uiEventHub
	mu               sync.Mutex
	busy             bool
	applying         bool
	lastHeartbeat    time.Time
}

func newUIApplication(options operationOptions, host, token string) *uiApplication {
	return &uiApplication{
		options:          options,
		expectedHost:     host,
		token:            token,
		heartbeatTimeout: uiHeartbeatTimeout,
		monitorInterval:  5 * time.Second,
		picker:           chooseExtensionDirectory,
		runner:           runOperation,
		events:           newUIEventHub(),
		lastHeartbeat:    time.Now(),
	}
}

func runUICommand(arguments []string, stdout, stderr *os.File) int {
	flags := flag.NewFlagSet("vless-eevee-updater ui", flag.ContinueOnError)
	flags.SetOutput(stderr)
	directory := flags.String("dir", "", "worker and core installation directory")
	extensionDir := flags.String("extension-dir", "", "unpacked Chrome extension directory")
	releaseURL := flags.String("release-url", "", "base URL for release files (HTTPS or loopback HTTP)")
	dataDir := flags.String("data-dir", "", "worker data directory used when restarting it")
	configDir := flags.String("config-dir", "", "updater settings, log, and lock directory")
	if err := flags.Parse(arguments); err != nil {
		if err == flag.ErrHelp {
			return exitOK
		}
		return exitInstall
	}
	if *directory == "" {
		fmt.Fprintln(stderr, "--dir is required")
		return exitInstall
	}
	resolvedReleaseURL, err := releaseSourceFromEnvironment(*releaseURL)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitInstall
	}
	resolvedConfigDir := *configDir
	if resolvedConfigDir == "" {
		userConfig, err := os.UserConfigDir()
		if err != nil {
			fmt.Fprintln(stderr, err)
			return exitPermission
		}
		resolvedConfigDir = filepath.Join(userConfig, "vless-eevee")
	}
	resolvedConfigDir, err = filepath.Abs(resolvedConfigDir)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitInstall
	}
	resolvedDirectory, err := filepath.Abs(*directory)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitInstall
	}
	resolvedDataDir := *dataDir
	if resolvedDataDir != "" {
		resolvedDataDir, err = filepath.Abs(resolvedDataDir)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return exitInstall
		}
	}
	if err := os.MkdirAll(resolvedConfigDir, 0700); err != nil {
		fmt.Fprintln(stderr, err)
		return exitPermission
	}
	options := operationOptions{
		Directory:       resolvedDirectory,
		DataDirectory:   resolvedDataDir,
		ConfigDirectory: resolvedConfigDir,
		ExtensionDir:    *extensionDir,
		ReleaseURL:      resolvedReleaseURL,
		Mode:            "check",
	}
	lockPath := filepath.Join(resolvedConfigDir, uiLockFileName)
	if existingURL, found, err := findExistingUI(lockPath); err != nil {
		fmt.Fprintln(stderr, err)
		return exitInstall
	} else if found {
		return writeUIURL(stdout, existingURL)
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitInstall
	}
	host := listener.Addr().String()
	token, err := newUIToken()
	if err != nil {
		listener.Close()
		fmt.Fprintln(stderr, err)
		return exitInstall
	}
	record := uiInstanceRecord{PID: os.Getpid(), Host: host, Token: token}
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		listener.Close()
		if os.IsExist(err) {
			existingURL, found, lookupErr := findExistingUI(lockPath)
			if lookupErr == nil && found {
				return writeUIURL(stdout, existingURL)
			}
		}
		fmt.Fprintln(stderr, fmt.Errorf("create updater UI lock: %w", err))
		return exitInstall
	}
	encoderErr := json.NewEncoder(lock).Encode(record)
	if encoderErr == nil {
		encoderErr = lock.Sync()
	}
	if closeErr := lock.Close(); encoderErr == nil {
		encoderErr = closeErr
	}
	if encoderErr != nil {
		listener.Close()
		os.Remove(lockPath)
		fmt.Fprintln(stderr, fmt.Errorf("write updater UI lock: %w", encoderErr))
		return exitInstall
	}
	defer removeUIInstanceLock(lockPath, record)

	application := newUIApplication(options, host, token)
	server := &http.Server{
		Handler:           application,
		ReadHeaderTimeout: 5 * time.Second,
	}
	serveDone := make(chan error, 1)
	go func() {
		serveDone <- server.Serve(listener)
	}()
	shutdownDone := make(chan struct{})
	stopMonitor := make(chan struct{})
	go application.monitor(server, shutdownDone, stopMonitor)
	address := "http://" + host + "/?t=" + url.QueryEscape(token)
	if code := writeUIURL(stdout, address); code != exitOK {
		shutdownUI(server)
		close(stopMonitor)
		<-shutdownDone
		return code
	}
	exitCode := exitOK
	select {
	case <-shutdownDone:
	case serveErr := <-serveDone:
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			fmt.Fprintln(stderr, serveErr)
			exitCode = exitInstall
		}
		shutdownUI(server)
		close(stopMonitor)
		<-shutdownDone
	}
	return exitCode
}

func writeUIURL(stdout *os.File, address string) int {
	if err := json.NewEncoder(stdout).Encode(struct {
		URL string `json:"url"`
	}{URL: address}); err != nil {
		return exitInstall
	}
	return exitOK
}

func newUIToken() (string, error) {
	data := make([]byte, 32)
	if _, err := rand.Read(data); err != nil {
		return "", fmt.Errorf("generate updater UI token: %w", err)
	}
	return hex.EncodeToString(data), nil
}

func removeUIInstanceLock(path string, expected uiInstanceRecord) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var actual uiInstanceRecord
	if json.Unmarshal(data, &actual) == nil && actual.PID == expected.PID && actual.Token == expected.Token {
		_ = os.Remove(path)
	}
}

func findExistingUI(lockPath string) (string, bool, error) {
	for attempt := 0; attempt < uiLockWaitAttempts; attempt++ {
		data, err := os.ReadFile(lockPath)
		if os.IsNotExist(err) {
			return "", false, nil
		}
		if err != nil {
			return "", false, fmt.Errorf("read updater UI lock: %w", err)
		}
		var record uiInstanceRecord
		if json.Unmarshal(data, &record) == nil && validUIRecord(record) {
			if !processExists(record.PID) {
				if err := os.Remove(lockPath); err != nil && !os.IsNotExist(err) {
					return "", false, fmt.Errorf("remove stale updater UI lock: %w", err)
				}
				return "", false, nil
			}
			if probeUIInstance(record) {
				return uiURL(record), true, nil
			}
			time.Sleep(uiLockWaitInterval)
			continue
		}
		info, statErr := os.Stat(lockPath)
		if statErr != nil && !os.IsNotExist(statErr) {
			return "", false, fmt.Errorf("inspect updater UI lock: %w", statErr)
		}
		if statErr == nil && time.Since(info.ModTime()) < time.Second {
			time.Sleep(uiLockWaitInterval)
			continue
		}
		if err := os.Remove(lockPath); err != nil && !os.IsNotExist(err) {
			return "", false, fmt.Errorf("remove invalid updater UI lock: %w", err)
		}
		return "", false, nil
	}
	return "", false, fmt.Errorf("updater UI lock exists but its server is not responding")
}

func validUIRecord(record uiInstanceRecord) bool {
	if record.PID <= 0 || len(record.Token) != 64 {
		return false
	}
	ip, port, err := net.SplitHostPort(record.Host)
	if err != nil || ip != "127.0.0.1" {
		return false
	}
	number, err := strconv.Atoi(port)
	return err == nil && number > 0 && number <= 65535
}

func uiURL(record uiInstanceRecord) string {
	return "http://" + record.Host + "/?t=" + url.QueryEscape(record.Token)
}

func probeUIInstance(record uiInstanceRecord) bool {
	request, err := http.NewRequest(http.MethodGet, "http://"+record.Host+"/api/ping", nil)
	if err != nil {
		return false
	}
	request.Header.Set(uiTokenHeader, record.Token)
	client := &http.Client{Timeout: 300 * time.Millisecond}
	response, err := client.Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	return response.StatusCode == http.StatusNoContent
}

func (application *uiApplication) monitor(server *http.Server, done chan<- struct{}, stop <-chan struct{}) {
	interval := application.monitorInterval
	if interval <= 0 {
		interval = 5 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	defer close(done)
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			application.mu.Lock()
			idle := time.Since(application.lastHeartbeat) > application.heartbeatTimeout
			applying := application.applying
			application.mu.Unlock()
			if idle && !applying {
				shutdownUI(server)
				return
			}
		}
	}
}

func shutdownUI(server *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)
}

func (application *uiApplication) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	writer.Header().Set("X-Content-Type-Options", "nosniff")
	writer.Header().Set("Referrer-Policy", "no-referrer")
	if request.Host != application.expectedHost {
		http.Error(writer, "forbidden host", http.StatusForbidden)
		return
	}
	if request.URL.Path == "/favicon.ico" {
		if request.Method != http.MethodGet && request.Method != http.MethodHead {
			methodNotAllowed(writer)
			return
		}
		writer.Header().Set("Content-Type", "image/png")
		writer.Header().Set("Cache-Control", "public, max-age=86400")
		writer.WriteHeader(http.StatusOK)
		if request.Method == http.MethodGet {
			_, _ = writer.Write(updaterUIFavicon)
		}
		return
	}
	if request.URL.Path == "/" {
		if request.Method != http.MethodGet {
			http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if subtle.ConstantTimeCompare([]byte(request.URL.Query().Get("t")), []byte(application.token)) != 1 {
			http.Error(writer, "forbidden", http.StatusForbidden)
			return
		}
		writer.Header().Set("Content-Type", "text/html; charset=utf-8")
		writer.Header().Set("Cache-Control", "no-store")
		writer.Header().Set("Content-Security-Policy", "default-src 'none'; connect-src 'self'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		writer.WriteHeader(http.StatusOK)
		_, _ = writer.Write(updaterUIPage)
		return
	}
	if !strings.HasPrefix(request.URL.Path, "/api/") {
		http.NotFound(writer, request)
		return
	}
	if !application.authorizeAPI(writer, request) {
		return
	}
	switch request.URL.Path {
	case "/api/ping":
		if request.Method != http.MethodGet {
			methodNotAllowed(writer)
			return
		}
		writer.WriteHeader(http.StatusNoContent)
	case "/api/status":
		if request.Method != http.MethodGet {
			methodNotAllowed(writer)
			return
		}
		application.handleStatus(writer)
	case "/api/settings":
		switch request.Method {
		case http.MethodGet:
			application.handleGetSettings(writer)
		case http.MethodPost:
			application.handlePostSettings(writer, request)
		default:
			methodNotAllowed(writer)
		}
	case "/api/heartbeat":
		if request.Method != http.MethodPost {
			methodNotAllowed(writer)
			return
		}
		application.mu.Lock()
		application.lastHeartbeat = time.Now()
		application.mu.Unlock()
		writeJSONResponse(writer, http.StatusOK, map[string]bool{"ok": true})
	case "/api/check":
		if request.Method != http.MethodPost {
			methodNotAllowed(writer)
			return
		}
		application.handleCheck(writer, request)
	case "/api/apply":
		if request.Method != http.MethodPost {
			methodNotAllowed(writer)
			return
		}
		application.handleApply(writer)
	case "/api/events":
		if request.Method != http.MethodGet {
			methodNotAllowed(writer)
			return
		}
		application.handleEvents(writer, request)
	case "/api/pick-folder":
		if request.Method != http.MethodPost {
			methodNotAllowed(writer)
			return
		}
		application.handlePickFolder(writer)
	default:
		http.NotFound(writer, request)
	}
}

func (application *uiApplication) authorizeAPI(writer http.ResponseWriter, request *http.Request) bool {
	if request.Host != application.expectedHost {
		http.Error(writer, "forbidden host", http.StatusForbidden)
		return false
	}
	origin := request.Header.Get("Origin")
	if request.Method == http.MethodPost && origin == "" {
		http.Error(writer, "origin required", http.StatusForbidden)
		return false
	}
	if origin != "" && origin != "http://"+application.expectedHost {
		http.Error(writer, "forbidden origin", http.StatusForbidden)
		return false
	}
	if subtle.ConstantTimeCompare([]byte(request.Header.Get(uiTokenHeader)), []byte(application.token)) != 1 {
		http.Error(writer, "unauthorized", http.StatusUnauthorized)
		return false
	}
	return true
}

func methodNotAllowed(writer http.ResponseWriter) {
	http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
}

func writeJSONResponse(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.Header().Set("Cache-Control", "no-store")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(value)
}

func writeAPIError(writer http.ResponseWriter, status int, err error) {
	writeJSONResponse(writer, status, map[string]string{"error": err.Error()})
}

func (application *uiApplication) handleStatus(writer http.ResponseWriter) {
	directory, err := filepath.Abs(application.options.Directory)
	if err != nil {
		writeAPIError(writer, http.StatusInternalServerError, err)
		return
	}
	versions, _, readErr := readComponents(directory)
	componentErrors := make(map[string]string)
	if readErr != nil {
		componentErrors["installation"] = readErr.Error()
		versions = ComponentVersions{}
	}
	if versions.Cores == nil {
		versions.Cores = map[string]string{}
	}
	if versions.Geo == nil {
		versions.Geo = map[string]string{}
	}
	extensionDir, err := application.extensionDirectory()
	if err != nil {
		writeAPIError(writer, http.StatusInternalServerError, err)
		return
	}
	if extensionDir != "" {
		versions.Extension, err = readExtensionVersion(extensionDir)
	}
	if err != nil {
		componentErrors["extension"] = err.Error()
	}
	installed := map[string]string{
		"helper":    versions.Helper,
		"xray":      versions.Cores["xray"],
		"sing-box":  versions.Cores["sing-box"],
		"mihomo":    versions.Cores["mihomo"],
		"geoip":     versions.Geo["geoip"],
		"geosite":   versions.Geo["geosite"],
		"extension": versions.Extension,
	}
	writable := make(map[string]bool)
	for _, name := range []string{"helper", "xray", "sing-box", "mihomo", "geoip", "geosite"} {
		writable[name] = directoryWritable(directory) == nil
	}
	dataDirectory := application.options.DataDirectory
	if dataDirectory == "" {
		dataDirectory = application.options.ConfigDirectory
	}
	writable["data"] = directoryWritable(dataDirectory) == nil
	writable["config"] = directoryWritable(application.options.ConfigDirectory) == nil
	if extensionDir != "" {
		writable["extension"] = directoryWritable(extensionDir) == nil
	}
	writeJSONResponse(writer, http.StatusOK, uiStatus{
		Directory:       directory,
		DataDirectory:   dataDirectory,
		ConfigDirectory: application.options.ConfigDirectory,
		ReleaseSource:   application.options.ReleaseURL,
		ExtensionDir:    extensionDir,
		Installed:       installed,
		Writable:        writable,
		Errors:          componentErrors,
		ExtensionDirSet: extensionDir != "",
	})
}

func (application *uiApplication) extensionDirectory() (string, error) {
	application.mu.Lock()
	explicit := application.options.ExtensionDir
	application.mu.Unlock()
	config, err := loadUpdaterConfig(application.options.ConfigDirectory)
	if err != nil {
		return "", err
	}
	return replacementTarget("", explicit, config), nil
}

func (application *uiApplication) handleGetSettings(writer http.ResponseWriter) {
	directory, err := application.extensionDirectory()
	if err != nil {
		writeAPIError(writer, http.StatusInternalServerError, err)
		return
	}
	writeJSONResponse(writer, http.StatusOK, UpdaterConfig{ExtensionDir: directory})
}

func (application *uiApplication) handlePostSettings(writer http.ResponseWriter, request *http.Request) {
	if !application.beginOperation(false) {
		writeAPIError(writer, http.StatusConflict, errors.New("an updater operation is already running"))
		return
	}
	defer application.endOperation()
	request.Body = http.MaxBytesReader(writer, request.Body, 64<<10)
	var settings UpdaterConfig
	if err := json.NewDecoder(request.Body).Decode(&settings); err != nil {
		writeAPIError(writer, http.StatusBadRequest, fmt.Errorf("decode settings: %w", err))
		return
	}
	directory, err := validateExtensionDirectory(settings.ExtensionDir)
	if err != nil {
		writeAPIError(writer, http.StatusBadRequest, err)
		return
	}
	config, err := loadUpdaterConfig(application.options.ConfigDirectory)
	if err != nil {
		writeAPIError(writer, http.StatusInternalServerError, err)
		return
	}
	config.ExtensionDir = directory
	if err := os.MkdirAll(application.options.ConfigDirectory, 0700); err != nil {
		writeAPIError(writer, http.StatusInternalServerError, err)
		return
	}
	if err := writeJSONAtomic(application.options.ConfigDirectory, "updater.json", config); err != nil {
		writeAPIError(writer, classifyFilesystemError(err), err)
		return
	}
	application.mu.Lock()
	application.options.ExtensionDir = ""
	application.mu.Unlock()
	writeJSONResponse(writer, http.StatusOK, UpdaterConfig{ExtensionDir: directory})
}

func validateExtensionDirectory(directory string) (string, error) {
	directory = strings.TrimSpace(directory)
	if directory == "" {
		return "", nil
	}
	absolute, err := filepath.Abs(directory)
	if err != nil {
		return "", fmt.Errorf("resolve extension directory: %w", err)
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return "", fmt.Errorf("inspect extension directory: %w", err)
	}
	if !info.IsDir() {
		return "", errors.New("extension path is not a directory")
	}
	if _, err := readExtensionVersion(absolute); err != nil {
		return "", fmt.Errorf("extension directory must contain a valid manifest.json: %w", err)
	}
	return absolute, nil
}

func (application *uiApplication) operationOptions(mode string) operationOptions {
	application.mu.Lock()
	options := application.options
	application.mu.Unlock()
	options.Mode = mode
	return options
}

func (application *uiApplication) beginOperation(apply bool) bool {
	application.mu.Lock()
	defer application.mu.Unlock()
	if application.busy {
		return false
	}
	application.busy = true
	application.applying = apply
	return true
}

func (application *uiApplication) endOperation() {
	application.mu.Lock()
	application.busy = false
	application.applying = false
	application.mu.Unlock()
}

func (application *uiApplication) executeOperation(ctx context.Context, options operationOptions) (UpdateResult, int, error) {
	if options.ReleaseURL != "" {
		application.appendLog("release_source=" + options.ReleaseURL)
	}
	lock, err := acquireUpdaterLock(filepath.Join(options.ConfigDirectory, "updater.lock"))
	if err != nil {
		return UpdateResult{Components: map[string]ComponentStatus{}, ReleaseSource: options.ReleaseURL}, exitInstall, err
	}
	defer releaseUpdaterLock(lock)
	result, code, err := application.runner(ctx, options)
	if options.ReleaseURL != "" {
		result.ReleaseSource = options.ReleaseURL
	}
	return result, code, err
}

func (application *uiApplication) handleCheck(writer http.ResponseWriter, request *http.Request) {
	if !application.beginOperation(false) {
		writeAPIError(writer, http.StatusConflict, errors.New("an updater operation is already running"))
		return
	}
	defer application.endOperation()
	ctx, cancel := context.WithTimeout(request.Context(), uiOperationTimeout)
	defer cancel()
	result, _, err := application.executeOperation(ctx, application.operationOptions("check"))
	if err != nil {
		result.Error = err.Error()
	}
	writeJSONResponse(writer, http.StatusOK, uiUpdateResult{
		UpdateResult: result,
		ReleaseNotes: result.ReleaseNotes,
	})
}

func (application *uiApplication) handleApply(writer http.ResponseWriter) {
	if !application.beginOperation(true) {
		writeAPIError(writer, http.StatusConflict, errors.New("an updater operation is already running"))
		return
	}
	application.events.publish("progress", map[string]string{"message": "Обновление запущено"})
	writeJSONResponse(writer, http.StatusAccepted, map[string]bool{"accepted": true})
	go func() {
		defer application.endOperation()
		options := application.operationOptions("apply")
		options.Progress = func(message string) {
			application.events.publish("progress", map[string]string{"message": message})
			application.appendLog(message)
		}
		ctx, cancel := context.WithTimeout(context.Background(), uiOperationTimeout)
		defer cancel()
		result, code, err := application.executeOperation(ctx, options)
		if err != nil {
			result.Error = err.Error()
			application.appendLog("ERROR " + err.Error())
		}
		componentNames := make([]string, 0, len(result.Components))
		for name := range result.Components {
			componentNames = append(componentNames, name)
		}
		sort.Strings(componentNames)
		for _, name := range componentNames {
			component := result.Components[name]
			message := fmt.Sprintf("%s: %s", name, component.Status)
			if component.Error != "" {
				message += ": " + component.Error
			}
			application.events.publish("log", map[string]string{"message": message})
			application.appendLog(message)
		}
		application.events.publish("complete", map[string]any{
			"result":    uiUpdateResult{UpdateResult: result, ReleaseNotes: result.ReleaseNotes},
			"exit_code": code,
		})
	}()
}

func (application *uiApplication) appendLog(message string) {
	file, err := os.OpenFile(filepath.Join(application.options.ConfigDirectory, "updater.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		application.events.publish("log_error", map[string]string{"error": err.Error()})
		return
	}
	_, writeErr := fmt.Fprintf(file, "%s %s\n", time.Now().Format(time.RFC3339), message)
	closeErr := file.Close()
	if writeErr != nil {
		application.events.publish("log_error", map[string]string{"error": writeErr.Error()})
	} else if closeErr != nil {
		application.events.publish("log_error", map[string]string{"error": closeErr.Error()})
	}
}

func (application *uiApplication) handleEvents(writer http.ResponseWriter, request *http.Request) {
	flusher, ok := writer.(http.Flusher)
	if !ok {
		writeAPIError(writer, http.StatusInternalServerError, errors.New("streaming is not supported"))
		return
	}
	after, _ := strconv.ParseUint(request.Header.Get("Last-Event-ID"), 10, 64)
	initial, channel, unsubscribe := application.events.subscribe(after)
	defer unsubscribe()
	writer.Header().Set("Content-Type", "text/event-stream")
	writer.Header().Set("Cache-Control", "no-cache, no-store")
	writer.Header().Set("Connection", "keep-alive")
	writer.Header().Set("X-Accel-Buffering", "no")
	writer.WriteHeader(http.StatusOK)
	for _, event := range initial {
		if !writeSSEEvent(writer, event) {
			return
		}
	}
	flusher.Flush()
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-request.Context().Done():
			return
		case event := <-channel:
			if !writeSSEEvent(writer, event) {
				return
			}
			flusher.Flush()
		case <-ticker.C:
			if _, err := io.WriteString(writer, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func writeSSEEvent(writer io.Writer, event uiEvent) bool {
	_, err := fmt.Fprintf(writer, "id: %d\nevent: %s\ndata: %s\n\n", event.ID, event.Name, event.Data)
	return err == nil
}

func (application *uiApplication) handlePickFolder(writer http.ResponseWriter) {
	directory, err := application.picker()
	if err != nil {
		writeAPIError(writer, http.StatusInternalServerError, err)
		return
	}
	if directory == "" {
		writeJSONResponse(writer, http.StatusOK, UpdaterConfig{})
		return
	}
	absolute, err := validateExtensionDirectory(directory)
	if err != nil {
		writeAPIError(writer, http.StatusBadRequest, err)
		return
	}
	writeJSONResponse(writer, http.StatusOK, UpdaterConfig{ExtensionDir: absolute})
}

func chooseExtensionDirectory() (string, error) {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		script := `Add-Type -AssemblyName System.Windows.Forms; $dialog = New-Object System.Windows.Forms.FolderBrowserDialog; if ($dialog.ShowDialog() -eq "OK") { [Console]::Write($dialog.SelectedPath) }`
		command = exec.Command("powershell.exe", "-NoProfile", "-STA", "-Command", script)
	case "darwin":
		command = exec.Command("osascript", "-e", `POSIX path of (choose folder with prompt "Выберите папку распакованного расширения")`)
	default:
		if zenity, err := exec.LookPath("zenity"); err == nil {
			command = exec.Command(zenity, "--file-selection", "--directory", "--title=Папка распакованного расширения")
		} else if kdialog, err := exec.LookPath("kdialog"); err == nil {
			command = exec.Command(kdialog, "--getexistingdirectory", ".", "--title", "Папка распакованного расширения")
		} else {
			return "", errors.New("для выбора папки в Linux требуется zenity или kdialog")
		}
	}
	output, err := command.Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 1 {
			return "", nil
		}
		return "", fmt.Errorf("choose extension directory: %w", err)
	}
	return strings.TrimSpace(string(output)), nil
}
