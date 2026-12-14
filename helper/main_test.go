package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestWorkDirUsesUserConfigDirectory(t *testing.T) {
	configDir := t.TempDir()
	configEnv := "XDG_CONFIG_HOME"
	if runtime.GOOS == "windows" {
		configEnv = "APPDATA"
	}
	t.Setenv(configEnv, configDir)

	dir, err := workDir()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(configDir, appDirectoryName); dir != want {
		t.Fatalf("workDir() = %q, want %q", dir, want)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if got, want := info.Mode().Perm(), os.FileMode(0700); got != want {
			t.Fatalf("work directory permissions = %04o, want %04o", got, want)
		}
	}
}

func TestWorkDirHonorsWorkerDataDir(t *testing.T) {
	dir := t.TempDir()
	old := workerDataDir
	workerDataDir = dir
	t.Cleanup(func() { workerDataDir = old })

	got, err := workDir()
	if err != nil {
		t.Fatal(err)
	}
	if got != dir {
		t.Fatalf("workDir() = %q, want %q", got, dir)
	}
}

func TestWorkDirMigratesLegacyExplicitDataDirectory(t *testing.T) {
	parent := t.TempDir()
	legacyDirectory := filepath.Join(parent, legacyAppDirectoryName)
	if err := os.MkdirAll(legacyDirectory, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDirectory, "state.json"), []byte("saved"), 0600); err != nil {
		t.Fatal(err)
	}
	old := workerDataDir
	workerDataDir = filepath.Join(parent, appDirectoryName)
	t.Cleanup(func() { workerDataDir = old })

	got, err := workDir()
	if err != nil {
		t.Fatal(err)
	}
	if contents, err := os.ReadFile(filepath.Join(got, "state.json")); err != nil || string(contents) != "saved" {
		t.Fatalf("migrated worker data = %q, err = %v", contents, err)
	}
}

func TestIsLegacyExecutablePath(t *testing.T) {
	for _, path := range []string{
		`C:\Program Files\vless-eevee\helper.exe`,
		`C:\Users\evie\AppData\Local\vless-eevee\tray.exe`,
		`C:/Users/evie/AppData/Local/vless-eevee/vless-eevee-updater.exe`,
		`C:\Program Files\vless-eevee\xray.exe`,
	} {
		if !isLegacyExecutablePath(path) {
			t.Errorf("isLegacyExecutablePath(%q) = false, want true", path)
		}
	}
	for _, path := range []string{
		`C:\Program Files\KitsuRay\helper.exe`,
		`C:\Program Files\vless-eevee\geosite.dat`,
		`C:\Program Files\other\tray.exe`,
	} {
		if isLegacyExecutablePath(path) {
			t.Errorf("isLegacyExecutablePath(%q) = true, want false", path)
		}
	}
}

func TestStopCoreDoesNotDeleteNextActiveConfig(t *testing.T) {
	dir := t.TempDir()
	link := "vless://11111111-1111-4111-8111-111111111111@node.example:443?security=none&type=tcp#test"
	oldConfigPath, err := writeCoreConfig(xrayAdapter{}, link, nil, nil, 1080, dir, "active-config")
	if err != nil {
		t.Fatal(err)
	}
	nextConfigPath, err := writeCoreConfig(xrayAdapter{}, link, nil, nil, 1080, dir, "active-config")
	if err != nil {
		t.Fatal(err)
	}
	if oldConfigPath == nextConfigPath {
		t.Fatalf("successive configs share path %q", oldConfigPath)
	}

	session := &coreSession{configPath: oldConfigPath}
	session.stopCore()
	if _, err := os.Stat(nextConfigPath); err != nil {
		t.Fatalf("stopping previous core removed next config %q: %v", nextConfigPath, err)
	}
}

func TestRecordExtensionVersion(t *testing.T) {
	dir := t.TempDir()
	old := workerDataDir
	workerDataDir = dir
	t.Cleanup(func() { workerDataDir = old })

	if err := recordExtensionVersion("1.2.3"); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "installed-extension-version.txt")); err != nil || string(got) != "1.2.3\n" {
		t.Fatalf("recorded version = %q, err = %v", got, err)
	}
	if err := recordExtensionVersion("../1.2.3"); err == nil {
		t.Fatal("invalid extension version was accepted")
	}
}

func TestHandleVersion(t *testing.T) {
	old := appVersion
	appVersion = "1.2.3"
	t.Cleanup(func() { appVersion = old })

	got := handle(request{ID: 7, Cmd: "version"})
	if !got.OK || got.ID != 7 || got.Version != "1.2.3" || got.ProtocolVersion != 1 {
		t.Fatalf("handle(version) = %+v", got)
	}
}

