package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

type coreAdapter interface {
	Name() string
	BinaryName() string
	ConfigExtension() string
	BuildConfig(link string, raw json.RawMessage, selected *serverMetadata, port int) ([]byte, error)
	CommandArgs(configPath, dataDir string) []string
	CheckArgs(configPath, dataDir string) []string
}

type coreOutputLog struct {
	mu           sync.Mutex
	buffer       bytes.Buffer
	file         *os.File
	fileWriteErr error
}

const maxCoreOutputBytes = 64 * 1024

func newCoreOutputLog(path string) (*coreOutputLog, error) {
	output := &coreOutputLog{}
	if path == "" {
		return output, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, fmt.Errorf("create core log directory: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644)
	if err != nil {
		return nil, fmt.Errorf("open core log %s: %w", path, err)
	}
	if err := file.Chmod(0644); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("set core log permissions %s: %w", path, err)
	}
	output.file = file
	return output, nil
}

func (log *coreOutputLog) Write(data []byte) (int, error) {
	log.mu.Lock()
	defer log.mu.Unlock()
	if log.file != nil && log.fileWriteErr == nil {
		written, err := log.file.Write(data)
		if err != nil {
			log.fileWriteErr = err
		} else if written != len(data) {
			log.fileWriteErr = io.ErrShortWrite
		}
	}
	if len(data) >= maxCoreOutputBytes {
		log.buffer.Reset()
		_, _ = log.buffer.Write(data[len(data)-maxCoreOutputBytes:])
		return len(data), nil
	}
	if overflow := log.buffer.Len() + len(data) - maxCoreOutputBytes; overflow > 0 {
		remaining := append([]byte(nil), log.buffer.Bytes()[overflow:]...)
		log.buffer.Reset()
		_, _ = log.buffer.Write(remaining)
	}
	_, _ = log.buffer.Write(data)
	return len(data), nil
}

func (log *coreOutputLog) Close() error {
	log.mu.Lock()
	defer log.mu.Unlock()
	var closeErr error
	if log.file != nil {
		closeErr = log.file.Close()
		log.file = nil
	}
	if log.fileWriteErr != nil {
		return fmt.Errorf("write core log: %w", log.fileWriteErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close core log: %w", closeErr)
	}
	return nil
}

func (log *coreOutputLog) String() string {
	log.mu.Lock()
	defer log.mu.Unlock()
	return log.buffer.String()
}

type xrayAdapter struct{}
type singBoxAdapter struct{}
type mihomoAdapter struct{}

type vlessCoreConfig struct {
	host            string
	port            int
	uuid            string
	flow            string
	network         string
	security        string
	serverName      string
	fingerprint     string
	alpn            []string
	publicKey       string
	shortID         string
	wsPath          string
	wsHost          string
	grpcServiceName string
	tcpHeaderType   string
	xhttpSettings   map[string]any
}

func normalizeCoreName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return "xray"
	}
	return name
}

func getCoreAdapter(name string) (coreAdapter, error) {
	switch normalizeCoreName(name) {
	case "xray":
		return xrayAdapter{}, nil
	case "sing-box", "singbox":
		return singBoxAdapter{}, nil
	case "mihomo":
		return mihomoAdapter{}, nil
	default:
		return nil, fmt.Errorf("неизвестное ядро %q", name)
	}
}

func executableName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func (xrayAdapter) Name() string            { return "xray" }
func (xrayAdapter) BinaryName() string      { return executableName("xray") }
func (xrayAdapter) ConfigExtension() string { return ".json" }
func (xrayAdapter) CommandArgs(configPath, _ string) []string {
	return []string{"run", "-c", configPath}
}
func (xrayAdapter) CheckArgs(configPath, _ string) []string {
	return []string{"run", "-test", "-c", configPath}
}

