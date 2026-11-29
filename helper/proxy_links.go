package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

type proxyLinkConfig struct {
	protocol      string
	host          string
	port          int
	uuid          string
	username      string
	password      string
	version       string
	method        string
	cipher        string
	alterID       int
	flow          string
	network       string
	tls           bool
	security      string
	serverName    string
	fingerprint   string
	alpn          []string
	publicKey     string
	shortID       string
	path          string
	transportHost string
	serviceName   string
	upMbps        int
	downMbps      int
	obfs          string
	obfsPassword  string
	ssrProtocol   string
	obfsParam     string
	protocolParam string
	plugin        string
	pluginOpts    map[string]string
	congestion    string
	udpRelayMode  string
	insecure      bool
}

func decodeLinkBase64(value string) ([]byte, error) {
	value = strings.TrimSpace(strings.NewReplacer("-", "+", "_", "/").Replace(value))
	encodings := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	for _, encoding := range encodings {
		decoded, err := encoding.DecodeString(value)
		if err == nil {
			return decoded, nil
		}
	}
	return nil, fmt.Errorf("invalid base64 data")
}

func parseLinkPort(raw string, fallback int) (int, error) {
	if raw == "" {
		if fallback > 0 {
			return fallback, nil
		}
		return 0, fmt.Errorf("порт не указан")
	}
	port, err := strconv.Atoi(raw)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("некорректный порт %q", raw)
	}
	return port, nil
}

func parseLinkURL(link, scheme string) (*url.URL, error) {
	return url.Parse("http://" + link[len(scheme)+3:])
}

func parseProxyLink(link string) (proxyLinkConfig, error) {
	link = strings.TrimSpace(link)
	separator := strings.Index(link, "://")
	if separator <= 0 {
		return proxyLinkConfig{}, fmt.Errorf("ожидается ссылка proxy://")
	}
	scheme := strings.ToLower(link[:separator])

	switch scheme {
	case "vmess":
		return parseVMessLink(link)
	case "ss", "shadowsocks":
		return parseShadowsocksLink(link, scheme)
	case "ssr", "shadowsocksr":
		return parseShadowsocksRLink(link, scheme)
	case "vless":
		proxy, err := parseVLESSForCore(link)
		if err != nil {
			return proxyLinkConfig{}, err
		}
		return proxyLinkConfig{
			protocol: "vless", host: proxy.host, port: proxy.port, uuid: proxy.uuid,
			flow: proxy.flow, network: proxy.network, security: proxy.security,
			tls:        proxy.security == "tls" || proxy.security == "reality",
			serverName: proxy.serverName, fingerprint: proxy.fingerprint, alpn: proxy.alpn,
			publicKey: proxy.publicKey, shortID: proxy.shortID, path: proxy.wsPath,
			transportHost: proxy.wsHost, serviceName: proxy.grpcServiceName,
			obfs: proxy.tcpHeaderType,
		}, nil
	case "trojan", "hy2", "hysteria", "hysteria2", "tuic", "anytls",
		"socks", "socks5", "socks5h", "http", "https":
		return parseURLProxyLink(link, scheme)
	default:
		return proxyLinkConfig{}, fmt.Errorf("схема %q не поддерживается", scheme)
	}
}

func parseURLProxyLink(link, scheme string) (proxyLinkConfig, error) {
	parsed, err := parseLinkURL(link, scheme)
	if err != nil {
		return proxyLinkConfig{}, fmt.Errorf("не удалось разобрать ссылку %s: %w", scheme, err)
	}
	defaultPort := 443
	if scheme == "socks" || scheme == "socks5" || scheme == "socks5h" ||
		scheme == "http" || (scheme == "https" && parsed.User == nil) {
		defaultPort = 0
	}
	port, err := parseLinkPort(parsed.Port(), defaultPort)
	if err != nil {
		return proxyLinkConfig{}, err
	}
	proxy := proxyLinkConfig{
		protocol: scheme,
		host:     parsed.Hostname(),
		port:     port,
		network:  parsed.Query().Get("type"),
		security: parsed.Query().Get("security"),
		serverName: firstNonEmpty(
			parsed.Query().Get("sni"),
			parsed.Query().Get("peer"),
			parsed.Query().Get("servername"),
		),
		fingerprint: firstNonEmpty(parsed.Query().Get("fp"), parsed.Query().Get("fingerprint")),
		path:        parsed.Query().Get("path"),
		transportHost: firstNonEmpty(
			parsed.Query().Get("host"),
			parsed.Query().Get("authority"),
		),
		serviceName:  firstNonEmpty(parsed.Query().Get("serviceName"), parsed.Query().Get("service_name")),
		alpn:         splitList(parsed.Query().Get("alpn")),
		upMbps:       queryInt(parsed.Query(), "upmbps", "up"),
		downMbps:     queryInt(parsed.Query(), "downmbps", "down"),
		obfs:         firstNonEmpty(parsed.Query().Get("obfs"), parsed.Query().Get("obfsType")),
		obfsPassword: firstNonEmpty(parsed.Query().Get("obfs-password"), parsed.Query().Get("obfsPassword")),
		congestion:   firstNonEmpty(parsed.Query().Get("congestion_control"), parsed.Query().Get("congestion-controller")),
		udpRelayMode: firstNonEmpty(parsed.Query().Get("udp_relay_mode"), parsed.Query().Get("udp-relay-mode")),
		insecure:     queryBool(parsed.Query().Get("insecure")) || queryBool(parsed.Query().Get("allowInsecure")),
	}
	if proxy.host == "" {
		return proxyLinkConfig{}, fmt.Errorf("%s ссылка не содержит адрес сервера", scheme)
	}
	if proxy.network == "" {
		proxy.network = "tcp"
	}
	if parsed.User != nil {
		if scheme == "socks" || scheme == "socks5" || scheme == "socks5h" || scheme == "http" || scheme == "https" {
			proxy.username = parsed.User.Username()
			proxy.password, _ = parsed.User.Password()
		}
		proxy.uuid, _ = parsed.User.Password()
		if proxy.uuid == "" {
			proxy.uuid = parsed.User.Username()
		}
		proxy.password, _ = parsed.User.Password()
		if proxy.password == "" && (scheme == "trojan" || scheme == "hysteria" || scheme == "hy2" || scheme == "hysteria2" || scheme == "anytls") {
			proxy.password = parsed.User.Username()
		}
		if scheme == "tuic" {
			proxy.uuid = parsed.User.Username()
		}
	}
	if proxy.password == "" {
		proxy.password = firstNonEmpty(parsed.Query().Get("password"), parsed.Query().Get("auth"), parsed.Query().Get("auth_str"))
	}
	if scheme == "hy2" || scheme == "hysteria2" {
		proxy.protocol = "hysteria2"
		if proxy.password == "" {
			proxy.password = proxy.uuid
		}
		if parsed.User != nil {
			username := parsed.User.Username()
			if password, ok := parsed.User.Password(); ok && username != "" {
				proxy.password = username + ":" + password
			}
		}
	}
	if scheme == "hysteria" || scheme == "hysteria2" || scheme == "hy2" || scheme == "tuic" || scheme == "trojan" || scheme == "anytls" {
		proxy.tls = true
		if proxy.security == "" {
			proxy.security = "tls"
		}
	}
	if proxy.protocol == "hysteria" {
		proxy.network = firstNonEmpty(parsed.Query().Get("protocol"), "udp")
	}
	if proxy.protocol == "tuic" {
		proxy.congestion = firstNonEmpty(proxy.congestion, "cubic")
		proxy.udpRelayMode = firstNonEmpty(proxy.udpRelayMode, "native")
	}
	if proxy.protocol == "hysteria2" && proxy.obfs != "" && proxy.obfsPassword == "" {
		proxy.obfsPassword = parsed.Query().Get("obfs-password")
	}
	if scheme == "socks" || scheme == "socks5" || scheme == "socks5h" {
		proxy.protocol = "socks"
		proxy.version = "5"
	}
	if scheme == "https" {
		proxy.protocol = "http"
		proxy.tls = true
	}
	if scheme == "hysteria" && parsed.User != nil {
		if username := parsed.User.Username(); username != "" {
			if password, ok := parsed.User.Password(); ok {
				proxy.password = username + ":" + password
			}
		}
	}
	if err := validateProxyCredentials(proxy); err != nil {
		return proxyLinkConfig{}, err
	}
	return proxy, nil
}

