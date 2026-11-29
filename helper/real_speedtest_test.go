package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const realCoreTestUUID = "11111111-1111-4111-8111-111111111111"

type realCoreProcess struct {
	cmd     *exec.Cmd
	log     *coreOutputLog
	done    chan struct{}
	waitErr error
}

func TestRealCoreSpeedMeasurement(t *testing.T) {
	coreDir := os.Getenv("VLESS_EEVEE_REAL_CORES")
	if coreDir == "" {
		t.Skip("set VLESS_EEVEE_REAL_CORES to run the real-core speed integration test")
	}
	coreDir, err := filepath.Abs(coreDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("VLESS_EEVEE_DATA_DIR", t.TempDir())

	upstream := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/__down" {
			http.NotFound(writer, request)
			return
		}
		size, err := strconv.ParseInt(request.URL.Query().Get("bytes"), 10, 64)
		if err != nil || size <= 0 {
			http.Error(writer, "invalid bytes parameter", http.StatusBadRequest)
			return
		}
		writer.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		writer.WriteHeader(http.StatusOK)
		chunk := make([]byte, 64*1024)
		for written := int64(0); written < size; {
			count := int64(len(chunk))
			if size-written < count {
				count = size - written
			}
			if _, err := writer.Write(chunk[:count]); err != nil {
				return
			}
			written += count
		}
	}))
	defer upstream.Close()
	endpoint, upstreamAddress := testSpeedEndpoint(t, upstream)
	endpoint.host = "127.0.0.1"
	endpoint.tlsConfig = &tls.Config{
		RootCAs:    endpoint.tlsConfig.RootCAs,
		ServerName: endpoint.tlsConfig.ServerName,
		MinVersion: tls.VersionTLS12,
	}
	for _, coreName := range []string{"xray", "sing-box", "mihomo"} {
		t.Run(coreName, func(t *testing.T) {
			adapter, err := getCoreAdapter(coreName)
			if err != nil {
				t.Fatal(err)
			}
			binaryPath := filepath.Join(coreDir, adapter.BinaryName())
			if info, err := os.Stat(binaryPath); err != nil || !info.Mode().IsRegular() {
				t.Fatalf("real core binary %s is unavailable: %v", binaryPath, err)
			}
			versionArgs := map[string][]string{
				"xray":     {"version"},
				"sing-box": {"version"},
				"mihomo":   {"-v"},
			}[coreName]
			versionOutput, err := exec.Command(binaryPath, versionArgs...).CombinedOutput()
			if err != nil {
				t.Fatalf("read %s version: %v: %s", coreName, err, strings.TrimSpace(string(versionOutput)))
			}
			t.Logf("%s version: %s", coreName, firstLine(string(versionOutput)))

			relayPort := 0
			var stopRelay func()
			if coreName == "xray" || coreName == "sing-box" {
				relayPort, stopRelay = startRealCoreSOCKSRelay(t, upstreamAddress)
				defer stopRelay()
			}
			serverPort, releaseServerPort, err := reserveTestPort()
			if err != nil {
				t.Fatal(err)
			}
			defer releaseServerPort()
			dataDir := t.TempDir()
			serverConfig, err := realCoreServerConfig(coreName, serverPort, relayPort)
			if err != nil {
				t.Fatal(err)
			}
			serverConfigPath := filepath.Join(dataDir, "local-vless-server"+adapter.ConfigExtension())
			if err := os.WriteFile(serverConfigPath, serverConfig, 0600); err != nil {
				t.Fatal(err)
			}
			t.Logf("%s local server config:\n%s", coreName, redactRealCoreSecrets(string(serverConfig)))
			if err := validateCoreConfigWithPath(adapter, binaryPath, serverConfigPath, dataDir); err != nil {
				t.Fatalf("%s server config validation failed: %v", coreName, err)
			}
			serverProcess, err := startRealCoreProcess(binaryPath, serverCommandArgs(coreName, serverConfigPath, dataDir))
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				serverProcess.stop(t)
				t.Logf("%s server stderr/stdout:\n%s", coreName, serverProcess.log.String())
			}()
			readyContext, cancelReady := context.WithTimeout(context.Background(), 10*time.Second)
			err = waitForTCPPort(readyContext, serverPort, serverProcess.done)
			cancelReady()
			if err != nil {
				t.Fatalf("%s local VLESS server did not start: %v; output: %s",
					coreName, err, serverProcess.log.String())
			}

			link := fmt.Sprintf("vless://%s@127.0.0.1:%d?encryption=none&security=none&type=tcp#real-core-test",
				realCoreTestUUID, serverPort)
			var clientProcess *realCoreProcess
			starter := func(adapter coreAdapter, configPath, dataDir string, _ int) (*exec.Cmd, *coreOutputLog, error) {
				clientConfig, err := os.ReadFile(configPath)
				if err != nil {
					return nil, nil, err
				}
				t.Logf("%s generated client config:\n%s", coreName, redactRealCoreSecrets(string(clientConfig)))
				if err := validateCoreConfigWithPath(adapter, binaryPath, configPath, dataDir); err != nil {
					return nil, nil, fmt.Errorf("%s client config validation failed: %w", coreName, err)
				}
				clientProcess, err = startRealCoreProcess(binaryPath, adapter.CommandArgs(configPath, dataDir))
				if err != nil {
					return nil, nil, err
				}
				return clientProcess.cmd, clientProcess.log, nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			result := measureSpeedWithAdapter(ctx, adapter, link, nil, nil, 1, 8*time.Second, endpoint, starter)
			cancel()
			if clientProcess != nil {
				t.Logf("%s client stderr/stdout:\n%s", coreName, clientProcess.log.String())
			}
			t.Logf("%s speed result: status=%s Mbps=%.3f reason=%q", coreName, result.Status, result.Mbps, result.Reason)
			if result.Status != "ok" || result.Mbps <= 0 {
				t.Fatalf("%s real-core speed result = %+v, want status=ok and Mbps>0", coreName, result)
			}
		})
	}
}

