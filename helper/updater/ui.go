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
	"path/filepath"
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
	Directory            string            `json:"directory"`
	DataDirectory        string            `json:"data_directory"`
	ConfigDirectory      string            `json:"config_directory"`
	ReleaseSource        string            `json:"release_source,omitempty"`
	UseUnpackedExtension bool              `json:"use_unpacked_extension"`
	UnpackedExtensionDir string            `json:"unpacked_extension_dir,omitempty"`
	Installed            map[string]string `json:"installed"`
	Writable             map[string]bool   `json:"writable"`
	Errors               map[string]string `json:"errors,omitempty"`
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
	language         string
	theme            updaterUITheme
	heartbeatTimeout time.Duration
	monitorInterval  time.Duration
	runner           func(context.Context, operationOptions) (UpdateResult, int, error)
	folderPicker     func(context.Context) (string, error)
	events           *uiEventHub
	mu               sync.Mutex
	busy             bool
	applying         bool
	lastHeartbeat    time.Time
	focusWindow      func()
	closeWindow      func()
}

func newUIApplication(options operationOptions, host, token string) *uiApplication {
	return &uiApplication{
		options:          options,
		expectedHost:     host,
		token:            token,
		heartbeatTimeout: uiHeartbeatTimeout,
		monitorInterval:  5 * time.Second,
		runner:           runOperation,
		folderPicker:     showDirectoryPicker,
		events:           newUIEventHub(),
		lastHeartbeat:    time.Now(),
		language:         "en",
		theme:            updaterUITheme{Name: "classic", Mode: "dark"},
	}
}

func (application *uiApplication) setWindowCallbacks(focus, close func()) {
	application.mu.Lock()
	application.focusWindow = focus
	application.closeWindow = close
	application.mu.Unlock()
}

func (application *uiApplication) focusWindowIfOpen() {
	application.mu.Lock()
	focus := application.focusWindow
	application.mu.Unlock()
	if focus != nil {
		focus()
	}
}

func (application *uiApplication) closeWindowIfOpen() {
	application.mu.Lock()
	closeWindow := application.closeWindow
	application.mu.Unlock()
	if closeWindow != nil {
		closeWindow()
	}
}