func parseVMessLink(link string) (proxyLinkConfig, error) {
	payload := strings.SplitN(link[len("vmess://"):], "#", 2)[0]
	decoded, err := decodeLinkBase64(payload)
	if err != nil {
		return proxyLinkConfig{}, fmt.Errorf("VMess ссылка содержит некорректный base64")
	}
	var data map[string]any
	if err := json.Unmarshal(decoded, &data); err != nil {
		return proxyLinkConfig{}, fmt.Errorf("VMess ссылка содержит некорректный JSON")
	}
	port, err := parseLinkPort(jsonValue(data["port"]), 0)
	if err != nil {
		return proxyLinkConfig{}, err
	}
	host := jsonValue(data["add"])
	uuid := jsonValue(data["id"])
	if host == "" || uuid == "" {
		return proxyLinkConfig{}, fmt.Errorf("VMess ссылка не содержит адрес или UUID")
	}
	tls := strings.EqualFold(jsonValue(data["tls"]), "tls")
	return proxyLinkConfig{
		protocol:      "vmess",
		host:          host,
		port:          port,
		uuid:          uuid,
		cipher:        firstNonEmpty(jsonValue(data["scy"]), "auto"),
		alterID:       queryInt(url.Values{"aid": []string{jsonValue(data["aid"])}}, "aid"),
		network:       firstNonEmpty(jsonValue(data["net"]), "tcp"),
		tls:           tls,
		security:      map[bool]string{true: "tls", false: "none"}[tls],
		serverName:    firstNonEmpty(jsonValue(data["sni"]), jsonValue(data["host"])),
		fingerprint:   jsonValue(data["fp"]),
		alpn:          splitList(jsonValue(data["alpn"])),
		path:          jsonValue(data["path"]),
		transportHost: jsonValue(data["host"]),
		insecure:      queryBool(jsonValue(data["allowInsecure"])),
	}, nil
}

func parseShadowsocksLink(link, scheme string) (proxyLinkConfig, error) {
	content := strings.SplitN(link[len(scheme)+3:], "#", 2)[0]
	var parsed *url.URL
	var err error
	if strings.Contains(content, "@") {
		parsed, err = url.Parse("http://" + content)
	} else {
		decoded, decodeErr := decodeLinkBase64(content)
		if decodeErr != nil {
			return proxyLinkConfig{}, fmt.Errorf("Shadowsocks ссылка содержит некорректный base64")
		}
		parsed, err = url.Parse("http://" + string(decoded))
	}
	if err != nil || parsed.User == nil || parsed.Hostname() == "" {
		return proxyLinkConfig{}, fmt.Errorf("некорректная Shadowsocks ссылка")
	}
	method := parsed.User.Username()
	password, hasPassword := parsed.User.Password()
	if !hasPassword {
		auth, decodeErr := decodeLinkBase64(method)
		if decodeErr == nil {
			method, password, hasPassword = strings.Cut(string(auth), ":")
		} else {
			return proxyLinkConfig{}, fmt.Errorf("Shadowsocks ссылка не содержит method:password")
		}
	}
	port, err := parseLinkPort(parsed.Port(), 0)
	if err != nil {
		return proxyLinkConfig{}, err
	}
	proxy := proxyLinkConfig{
		protocol: "ss", host: parsed.Hostname(), port: port, method: method,
		password: password, network: "tcp", pluginOpts: make(map[string]string),
	}
	if plugin := parsed.Query().Get("plugin"); plugin != "" {
		parts := strings.Split(plugin, ";")
		proxy.plugin = parts[0]
		for _, option := range parts[1:] {
			key, value, ok := strings.Cut(option, "=")
			if ok {
				proxy.pluginOpts[key] = value
			} else if option != "" {
				proxy.pluginOpts[option] = "true"
			}
		}
	}
	if err := validateProxyCredentials(proxy); err != nil {
		return proxyLinkConfig{}, err
	}
	return proxy, nil
}