func (xrayAdapter) BuildConfig(link string, raw json.RawMessage, selected *serverMetadata, port int) ([]byte, error) {
	var cfg *xrayConfig
	var err error
	if len(raw) > 0 {
		cfg, err = adoptConfig(raw, selected)
	} else if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(link)), "vless://") {
		return buildXrayConfigFromLink(link, port)
	} else {
		cfg, err = buildConfig(link)
	}
	if err != nil {
		return nil, err
	}
	cfg.setInboundPort(port)
	return json.MarshalIndent(cfg.root, "", "  ")
}

func (singBoxAdapter) Name() string            { return "sing-box" }
func (singBoxAdapter) BinaryName() string      { return executableName("sing-box") }
func (singBoxAdapter) ConfigExtension() string { return ".json" }
func (singBoxAdapter) CommandArgs(configPath, dataDir string) []string {
	return []string{"run", "-D", dataDir, "-c", configPath}
}
func (singBoxAdapter) CheckArgs(configPath, dataDir string) []string {
	return []string{"check", "-D", dataDir, "-c", configPath}
}

func (singBoxAdapter) BuildConfig(link string, raw json.RawMessage, selected *serverMetadata, port int) ([]byte, error) {
	if len(raw) > 0 {
		return buildSingBoxXrayProfile(raw, selected, port)
	}
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(link)), "vless://") {
		return buildSingBoxConfig(link, port)
	}
	proxy, err := parseVLESSForCore(link)
	if err != nil {
		return nil, err
	}
	outbound := map[string]any{
		"type":        "vless",
		"tag":         "proxy",
		"server":      proxy.host,
		"server_port": proxy.port,
		"uuid":        proxy.uuid,
	}
	if proxy.flow != "" {
		outbound["flow"] = proxy.flow
	}
	if proxy.security == "tls" || proxy.security == "reality" {
		tls := map[string]any{"enabled": true}
		if proxy.serverName != "" {
			tls["server_name"] = proxy.serverName
		}
		if len(proxy.alpn) > 0 {
			tls["alpn"] = proxy.alpn
		}
		if proxy.fingerprint != "" {
			tls["utls"] = map[string]any{
				"enabled":     true,
				"fingerprint": proxy.fingerprint,
			}
		}
		if proxy.security == "reality" {
			tls["reality"] = map[string]any{
				"enabled":    true,
				"public_key": proxy.publicKey,
				"short_id":   proxy.shortID,
			}
		}
		outbound["tls"] = tls
	}
	switch proxy.network {
	case "", "tcp":
		if proxy.tcpHeaderType != "" {
			return nil, fmt.Errorf("sing-box: TCP header type %q не поддерживается", proxy.tcpHeaderType)
		}
	case "ws":
		transport := map[string]any{"type": "ws", "path": proxy.wsPath}
		if proxy.wsHost != "" {
			transport["headers"] = map[string]any{"Host": proxy.wsHost}
		}
		outbound["transport"] = transport
	case "grpc":
		outbound["transport"] = map[string]any{
			"type":         "grpc",
			"service_name": proxy.grpcServiceName,
		}
	case "xhttp", "splithttp":
		transport, err := buildSingBoxXHTTPTransport(proxy.xhttpSettings)
		if err != nil {
			return nil, err
		}
		outbound["transport"] = transport
	default:
		return nil, fmt.Errorf("sing-box: транспорт %q не поддерживается", proxy.network)
	}

	config := map[string]any{
		"log":          map[string]any{"level": "warn"},
		"experimental": singBoxExperimentalOptions(),
		"inbounds": []any{
			map[string]any{
				"type":        "socks",
				"tag":         "local-socks",
				"listen":      "127.0.0.1",
				"listen_port": port,
			},
		},
		"outbounds": []any{
			outbound,
			map[string]any{"type": "direct", "tag": "direct"},
		},
		"route": map[string]any{"final": "proxy"},
	}
	return json.MarshalIndent(config, "", "  ")
}