func TestVersionDoesNotUseRunningDaemon(t *testing.T) {
	if _, ok := callDaemon(context.Background(), request{Cmd: "version"}); ok {
		t.Fatal("version request was delegated to the daemon")
	}
}

func TestUIThemePreferenceDoesNotUseSystemDaemon(t *testing.T) {
	if _, ok := callDaemon(context.Background(), request{Cmd: "uiTheme", ThemeName: "anime", ThemeMode: "light"}); ok {
		t.Fatal("UI theme preference was delegated to the system daemon")
	}
}

func TestFetchSubReturnsHeaders(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Profile-Title", "Example subscription")
		w.Header().Set("Subscription-Userinfo", "upload=10; download=20; total=100; expire=200")
		_, _ = w.Write([]byte("subscription body"))
	}))
	defer server.Close()

	body, headers, err := fetchSub(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if body != "subscription body" {
		t.Fatalf("body = %q, want subscription body", body)
	}
	if got := headers.Get("Profile-Title"); got != "Example subscription" {
		t.Fatalf("Profile-Title = %q, want Example subscription", got)
	}
	if got := headers.Get("Subscription-Userinfo"); got != "upload=10; download=20; total=100; expire=200" {
		t.Fatalf("Subscription-Userinfo = %q, want subscription metadata", got)
	}
}

func TestNormalizeSpeedTestOptions(t *testing.T) {
	tests := []struct {
		name        string
		sizeMB      int
		timeoutSecs int
		wantSizeMB  int
		wantTimeout time.Duration
	}{
		{name: "defaults", wantSizeMB: 1, wantTimeout: 15 * time.Second},
		{name: "one second timeout", sizeMB: 10, timeoutSecs: 1, wantSizeMB: 10, wantTimeout: time.Second},
		{name: "two second timeout", sizeMB: 10, timeoutSecs: 2, wantSizeMB: 10, wantTimeout: 2 * time.Second},
		{name: "three second timeout", sizeMB: 10, timeoutSecs: 3, wantSizeMB: 10, wantTimeout: 3 * time.Second},
		{name: "five second timeout", sizeMB: 50, timeoutSecs: 5, wantSizeMB: 50, wantTimeout: 5 * time.Second},
		{name: "invalid size uses default", sizeMB: 20, timeoutSecs: 3, wantSizeMB: 1, wantTimeout: 3 * time.Second},
		{name: "existing ten second timeout", sizeMB: 5, timeoutSecs: 10, wantSizeMB: 5, wantTimeout: 10 * time.Second},
		{name: "existing twenty second timeout", sizeMB: 5, timeoutSecs: 20, wantSizeMB: 5, wantTimeout: 20 * time.Second},
		{name: "invalid timeout uses default", sizeMB: 5, timeoutSecs: 25, wantSizeMB: 5, wantTimeout: 15 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotSizeMB, gotTimeout := normalizeSpeedTestOptions(tt.sizeMB, tt.timeoutSecs)
			if gotSizeMB != tt.wantSizeMB || gotTimeout != tt.wantTimeout {
				t.Fatalf("normalizeSpeedTestOptions() = (%d, %s), want (%d, %s)",
					gotSizeMB, gotTimeout, tt.wantSizeMB, tt.wantTimeout)
			}
		})
	}
}

func TestNormalizeSpeedTestWorkers(t *testing.T) {
	tests := []struct {
		workers int
		want    int
	}{
		{workers: 0, want: 4},
		{workers: 1, want: 1},
		{workers: 4, want: 4},
		{workers: 8, want: 8},
		{workers: 9, want: 4},
	}
	for _, test := range tests {
		if got := normalizeSpeedTestWorkers(test.workers); got != test.want {
			t.Errorf("normalizeSpeedTestWorkers(%d) = %d, want %d", test.workers, got, test.want)
		}
	}
}

func TestSpeedRequestWorkerSettingIsBackwardCompatible(t *testing.T) {
	tests := []struct {
		name        string
		payload     string
		wantWorkers int
	}{
		{name: "older extension omits workers", payload: `{"cmd":"speed","speedTimeoutSeconds":3}`, wantWorkers: 4},
		{name: "new extension selects eight workers", payload: `{"cmd":"speed","speedTestWorkers":8}`, wantWorkers: 8},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var req request
			if err := json.Unmarshal([]byte(test.payload), &req); err != nil {
				t.Fatal(err)
			}
			if got := normalizeSpeedTestWorkers(req.SpeedTestWorkers); got != test.wantWorkers {
				t.Fatalf("normalized workers = %d, want %d", got, test.wantWorkers)
			}
		})
	}
}