func parseShadowsocksRLink(link, scheme string) (proxyLinkConfig, error) {
	payload := strings.SplitN(link[len(scheme)+3:], "#", 2)[0]
	decoded, err := decodeLinkBase64(payload)
	if err != nil {
		return proxyLinkConfig{}, fmt.Errorf("ShadowsocksR ссылка содержит некорректный base64")
	}
	main, queryString, _ := strings.Cut(string(decoded), "/?")
	var fields []string
	if strings.HasPrefix(main, "[") {
		end := strings.Index(main, "]:")
		if end < 0 {
			return proxyLinkConfig{}, fmt.Errorf("некорректная ShadowsocksR ссылка")
		}
		fields = append([]string{main[1:end]}, strings.SplitN(main[end+2:], ":", 5)...)
	} else {
		fields = strings.SplitN(main, ":", 6)
	}
	if len(fields) != 6 {
		return proxyLinkConfig{}, fmt.Errorf("некорректная ShadowsocksR ссылка")
	}
	port, err := parseLinkPort(fields[1], 0)
	if err != nil {
		return proxyLinkConfig{}, err
	}
	passwordBytes, err := decodeLinkBase64(fields[5])
	if err != nil {
		return proxyLinkConfig{}, fmt.Errorf("ShadowsocksR ссылка содержит некорректный пароль")
	}
	query, err := url.ParseQuery(queryString)
	if err != nil {
		return proxyLinkConfig{}, fmt.Errorf("некорректные параметры ShadowsocksR ссылки")
	}
	proxy := proxyLinkConfig{
		protocol: "ssr", host: fields[0], port: port, ssrProtocol: fields[2],
		method: fields[3], obfs: fields[4], password: string(passwordBytes),
		obfsParam:     decodeOptionalBase64(query.Get("obfsparam")),
		protocolParam: decodeOptionalBase64(query.Get("protoparam")),
		network:       "tcp",
	}
	if err := validateProxyCredentials(proxy); err != nil {
		return proxyLinkConfig{}, err
	}
	return proxy, nil
}

func decodeOptionalBase64(value string) string {
	if value == "" {
		return ""
	}
	decoded, err := decodeLinkBase64(value)
	if err != nil {
		return value
	}
	return string(decoded)
}

func jsonValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case json.Number:
		return typed.String()
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case nil:
		return ""
	default:
		return fmt.Sprint(typed)
	}
}

func queryInt(values url.Values, keys ...string) int {
	for _, key := range keys {
		if value := values.Get(key); value != "" {
			parsed, err := strconv.Atoi(value)
			if err == nil && parsed > 0 {
				return parsed
			}
		}
	}
	return 0
}

func queryBool(value string) bool {
	parsed, _ := strconv.ParseBool(value)
	return parsed || value == "1"
}

func splitList(value string) []string {
	if value == "" {
		return nil
	}
	var result []string
	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			result = append(result, item)
		}
	}
	return result
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func buildSingBoxConfig(link string, port int) ([]byte, error) {
	proxy, err := parseProxyLink(link)
	if err != nil {
		return nil, err
	}
	outbound, err := singBoxOutbound(proxy)
	if err != nil {
		return nil, err
	}
	config := map[string]any{
		"log":          map[string]any{"level": "warn"},
		"experimental": singBoxExperimentalOptions(),
		"inbounds": []any{
			map[string]any{"type": "socks", "tag": "local-socks", "listen": "127.0.0.1", "listen_port": port},
		},
		"outbounds": []any{outbound, map[string]any{"type": "direct", "tag": "direct"}},
		"route":     map[string]any{"final": "proxy"},
	}
	return json.MarshalIndent(config, "", "  ")
}

func singBoxExperimentalOptions() map[string]any {
	return map[string]any{
		"cache_file": map[string]any{"enabled": true},
	}
}