func (mihomoAdapter) Name() string            { return "mihomo" }
func (mihomoAdapter) BinaryName() string      { return executableName("mihomo") }
func (mihomoAdapter) ConfigExtension() string { return ".yaml" }
func (mihomoAdapter) CommandArgs(configPath, dataDir string) []string {
	return []string{"-d", dataDir, "-f", configPath}
}
func (mihomoAdapter) CheckArgs(configPath, dataDir string) []string {
	return []string{"-t", "-d", dataDir, "-f", configPath}
}

func (mihomoAdapter) BuildConfig(link string, raw json.RawMessage, selected *serverMetadata, port int) ([]byte, error) {
	if len(raw) > 0 {
		return buildMihomoXrayProfile(raw, selected, port)
	}
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(link)), "vless://") {
		return buildMihomoConfig(link, port)
	}
	proxy, err := parseVLESSForCore(link)
	if err != nil {
		return nil, err
	}
	if proxy.tcpHeaderType != "" {
		return nil, fmt.Errorf("Mihomo: TCP header type %q не поддерживается", proxy.tcpHeaderType)
	}

	var config strings.Builder
	fmt.Fprintf(&config, "socks-port: %d\nallow-lan: false\nbind-address: \"127.0.0.1\"\nmode: \"global\"\nlog-level: \"warning\"\n", port)
	config.WriteString("proxies:\n")
	fmt.Fprintf(&config, "  - name: %s\n    type: vless\n    server: %s\n    port: %d\n    uuid: %s\n    udp: true\n",
		yamlQuote("proxy"), yamlQuote(proxy.host), proxy.port, yamlQuote(proxy.uuid))
	if proxy.flow != "" {
		fmt.Fprintf(&config, "    flow: %s\n", yamlQuote(proxy.flow))
	}
	if proxy.network == "ws" || proxy.network == "grpc" {
		fmt.Fprintf(&config, "    network: %s\n", yamlQuote(proxy.network))
	}
	if proxy.security == "tls" || proxy.security == "reality" {
		config.WriteString("    tls: true\n")
		if proxy.serverName != "" {
			fmt.Fprintf(&config, "    servername: %s\n", yamlQuote(proxy.serverName))
		}
		if proxy.fingerprint != "" {
			fmt.Fprintf(&config, "    client-fingerprint: %s\n", yamlQuote(proxy.fingerprint))
		}
		if len(proxy.alpn) > 0 {
			config.WriteString("    alpn:\n")
			for _, protocol := range proxy.alpn {
				fmt.Fprintf(&config, "      - %s\n", yamlQuote(protocol))
			}
		}
		if proxy.security == "reality" {
			config.WriteString("    reality-opts:\n")
			fmt.Fprintf(&config, "      public-key: %s\n      short-id: %s\n", yamlQuote(proxy.publicKey), yamlQuote(proxy.shortID))
		}
	}
	switch proxy.network {
	case "", "tcp":
	case "ws":
		config.WriteString("    ws-opts:\n")
		fmt.Fprintf(&config, "      path: %s\n", yamlQuote(proxy.wsPath))
		if proxy.wsHost != "" {
			fmt.Fprintf(&config, "      headers:\n        Host: %s\n", yamlQuote(proxy.wsHost))
		}
	case "grpc":
		config.WriteString("    grpc-opts:\n")
		fmt.Fprintf(&config, "      grpc-service-name: %s\n", yamlQuote(proxy.grpcServiceName))
	case "xhttp", "splithttp":
		options, err := mihomoXHTTPOptions(proxy.xhttpSettings)
		if err != nil {
			return nil, err
		}
		encoded, err := json.Marshal(options)
		if err != nil {
			return nil, fmt.Errorf("не удалось собрать Mihomo XHTTP options: %w", err)
		}
		config.WriteString("    network: \"xhttp\"\n")
		fmt.Fprintf(&config, "    xhttp-opts: %s\n", encoded)
	default:
		return nil, fmt.Errorf("Mihomo: транспорт %q не поддерживается", proxy.network)
	}
	config.WriteString("proxy-groups:\n  - name: \"OUT\"\n    type: select\n    proxies:\n      - \"proxy\"\nrules:\n  - \"MATCH,OUT\"\n")
	return []byte(config.String()), nil
}