func TestRealCoreXHTTPSpeedMeasurement(t *testing.T) {
	coreDir := os.Getenv("VLESS_EEVEE_REAL_CORES")
	if coreDir == "" {
		t.Skip("set VLESS_EEVEE_REAL_CORES to run the real-core XHTTP integration test")
	}
	coreDir, err := filepath.Abs(coreDir)
	if err != nil {
		t.Fatal(err)
	}
	xrayPath := filepath.Join(coreDir, executableName("xray"))
	singBoxPath := filepath.Join(coreDir, executableName("sing-box"))
	for _, path := range []string{xrayPath, singBoxPath} {
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			t.Fatalf("required XHTTP core %s is unavailable: %v", filepath.Base(path), err)
		}
	}
	t.Setenv("VLESS_EEVEE_DATA_DIR", t.TempDir())

	upstream := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		size, err := strconv.ParseInt(request.URL.Query().Get("bytes"), 10, 64)
		if err != nil || request.URL.Path != "/__down" || size <= 0 {
			http.Error(writer, "invalid speed request", http.StatusBadRequest)
			return
		}
		writer.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		writer.WriteHeader(http.StatusOK)
		chunk := []byte(strings.Repeat("x", 64*1024))
		for written := int64(0); written < size; {
			count := int64(len(chunk))
			if size-written < count {
				count = size - written
			}
			if _, err := writer.Write(chunk[:count]); err != nil {
				return
			}
			written += count
		}
	}))
	defer upstream.Close()
	endpoint, upstreamAddress := testSpeedEndpoint(t, upstream)
	endpoint.host = "127.0.0.1"
	endpoint.tlsConfig = &tls.Config{
		RootCAs:    endpoint.tlsConfig.RootCAs,
		ServerName: endpoint.tlsConfig.ServerName,
		MinVersion: tls.VersionTLS12,
	}
	relayPort, stopRelay := startRealCoreSOCKSRelay(t, upstreamAddress)
	defer stopRelay()

	serverPort, releasePort, err := reserveTestPort()
	if err != nil {
		t.Fatal(err)
	}
	defer releasePort()
	serverConfig := map[string]any{
		"log": map[string]any{"loglevel": "warning"},
		"inbounds": []any{
			map[string]any{
				"listen": "127.0.0.1", "port": serverPort, "protocol": "vless",
				"settings": map[string]any{
					"clients": []any{map[string]any{"id": realCoreTestUUID}}, "decryption": "none",
				},
				"streamSettings": map[string]any{
					"network":       "xhttp",
					"xhttpSettings": map[string]any{"path": "/xhttp", "mode": "auto"},
				},
			},
		},
		"outbounds": []any{
			map[string]any{
				"protocol": "socks", "tag": "direct",
				"settings": map[string]any{"servers": []any{
					map[string]any{"address": "127.0.0.1", "port": relayPort},
				}},
			},
		},
		"routing": map[string]any{"rules": []any{
			map[string]any{"type": "field", "ip": []string{"127.0.0.0/8"}, "outboundTag": "direct"},
		}},
	}
	serverBytes, err := json.MarshalIndent(serverConfig, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	serverConfigPath := filepath.Join(dataDir, "local-vless-xhttp-server.json")
	if err := os.WriteFile(serverConfigPath, serverBytes, 0600); err != nil {
		t.Fatal(err)
	}
	xray, _ := getCoreAdapter("xray")
	if err := validateCoreConfigWithPath(xray, xrayPath, serverConfigPath, dataDir); err != nil {
		t.Fatalf("Xray XHTTP server config validation failed: %v", err)
	}
	serverProcess, err := startRealCoreProcess(xrayPath, serverCommandArgs("xray", serverConfigPath, dataDir))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		serverProcess.stop(t)
		t.Logf("Xray XHTTP server stderr/stdout:\n%s", serverProcess.log.String())
	}()
	readyContext, cancelReady := context.WithTimeout(context.Background(), 10*time.Second)
	err = waitForTCPPort(readyContext, serverPort, serverProcess.done)
	cancelReady()
	if err != nil {
		t.Fatalf("Xray XHTTP server did not start: %v; output: %s", err, serverProcess.log.String())
	}

	raw := json.RawMessage(fmt.Sprintf(`{"outbounds":[{"protocol":"vless","tag":"xhttp-test","settings":{"vnext":[{"address":"127.0.0.1","port":%d,"users":[{"id":"%s","encryption":"none"}]}]},"streamSettings":{"network":"xhttp","security":"none","xhttpSettings":{"path":"/xhttp","mode":"auto","extra":{"seqKey":"test-sequence-key"}}}}]}`,
		serverPort, realCoreTestUUID))
	outboundIndex, nodeIndex := 0, 0
	selected := &serverMetadata{OutboundIndex: &outboundIndex, NodeKey: "vnext", NodeIndex: &nodeIndex}
	schemaDir := t.TempDir()
	for _, coreName := range []string{"xray", "mihomo"} {
		adapter, _ := getCoreAdapter(coreName)
		config, err := adapter.BuildConfig("", raw, selected, 1080)
		if err != nil {
			t.Fatalf("%s could not build XHTTP config: %v", coreName, err)
		}
		configPath := filepath.Join(schemaDir, "schema-"+coreName+adapter.ConfigExtension())
		if err := os.WriteFile(configPath, config, 0600); err != nil {
			t.Fatal(err)
		}
		binaryPath := map[string]string{"xray": xrayPath, "sing-box": singBoxPath, "mihomo": filepath.Join(coreDir, executableName("mihomo"))}[coreName]
		if err := validateCoreConfigWithPath(adapter, binaryPath, configPath, schemaDir); err != nil {
			t.Fatalf("%s rejected generated XHTTP config: %v", coreName, err)
		}
		t.Logf("%s accepted generated XHTTP config without incompatible fields", coreName)
	}
	singBox, _ := getCoreAdapter("sing-box")
	if _, err := singBox.BuildConfig("", raw, selected, 1080); err == nil ||
		!strings.Contains(err.Error(), "seqKey") {
		t.Fatalf("sing-box should reject XHTTP seqKey and trigger fallback; error=%v", err)
	}
	rawWithoutSeqKey := json.RawMessage(strings.Replace(string(raw), `,"extra":{"seqKey":"test-sequence-key"}`, "", 1))
	singBoxConfig, err := singBox.BuildConfig("", rawWithoutSeqKey, selected, 1080)
	if err != nil {
		t.Fatalf("sing-box should build XHTTP without seqKey: %v", err)
	}
	if strings.Contains(string(singBoxConfig), "seqKey") {
		t.Fatalf("sing-box XHTTP config contains unsupported seqKey:\n%s", singBoxConfig)
	}
	singBoxConfigPath := filepath.Join(schemaDir, "schema-sing-box.json")
	if err := os.WriteFile(singBoxConfigPath, singBoxConfig, 0600); err != nil {
		t.Fatal(err)
	}
	if err := validateCoreConfigWithPath(singBox, singBoxPath, singBoxConfigPath, schemaDir); err != nil {
		t.Fatalf("sing-box rejected XHTTP config without seqKey: %v", err)
	}
	t.Log("sing-box 1.13.0.h5 rejects seqKey; its XHTTP config without seqKey passes check")

	var clientProcess *realCoreProcess
	var clientCore string
	starter := func(adapter coreAdapter, configPath, dataDir string, _ int) (*exec.Cmd, *coreOutputLog, error) {
		clientConfig, err := os.ReadFile(configPath)
		if err != nil {
			return nil, nil, err
		}
		if strings.Contains(string(clientConfig), "seqKey") {
			if adapter.Name() == "sing-box" {
				return nil, nil, fmt.Errorf("sing-box XHTTP config retained unsupported seqKey")
			}
		}
		t.Logf("%s helper-generated XHTTP client config:\n%s", adapter.Name(), redactRealCoreSecrets(string(clientConfig)))
		binaryPath := filepath.Join(coreDir, adapter.BinaryName())
		if err := validateCoreConfigWithPath(adapter, binaryPath, configPath, dataDir); err != nil {
			return nil, nil, fmt.Errorf("%s XHTTP client config validation failed: %w", adapter.Name(), err)
		}
		clientCore = adapter.Name()
		clientProcess, err = startRealCoreProcess(binaryPath, adapter.CommandArgs(configPath, dataDir))
		if err != nil {
			return nil, nil, err
		}
		return clientProcess.cmd, clientProcess.log, nil
	}
	for _, test := range []struct {
		name      string
		config    json.RawMessage
		preferred string
		wantCore  string
	}{
		{name: "fallback for seqKey", config: raw, preferred: "sing-box", wantCore: "xray"},
		{name: "sing-box XHTTP", config: rawWithoutSeqKey, preferred: "sing-box", wantCore: "sing-box"},
		{name: "mihomo XHTTP", config: raw, preferred: "mihomo", wantCore: "mihomo"},
	} {
		t.Run(test.name, func(t *testing.T) {
			clientProcess = nil
			clientCore = ""
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			result := measureSpeedWithFallback(ctx, test.preferred, "", test.config, selected, 1, 8*time.Second, endpoint, starter)
			cancel()
			if clientProcess != nil {
				t.Logf("%s XHTTP client stderr/stdout:\n%s", clientCore, clientProcess.log.String())
			}
			t.Logf("XHTTP speed result: core=%s status=%s Mbps=%.3f reason=%q", clientCore, result.Status, result.Mbps, result.Reason)
			if clientCore != test.wantCore || result.Status != "ok" || result.Mbps <= 0 {
				t.Fatalf("real XHTTP speed result = core=%s %+v, want core=%s status=ok and Mbps>0",
					clientCore, result, test.wantCore)
			}
		})
	}
}