func buildSingBoxXrayProfile(raw json.RawMessage, selected *serverMetadata, port int) ([]byte, error) {
	sourceOutbounds, err := xrayOutboundsForCore(raw, selected)
	if err != nil {
		return nil, err
	}

	var outbounds []any
	var tags []string
	usedTags := map[string]bool{"proxy": true, "direct": true, "local-socks": true}
	appendOutbound := func(outbound map[string]any, fallbackTag string) {
		baseTag := strings.TrimSpace(stringValue(outbound["tag"]))
		if baseTag == "" {
			baseTag = fallbackTag
		}
		tag := baseTag
		for suffix := 2; usedTags[tag]; suffix++ {
			tag = fmt.Sprintf("%s-%d", baseTag, suffix)
		}
		usedTags[tag] = true
		outbound["tag"] = tag
		outbounds = append(outbounds, outbound)
		tags = append(tags, tag)
	}

	for _, value := range sourceOutbounds {
		source, ok := value.(map[string]any)
		if !ok {
			continue
		}
		protocol := stringValue(source["protocol"])
		switch protocol {
		case "dns", "freedom", "loopback":
			continue
		case "blackhole":
			tag := strings.TrimSpace(stringValue(source["tag"]))
			if tag == "" {
				tag = fmt.Sprintf("block-%d", len(outbounds)+1)
			}
			outbounds = append(outbounds, map[string]any{"type": "block", "tag": tag})
		case "hysteria":
			settings, _ := source["settings"].(map[string]any)
			stream, _ := source["streamSettings"].(map[string]any)
			hysteria, _ := stream["hysteriaSettings"].(map[string]any)
			tlsSettings, _ := stream["tlsSettings"].(map[string]any)
			version := intValue(hysteria["version"])
			if version == 0 {
				version = intValue(settings["version"])
			}
			if version != 2 {
				return nil, fmt.Errorf("готовый профиль Xray использует неподдерживаемую версию Hysteria; попробуйте ядро Xray")
			}
			host := stringValue(settings["address"])
			serverPort := intValue(settings["port"])
			password := firstNonEmpty(stringValue(hysteria["auth"]), stringValue(hysteria["auth_str"]))
			if host == "" || serverPort < 1 || serverPort > 65535 || password == "" {
				return nil, fmt.Errorf("Hysteria v2 outbound содержит неполный адрес или auth")
			}

			tls := map[string]any{"enabled": true}
			if serverName := stringValue(tlsSettings["serverName"]); serverName != "" {
				tls["server_name"] = serverName
			}
			if alpn, ok := tlsSettings["alpn"].([]any); ok {
				protocols := make([]string, 0, len(alpn))
				for _, value := range alpn {
					if protocol, ok := value.(string); ok && protocol != "" {
						protocols = append(protocols, protocol)
					}
				}
				if len(protocols) > 0 {
					tls["alpn"] = protocols
				}
			}
			if queryBool(jsonValue(tlsSettings["allowInsecure"])) || queryBool(jsonValue(tlsSettings["insecure"])) {
				tls["insecure"] = true
			}
			if fingerprint := stringValue(tlsSettings["fingerprint"]); fingerprint != "" {
				tls["utls"] = map[string]any{"enabled": true, "fingerprint": fingerprint}
			}

			outbound := map[string]any{
				"type": "hysteria2", "tag": stringValue(source["tag"]),
				"server": host, "server_port": serverPort,
				"password": password, "tls": tls,
			}
			if obfs := stringValue(hysteria["obfs"]); obfs != "" {
				obfsConfig := map[string]any{"type": obfs}
				if obfsPassword := stringValue(hysteria["obfsPassword"]); obfsPassword != "" {
					obfsConfig["password"] = obfsPassword
				}
				outbound["obfs"] = obfsConfig
			}
			appendOutbound(outbound, fmt.Sprintf("hysteria-%d", len(tags)+1))
		case "vless":
			converted, err := buildSingBoxVLESSOutbounds(source)
			if err != nil {
				return nil, fmt.Errorf("готовый профиль Xray: %w", err)
			}
			for _, outbound := range converted {
				appendOutbound(outbound, fmt.Sprintf("vless-%d", len(tags)+1))
			}
		default:
			return nil, fmt.Errorf("готовый профиль Xray содержит outbound %q, который пока не поддерживается конвертером sing-box", protocol)
		}
	}
	if len(tags) == 0 {
		return nil, fmt.Errorf("готовый профиль Xray не содержит поддерживаемых VLESS или Hysteria v2 outbound")
	}
	if len(tags) == 1 {
		for _, value := range outbounds {
			outbound, _ := value.(map[string]any)
			if outbound != nil && stringValue(outbound["tag"]) == tags[0] {
				outbound["tag"] = "proxy"
				break
			}
		}
	} else {
		outbounds = append(outbounds, map[string]any{
			"type": "urltest", "tag": "proxy", "outbounds": tags,
			"url": "https://www.gstatic.com/generate_204", "interval": "3m",
		})
	}
	outbounds = append(outbounds, map[string]any{"type": "direct", "tag": "direct"})
	config := map[string]any{
		"log":          map[string]any{"level": "warn"},
		"experimental": singBoxExperimentalOptions(),
		"inbounds": []any{
			map[string]any{"type": "socks", "tag": "local-socks", "listen": "127.0.0.1", "listen_port": port},
		},
		"outbounds": outbounds,
		"route":     map[string]any{"final": "proxy"},
	}
	return json.MarshalIndent(config, "", "  ")
}

func buildSingBoxVLESSOutbounds(source map[string]any) ([]map[string]any, error) {
	settings, _ := source["settings"].(map[string]any)
	vnext, ok := settings["vnext"].([]any)
	if !ok || len(vnext) == 0 {
		return nil, fmt.Errorf("VLESS outbound не содержит серверов")
	}
	stream, _ := source["streamSettings"].(map[string]any)
	tls, err := buildSingBoxVLESSTLS(stream)
	if err != nil {
		return nil, err
	}
	transport, err := buildSingBoxVLESSTransport(stream)
	if err != nil {
		return nil, err
	}
	baseTag := strings.TrimSpace(stringValue(source["tag"]))

	var outbounds []map[string]any
	for _, value := range vnext {
		server, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("VLESS outbound содержит некорректный сервер")
		}
		host := stringValue(server["address"])
		port := intValue(server["port"])
		users, ok := server["users"].([]any)
		if host == "" || port < 1 || port > 65535 || !ok || len(users) == 0 {
			return nil, fmt.Errorf("VLESS outbound содержит неполный адрес или users")
		}
		for _, value := range users {
			user, ok := value.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("VLESS outbound содержит некорректного пользователя")
			}
			uuid := stringValue(user["id"])
			if uuid == "" {
				return nil, fmt.Errorf("VLESS outbound не содержит UUID")
			}
			encryption := stringValue(user["encryption"])
			if encryption != "" && encryption != "none" {
				return nil, fmt.Errorf("sing-box не поддерживает VLESS encryption %q", encryption)
			}

			outbound := map[string]any{
				"type": "vless", "tag": baseTag,
				"server": host, "server_port": port, "uuid": uuid,
			}
			if flow := stringValue(user["flow"]); flow != "" {
				outbound["flow"] = flow
			}
			if packetEncoding := stringValue(source["packetEncoding"]); packetEncoding != "" {
				outbound["packet_encoding"] = packetEncoding
			}
			if tls != nil {
				outbound["tls"] = tls
			}
			if transport != nil {
				outbound["transport"] = transport
			}
			outbounds = append(outbounds, outbound)
		}
	}
	return outbounds, nil
}

func buildSingBoxVLESSTLS(stream map[string]any) (map[string]any, error) {
	security := stringValue(stream["security"])
	if security == "" || security == "none" {
		return nil, nil
	}
	tlsSettings, _ := stream["tlsSettings"].(map[string]any)
	realitySettings, _ := stream["realitySettings"].(map[string]any)
	tls := map[string]any{"enabled": true}
	switch security {
	case "tls":
		if serverName := stringValue(tlsSettings["serverName"]); serverName != "" {
			tls["server_name"] = serverName
		}
		if alpn, ok := tlsSettings["alpn"].([]any); ok {
			protocols := make([]string, 0, len(alpn))
			for _, value := range alpn {
				if protocol, ok := value.(string); ok && protocol != "" {
					protocols = append(protocols, protocol)
				}
			}
			if len(protocols) > 0 {
				tls["alpn"] = protocols
			}
		}
		if queryBool(jsonValue(tlsSettings["allowInsecure"])) {
			tls["insecure"] = true
		}
		if fingerprint := stringValue(tlsSettings["fingerprint"]); fingerprint != "" {
			tls["utls"] = map[string]any{"enabled": true, "fingerprint": fingerprint}
		}
	case "reality":
		publicKey := stringValue(realitySettings["publicKey"])
		if publicKey == "" {
			return nil, fmt.Errorf("VLESS REALITY outbound не содержит publicKey")
		}
		if serverName := stringValue(realitySettings["serverName"]); serverName != "" {
			tls["server_name"] = serverName
		}
		tls["reality"] = map[string]any{
			"enabled": true, "public_key": publicKey,
			"short_id": stringValue(realitySettings["shortId"]),
		}
		if fingerprint := stringValue(realitySettings["fingerprint"]); fingerprint != "" {
			tls["utls"] = map[string]any{"enabled": true, "fingerprint": fingerprint}
		}
	default:
		return nil, fmt.Errorf("VLESS outbound использует неподдерживаемую security %q", security)
	}
	return tls, nil
}

