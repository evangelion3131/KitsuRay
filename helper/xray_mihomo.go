package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

type mihomoProxyVariant struct {
	name   string
	config string
}

func buildMihomoXrayProfile(raw json.RawMessage, selected *serverMetadata, port int) ([]byte, error) {
	sourceOutbounds, err := xrayOutboundsForCore(raw, selected)
	if err != nil {
		return nil, err
	}

	var proxies []mihomoProxyVariant
	usedNames := map[string]bool{"OUT": true}
	for _, value := range sourceOutbounds {
		source, ok := value.(map[string]any)
		if !ok {
			continue
		}
		switch protocol := stringValue(source["protocol"]); protocol {
		case "freedom", "blackhole", "dns", "loopback":
			continue
		case "vless":
			converted, err := buildMihomoXrayVLESS(source, usedNames)
			if err != nil {
				return nil, fmt.Errorf("готовый профиль Xray: %w", err)
			}
			proxies = append(proxies, converted...)
		case "hysteria":
			converted, err := buildMihomoXrayHysteria(source, usedNames)
			if err != nil {
				return nil, fmt.Errorf("готовый профиль Xray: %w", err)
			}
			proxies = append(proxies, converted)
		default:
			return nil, fmt.Errorf("готовый профиль Xray содержит outbound %q, который пока не поддерживается конвертером Mihomo", protocol)
		}
	}
	if len(proxies) == 0 {
		return nil, fmt.Errorf("готовый профиль Xray не содержит поддерживаемых VLESS или Hysteria outbound")
	}

	var config strings.Builder
	fmt.Fprintf(&config, "socks-port: %d\nallow-lan: false\nbind-address: \"127.0.0.1\"\nmode: \"global\"\nlog-level: \"warning\"\n", port)
	config.WriteString("proxies:\n")
	for _, proxy := range proxies {
		config.WriteString(proxy.config)
	}
	groupType := "select"
	if len(proxies) > 1 {
		groupType = "url-test"
	}
	fmt.Fprintf(&config, "proxy-groups:\n  - name: \"OUT\"\n    type: %s\n    proxies:\n", groupType)
	for _, proxy := range proxies {
		fmt.Fprintf(&config, "      - %s\n", yamlQuote(proxy.name))
	}
	if groupType == "url-test" {
		config.WriteString("    url: \"https://www.gstatic.com/generate_204\"\n    interval: 180\n")
	}
	config.WriteString("rules:\n  - \"MATCH,OUT\"\n")
	return []byte(config.String()), nil
}

func buildMihomoXrayVLESS(source map[string]any, usedNames map[string]bool) ([]mihomoProxyVariant, error) {
	settings, _ := source["settings"].(map[string]any)
	vnext, ok := settings["vnext"].([]any)
	if !ok || len(vnext) == 0 {
		return nil, fmt.Errorf("VLESS outbound не содержит серверов")
	}
	stream, _ := source["streamSettings"].(map[string]any)
	baseTag := strings.TrimSpace(stringValue(source["tag"]))
	var result []mihomoProxyVariant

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
		for _, userValue := range users {
			user, ok := userValue.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("VLESS outbound содержит некорректного пользователя")
			}
			uuid := stringValue(user["id"])
			if uuid == "" {
				return nil, fmt.Errorf("VLESS outbound не содержит UUID")
			}

			name := uniqueMihomoName(baseTag, usedNames)
			var proxy strings.Builder
			fmt.Fprintf(&proxy, "  - name: %s\n    type: vless\n    server: %s\n    port: %d\n    uuid: %s\n    udp: true\n",
				yamlQuote(name), yamlQuote(host), port, yamlQuote(uuid))
			if flow := stringValue(user["flow"]); flow != "" {
				fmt.Fprintf(&proxy, "    flow: %s\n", yamlQuote(flow))
			}
			if encryption := stringValue(user["encryption"]); encryption != "" && encryption != "none" {
				fmt.Fprintf(&proxy, "    encryption: %s\n", yamlQuote(encryption))
			}
			if packetEncoding := stringValue(source["packetEncoding"]); packetEncoding != "" {
				fmt.Fprintf(&proxy, "    packet-encoding: %s\n", yamlQuote(packetEncoding))
			}
			if err := writeMihomoXrayVLESSTLS(&proxy, stream); err != nil {
				return nil, err
			}
			if err := writeMihomoXrayVLESSTransport(&proxy, stream); err != nil {
				return nil, err
			}
			result = append(result, mihomoProxyVariant{name: name, config: proxy.String()})
		}
	}
	return result, nil
}