func TestLongRunningCommandsAreDispatchedAsynchronously(t *testing.T) {
	for _, cmd := range []string{"fetchSub", "latency", "speed"} {
		if !isLongRunningCommand(cmd) {
			t.Errorf("%q should be dispatched asynchronously", cmd)
		}
	}
	if isLongRunningCommand("status") {
		t.Fatal("status should remain synchronous")
	}
}

func TestStopAllCoreSessionsClearsEveryClient(t *testing.T) {
	handleMu.Lock()
	previous := coreSessions
	coreSessions = map[string]*coreSession{
		"first":  {},
		"second": {},
	}
	handleMu.Unlock()
	t.Cleanup(func() {
		handleMu.Lock()
		coreSessions = previous
		handleMu.Unlock()
	})
	stopAllCoreSessions()
	handleMu.Lock()
	defer handleMu.Unlock()
	if len(coreSessions) != 0 {
		t.Fatalf("remaining core sessions after shutdown: %d", len(coreSessions))
	}
}

func TestShutdownLatchBlocksNewCoreSessions(t *testing.T) {
	oldDataDir := workerDataDir
	dataDir := t.TempDir()
	workerDataDir = dataDir
	t.Cleanup(func() { workerDataDir = oldDataDir })
	if err := os.WriteFile(filepath.Join(dataDir, "shutdown-latch"), []byte("test\n"), 0600); err != nil {
		t.Fatal(err)
	}
	result := handleContext(context.Background(), request{ID: 1, Cmd: "start"})
	if result.OK || !strings.Contains(result.Error, "start the tray app") {
		t.Fatalf("start response with shutdown latch = %+v", result)
	}
}

func TestConcurrentNativeMessageWritesKeepFramesIntact(t *testing.T) {
	const count = 100
	var output bytes.Buffer
	var writers sync.WaitGroup
	for id := 0; id < count; id++ {
		writers.Add(1)
		go func(id int) {
			defer writers.Done()
			writeMessage(&output, response{ID: id, OK: true})
		}(id)
	}
	writers.Wait()

	reader := bytes.NewReader(output.Bytes())
	seen := make(map[int]bool, count)
	for i := 0; i < count; i++ {
		var length uint32
		if err := binary.Read(reader, binary.LittleEndian, &length); err != nil {
			t.Fatalf("read frame length: %v", err)
		}
		frame := make([]byte, length)
		if _, err := io.ReadFull(reader, frame); err != nil {
			t.Fatalf("read frame body: %v", err)
		}
		var got response
		if err := json.Unmarshal(frame, &got); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if seen[got.ID] {
			t.Fatalf("duplicate response ID %d", got.ID)
		}
		seen[got.ID] = true
	}
	if reader.Len() != 0 {
		t.Fatalf("%d unexpected trailing bytes", reader.Len())
	}
}

func TestDaemonRejectsSecondListener(t *testing.T) {
	listener, err := net.Listen("tcp", workerAddress)
	if err == nil {
		defer listener.Close()
	}
	got := runDaemon()
	if got == nil {
		t.Fatal("runDaemon() unexpectedly started a second worker")
	}
}

func TestStopAffectsOnlyItsCoreSession(t *testing.T) {
	oldSessions := coreSessions
	t.Cleanup(func() { coreSessions = oldSessions })
	now := time.Now()
	coreSessions = map[string]*coreSession{
		"profile-a": {
			port:     1080,
			server:   &serverMetadata{Name: "Server A", Host: "a.example.com", Port: 443, Protocol: "vless"},
			key:      "config-a",
			lastSeen: now,
		},
		"profile-b": {
			port:     1081,
			server:   &serverMetadata{Name: "Server B", Host: "b.example.com", Port: 443, Protocol: "vless"},
			key:      "config-b",
			lastSeen: now,
		},
	}

	res := handle(request{ID: 1, Cmd: "stop", ClientID: "profile-a"})
	if !res.OK || res.ClientConnected || res.Port != 0 || res.Server != nil {
		t.Fatalf("stop response = %+v, want only profile-a stopped", res)
	}
	if _, active := coreSessions["profile-a"]; active {
		t.Fatal("profile-a session remains after stop")
	}
	res = handle(request{ID: 2, Cmd: "status", ClientID: "profile-b"})
	if !res.OK || !res.ClientConnected || res.Port != 1081 || res.Server == nil || res.Server.Name != "Server B" {
		t.Fatalf("profile-b status = %+v, want its independent core unchanged", res)
	}
}