func buildSingBoxVLESSTransport(stream map[string]any) (map[string]any, error) {
	network := stringValue(stream["network"])
	switch network {
	case "", "tcp":
		tcpSettings, _ := stream["tcpSettings"].(map[string]any)
		header, _ := tcpSettings["header"].(map[string]any)
		if headerType := stringValue(header["type"]); headerType == "" || headerType == "none" {
			return nil, nil
		} else if headerType != "http" {
			return nil, fmt.Errorf("sing-box не поддерживает Xray TCP header %q", headerType)
		}
		request, _ := header["request"].(map[string]any)
		transport := map[string]any{"type": "http"}
		if paths, ok := request["path"].([]any); ok && len(paths) > 0 {
			if path, ok := paths[0].(string); ok && path != "" {
				transport["path"] = path
			}
		}
		if headers, ok := request["headers"].(map[string]any); ok {
			if hostValue, ok := headers["Host"].([]any); ok {
				var hosts []string
				for _, value := range hostValue {
					if host, ok := value.(string); ok && host != "" {
						hosts = append(hosts, host)
					}
				}
				if len(hosts) > 0 {
					transport["host"] = hosts
				}
			}
		}
		return transport, nil
	case "ws":
		settings, _ := stream["wsSettings"].(map[string]any)
		transport := map[string]any{"type": "ws"}
		if path := stringValue(settings["path"]); path != "" {
			transport["path"] = path
		}
		if headers, ok := settings["headers"].(map[string]any); ok && len(headers) > 0 {
			transport["headers"] = headers
		}
		return transport, nil
	case "grpc":
		settings, _ := stream["grpcSettings"].(map[string]any)
		return map[string]any{"type": "grpc", "service_name": stringValue(settings["serviceName"])}, nil
	case "http", "h2":
		settings, _ := stream["httpSettings"].(map[string]any)
		transport := map[string]any{"type": "http"}
		if path := stringValue(settings["path"]); path != "" {
			transport["path"] = path
		}
		if hosts, ok := settings["host"].([]any); ok {
			var values []string
			for _, value := range hosts {
				if host, ok := value.(string); ok && host != "" {
					values = append(values, host)
				}
			}
			if len(values) > 0 {
				transport["host"] = values
			}
		}
		return transport, nil
	case "httpupgrade":
		settings, _ := stream["httpupgradeSettings"].(map[string]any)
		return map[string]any{
			"type": "httpupgrade", "path": stringValue(settings["path"]),
			"host": stringValue(settings["host"]),
		}, nil
	case "xhttp", "splithttp":
		settings := xrayXHTTPSettings(stream)
		if settings == nil {
			return nil, fmt.Errorf("Xray XHTTP outbound не содержит xhttpSettings")
		}
		return buildSingBoxXHTTPTransport(settings)
	default:
		return nil, fmt.Errorf("sing-box не поддерживает Xray VLESS network %q", network)
	}
}

// This allowlist is verified with the sing-box 1.13.0.h5 config decoder.
func buildSingBoxXHTTPTransport(settings map[string]any) (map[string]any, error) {
	transport := map[string]any{"type": "xhttp"}
	for _, key := range []string{"path", "host", "mode"} {
		if value, ok := settings[key]; ok && value != nil && value != "" {
			transport[key] = value
		}
	}

	headers, _ := settings["headers"].(map[string]any)
	normalizedHeaders := make(map[string]string)
	for key, value := range headers {
		if strings.EqualFold(key, "host") {
			if stringValue(transport["host"]) == "" {
				transport["host"] = xrayHeaderHost(value)
			}
			continue
		}
		headerValue := xrayHeaderHost(value)
		if headerValue != "" {
			normalizedHeaders[key] = headerValue
		}
	}
	if len(normalizedHeaders) > 0 {
		transport["headers"] = normalizedHeaders
	}

	extra, err := xrayXHTTPExtra(settings["extra"])
	if err != nil {
		return nil, err
	}
	for key, value := range extra {
		switch key {
		case "scMaxEachPostBytes", "noGRPCHeader":
			transport[key] = value
		case "seqKey":
			return nil, fmt.Errorf("sing-box не поддерживает XHTTP extra field %q", key)
		default:
			return nil, fmt.Errorf("sing-box не поддерживает XHTTP extra field %q", key)
		}
	}
	return transport, nil
}