func yamlQuote(value string) string {
	return strconv.Quote(value)
}

func parseVLESSForCore(link string) (vlessCoreConfig, error) {
	cfg, err := buildConfig(link)
	if err != nil {
		return vlessCoreConfig{}, err
	}
	outbounds, ok := cfg.root["outbounds"].([]any)
	if !ok || len(outbounds) == 0 {
		return vlessCoreConfig{}, fmt.Errorf("в конфиге нет VLESS outbound")
	}
	outbound, ok := outbounds[0].(map[string]any)
	if !ok {
		return vlessCoreConfig{}, fmt.Errorf("VLESS outbound имеет неверный формат")
	}
	settings, ok := outbound["settings"].(map[string]any)
	if !ok {
		return vlessCoreConfig{}, fmt.Errorf("у VLESS outbound нет settings")
	}
	vnext, ok := settings["vnext"].([]any)
	if !ok || len(vnext) == 0 {
		return vlessCoreConfig{}, fmt.Errorf("у VLESS outbound нет сервера")
	}
	node, ok := vnext[0].(map[string]any)
	if !ok {
		return vlessCoreConfig{}, fmt.Errorf("VLESS сервер имеет неверный формат")
	}
	users, ok := node["users"].([]any)
	if !ok || len(users) == 0 {
		return vlessCoreConfig{}, fmt.Errorf("у VLESS сервера нет пользователя")
	}
	user, ok := users[0].(map[string]any)
	if !ok {
		return vlessCoreConfig{}, fmt.Errorf("VLESS пользователь имеет неверный формат")
	}
	stream, _ := outbound["streamSettings"].(map[string]any)
	result := vlessCoreConfig{
		host:     stringValue(node["address"]),
		port:     intValue(node["port"]),
		uuid:     stringValue(user["id"]),
		flow:     stringValue(user["flow"]),
		network:  stringValue(stream["network"]),
		security: stringValue(stream["security"]),
	}
	switch result.security {
	case "", "none", "tls", "reality":
	default:
		return vlessCoreConfig{}, fmt.Errorf("тип защиты %q не поддерживается", result.security)
	}
	switch tls := stream["tlsSettings"].(type) {
	case map[string]any:
		result.serverName = stringValue(tls["serverName"])
		result.fingerprint = stringValue(tls["fingerprint"])
		if alpn, ok := tls["alpn"].([]string); ok {
			result.alpn = alpn
		}
	}
	if reality, ok := stream["realitySettings"].(map[string]any); ok {
		result.serverName = stringValue(reality["serverName"])
		result.fingerprint = stringValue(reality["fingerprint"])
		result.publicKey = stringValue(reality["publicKey"])
		result.shortID = stringValue(reality["shortId"])
	}
	if result.security == "reality" && result.publicKey == "" {
		return vlessCoreConfig{}, fmt.Errorf("для REALITY требуется public key")
	}
	if ws, ok := stream["wsSettings"].(map[string]any); ok {
		result.wsPath = stringValue(ws["path"])
		if headers, ok := ws["headers"].(map[string]any); ok {
			result.wsHost = stringValue(headers["Host"])
		}
	}
	if grpc, ok := stream["grpcSettings"].(map[string]any); ok {
		result.grpcServiceName = stringValue(grpc["serviceName"])
	}
	result.xhttpSettings, _ = stream["xhttpSettings"].(map[string]any)
	if tcp, ok := stream["tcpSettings"].(map[string]any); ok {
		if header, ok := tcp["header"].(map[string]any); ok {
			result.tcpHeaderType = stringValue(header["type"])
		}
	}
	if result.host == "" || result.port < 1 || result.port > 65535 || result.uuid == "" {
		return vlessCoreConfig{}, fmt.Errorf("VLESS ссылка содержит некорректный сервер")
	}
	return result, nil
}

