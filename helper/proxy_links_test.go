package main

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

func TestProxyLinksBuildSingBoxAndMihomoConfigs(t *testing.T) {
	vmessPayload := base64.StdEncoding.EncodeToString([]byte(
		`{"add":"vmess.example","port":"443","id":"11111111-1111-4111-8111-111111111111","aid":"0","scy":"auto","net":"ws","tls":"tls","sni":"front.example","host":"cdn.example","path":"/edge"}`,
	))
	shadowsocksAuth := base64.StdEncoding.EncodeToString([]byte("aes-128-gcm:secret"))
	links := []struct {
		name        string
		link        string
		singBoxType string
		singBoxHas  []string
		mihomoType  string
		mihomoHas   []string
	}{
		{
			name:        "vmess",
			link:        "vmess://" + vmessPayload,
			singBoxType: `"type": "vmess"`,
			singBoxHas:  []string{`"uuid": "11111111-1111-4111-8111-111111111111"`, `"server_name": "front.example"`, `"path": "/edge"`},
			mihomoType:  "type: \"vmess\"",
			mihomoHas:   []string{"uuid: \"11111111-1111-4111-8111-111111111111\"", "servername: \"front.example\"", "path: \"/edge\""},
		},
		{
			name:        "trojan",
			link:        "trojan://secret@trojan.example:443?sni=front.example&type=grpc&serviceName=tunnel",
			singBoxType: `"type": "trojan"`,
			singBoxHas:  []string{`"password": "secret"`, `"server_name": "front.example"`, `"service_name": "tunnel"`},
			mihomoType:  "type: \"trojan\"",
			mihomoHas:   []string{"password: \"secret\"", "sni: \"front.example\"", "grpc-service-name: \"tunnel\""},
		},
		{
			name:        "shadowsocks",
			link:        "ss://" + shadowsocksAuth + "@ss.example:8388",
			singBoxType: `"type": "shadowsocks"`,
			singBoxHas:  []string{`"method": "aes-128-gcm"`, `"password": "secret"`},
			mihomoType:  "type: \"ss\"",
			mihomoHas:   []string{"cipher: \"aes-128-gcm\"", "password: \"secret\""},
		},
		{
			name:        "shadowsocks-alias",
			link:        "shadowsocks://" + shadowsocksAuth + "@ss.example:8388",
			singBoxType: `"type": "shadowsocks"`,
			singBoxHas:  []string{`"method": "aes-128-gcm"`, `"password": "secret"`},
			mihomoType:  "type: \"ss\"",
			mihomoHas:   []string{"cipher: \"aes-128-gcm\"", "password: \"secret\""},
		},
		{
			name:        "socks5",
			link:        "socks5://alice:secret@socks.example:1080",
			singBoxType: `"type": "socks"`,
			singBoxHas:  []string{`"version": "5"`, `"username": "alice"`, `"password": "secret"`},
			mihomoType:  "type: \"socks5\"",
			mihomoHas:   []string{"username: \"alice\"", "password: \"secret\""},
		},
		{
			name:        "http",
			link:        "http://alice:secret@http.example:8080",
			singBoxType: `"type": "http"`,
			singBoxHas:  []string{`"username": "alice"`, `"password": "secret"`},
			mihomoType:  "type: \"http\"",
			mihomoHas:   []string{"username: \"alice\"", "password: \"secret\""},
		},
		{
			name:        "https",
			link:        "https://alice:secret@https.example:443?sni=front.example",
			singBoxType: `"type": "http"`,
			singBoxHas:  []string{`"username": "alice"`, `"password": "secret"`, `"enabled": true`, `"server_name": "front.example"`},
			mihomoType:  "type: \"http\"",
			mihomoHas:   []string{"username: \"alice\"", "password: \"secret\"", "tls: true", "servername: \"front.example\""},
		},
		{
			name:        "hysteria",
			link:        "hysteria://secret@hy.example:443?protocol=udp&upmbps=20&downmbps=50&peer=front.example",
			singBoxType: `"type": "hysteria"`,
			singBoxHas:  []string{`"up_mbps": 20`, `"down_mbps": 50`, `"auth_str": "secret"`, `"server_name": "front.example"`},
			mihomoType:  "type: \"hysteria\"",
			mihomoHas:   []string{"up: \"20 Mbps\"", "down: \"50 Mbps\"", "auth-str: \"secret\"", "sni: \"front.example\""},
		},
		{
			name:        "hysteria2",
			link:        "hy2://secret@hy2.example:443?sni=front.example&obfs=salamander&obfs-password=hidden",
			singBoxType: `"type": "hysteria2"`,
			singBoxHas:  []string{`"password": "secret"`, `"type": "salamander"`, `"password": "hidden"`, `"server_name": "front.example"`},
			mihomoType:  "type: \"hysteria2\"",
			mihomoHas:   []string{"password: \"secret\"", "obfs: \"salamander\"", "obfs-password: \"hidden\"", "sni: \"front.example\""},
		},
		{
			name:        "tuic",
			link:        "tuic://11111111-1111-4111-8111-111111111111:secret@tuic.example:443?congestion_control=bbr&udp_relay_mode=quic",
			singBoxType: `"type": "tuic"`,
			singBoxHas:  []string{`"uuid": "11111111-1111-4111-8111-111111111111"`, `"password": "secret"`, `"congestion_control": "bbr"`},
			mihomoType:  "type: \"tuic\"",
			mihomoHas:   []string{"uuid: \"11111111-1111-4111-8111-111111111111\"", "password: \"secret\"", "congestion-controller: \"bbr\""},
		},
		{
			name:        "anytls",
			link:        "anytls://secret@anytls.example:443?sni=front.example",
			singBoxType: `"type": "anytls"`,
			singBoxHas:  []string{`"password": "secret"`, `"server_name": "front.example"`},
			mihomoType:  "type: \"anytls\"",
			mihomoHas:   []string{"password: \"secret\"", "sni: \"front.example\""},
		},
	}

	for _, test := range links {
		t.Run(test.name, func(t *testing.T) {
			parsed, err := parseProxyLink(test.link)
			if err != nil {
				t.Fatal(err)
			}
			if parsed.host == "" || parsed.port < 1 {
				t.Fatalf("parsed endpoint = %q:%d", parsed.host, parsed.port)
			}

			singBoxConfig, err := buildSingBoxConfig(test.link, 1080)
			if err != nil {
				t.Fatal(err)
			}
			if !json.Valid(singBoxConfig) || !strings.Contains(string(singBoxConfig), test.singBoxType) {
				t.Fatalf("unexpected sing-box config:\n%s", singBoxConfig)
			}
			assertSingBoxCacheFileEnabled(t, singBoxConfig)
			for _, expected := range test.singBoxHas {
				if !strings.Contains(string(singBoxConfig), expected) {
					t.Errorf("sing-box config missing %q:\n%s", expected, singBoxConfig)
				}
			}

			mihomoConfig, err := buildMihomoConfig(test.link, 1080)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(mihomoConfig), test.mihomoType) {
				t.Fatalf("unexpected Mihomo config:\n%s", mihomoConfig)
			}
			for _, expected := range test.mihomoHas {
				if !strings.Contains(string(mihomoConfig), expected) {
					t.Errorf("Mihomo config missing %q:\n%s", expected, mihomoConfig)
				}
			}
		})
	}
}