func singBoxOutbound(proxy proxyLinkConfig) (map[string]any, error) {
	if err := validateProxyCredentials(proxy); err != nil {
		return nil, err
	}
	outbound := map[string]any{
		"type": proxy.protocol, "tag": "proxy",
		"server": proxy.host, "server_port": proxy.port,
	}
	switch proxy.protocol {
	case "vmess":
		outbound["uuid"] = proxy.uuid
		outbound["security"] = proxy.cipher
		outbound["alter_id"] = proxy.alterID
	case "socks":
		outbound["version"] = proxy.version
		if proxy.username != "" {
			outbound["username"] = proxy.username
			outbound["password"] = proxy.password
		}
	case "http":
		if proxy.username != "" {
			outbound["username"] = proxy.username
			outbound["password"] = proxy.password
		}
	case "trojan":
		outbound["password"] = proxy.password
	case "anytls":
		outbound["password"] = proxy.password
	case "ss":
		outbound["type"] = "shadowsocks"
		outbound["method"] = proxy.method
		outbound["password"] = proxy.password
		if proxy.plugin != "" {
			if proxy.plugin != "obfs-local" && proxy.plugin != "v2ray-plugin" {
				return nil, fmt.Errorf("sing-box не поддерживает Shadowsocks plugin %q", proxy.plugin)
			}
			outbound["plugin"] = proxy.plugin
			outbound["plugin_opts"] = encodePluginOptions(proxy.pluginOpts)
		}
	case "hysteria":
		if proxy.network != "tcp" && proxy.network != "udp" {
			return nil, fmt.Errorf("sing-box: Hysteria не поддерживает network %q", proxy.network)
		}
		if proxy.upMbps == 0 || proxy.downMbps == 0 {
			return nil, fmt.Errorf("Hysteria требует параметры upmbps и downmbps")
		}
		outbound["up_mbps"] = proxy.upMbps
		outbound["down_mbps"] = proxy.downMbps
		outbound["auth_str"] = proxy.password
		if proxy.obfs != "" {
			outbound["obfs"] = proxy.obfs
		}
	case "hysteria2":
		outbound["password"] = proxy.password
		if proxy.obfs != "" {
			if proxy.obfsPassword == "" {
				return nil, fmt.Errorf("Hysteria2 obfs требует obfs-password")
			}
			outbound["obfs"] = map[string]any{"type": proxy.obfs, "password": proxy.obfsPassword}
		}
	case "tuic":
		outbound["uuid"] = proxy.uuid
		outbound["password"] = proxy.password
		outbound["congestion_control"] = proxy.congestion
		outbound["udp_relay_mode"] = proxy.udpRelayMode
	case "ssr":
		return nil, fmt.Errorf("sing-box не поддерживает ShadowsocksR; для этой ссылки выберите Mihomo")
	default:
		return nil, fmt.Errorf("sing-box: схема %q не поддерживается", proxy.protocol)
	}

	if proxy.protocol == "trojan" || proxy.protocol == "anytls" || proxy.protocol == "hysteria" ||
		proxy.protocol == "hysteria2" || proxy.protocol == "tuic" || proxy.tls {
		outbound["tls"] = singBoxTLS(proxy)
	}
	if proxy.protocol == "vmess" || proxy.protocol == "trojan" {
		transport, err := singBoxTransport(proxy)
		if err != nil {
			return nil, err
		}
		if transport != nil {
			outbound["transport"] = transport
		}
	}
	return outbound, nil
}

func singBoxTLS(proxy proxyLinkConfig) map[string]any {
	config := map[string]any{"enabled": true}
	if proxy.serverName != "" {
		config["server_name"] = proxy.serverName
	}
	if len(proxy.alpn) > 0 {
		config["alpn"] = proxy.alpn
	}
	if proxy.fingerprint != "" {
		config["utls"] = map[string]any{"enabled": true, "fingerprint": proxy.fingerprint}
	}
	if proxy.insecure {
		config["insecure"] = true
	}
	return config
}

func singBoxTransport(proxy proxyLinkConfig) (map[string]any, error) {
	switch proxy.network {
	case "", "tcp":
		return nil, nil
	case "ws":
		transport := map[string]any{"type": "ws", "path": proxy.path}
		if proxy.transportHost != "" {
			transport["headers"] = map[string]any{"Host": proxy.transportHost}
		}
		return transport, nil
	case "grpc":
		return map[string]any{"type": "grpc", "service_name": proxy.serviceName}, nil
	case "http", "h2":
		transport := map[string]any{"type": "http", "path": proxy.path}
		if proxy.transportHost != "" {
			transport["host"] = []string{proxy.transportHost}
		}
		return transport, nil
	case "httpupgrade":
		return map[string]any{"type": "httpupgrade", "path": proxy.path, "host": proxy.transportHost}, nil
	case "quic":
		return map[string]any{"type": "quic"}, nil
	default:
		return nil, fmt.Errorf("sing-box: транспорт %q не поддерживается", proxy.network)
	}
}

func buildMihomoConfig(link string, port int) ([]byte, error) {
	proxy, err := parseProxyLink(link)
	if err != nil {
		return nil, err
	}
	if err := validateProxyCredentials(proxy); err != nil {
		return nil, err
	}
	var config strings.Builder
	fmt.Fprintf(&config, "socks-port: %d\nallow-lan: false\nbind-address: \"127.0.0.1\"\nmode: \"global\"\nlog-level: \"warning\"\n", port)
	config.WriteString("proxies:\n")
	fmt.Fprintf(&config, "  - name: %s\n    type: %s\n    server: %s\n    port: %d\n",
		yamlQuote("proxy"), yamlQuote(mihomoType(proxy.protocol)), yamlQuote(proxy.host), proxy.port)
	if err := writeMihomoProtocolFields(&config, proxy); err != nil {
		return nil, err
	}
	if proxy.protocol == "vless" || proxy.protocol == "vmess" || proxy.protocol == "trojan" {
		if err := writeMihomoTransport(&config, proxy); err != nil {
			return nil, err
		}
	}
	tlsEnabled := proxy.tls || proxy.protocol == "trojan" || proxy.protocol == "hysteria" ||
		proxy.protocol == "hysteria2" || proxy.protocol == "tuic" || proxy.protocol == "anytls"
	if tlsEnabled {
		if proxy.protocol == "vless" || proxy.protocol == "vmess" || proxy.protocol == "http" {
			config.WriteString("    tls: true\n")
		}
		if proxy.serverName != "" {
			if proxy.protocol == "trojan" || proxy.protocol == "anytls" ||
				proxy.protocol == "hysteria" || proxy.protocol == "hysteria2" || proxy.protocol == "tuic" {
				fmt.Fprintf(&config, "    sni: %s\n", yamlQuote(proxy.serverName))
			} else {
				fmt.Fprintf(&config, "    servername: %s\n", yamlQuote(proxy.serverName))
			}
		}
		if proxy.fingerprint != "" {
			fmt.Fprintf(&config, "    client-fingerprint: %s\n", yamlQuote(proxy.fingerprint))
		}
		if proxy.insecure {
			config.WriteString("    skip-cert-verify: true\n")
		}
		if len(proxy.alpn) > 0 {
			config.WriteString("    alpn:\n")
			for _, protocol := range proxy.alpn {
				fmt.Fprintf(&config, "      - %s\n", yamlQuote(protocol))
			}
		}
		if proxy.protocol == "vless" && proxy.security == "reality" {
			config.WriteString("    reality-opts:\n")
			fmt.Fprintf(&config, "      public-key: %s\n      short-id: %s\n", yamlQuote(proxy.publicKey), yamlQuote(proxy.shortID))
		}
	}
	config.WriteString("proxy-groups:\n  - name: \"OUT\"\n    type: select\n    proxies:\n      - \"proxy\"\nrules:\n  - \"MATCH,OUT\"\n")
	return []byte(config.String()), nil
}

