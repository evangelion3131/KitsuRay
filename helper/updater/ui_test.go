package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testUIApplication(t *testing.T) (*uiApplication, *httptest.Server) {
	t.Helper()
	directory := t.TempDir()
	configDirectory := t.TempDir()
	application := newUIApplication(operationOptions{
		Directory:       directory,
		ConfigDirectory: configDirectory,
	}, "", strings.Repeat("a", 64))
	server := httptest.NewServer(application)
	application.expectedHost = strings.TrimPrefix(server.URL, "http://")
	t.Cleanup(server.Close)
	return application, server
}

func uiRequest(t *testing.T, server *httptest.Server, token, method, path string, body any) *http.Response {
	t.Helper()
	var requestBody *strings.Reader
	if body == nil {
		requestBody = strings.NewReader("")
	} else {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		requestBody = strings.NewReader(string(encoded))
	}
	request, err := http.NewRequest(method, server.URL+path, requestBody)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		request.Header.Set(uiTokenHeader, token)
	}
	request.Header.Set("Origin", server.URL)
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func closeResponse(t *testing.T, response *http.Response) {
	t.Helper()
	if err := response.Body.Close(); err != nil {
		t.Errorf("close response body: %v", err)
	}
}

func TestUIAPIRequiresTokenAndValidHostAndOrigin(t *testing.T) {
	application, server := testUIApplication(t)
	token := application.token
	for _, test := range []struct {
		name       string
		token      string
		host       string
		origin     string
		wantStatus int
	}{
		{name: "missing token", wantStatus: http.StatusUnauthorized},
		{name: "wrong token", token: strings.Repeat("b", 64), wantStatus: http.StatusUnauthorized},
		{name: "wrong host", token: token, host: "attacker.example", wantStatus: http.StatusForbidden},
		{name: "wrong origin", token: token, origin: "http://attacker.example", wantStatus: http.StatusForbidden},
		{name: "valid", token: token, origin: server.URL, wantStatus: http.StatusOK},
	} {
		t.Run(test.name, func(t *testing.T) {
			request, err := http.NewRequest(http.MethodGet, server.URL+"/api/status", nil)
			if err != nil {
				t.Fatal(err)
			}
			if test.token != "" {
				request.Header.Set(uiTokenHeader, test.token)
			}
			if test.origin != "" {
				request.Header.Set("Origin", test.origin)
			}
			if test.host != "" {
				request.Host = test.host
			}
			response, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			closeResponse(t, response)
			if response.StatusCode != test.wantStatus {
				t.Fatalf("status = %d, want %d", response.StatusCode, test.wantStatus)
			}
			if response.Header.Get("Access-Control-Allow-Origin") != "" {
				t.Fatal("API unexpectedly enables CORS")
			}
		})
	}
	request, err := http.NewRequest(http.MethodPost, server.URL+"/api/heartbeat", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set(uiTokenHeader, token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	closeResponse(t, response)
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("POST without Origin status = %d, want %d", response.StatusCode, http.StatusForbidden)
	}
	page, err := http.Get(server.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	closeResponse(t, page)
	if page.StatusCode != http.StatusForbidden {
		t.Fatalf("page without token status = %d, want %d", page.StatusCode, http.StatusForbidden)
	}
	page, err = http.Get(server.URL + "/?t=" + token)
	if err != nil {
		t.Fatal(err)
	}
	if page.StatusCode != http.StatusOK ||
		page.Header.Get("Content-Security-Policy") == "" ||
		page.Header.Get("Referrer-Policy") != "no-referrer" {
		closeResponse(t, page)
		t.Fatalf("page response headers/status = %d, %+v", page.StatusCode, page.Header)
	}
	closeResponse(t, page)
}

func TestUIStateChangingEndpointsRequirePOST(t *testing.T) {
	application, server := testUIApplication(t)
	for _, path := range []string{"/api/heartbeat", "/api/check", "/api/apply"} {
		response := uiRequest(t, server, application.token, http.MethodGet, path, nil)
		closeResponse(t, response)
		if response.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("GET %s status = %d, want %d", path, response.StatusCode, http.StatusMethodNotAllowed)
		}
	}
}

func TestUIFaviconIsPublicAndUnknownPathsRemainNotFound(t *testing.T) {
	_, server := testUIApplication(t)
	response, err := http.Get(server.URL + "/favicon.ico")
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(response.Body)
	closeResponse(t, response)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("favicon response status/content-type = %d / %q", response.StatusCode, response.Header.Get("Content-Type"))
	}
	if !bytes.Equal(data, updaterUIFavicon) || len(data) == 0 {
		t.Fatal("favicon response does not match the embedded tray icon")
	}

	response, err = http.Get(server.URL + "/not-found")
	if err != nil {
		t.Fatal(err)
	}
	closeResponse(t, response)
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown path status = %d, want %d", response.StatusCode, http.StatusNotFound)
	}
}