func writeMihomoXrayVLESSTLS(config *strings.Builder, stream map[string]any) error {
	security := stringValue(stream["security"])
	if security == "" || security == "none" {
		return nil
	}
	tlsSettings, _ := stream["tlsSettings"].(map[string]any)
	realitySettings, _ := stream["realitySettings"].(map[string]any)
	switch security {
	case "tls":
		config.WriteString("    tls: true\n")
		if serverName := stringValue(tlsSettings["serverName"]); serverName != "" {
			fmt.Fprintf(config, "    servername: %s\n", yamlQuote(serverName))
		}
		if fingerprint := stringValue(tlsSettings["fingerprint"]); fingerprint != "" {
			fmt.Fprintf(config, "    client-fingerprint: %s\n", yamlQuote(fingerprint))
		}
		if queryBool(jsonValue(tlsSettings["allowInsecure"])) {
			config.WriteString("    skip-cert-verify: true\n")
		}
		writeMihomoALPN(config, tlsSettings["alpn"])
	case "reality":
		publicKey := stringValue(realitySettings["publicKey"])
		if publicKey == "" {
			return fmt.Errorf("VLESS REALITY outbound не содержит publicKey")
		}
		config.WriteString("    tls: true\n")
		if serverName := stringValue(realitySettings["serverName"]); serverName != "" {
			fmt.Fprintf(config, "    servername: %s\n", yamlQuote(serverName))
		}
		if fingerprint := stringValue(realitySettings["fingerprint"]); fingerprint != "" {
			fmt.Fprintf(config, "    client-fingerprint: %s\n", yamlQuote(fingerprint))
		}
		config.WriteString("    reality-opts:\n")
		fmt.Fprintf(config, "      public-key: %s\n      short-id: %s\n",
			yamlQuote(publicKey), yamlQuote(stringValue(realitySettings["shortId"])))
	default:
		return fmt.Errorf("Mihomo не поддерживает Xray VLESS security %q", security)
	}
	return nil
}

func writeMihomoALPN(config *strings.Builder, value any) {
	alpn, ok := value.([]any)
	if !ok || len(alpn) == 0 {
		return
	}
	var protocols []string
	for _, item := range alpn {
		if protocol, ok := item.(string); ok && protocol != "" {
			protocols = append(protocols, protocol)
		}
	}
	if len(protocols) == 0 {
		return
	}
	config.WriteString("    alpn:\n")
	for _, protocol := range protocols {
		fmt.Fprintf(config, "      - %s\n", yamlQuote(protocol))
	}
}