func mihomoType(protocol string) string {
	switch protocol {
	case "socks":
		return "socks5"
	case "ss":
		return "ss"
	case "hysteria2":
		return "hysteria2"
	default:
		return protocol
	}
}

func writeMihomoProtocolFields(config *strings.Builder, proxy proxyLinkConfig) error {
	switch proxy.protocol {
	case "vless", "vmess":
		fmt.Fprintf(config, "    uuid: %s\n    udp: true\n", yamlQuote(proxy.uuid))
		if proxy.protocol == "vmess" {
			fmt.Fprintf(config, "    alterId: %d\n    cipher: %s\n", proxy.alterID, yamlQuote(proxy.cipher))
		}
		if proxy.protocol == "vless" && proxy.flow != "" {
			fmt.Fprintf(config, "    flow: %s\n", yamlQuote(proxy.flow))
		}
	case "trojan":
		fmt.Fprintf(config, "    password: %s\n    udp: true\n", yamlQuote(proxy.password))
	case "socks", "http":
		if proxy.username != "" {
			fmt.Fprintf(config, "    username: %s\n    password: %s\n", yamlQuote(proxy.username), yamlQuote(proxy.password))
		}
		if proxy.protocol == "socks" {
			config.WriteString("    udp: true\n")
		}
	case "anytls":
		fmt.Fprintf(config, "    password: %s\n    udp: true\n", yamlQuote(proxy.password))
	case "ss":
		fmt.Fprintf(config, "    cipher: %s\n    password: %s\n    udp: true\n", yamlQuote(proxy.method), yamlQuote(proxy.password))
		if proxy.plugin != "" {
			plugin := proxy.plugin
			if plugin == "obfs-local" {
				plugin = "obfs"
			}
			fmt.Fprintf(config, "    plugin: %s\n", yamlQuote(plugin))
			if len(proxy.pluginOpts) > 0 {
				config.WriteString("    plugin-opts:\n")
				keys := make([]string, 0, len(proxy.pluginOpts))
				for key := range proxy.pluginOpts {
					keys = append(keys, key)
				}
				sort.Strings(keys)
				for _, key := range keys {
					value := proxy.pluginOpts[key]
					if plugin == "obfs" {
						switch key {
						case "obfs":
							key = "mode"
						case "obfs-host":
							key = "host"
						}
					}
					if plugin == "v2ray-plugin" && (key == "tls" || key == "mux") && queryBool(value) {
						fmt.Fprintf(config, "      %s: true\n", yamlQuote(key))
					} else {
						fmt.Fprintf(config, "      %s: %s\n", yamlQuote(key), yamlQuote(value))
					}
				}
			}
		}
	case "ssr":
		fmt.Fprintf(config, "    cipher: %s\n    password: %s\n    protocol: %s\n    obfs: %s\n",
			yamlQuote(proxy.method), yamlQuote(proxy.password), yamlQuote(proxy.ssrProtocol), yamlQuote(proxy.obfs))
		if proxy.obfsParam != "" {
			fmt.Fprintf(config, "    obfs-param: %s\n", yamlQuote(proxy.obfsParam))
		}
		if proxy.protocolParam != "" {
			fmt.Fprintf(config, "    protocol-param: %s\n", yamlQuote(proxy.protocolParam))
		}
	case "hysteria":
		fmt.Fprintf(config, "    auth-str: %s\n    protocol: %s\n", yamlQuote(proxy.password), yamlQuote(proxy.network))
		if proxy.upMbps > 0 {
			fmt.Fprintf(config, "    up: %s\n", yamlQuote(fmt.Sprintf("%d Mbps", proxy.upMbps)))
		}
		if proxy.downMbps > 0 {
			fmt.Fprintf(config, "    down: %s\n", yamlQuote(fmt.Sprintf("%d Mbps", proxy.downMbps)))
		}
		if proxy.obfs != "" {
			fmt.Fprintf(config, "    obfs: %s\n", yamlQuote(proxy.obfs))
		}
	case "hysteria2":
		fmt.Fprintf(config, "    password: %s\n", yamlQuote(proxy.password))
		if proxy.obfs != "" {
			fmt.Fprintf(config, "    obfs: %s\n    obfs-password: %s\n", yamlQuote(proxy.obfs), yamlQuote(proxy.obfsPassword))
		}
		if proxy.upMbps > 0 {
			fmt.Fprintf(config, "    up: %s\n", yamlQuote(fmt.Sprintf("%d Mbps", proxy.upMbps)))
		}
		if proxy.downMbps > 0 {
			fmt.Fprintf(config, "    down: %s\n", yamlQuote(fmt.Sprintf("%d Mbps", proxy.downMbps)))
		}
	case "tuic":
		fmt.Fprintf(config, "    uuid: %s\n    password: %s\n    udp: true\n    congestion-controller: %s\n    udp-relay-mode: %s\n",
			yamlQuote(proxy.uuid), yamlQuote(proxy.password), yamlQuote(proxy.congestion), yamlQuote(proxy.udpRelayMode))
	default:
		return fmt.Errorf("Mihomo: схема %q не поддерживается", proxy.protocol)
	}
	return nil
}

func writeMihomoTransport(config *strings.Builder, proxy proxyLinkConfig) error {
	if proxy.network == "" || proxy.network == "tcp" {
		return nil
	}
	fmt.Fprintf(config, "    network: %s\n", yamlQuote(proxy.network))
	switch proxy.network {
	case "ws":
		config.WriteString("    ws-opts:\n")
		fmt.Fprintf(config, "      path: %s\n", yamlQuote(proxy.path))
		if proxy.transportHost != "" {
			fmt.Fprintf(config, "      headers:\n        Host: %s\n", yamlQuote(proxy.transportHost))
		}
	case "grpc":
		config.WriteString("    grpc-opts:\n")
		fmt.Fprintf(config, "      grpc-service-name: %s\n", yamlQuote(proxy.serviceName))
	default:
		return fmt.Errorf("Mihomo: транспорт %q не поддерживается", proxy.network)
	}
	return nil
}