func realCoreServerConfig(core string, port, relayPort int) ([]byte, error) {
	switch core {
	case "xray":
		config := map[string]any{
			"log": map[string]any{"loglevel": "warning"},
			"inbounds": []any{
				map[string]any{
					"listen":   "127.0.0.1",
					"port":     port,
					"protocol": "vless",
					"settings": map[string]any{
						"clients":    []any{map[string]any{"id": realCoreTestUUID}},
						"decryption": "none",
					},
					"streamSettings": map[string]any{"network": "tcp"},
				},
			},
			"outbounds": []any{
				map[string]any{
					"protocol": "socks",
					"tag":      "direct",
					"settings": map[string]any{
						"servers": []any{
							map[string]any{
								"address": "127.0.0.1",
								"port":    relayPort,
							},
						},
					},
				},
			},
			"routing": map[string]any{
				"rules": []any{
					map[string]any{
						"type":        "field",
						"ip":          []string{"127.0.0.0/8"},
						"outboundTag": "direct",
					},
				},
			},
		}
		return json.MarshalIndent(config, "", "  ")
	case "sing-box":
		config := map[string]any{
			"log": map[string]any{"level": "warn"},
			"experimental": map[string]any{
				"cache_file": map[string]any{"enabled": true},
			},
			"inbounds": []any{
				map[string]any{
					"type":        "vless",
					"tag":         "local-vless",
					"listen":      "127.0.0.1",
					"listen_port": port,
					"users":       []any{map[string]any{"uuid": realCoreTestUUID}},
				},
			},
			"outbounds": []any{
				map[string]any{
					"type": "socks", "tag": "direct",
					"server": "127.0.0.1", "server_port": relayPort,
				},
			},
			"route": map[string]any{"final": "direct"},
		}
		return json.MarshalIndent(config, "", "  ")
	case "mihomo":
		config := map[string]any{
			"listeners": []any{
				map[string]any{
					"name":           "local-vless",
					"type":           "vless",
					"listen":         "127.0.0.1",
					"port":           port,
					"users":          []any{map[string]any{"uuid": realCoreTestUUID}},
					"allow-insecure": true,
				},
			},
			"proxies":      []any{},
			"proxy-groups": []any{},
			"rules":        []string{"MATCH,DIRECT"},
		}
		return json.MarshalIndent(config, "", "  ")
	default:
		return nil, fmt.Errorf("unsupported real-core server %q", core)
	}
}