func TestStartingSameConfigReusesOnlyItsCoreSession(t *testing.T) {
	req := request{
		ID:       1,
		Cmd:      "start",
		ClientID: "profile-b",
		Config:   json.RawMessage(`{"outbounds":[{"protocol":"vless"}]}`),
		Server:   &serverMetadata{Name: "Same server", Host: "example.com", Port: 443, Protocol: "vless"},
	}

	oldSessions := coreSessions
	t.Cleanup(func() { coreSessions = oldSessions })
	coreSessions = map[string]*coreSession{
		"profile-a": {
			port:     1080,
			server:   &serverMetadata{Name: "Profile A server", Host: "a.example.com", Port: 443, Protocol: "vless"},
			key:      "unrelated",
			lastSeen: time.Now(),
		},
		"profile-b": {
			port:     1081,
			server:   &serverMetadata{Name: "Previous label", Host: "example.com", Port: 443, Protocol: "vless"},
			key:      connectionKey(req),
			lastSeen: time.Now(),
		},
	}

	res := handle(req)
	if !res.OK || !res.ClientConnected || res.Port != 1081 {
		t.Fatalf("start response = %+v, want profile-b's existing tunnel reused", res)
	}
	if res.Server == nil || res.Server.Name != "Same server" {
		t.Fatalf("server metadata = %+v, want new display name", res.Server)
	}

	res = handle(request{ID: 2, Cmd: "status", ClientID: "profile-a"})
	if !res.ClientConnected || res.Port != 1080 || res.Server == nil || res.Server.Name != "Profile A server" {
		t.Fatalf("profile-a status = %+v, want its independent server and port", res)
	}
}

func TestConnectionKeyIncludesSelectedCore(t *testing.T) {
	xray := request{Core: "xray", Link: "vless://example"}
	singBox := request{Core: "sing-box", Link: xray.Link}
	if connectionKey(xray) == connectionKey(singBox) {
		t.Fatal("different cores have the same connection key")
	}
}

func TestConnectionKeyNormalizesRawConfigJSON(t *testing.T) {
	first := request{Core: "xray", Config: json.RawMessage(`{"outbounds":[{"protocol":"vless"}]}`)}
	second := request{Core: "xray", Config: json.RawMessage(`{ "outbounds" : [ { "protocol" : "vless" } ] }`)}
	if connectionKey(first) != connectionKey(second) {
		t.Fatal("equivalent raw configs have different connection keys")
	}
}

func TestWriteUIThemePreference(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ui-theme.json")
	if err := writeUIThemePreference(path, uiThemePreference{Name: "classic", Mode: "dark"}); err != nil {
		t.Fatalf("Classic preference rejected: %v", err)
	}
	want := uiThemePreference{Name: "mono", Mode: "dark"}
	if err := writeUIThemePreference(path, want); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got uiThemePreference
	if err := json.Unmarshal(contents, &got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("theme preference = %+v, want %+v", got, want)
	}
	if err := writeUIThemePreference(path, uiThemePreference{Name: "anime", Mode: "dark"}); err == nil {
		t.Fatal("invalid fixed theme mode was accepted")
	}
}

func TestUIThemeConfigDirectoryFallsBackToCurrentUsersHome(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("APPDATA", "")
	currentUser, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}

	got, err := uiThemeConfigDirectory()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(currentUser.HomeDir, ".config")
	if runtime.GOOS == "darwin" {
		want = filepath.Join(currentUser.HomeDir, "Library", "Application Support")
	} else if runtime.GOOS == "windows" {
		want = filepath.Join(currentUser.HomeDir, "AppData", "Roaming")
	}
	if got != want {
		t.Fatalf("theme config directory = %q, want %q", got, want)
	}
}

func TestHandleUIThemePersistsWithoutProtocolVersionChange(t *testing.T) {
	configDir := t.TempDir()
	configEnv := "XDG_CONFIG_HOME"
	wantConfigDir := configDir
	if runtime.GOOS == "windows" {
		configEnv = "APPDATA"
	} else if runtime.GOOS == "darwin" {
		configEnv = "HOME"
		configDir = filepath.Join(configDir, "home")
		if err := os.MkdirAll(configDir, 0700); err != nil {
			t.Fatal(err)
		}
		wantConfigDir = filepath.Join(configDir, "Library", "Application Support")
	}
	t.Setenv(configEnv, configDir)

	got := handle(request{ID: 8, Cmd: "uiTheme", ThemeName: "anime", ThemeMode: "light"})
	if !got.OK || got.ID != 8 || got.ProtocolVersion != 1 {
		t.Fatalf("handle(uiTheme) = %+v", got)
	}
	contents, err := os.ReadFile(filepath.Join(wantConfigDir, appDirectoryName, "ui-theme.json"))
	if err != nil {
		t.Fatal(err)
	}
	var preference uiThemePreference
	if err := json.Unmarshal(contents, &preference); err != nil {
		t.Fatal(err)
	}
	if preference != (uiThemePreference{Name: "anime", Mode: "light"}) {
		t.Fatalf("persisted theme = %+v", preference)
	}
}