func runUICommand(arguments []string, stdout, stderr *os.File) int {
	flags := flag.NewFlagSet("kitsuray-updater ui", flag.ContinueOnError)
	flags.SetOutput(stderr)
	directory := flags.String("dir", "", "worker and core installation directory")
	extensionDir := flags.String("extension-dir", "", "путь к распакованному расширению")
	releaseURL := flags.String("release-url", "", "base URL for release files (HTTPS or loopback HTTP)")
	dataDir := flags.String("data-dir", "", "worker data directory used when restarting it")
	configDir := flags.String("config-dir", "", "updater settings, log, and lock directory")
	language := flags.String("language", "en", "UI language (en or ru)")
	themeName := flags.String("theme", "classic", "UI theme")
	themeMode := flags.String("theme-mode", "dark", "UI theme mode")
	if err := flags.Parse(arguments); err != nil {
		if err == flag.ErrHelp {
			return exitOK
		}
		return exitInstall
	}
	if *extensionDir != "" {
		fmt.Fprintln(stderr, "--extension-dir is ignored by the UI command; use the updater CLI to configure unpacked extension updates.")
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
		resolvedConfigDir, err = defaultAppConfigDir()
		if err != nil {
			fmt.Fprintln(stderr, err)
			return exitPermission
		}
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
	config, configErr := loadUpdaterConfig(resolvedConfigDir)
	if configErr != nil {
		fmt.Fprintln(stderr, configErr)
		return exitInstall
	}
	options := operationOptions{
		Directory:            resolvedDirectory,
		DataDirectory:        resolvedDataDir,
		ConfigDirectory:      resolvedConfigDir,
		ReleaseURL:           resolvedReleaseURL,
		Mode:                 "check",
		UseUnpackedExtension: config.UseUnpackedExtension,
		UnpackedExtensionDir: config.UnpackedExtensionDir,
	}
	theme := updaterUITheme{Name: *themeName, Mode: *themeMode}
	if *language != "en" && *language != "ru" {
		fmt.Fprintln(stderr, "unsupported UI language")
		return exitInstall
	}
	if !validUpdaterTheme(theme) {
		fmt.Fprintln(stderr, "unsupported UI theme")
		return exitInstall
	}
	lockPath := filepath.Join(resolvedConfigDir, uiLockFileName)
	if existingURL, found, err := findExistingUI(lockPath); err != nil {
		fmt.Fprintln(stderr, err)
		return exitInstall
	} else if found {
		if err := activateExistingUI(existingURL); err != nil {
			fmt.Fprintln(stderr, err)
			return exitInstall
		}
		return writeUIReady(stdout)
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
				if err := activateExistingUI(existingURL); err != nil {
					fmt.Fprintln(stderr, err)
					return exitInstall
				}
				return writeUIReady(stdout)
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
	application.language = *language
	application.theme = theme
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
	if err := runGTKUpdaterUI(application, host, token, *language, theme, stdout); err != nil {
		fmt.Fprintln(stderr, err)
		shutdownUI(server)
		close(stopMonitor)
		<-shutdownDone
		return exitInstall
	}
	shutdownUI(server)
	close(stopMonitor)
	<-shutdownDone
	select {
	case serveErr := <-serveDone:
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			fmt.Fprintln(stderr, serveErr)
			return exitInstall
		}
	default:
	}
	return exitOK
}

func writeUIReady(stdout *os.File) int {
	if err := json.NewEncoder(stdout).Encode(struct {
		Ready bool `json:"ready"`
	}{Ready: true}); err != nil {
		return exitInstall
	}
	return exitOK
}

func activateExistingUI(rawURL string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "http" || parsed.Path != "/" ||
		parsed.User != nil || parsed.Hostname() != "127.0.0.1" ||
		parsed.Query().Get("t") == "" {
		return fmt.Errorf("existing updater instance returned an invalid local address")
	}
	request, err := http.NewRequest(http.MethodPost, "http://"+parsed.Host+"/api/focus", nil)
	if err != nil {
		return err
	}
	token := parsed.Query().Get("t")
	request.Header.Set(uiTokenHeader, token)
	request.Header.Set("Origin", "http://"+parsed.Host)
	response, err := (&http.Client{Timeout: time.Second}).Do(request)
	if err != nil {
		return fmt.Errorf("activate existing updater window: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("activate existing updater window: HTTP %d", response.StatusCode)
	}
	return nil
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
				application.closeWindowIfOpen()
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
	case "/api/focus":
		if request.Method != http.MethodPost {
			methodNotAllowed(writer)
			return
		}
		application.focusWindowIfOpen()
		writeJSONResponse(writer, http.StatusOK, map[string]bool{"ok": true})
	case "/api/status":
		if request.Method != http.MethodGet {
			methodNotAllowed(writer)
			return
		}
		application.handleStatus(writer)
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
	case "/api/config":
		if request.Method != http.MethodPost {
			methodNotAllowed(writer)
			return
		}
		application.handleConfig(writer, request)
	case "/api/select-folder":
		if request.Method != http.MethodPost {
			methodNotAllowed(writer)
			return
		}
		application.handleSelectFolder(writer, request)
	case "/api/events":
		if request.Method != http.MethodGet {
			methodNotAllowed(writer)
			return
		}
		application.handleEvents(writer, request)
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

func (application *uiApplication) handleConfig(writer http.ResponseWriter, request *http.Request) {
	var config UpdaterConfig
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		writeAPIError(writer, http.StatusBadRequest, err)
		return
	}
	if config.UseUnpackedExtension {
		if strings.TrimSpace(config.UnpackedExtensionDir) == "" {
			writeAPIError(writer, http.StatusBadRequest, errors.New("укажите путь к распакованному расширению"))
			return
		}
		absolute, err := filepath.Abs(config.UnpackedExtensionDir)
		if err != nil {
			writeAPIError(writer, http.StatusBadRequest, err)
			return
		}
		resolved, err := filepath.EvalSymlinks(absolute)
		if err != nil {
			writeAPIError(writer, http.StatusBadRequest, fmt.Errorf("проверить папку распакованного расширения: %w", err))
			return
		}
		config.UnpackedExtensionDir = resolved
	}
	if err := saveUpdaterConfig(application.options.ConfigDirectory, config); err != nil {
		writeAPIError(writer, http.StatusInternalServerError, err)
		return
	}
	application.mu.Lock()
	application.options.UseUnpackedExtension = config.UseUnpackedExtension
	application.options.UnpackedExtensionDir = config.UnpackedExtensionDir
	application.mu.Unlock()
	writeJSONResponse(writer, http.StatusOK, map[string]bool{"ok": true})
}

func (application *uiApplication) handleSelectFolder(writer http.ResponseWriter, request *http.Request) {
	picker := application.folderPicker
	if picker == nil {
		picker = showDirectoryPicker
	}
	directory, err := picker(request.Context())
	if err != nil {
		writeAPIError(writer, http.StatusBadRequest, err)
		return
	}
	resolved, err := filepath.EvalSymlinks(directory)
	if err != nil {
		writeAPIError(writer, http.StatusBadRequest, err)
		return
	}
	if err := validateDirectoryAndManifest(resolved); err != nil {
		writeAPIError(writer, http.StatusBadRequest, err)
		return
	}
	writeJSONResponse(writer, http.StatusOK, map[string]string{"path": resolved})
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
	installed := map[string]string{
		"helper":   versions.Helper,
		"xray":     versions.Cores["xray"],
		"sing-box": versions.Cores["sing-box"],
		"mihomo":   versions.Cores["mihomo"],
		"geoip":    versions.Geo["geoip"],
		"geosite":  versions.Geo["geosite"],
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
	config, _ := loadUpdaterConfig(application.options.ConfigDirectory)
	writeJSONResponse(writer, http.StatusOK, uiStatus{
		Directory:            directory,
		DataDirectory:        dataDirectory,
		ConfigDirectory:      application.options.ConfigDirectory,
		ReleaseSource:        application.options.ReleaseURL,
		UseUnpackedExtension: config.UseUnpackedExtension,
		UnpackedExtensionDir: config.UnpackedExtensionDir,
		Installed:            installed,
		Writable:             writable,
		Errors:               componentErrors,
	})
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