func TestUIStatusAndLegacyUpdaterConfig(t *testing.T) {
	application, server := testUIApplication(t)
	application.options.ReleaseURL = "http://127.0.0.1:8000/test-releases"
	if err := os.WriteFile(filepath.Join(application.options.ConfigDirectory, "updater.json"), []byte(`{"extension_dir":"/legacy/unpacked/extension"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadUpdaterConfig(application.options.ConfigDirectory); err != nil {
		t.Fatalf("legacy updater.json should be ignored without error: %v", err)
	}
	versions := ComponentVersions{
		Helper: "1.2.0",
		Cores:  map[string]string{"xray": "1.8.0", "sing-box": "1.12.0", "mihomo": "1.19.0"},
		Geo:    map[string]string{"geoip": "1.8.0", "geosite": "1.8.0"},
	}
	data, err := json.Marshal(versions)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(application.options.Directory, "components.json"), data, 0600); err != nil {
		t.Fatal(err)
	}

	response := uiRequest(t, server, application.token, http.MethodGet, "/api/status", nil)
	var status uiStatus
	if err := json.NewDecoder(response.Body).Decode(&status); err != nil {
		closeResponse(t, response)
		t.Fatal(err)
	}
	closeResponse(t, response)
	if status.Installed["helper"] != "1.2.0" || len(status.Installed) != 6 {
		t.Fatalf("installed component versions = %+v", status.Installed)
	}
	if status.Directory != application.options.Directory ||
		status.ConfigDirectory != application.options.ConfigDirectory ||
		status.DataDirectory != application.options.ConfigDirectory ||
		status.ReleaseSource != application.options.ReleaseURL {
		t.Fatalf("status folders = %+v", status)
	}
	for _, component := range []string{"helper", "xray", "sing-box", "mihomo", "geoip", "geosite", "data", "config"} {
		if _, ok := status.Writable[component]; !ok {
			t.Errorf("writable status is missing %q", component)
		}
	}
	for _, path := range []string{"/api/settings", "/api/pick-folder"} {
		response := uiRequest(t, server, application.token, http.MethodPost, path, map[string]string{})
		closeResponse(t, response)
		if response.StatusCode != http.StatusNotFound {
			t.Errorf("removed extension endpoint %s status = %d, want %d", path, response.StatusCode, http.StatusNotFound)
		}
	}
}

func TestUISSEStreamsProgress(t *testing.T) {
	application, server := testUIApplication(t)
	application.events.publish("progress", map[string]string{"message": "Скачивание"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set(uiTokenHeader, application.token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("SSE status = %d", response.StatusCode)
	}
	reader := bufio.NewReader(response.Body)
	var event strings.Builder
	for {
		line, readErr := reader.ReadString('\n')
		if readErr != nil {
			t.Fatal(readErr)
		}
		event.WriteString(line)
		if line == "\n" {
			break
		}
	}
	if !strings.Contains(event.String(), "event: progress") || !strings.Contains(event.String(), "Скачивание") {
		t.Fatalf("SSE event = %q", event.String())
	}
}

func TestUICheckIncludesReleaseNotesWithoutChangingCLIResult(t *testing.T) {
	application, server := testUIApplication(t)
	application.options.ReleaseURL = "http://127.0.0.1:8000/test-releases"
	application.runner = func(_ context.Context, _ operationOptions) (UpdateResult, int, error) {
		return UpdateResult{
			UpdateAvailable: true,
			ReleaseNotes:    "Исправления и улучшения",
			Components:      map[string]ComponentStatus{"helper": {Status: "update_available"}},
		}, exitOK, nil
	}
	response := uiRequest(t, server, application.token, http.MethodPost, "/api/check", map[string]bool{})
	var payload map[string]any
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		closeResponse(t, response)
		t.Fatal(err)
	}
	closeResponse(t, response)
	if response.StatusCode != http.StatusOK || payload["release_notes"] != "Исправления и улучшения" ||
		payload["release_source"] != application.options.ReleaseURL {
		t.Fatalf("UI check response = %+v, status %d", payload, response.StatusCode)
	}
	if payload["update_available"] != true {
		t.Fatalf("UI check response lost updater result fields: %+v", payload)
	}
	logData, err := os.ReadFile(filepath.Join(application.options.ConfigDirectory, "updater.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logData), "release_source="+application.options.ReleaseURL) {
		t.Fatalf("UI journal is missing release source: %s", logData)
	}
	raw, err := json.Marshal(UpdateResult{ReleaseNotes: "not part of CLI output"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "release_notes") {
		t.Fatalf("CLI result format unexpectedly includes UI release notes: %s", raw)
	}
}

func TestUIHasTestSourceBannerAndPermissionNotice(t *testing.T) {
	page := string(updaterUIPage)
	for _, text := range []string{
		"Тестовый источник релизов:",
		"Updating the system installation directory requires administrator approval.",
		`<button id="apply" disabled>Update</button>`,
		"Use an unpacked extension",
		`placeholder="/path/to/unpacked/extension"`,
		"В релизе нет manifest.json: релиз не содержит файлов для обновления",
		`const uiLanguage = themeQuery.get("lang") === "ru" ? "ru" : "en";`,
		`"Использовать распакованное расширение": "Use an unpacked extension"`,
		`<link rel="icon" type="image/png" href="/favicon.ico">`,
	} {
		if !strings.Contains(page, text) {
			t.Errorf("embedded UI is missing %q", text)
		}
	}
	if strings.Contains(page, ">Продолжить</button>") {
		t.Fatal("update button still says Продолжить")
	}
	if strings.Contains(page, "loadStatus().then(checkUpdates)") {
		t.Fatal("opening the UI should not automatically check for updates")
	}
}

func TestUISelectsUnpackedExtensionFolder(t *testing.T) {
	application, server := testUIApplication(t)
	directory := t.TempDir()
	writeTestFile(t, filepath.Join(directory, "manifest.json"), `{"manifest_version":3,"name":"test","version":"1.0.0"}`)
	application.options.UseUnpackedExtension = true
	application.folderPicker = func(context.Context) (string, error) {
		return directory, nil
	}
	response := uiRequest(t, server, application.token, http.MethodPost, "/api/select-folder", map[string]bool{})
	var payload map[string]string
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		closeResponse(t, response)
		t.Fatal(err)
	}
	closeResponse(t, response)
	if response.StatusCode != http.StatusOK || payload["path"] != directory {
		t.Fatalf("folder picker response = %+v, status %d", payload, response.StatusCode)
	}
}

func TestUIApplyReportsPermissionFailurePerComponent(t *testing.T) {
	application, server := testUIApplication(t)
	application.runner = func(_ context.Context, options operationOptions) (UpdateResult, int, error) {
		options.Progress("Проверяю права")
		return UpdateResult{
			Components: map[string]ComponentStatus{
				"helper": {Status: "permission_denied", Error: "read-only"},
				"cores":  {Status: "permission_denied"},
			},
		}, exitPermission, nil
	}
	_, events, unsubscribe := application.events.subscribe(0)
	defer unsubscribe()
	response := uiRequest(t, server, application.token, http.MethodPost, "/api/apply", map[string]bool{})
	closeResponse(t, response)
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("POST apply status = %d, want %d", response.StatusCode, http.StatusAccepted)
	}
	deadline := time.After(2 * time.Second)
	for {
		select {
		case event := <-events:
			if event.Name != "complete" {
				continue
			}
			var payload struct {
				ExitCode int          `json:"exit_code"`
				Result   UpdateResult `json:"result"`
			}
			if err := json.Unmarshal(event.Data, &payload); err != nil {
				t.Fatal(err)
			}
			if payload.ExitCode != exitPermission {
				t.Fatalf("apply exit code = %d, want %d", payload.ExitCode, exitPermission)
			}
			if payload.Result.Components["helper"].Status != "permission_denied" {
				t.Fatalf("partial apply result = %+v", payload.Result)
			}
			return
		case <-deadline:
			t.Fatal("timed out waiting for apply result event")
		}
	}
}

func TestUIFindsExistingInstance(t *testing.T) {
	application, server := testUIApplication(t)
	lockPath := filepath.Join(t.TempDir(), uiLockFileName)
	record := uiInstanceRecord{
		PID:   os.Getpid(),
		Host:  strings.TrimPrefix(server.URL, "http://"),
		Token: application.token,
	}
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lockPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		address, found, err := findExistingUI(lockPath)
		if err != nil {
			t.Fatal(err)
		}
		if !found || address != uiURL(record) {
			t.Fatalf("existing UI = %q, found=%v", address, found)
		}
	}
	configDirectory := filepath.Dir(lockPath)
	stdout, err := os.CreateTemp(t.TempDir(), "ui-stdout-*")
	if err != nil {
		t.Fatal(err)
	}
	defer stdout.Close()
	stderr, err := os.CreateTemp(t.TempDir(), "ui-stderr-*")
	if err != nil {
		t.Fatal(err)
	}
	defer stderr.Close()
	code := runUICommand([]string{"--dir", application.options.Directory, "--config-dir", configDirectory}, stdout, stderr)
	if code != exitOK {
		t.Fatalf("runUICommand() exit code = %d", code)
	}
	if _, err := stdout.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	var response struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(stdout).Decode(&response); err != nil {
		t.Fatal(err)
	}
	if response.URL != uiURL(record) {
		t.Fatalf("second UI launch returned %q, want existing URL %q", response.URL, uiURL(record))
	}
}

func TestUIHeartbeatShutdownWaitsForUpdate(t *testing.T) {
	application := newUIApplication(operationOptions{
		Directory:       t.TempDir(),
		ConfigDirectory: t.TempDir(),
	}, "", strings.Repeat("a", 64))
	application.heartbeatTimeout = 20 * time.Millisecond
	application.monitorInterval = 5 * time.Millisecond
	application.mu.Lock()
	application.lastHeartbeat = time.Now().Add(-time.Second)
	application.applying = true
	application.mu.Unlock()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: application}
	serveDone := make(chan error, 1)
	go func() { serveDone <- server.Serve(listener) }()
	done := make(chan struct{})
	stop := make(chan struct{})
	go application.monitor(server, done, stop)
	select {
	case <-done:
		t.Fatal("UI server stopped while an update was running")
	case <-time.After(40 * time.Millisecond):
	}
	application.mu.Lock()
	application.applying = false
	application.mu.Unlock()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("UI server did not stop after heartbeat timeout")
	}
	if err := <-serveDone; err != http.ErrServerClosed {
		t.Fatalf("HTTP server exit = %v, want ErrServerClosed", err)
	}
}

func TestUpdaterUIPageIsEmbeddedAndOffline(t *testing.T) {
	page := string(updaterUIPage)
	if !strings.Contains(page, `<html lang="en">`) ||
		!strings.Contains(page, "prefers-color-scheme") ||
		!strings.Contains(page, "The browser extension updates automatically through") ||
		!strings.Contains(page, "document.documentElement.lang = uiLanguage") {
		t.Fatal("embedded updater page is missing required UI features")
	}
	if strings.Count(page, "https://") != 1 ||
		!strings.Contains(page, "https://chromewebstore.google.com/detail/mdilffmfflbgpfoblgbgldgjhimldeff") {
		t.Fatal("embedded updater page contains unexpected external resources")
	}
}