func encodePluginOptions(options map[string]string) string {
	keys := make([]string, 0, len(options))
	for key := range options {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		value := options[key]
		if value == "true" {
			parts = append(parts, key)
		} else {
			parts = append(parts, key+"="+value)
		}
	}
	return strings.Join(parts, ";")
}

func buildXrayConfigFromLink(link string, port int) ([]byte, error) {
	proxy, err := parseProxyLink(link)
	if err != nil {
		return nil, err
	}
	if err := validateProxyCredentials(proxy); err != nil {
		return nil, err
	}
	outbound := map[string]any{"tag": "proxy"}
	switch proxy.protocol {
	case "vmess":
		outbound["protocol"] = "vmess"
		outbound["settings"] = map[string]any{"vnext": []any{
			map[string]any{"address": proxy.host, "port": proxy.port, "users": []any{
				map[string]any{"id": proxy.uuid, "alterId": proxy.alterID, "security": proxy.cipher},
			}},
		}}
	case "trojan":
		outbound["protocol"] = "trojan"
		outbound["settings"] = map[string]any{"servers": []any{
			map[string]any{"address": proxy.host, "port": proxy.port, "password": proxy.password},
		}}
	case "socks":
		server := map[string]any{"address": proxy.host, "port": proxy.port}
		if proxy.username != "" {
			server["users"] = []any{map[string]any{"user": proxy.username, "pass": proxy.password}}
		}
		outbound["protocol"] = "socks"
		outbound["settings"] = map[string]any{"servers": []any{server}}
	case "http":
		server := map[string]any{"address": proxy.host, "port": proxy.port}
		if proxy.username != "" {
			server["user"] = proxy.username
			server["pass"] = proxy.password
		}
		outbound["protocol"] = "http"
		outbound["settings"] = map[string]any{"servers": []any{server}}
	case "ss":
		if proxy.plugin != "" {
			return nil, fmt.Errorf("Xray не поддерживает Shadowsocks plugin %q; выберите sing-box или Mihomo", proxy.plugin)
		}
		outbound["protocol"] = "shadowsocks"
		outbound["settings"] = map[string]any{"servers": []any{
			map[string]any{"address": proxy.host, "port": proxy.port, "method": proxy.method, "password": proxy.password},
		}}
	default:
		return nil, fmt.Errorf("Xray не поддерживает схему %q; выберите sing-box или Mihomo", proxy.protocol)
	}
	stream, err := xrayStreamSettings(proxy)
	if err != nil {
		return nil, err
	}
	if stream != nil {
		outbound["streamSettings"] = stream
	}
	config := map[string]any{
		"log":      map[string]any{"loglevel": "warning"},
		"inbounds": []any{localSocksInbound()},
		"outbounds": []any{
			outbound,
			map[string]any{"protocol": "freedom", "tag": "direct"},
		},
	}
	config["inbounds"].([]any)[0].(map[string]any)["port"] = port
	return json.MarshalIndent(config, "", "  ")
}

func xrayStreamSettings(proxy proxyLinkConfig) (map[string]any, error) {
	stream := map[string]any{}
	if proxy.network != "" && proxy.network != "tcp" {
		network := proxy.network
		if network == "h2" {
			network = "http"
		}
		stream["network"] = network
		switch network {
		case "ws":
			settings := map[string]any{"path": proxy.path}
			if proxy.transportHost != "" {
				settings["headers"] = map[string]any{"Host": proxy.transportHost}
			}
			stream["wsSettings"] = settings
		case "grpc":
			stream["grpcSettings"] = map[string]any{"serviceName": proxy.serviceName}
		case "http", "h2":
			host := []string{}
			if proxy.transportHost != "" {
				host = append(host, proxy.transportHost)
			}
			stream["httpSettings"] = map[string]any{"path": proxy.path, "host": host}
		case "httpupgrade":
			stream["httpupgradeSettings"] = map[string]any{"path": proxy.path, "host": proxy.transportHost}
		default:
			return nil, fmt.Errorf("Xray: транспорт %q не поддерживается", proxy.network)
		}
	}
	if proxy.tls {
		tls := map[string]any{"allowInsecure": proxy.insecure}
		if proxy.serverName != "" {
			tls["serverName"] = proxy.serverName
		}
		if proxy.fingerprint != "" {
			tls["fingerprint"] = proxy.fingerprint
		}
		if len(proxy.alpn) > 0 {
			tls["alpn"] = proxy.alpn
		}
		stream["security"] = "tls"
		stream["tlsSettings"] = tls
	}
	if len(stream) == 0 {
		return nil, nil
	}
	return stream, nil
}

func validateProxyCredentials(proxy proxyLinkConfig) error {
	if proxy.host == "" || proxy.port < 1 || proxy.port > 65535 {
		return fmt.Errorf("%s ссылка содержит некорректный адрес или порт", proxy.protocol)
	}
	switch proxy.protocol {
	case "vmess":
		if proxy.uuid == "" {
			return fmt.Errorf("VMess ссылка не содержит UUID")
		}
	case "trojan", "anytls", "hysteria2":
		if proxy.password == "" {
			return fmt.Errorf("%s ссылка не содержит пароль", proxy.protocol)
		}
		if proxy.protocol == "hysteria2" && proxy.obfs != "" && proxy.obfsPassword == "" {
			return fmt.Errorf("Hysteria2 obfs требует obfs-password")
		}
	case "ss":
		if proxy.method == "" || proxy.password == "" {
			return fmt.Errorf("Shadowsocks ссылка должна содержать method и password")
		}
	case "ssr":
		if proxy.method == "" || proxy.password == "" || proxy.ssrProtocol == "" || proxy.obfs == "" {
			return fmt.Errorf("ShadowsocksR ссылка содержит неполные параметры")
		}
	case "tuic":
		if proxy.uuid == "" || proxy.password == "" {
			return fmt.Errorf("TUIC ссылка должна содержать UUID и пароль")
		}
	case "socks", "http":
		if (proxy.username == "") != (proxy.password == "") {
			return fmt.Errorf("%s ссылка должна содержать одновременно логин и пароль", proxy.protocol)
		}
	}
	return nil
}