func stringValue(value any) string {
	result, _ := value.(string)
	return result
}

func intValue(value any) int {
	switch number := value.(type) {
	case int:
		return number
	case float64:
		return int(number)
	default:
		return 0
	}
}

func writeCoreConfig(adapter coreAdapter, link string, raw json.RawMessage, selected *serverMetadata, port int, dataDir, filename string) (string, error) {
	config, err := adapter.BuildConfig(link, raw, selected, port)
	if err != nil {
		return "", err
	}
	configFile, err := os.CreateTemp(dataDir, filename+"-*"+adapter.ConfigExtension())
	if err != nil {
		return "", err
	}
	configPath := configFile.Name()
	if _, err := configFile.Write(config); err != nil {
		_ = configFile.Close()
		_ = os.Remove(configPath)
		return "", err
	}
	if err := configFile.Close(); err != nil {
		_ = os.Remove(configPath)
		return "", err
	}
	return configPath, nil
}

func coreExecutablePath(adapter coreAdapter) (string, error) {
	helperPath, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("не удалось определить каталог helper: %w", err)
	}
	executable := filepath.Join(filepath.Dir(helperPath), adapter.BinaryName())
	if _, err := exec.LookPath(executable); err != nil {
		return "", fmt.Errorf("не найдено ядро %s рядом с helper'ом", adapter.Name())
	}
	return executable, nil
}

func validateCoreConfig(adapter coreAdapter, configPath, dataDir string) error {
	executable, err := coreExecutablePath(adapter)
	if err != nil {
		return newSpeedFailure("core_failed", "не найдено выбранное ядро", err)
	}
	return validateCoreConfigWithPath(adapter, executable, configPath, dataDir)
}

func validateCoreConfigWithPath(adapter coreAdapter, executable, configPath, dataDir string) error {
	args := adapter.CheckArgs(configPath, dataDir)
	cmd := exec.Command(executable, args...)
	hideWindow(cmd)
	output, err := cmd.CombinedOutput()
	debugSpeedf("core config validation core=%s command=%q config=%s exit=%v output=%q",
		adapter.Name(), append([]string{executable}, args...), configPath, err, output)
	if err != nil {
		return newSpeedFailure("config_invalid", "конфигурация ядра не проходит проверку",
			fmt.Errorf("%s config check: %w: %s", adapter.Name(), err, stripCoreANSI(string(output))))
	}
	return nil
}

func launchCore(adapter coreAdapter, configPath, dataDir string) (*exec.Cmd, error) {
	executable, err := coreExecutablePath(adapter)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(executable, adapter.CommandArgs(configPath, dataDir)...)
	hideWindow(cmd)
	return cmd, nil
}

func startCoreProcess(adapter coreAdapter, configPath, dataDir string) (*exec.Cmd, *coreOutputLog, error) {
	return startCoreProcessWithLog(adapter, configPath, dataDir, "")
}

func startCoreProcessWithLog(adapter coreAdapter, configPath, dataDir, logPath string) (*exec.Cmd, *coreOutputLog, error) {
	if err := validateCoreConfig(adapter, configPath, dataDir); err != nil {
		return nil, nil, err
	}
	cmd, err := launchCore(adapter, configPath, dataDir)
	if err != nil {
		return nil, nil, err
	}
	configureCoreProcess(cmd)
	log, err := newCoreOutputLog(logPath)
	if err != nil {
		return nil, nil, err
	}
	cmd.Stdout = log
	cmd.Stderr = log
	if err := cmd.Start(); err != nil {
		if closeErr := log.Close(); closeErr != nil {
			return nil, nil, fmt.Errorf("запуск %s: %w (закрытие журнала: %v)", adapter.Name(), err, closeErr)
		}
		return nil, nil, fmt.Errorf("запуск %s: %w", adapter.Name(), err)
	}
	return cmd, log, nil
}