func writeMihomoXrayVLESSTransport(config *strings.Builder, stream map[string]any) error {
	network := stringValue(stream["network"])
	switch network {
	case "", "tcp":
		tcpSettings, _ := stream["tcpSettings"].(map[string]any)
		header, _ := tcpSettings["header"].(map[string]any)
		if headerType := stringValue(header["type"]); headerType != "" && headerType != "none" {
			return fmt.Errorf("Mihomo не поддерживает Xray TCP header %q", headerType)
		}
	case "ws":
		settings, _ := stream["wsSettings"].(map[string]any)
		config.WriteString("    network: \"ws\"\n    ws-opts:\n")
		fmt.Fprintf(config, "      path: %s\n", yamlQuote(stringValue(settings["path"])))
		writeMihomoHeaders(config, settings["headers"], 8)
	case "grpc":
		settings, _ := stream["grpcSettings"].(map[string]any)
		config.WriteString("    network: \"grpc\"\n    grpc-opts:\n")
		fmt.Fprintf(config, "      grpc-service-name: %s\n", yamlQuote(stringValue(settings["serviceName"])))
	case "http", "h2":
		settings, _ := stream["httpSettings"].(map[string]any)
		optsKey := "http-opts"
		if network == "h2" {
			optsKey = "h2-opts"
		}
		fmt.Fprintf(config, "    network: %s\n    %s:\n", yamlQuote(network), optsKey)
		if path := stringValue(settings["path"]); path != "" {
			fmt.Fprintf(config, "      path: %s\n", yamlQuote(path))
		}
		if hosts, ok := settings["host"].([]any); ok && len(hosts) > 0 {
			config.WriteString("      host:\n")
			for _, value := range hosts {
				if host, ok := value.(string); ok && host != "" {
					fmt.Fprintf(config, "        - %s\n", yamlQuote(host))
				}
			}
		}
	case "httpupgrade":
		settings, _ := stream["httpupgradeSettings"].(map[string]any)
		config.WriteString("    network: \"ws\"\n    ws-opts:\n      v2ray-http-upgrade: true\n")
		fmt.Fprintf(config, "      path: %s\n", yamlQuote(stringValue(settings["path"])))
		if host := xrayTransportHost(settings); host != "" {
			fmt.Fprintf(config, "      headers:\n        Host: %s\n", yamlQuote(host))
		}
	case "xhttp", "splithttp":
		settings := xrayXHTTPSettings(stream)
		if settings == nil {
			return fmt.Errorf("Xray XHTTP outbound не содержит xhttpSettings")
		}
		options, err := mihomoXHTTPOptions(settings)
		if err != nil {
			return err
		}
		encoded, err := json.Marshal(options)
		if err != nil {
			return fmt.Errorf("не удалось собрать Mihomo XHTTP options: %w", err)
		}
		config.WriteString("    network: \"xhttp\"\n")
		fmt.Fprintf(config, "    xhttp-opts: %s\n", encoded)
	default:
		return fmt.Errorf("Mihomo не поддерживает Xray VLESS network %q", network)
	}
	return nil
}

func mihomoXHTTPOptions(settings map[string]any) (map[string]any, error) {
	options := make(map[string]any)
	for _, key := range []string{"path", "host", "mode", "headers"} {
		if value, ok := settings[key]; ok && value != nil {
			options[key] = value
		}
	}
	if stringValue(options["host"]) == "" {
		if headers, ok := settings["headers"].(map[string]any); ok {
			options["host"] = xrayHeaderHost(headers["Host"])
		}
	}
	extra, err := xrayXHTTPExtra(settings["extra"])
	if err != nil {
		return nil, err
	}
	for key, value := range normalizeMihomoXHTTPExtra(extra).(map[string]any) {
		options[key] = value
	}
	return options, nil
}

func xrayXHTTPSettings(stream map[string]any) map[string]any {
	settings, _ := stream["xhttpSettings"].(map[string]any)
	if settings == nil {
		settings, _ = stream["splithttpSettings"].(map[string]any)
	}
	return settings
}

func xrayXHTTPExtra(value any) (map[string]any, error) {
	switch typed := value.(type) {
	case nil:
		return map[string]any{}, nil
	case map[string]any:
		return typed, nil
	case string:
		var values map[string]any
		if err := json.Unmarshal([]byte(typed), &values); err != nil {
			return nil, fmt.Errorf("Xray XHTTP extra содержит некорректный JSON")
		}
		return values, nil
	default:
		return nil, fmt.Errorf("Xray XHTTP extra имеет неподдерживаемый формат")
	}
}

func normalizeMihomoXHTTPExtra(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		normalized := make(map[string]any, len(typed))
		for key, item := range typed {
			key = camelToKebab(key)
			if key == "headers" {
				normalized[key] = item
			} else {
				normalized[key] = normalizeMihomoXHTTPExtra(item)
			}
		}
		return normalized
	case []any:
		for i, item := range typed {
			typed[i] = normalizeMihomoXHTTPExtra(item)
		}
	}
	return value
}