func startRealCoreSOCKSRelay(t *testing.T, upstreamAddress string) (int, func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	var handlers sync.WaitGroup
	acceptDone := make(chan struct{})
	go func() {
		defer close(acceptDone)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			handlers.Add(1)
			go func() {
				defer handlers.Done()
				fakeSpeedSOCKSConnection(conn, upstreamAddress)
			}()
		}
	}()
	return port, func() {
		_ = listener.Close()
		<-acceptDone
		handlers.Wait()
	}
}

func serverCommandArgs(core, configPath, dataDir string) []string {
	switch core {
	case "xray":
		return []string{"run", "-c", configPath}
	case "sing-box":
		return []string{"run", "-D", dataDir, "-c", configPath}
	case "mihomo":
		return []string{"-d", dataDir, "-f", configPath}
	default:
		return nil
	}
}

func startRealCoreProcess(binaryPath string, arguments []string) (*realCoreProcess, error) {
	cmd := exec.Command(binaryPath, arguments...)
	hideWindow(cmd)
	configureCoreProcess(cmd)
	output := &coreOutputLog{}
	cmd.Stdout, cmd.Stderr = output, output
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", filepath.Base(binaryPath), err)
	}
	process := &realCoreProcess{cmd: cmd, log: output, done: make(chan struct{})}
	go func() {
		process.waitErr = cmd.Wait()
		close(process.done)
	}()
	return process, nil
}

func (process *realCoreProcess) stop(t *testing.T) {
	t.Helper()
	if err := terminateCoreProcess(process.cmd); err != nil {
		t.Errorf("terminate real core %s: %v", filepath.Base(process.cmd.Path), err)
	}
	select {
	case <-process.done:
	case <-time.After(5 * time.Second):
		t.Errorf("real core %s did not exit", filepath.Base(process.cmd.Path))
	}
}

func waitForTCPPort(ctx context.Context, port int, done <-chan struct{}) error {
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		dialContext, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
		conn, err := (&net.Dialer{}).DialContext(dialContext, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		cancel()
		if err == nil {
			_ = conn.Close()
			return nil
		}
		select {
		case <-done:
			return fmt.Errorf("server exited before listening")
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func firstLine(value string) string {
	if index := strings.IndexByte(value, '\n'); index >= 0 {
		return strings.TrimSpace(value[:index])
	}
	return strings.TrimSpace(value)
}

func redactRealCoreSecrets(value string) string {
	return strings.ReplaceAll(value, realCoreTestUUID, "<test-uuid>")
}