func TestShadowsocksRRequiresMihomo(t *testing.T) {
	password := base64.StdEncoding.EncodeToString([]byte("secret"))
	makeLink := func(address string) string {
		payload := base64.StdEncoding.EncodeToString([]byte(
			address + ":auth_sha1_v4:aes-128-ctr:tls1.2_ticket_auth:" + password + "/?obfsparam=" +
				base64.StdEncoding.EncodeToString([]byte("front.example")),
		))
		return "ssr://" + payload
	}
	link := makeLink("ssr.example:443")

	config, err := buildMihomoConfig(link, 1080)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"type: \"ssr\"", "auth_sha1_v4", "tls1.2_ticket_auth"} {
		if !strings.Contains(string(config), expected) {
			t.Errorf("Mihomo config missing %q:\n%s", expected, config)
		}
	}
	if _, err := buildSingBoxConfig(link, 1080); err == nil || !strings.Contains(err.Error(), "не поддерживает ShadowsocksR") {
		t.Fatalf("sing-box SSR error = %v, want explicit unsupported message", err)
	}

	ipv6, err := parseProxyLink(makeLink("[2001:db8::1]:443"))
	if err != nil {
		t.Fatal(err)
	}
	if ipv6.host != "2001:db8::1" {
		t.Fatalf("parsed IPv6 host = %q", ipv6.host)
	}
}

func TestXrayBuildsSupportedNonVlessLinks(t *testing.T) {
	vmessPayload := base64.StdEncoding.EncodeToString([]byte(
		`{"add":"vmess.example","port":"443","id":"11111111-1111-4111-8111-111111111111","aid":"0","scy":"auto","net":"tcp","tls":"tls"}`,
	))
	shadowsocksAuth := base64.StdEncoding.EncodeToString([]byte("aes-128-gcm:secret"))
	for _, test := range []struct {
		name, link, protocol string
	}{
		{"vmess", "vmess://" + vmessPayload, `"protocol": "vmess"`},
		{"trojan", "trojan://secret@trojan.example:443", `"protocol": "trojan"`},
		{"ss", "ss://" + shadowsocksAuth + "@ss.example:8388", `"protocol": "shadowsocks"`},
		{"socks5", "socks5://alice:secret@socks.example:1080", `"protocol": "socks"`},
		{"http", "http://alice:secret@http.example:8080", `"protocol": "http"`},
		{"https", "https://alice:secret@https.example:443", `"protocol": "http"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			config, err := buildXrayConfigFromLink(test.link, 1080)
			if err != nil {
				t.Fatal(err)
			}
			if !json.Valid(config) || !strings.Contains(string(config), test.protocol) {
				t.Fatalf("unexpected Xray config:\n%s", config)
			}
		})
	}

	if _, err := buildXrayConfigFromLink("tuic://uuid:secret@tuic.example:443", 1080); err == nil {
		t.Fatal("Xray accepted TUIC; it should require sing-box or Mihomo")
	}
}

func TestProxyLinkParserRejectsMalformedInputs(t *testing.T) {
	tests := []string{
		"vmess://not-base64",
		"ss://not-base64",
		"ss://YWVzLTEyOC1nY206c2VjcmV0@ss.example:70000",
		"trojan://@trojan.example:443",
		"anytls://@anytls.example:443",
		"http://proxy.example",
	}
	for _, link := range tests {
		t.Run(link, func(t *testing.T) {
			if _, err := parseProxyLink(link); err == nil {
				t.Errorf("malformed proxy link was accepted: %s", link)
			}
		})
	}
}