func camelToKebab(value string) string {
	runes := []rune(value)
	var result strings.Builder
	for i, r := range runes {
		if r == '_' {
			result.WriteByte('-')
			continue
		}
		if r >= 'A' && r <= 'Z' {
			previousLower := i > 0 && ((runes[i-1] >= 'a' && runes[i-1] <= 'z') || (runes[i-1] >= '0' && runes[i-1] <= '9'))
			acronymEnd := i > 0 && runes[i-1] >= 'A' && runes[i-1] <= 'Z' && i+1 < len(runes) && runes[i+1] >= 'a' && runes[i+1] <= 'z'
			if (previousLower || acronymEnd) && runes[i-1] != '_' && runes[i-1] != '-' {
				result.WriteByte('-')
			}
			r += 'a' - 'A'
		}
		result.WriteRune(r)
	}
	return result.String()
}

func writeMihomoHeaders(config *strings.Builder, value any, indent int) {
	headers, ok := value.(map[string]any)
	if !ok || len(headers) == 0 {
		return
	}
	prefix := strings.Repeat(" ", indent)
	config.WriteString(prefix + "headers:\n")
	for key, value := range headers {
		fmt.Fprintf(config, "%s  %s: %s\n", prefix, yamlQuote(key), yamlQuote(xrayHeaderHost(value)))
	}
}

func xrayHeaderHost(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case []any:
		if len(typed) > 0 {
			return stringValue(typed[0])
		}
	}
	return ""
}

func xrayTransportHost(settings map[string]any) string {
	if host := stringValue(settings["host"]); host != "" {
		return host
	}
	headers, _ := settings["headers"].(map[string]any)
	return xrayHeaderHost(headers["Host"])
}

func buildMihomoXrayHysteria(source map[string]any, usedNames map[string]bool) (mihomoProxyVariant, error) {
	settings, _ := source["settings"].(map[string]any)
	stream, _ := source["streamSettings"].(map[string]any)
	hysteria, _ := stream["hysteriaSettings"].(map[string]any)
	tlsSettings, _ := stream["tlsSettings"].(map[string]any)
	version := intValue(hysteria["version"])
	if version == 0 {
		version = intValue(settings["version"])
	}
	host, port := stringValue(settings["address"]), intValue(settings["port"])
	auth := firstNonEmpty(stringValue(hysteria["auth"]), stringValue(hysteria["auth_str"]))
	if host == "" || port < 1 || port > 65535 || auth == "" {
		return mihomoProxyVariant{}, fmt.Errorf("Hysteria outbound содержит неполный адрес или auth")
	}
	if version != 1 && version != 2 {
		return mihomoProxyVariant{}, fmt.Errorf("Mihomo не поддерживает Xray Hysteria version %d", version)
	}

	name := uniqueMihomoName(stringValue(source["tag"]), usedNames)
	protocol := map[int]string{1: "hysteria", 2: "hysteria2"}[version]
	var proxy strings.Builder
	fmt.Fprintf(&proxy, "  - name: %s\n    type: %s\n    server: %s\n    port: %d\n",
		yamlQuote(name), yamlQuote(protocol), yamlQuote(host), port)
	if version == 1 {
		fmt.Fprintf(&proxy, "    auth-str: %s\n    protocol: %s\n",
			yamlQuote(auth), yamlQuote(firstNonEmpty(stringValue(hysteria["network"]), "udp")))
	} else {
		fmt.Fprintf(&proxy, "    password: %s\n", yamlQuote(auth))
		if obfs := stringValue(hysteria["obfs"]); obfs != "" {
			fmt.Fprintf(&proxy, "    obfs: %s\n    obfs-password: %s\n",
				yamlQuote(obfs), yamlQuote(stringValue(hysteria["obfsPassword"])))
		}
	}
	if serverName := stringValue(tlsSettings["serverName"]); serverName != "" {
		fmt.Fprintf(&proxy, "    sni: %s\n", yamlQuote(serverName))
	}
	if queryBool(jsonValue(tlsSettings["allowInsecure"])) || queryBool(jsonValue(tlsSettings["insecure"])) {
		proxy.WriteString("    skip-cert-verify: true\n")
	}
	writeMihomoALPN(&proxy, tlsSettings["alpn"])
	return mihomoProxyVariant{name: name, config: proxy.String()}, nil
}

func uniqueMihomoName(base string, used map[string]bool) string {
	if base == "" {
		base = "proxy"
	}
	name := base
	for suffix := 2; used[name]; suffix++ {
		name = fmt.Sprintf("%s-%d", base, suffix)
	}
	used[name] = true
	return name
}
