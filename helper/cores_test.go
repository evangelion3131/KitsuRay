package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCoreOutputLogPersistsOutput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "xray.log")
	output, err := newCoreOutputLog(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := output.Write([]byte("core output\n")); err != nil {
		t.Fatal(err)
	}
	if err := output.Close(); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(contents), "core output\n"; got != want {
		t.Fatalf("core log = %q, want %q", got, want)
	}
}

func assertSingBoxCacheFileEnabled(t *testing.T, config []byte) {
	t.Helper()
	var decoded struct {
		Experimental struct {
			CacheFile struct {
				Enabled bool `json:"enabled"`
			} `json:"cache_file"`
		} `json:"experimental"`
	}
	if err := json.Unmarshal(config, &decoded); err != nil {
		t.Fatal(err)
	}
	if !decoded.Experimental.CacheFile.Enabled {
		t.Fatalf("sing-box cache file is not enabled:\n%s", config)
	}
}

func TestCoreAdaptersBuildConfigsFromVLESSLinks(t *testing.T) {
	link := "vless://11111111-1111-4111-8111-111111111111@node.example:443?security=reality&sni=front.example&fp=chrome&pbk=public-key&sid=abcd&type=ws&path=%2Fedge&host=cdn.example#test"
	tests := []struct {
		core     string
		contains []string
	}{
		{core: "xray", contains: []string{`"protocol": "socks"`, `"auth": "noauth"`, `"port": 1080`, `"network": "ws"`}},
		{core: "sing-box", contains: []string{`"type": "socks"`, `"listen_port": 1080`, `"type": "vless"`, `"public_key": "public-key"`}},
		{core: "mihomo", contains: []string{"socks-port: 1080", "type: vless", "public-key: \"public-key\"", "ws-opts:"}},
	}

	for _, tt := range tests {
		t.Run(tt.core, func(t *testing.T) {
			adapter, err := getCoreAdapter(tt.core)
			if err != nil {
				t.Fatal(err)
			}
			config, err := adapter.BuildConfig(link, nil, nil, 1080)
			if err != nil {
				t.Fatal(err)
			}
			for _, fragment := range tt.contains {
				if !strings.Contains(string(config), fragment) {
					t.Errorf("config for %s does not contain %q:\n%s", tt.core, fragment, config)
				}
			}
			if tt.core != "mihomo" && !json.Valid(config) {
				t.Fatalf("config for %s is not valid JSON: %s", tt.core, config)
			}
			if tt.core == "sing-box" {
				assertSingBoxCacheFileEnabled(t, config)
			}
		})
	}
}

func TestSingBoxPassesDataDirectoryToCore(t *testing.T) {
	got := (singBoxAdapter{}).CommandArgs("config.json", "state-dir")
	want := []string{"run", "-D", "state-dir", "-c", "config.json"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sing-box args = %v, want %v", got, want)
	}
}

func TestCoreAdaptersUseNativeConfigCheckCommands(t *testing.T) {
	tests := []struct {
		adapter coreAdapter
		want    []string
	}{
		{xrayAdapter{}, []string{"run", "-test", "-c", "config.json"}},
		{singBoxAdapter{}, []string{"check", "-D", "state-dir", "-c", "config.json"}},
		{mihomoAdapter{}, []string{"-t", "-d", "state-dir", "-f", "config.yaml"}},
	}
	for _, test := range tests {
		path := "config.json"
		if test.adapter.Name() == "mihomo" {
			path = "config.yaml"
		}
		if got := test.adapter.CheckArgs(path, "state-dir"); !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s check args = %v, want %v", test.adapter.Name(), got, test.want)
		}
	}
}

func TestMihomoXrayProxyGroupUsesNumericTestInterval(t *testing.T) {
	raw := json.RawMessage(`{
		"outbounds": [
			{"protocol":"vless","tag":"OUT","settings":{"vnext":[{"address":"one.example","port":443,"users":[{"id":"11111111-1111-4111-8111-111111111111","encryption":"none"}]}]},"streamSettings":{"network":"tcp"}},
			{"protocol":"vless","tag":"edge","settings":{"vnext":[{"address":"two.example","port":443,"users":[{"id":"22222222-2222-4222-8222-222222222222","encryption":"none"}]}]},"streamSettings":{"network":"tcp"}}
		]
	}`)
	config, err := buildMihomoXrayProfile(raw, nil, 1080)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(config), `interval: 180`) {
		t.Fatalf("Mihomo url-test interval must be an integer number of seconds:\n%s", config)
	}
	if strings.Contains(string(config), `interval: 3m`) {
		t.Fatalf("Mihomo url-test interval contains a duration string:\n%s", config)
	}
	if !strings.Contains(string(config), "name: \"OUT-2\"\n    type: vless") ||
		!strings.Contains(string(config), `- "OUT-2"`) {
		t.Fatalf("proxy name conflicts with the OUT group:\n%s", config)
	}
}

func TestCoreAdaptersUseXrayXHTTPVariantForSelectedNode(t *testing.T) {
	raw := json.RawMessage(`{
		"outbounds": [
			{"protocol":"vless","tag":"not-selected","settings":{"vnext":[{"address":"other.example","port":443,"users":[{"id":"22222222-2222-4222-8222-222222222222","encryption":"none"}]}]},"streamSettings":{"network":"tcp"}},
			{"protocol":"vless","tag":"xhttp-edge","settings":{"vnext":[{"address":"edge.example","port":443,"users":[{"id":"11111111-1111-4111-8111-111111111111","encryption":"none"}]}]},"streamSettings":{"network":"xhttp","security":"reality","realitySettings":{"serverName":"front.example","fingerprint":"chrome","publicKey":"public-key","shortId":"abcd"},"xhttpSettings":{"path":"/download","host":"front.example","mode":"auto","extra":{"scMaxEachPostBytes":100000,"noGRPCHeader":true}}}},
			{"protocol":"freedom","tag":"direct"}
		]
	}`)
	selectedOutbound := 1
	selected := &serverMetadata{OutboundIndex: &selectedOutbound}

	xray, err := getCoreAdapter("xray")
	if err != nil {
		t.Fatal(err)
	}
	xrayConfig, err := xray.BuildConfig("", raw, selected, 1080)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(xrayConfig), `"network": "xhttp"`) {
		t.Fatalf("Xray config lost XHTTP transport:\n%s", xrayConfig)
	}

	singBox, err := getCoreAdapter("sing-box")
	if err != nil {
		t.Fatal(err)
	}
	singBoxConfig, err := singBox.BuildConfig("", raw, selected, 1080)
	if err != nil {
		t.Fatalf("sing-box should convert Xray XHTTP profiles: %v", err)
	}
	assertSingBoxCacheFileEnabled(t, singBoxConfig)
	for _, fragment := range []string{
		`"type": "xhttp"`,
		`"path": "/download"`,
		`"host": "front.example"`,
		`"mode": "auto"`,
		`"scMaxEachPostBytes": 100000`,
		`"noGRPCHeader": true`,
	} {
		if !strings.Contains(string(singBoxConfig), fragment) {
			t.Errorf("sing-box config missing %q:\n%s", fragment, singBoxConfig)
		}
	}

	mihomo, err := getCoreAdapter("mihomo")
	if err != nil {
		t.Fatal(err)
	}
	config, err := mihomo.BuildConfig("", raw, selected, 1080)
	if err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{
		`name: "xhttp-edge"`,
		`network: "xhttp"`,
		`"path":"/download"`,
		`"host":"front.example"`,
		`"mode":"auto"`,
		`"sc-max-each-post-bytes":100000`,
		`"no-grpc-header":true`,
		`public-key: "public-key"`,
	} {
		if !strings.Contains(string(config), fragment) {
			t.Errorf("Mihomo config missing %q:\n%s", fragment, config)
		}
	}
	if strings.Contains(string(config), "not-selected") {
		t.Fatalf("Mihomo config contains an unselected node:\n%s", config)
	}
}

func TestBuildableSpeedAdaptersFallsBackForUnsupportedXHTTPOptions(t *testing.T) {
	raw := json.RawMessage(`{"outbounds":[{"protocol":"vless","tag":"xhttp","settings":{"vnext":[{"address":"edge.example","port":443,"users":[{"id":"11111111-1111-4111-8111-111111111111","encryption":"none"}]}]},"streamSettings":{"network":"xhttp","xhttpSettings":{"path":"/","extra":{"seqKey":"server-sequence-key"}}}}]}`)
	prepared, selected, err := prepareSpeedProfile(raw, &serverMetadata{ConfigProfile: true})
	if err != nil {
		t.Fatal(err)
	}
	adapters, err := buildableSpeedAdapters("sing-box", "", prepared, selected)
	if err != nil {
		t.Fatal(err)
	}
	if len(adapters) == 0 || adapters[0].Name() != "xray" {
		t.Fatalf("first fallback core = %v, want xray", adapterNames(adapters))
	}
}

func adapterNames(adapters []coreAdapter) []string {
	names := make([]string, 0, len(adapters))
	for _, adapter := range adapters {
		names = append(names, adapter.Name())
	}
	return names
}

func TestMihomoBuildsXHTTPFromVLESSLink(t *testing.T) {
	link := "vless://11111111-1111-4111-8111-111111111111@edge.example:443?security=tls&sni=front.example&type=xhttp&path=%2Fdownload&host=front.example&mode=auto"
	singBox, err := getCoreAdapter("sing-box")
	if err != nil {
		t.Fatal(err)
	}
	singBoxConfig, err := singBox.BuildConfig(link, nil, nil, 1080)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(singBoxConfig), `"type": "xhttp"`) {
		t.Fatalf("sing-box config missing XHTTP transport:\n%s", singBoxConfig)
	}

	adapter, err := getCoreAdapter("mihomo")
	if err != nil {
		t.Fatal(err)
	}
	config, err := adapter.BuildConfig(link, nil, nil, 1080)
	if err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{`network: "xhttp"`, `"path":"/download"`, `"host":"front.example"`, `"mode":"auto"`} {
		if !strings.Contains(string(config), fragment) {
			t.Errorf("Mihomo config missing %q:\n%s", fragment, config)
		}
	}
}

func TestSingBoxUsesSelectedNodeFromXrayProfile(t *testing.T) {
	raw := json.RawMessage(`{"outbounds":[{"protocol":"vless","tag":"aggregate","settings":{"vnext":[{"address":"first.example","port":443,"users":[{"id":"11111111-1111-4111-8111-111111111111","encryption":"none"}]},{"address":"selected.example","port":443,"users":[{"id":"22222222-2222-4222-8222-222222222222","encryption":"none"}]}]},"streamSettings":{"network":"tcp"}}]}`)
	outboundIndex, nodeIndex := 0, 1
	selected := &serverMetadata{OutboundIndex: &outboundIndex, NodeKey: "vnext", NodeIndex: &nodeIndex}
	adapter, err := getCoreAdapter("sing-box")
	if err != nil {
		t.Fatal(err)
	}
	config, err := adapter.BuildConfig("", raw, selected, 1080)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(config), `"server": "selected.example"`) {
		t.Fatalf("sing-box config does not use selected Xray node:\n%s", config)
	}
	if strings.Contains(string(config), "first.example") {
		t.Fatalf("sing-box config contains an unselected Xray node:\n%s", config)
	}
}

func TestSingBoxConvertsXrayVLESSProfile(t *testing.T) {
	raw := json.RawMessage(`{
		"outbounds": [
			{"protocol":"vless","tag":"edge","settings":{"vnext":[{"address":"edge.example","port":443,"users":[{"id":"11111111-1111-4111-8111-111111111111","encryption":"none","flow":"xtls-rprx-vision"}]}]},"streamSettings":{"network":"ws","security":"reality","realitySettings":{"serverName":"front.example","fingerprint":"chrome","publicKey":"public-key","shortId":"abcd"},"wsSettings":{"path":"/edge","headers":{"Host":"cdn.example"}}}},
			{"protocol":"freedom","tag":"direct"}
		]
	}`)
	adapter, err := getCoreAdapter("sing-box")
	if err != nil {
		t.Fatal(err)
	}
	config, err := adapter.BuildConfig("", raw, nil, 1080)
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(config) {
		t.Fatalf("generated config is not valid JSON: %s", config)
	}
	for _, fragment := range []string{
		`"type": "vless"`,
		`"tag": "proxy"`,
		`"server": "edge.example"`,
		`"uuid": "11111111-1111-4111-8111-111111111111"`,
		`"flow": "xtls-rprx-vision"`,
		`"server_name": "front.example"`,
		`"public_key": "public-key"`,
		`"short_id": "abcd"`,
		`"fingerprint": "chrome"`,
		`"type": "ws"`,
		`"path": "/edge"`,
		`"Host": "cdn.example"`,
	} {
		if !strings.Contains(string(config), fragment) {
			t.Errorf("generated config missing %q:\n%s", fragment, config)
		}
	}
}

func TestSingBoxConvertsMultiHysteriaXrayProfileToOneUrltestGroup(t *testing.T) {
	raw := json.RawMessage(`{
		"outbounds": [
			{"protocol":"hysteria","tag":"hy2-a","settings":{"address":"one.example","port":443,"version":2},"streamSettings":{"security":"tls","tlsSettings":{"serverName":"sni.example","alpn":["h3"]},"hysteriaSettings":{"version":2,"auth":"secret-a"}}},
			{"protocol":"hysteria","tag":"hy2-b","settings":{"address":"two.example","port":443,"version":2},"streamSettings":{"security":"tls","tlsSettings":{"serverName":"sni.example","alpn":["h3"]},"hysteriaSettings":{"version":2,"auth":"secret-b"}}},
			{"protocol":"vless","tag":"vless-a","settings":{"vnext":[{"address":"vless.example","port":443,"users":[{"id":"11111111-1111-4111-8111-111111111111","encryption":"none"}]}]},"streamSettings":{"network":"tcp","security":"tls","tlsSettings":{"serverName":"vless-sni.example"}}},
			{"protocol":"dns","tag":"dns-out"},
			{"protocol":"freedom","tag":"direct"}
		]
	}`)
	adapter, err := getCoreAdapter("sing-box")
	if err != nil {
		t.Fatal(err)
	}
	config, err := adapter.BuildConfig("", raw, nil, 1080)
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(config) {
		t.Fatalf("generated config is not valid JSON: %s", config)
	}
	var decoded map[string]any
	if err := json.Unmarshal(config, &decoded); err != nil {
		t.Fatal(err)
	}
	outbounds, ok := decoded["outbounds"].([]any)
	if !ok {
		t.Fatalf("outbounds have unexpected type: %T", decoded["outbounds"])
	}
	hysteriaCount := 0
	var urltest map[string]any
	for _, value := range outbounds {
		outbound, ok := value.(map[string]any)
		if !ok {
			continue
		}
		switch outbound["type"] {
		case "hysteria2":
			hysteriaCount++
		case "urltest":
			urltest = outbound
		}
	}
	if hysteriaCount != 2 {
		t.Fatalf("Hysteria2 outbound count = %d, want 2", hysteriaCount)
	}
	if urltest == nil {
		t.Fatal("generated config has no URL-test group")
	}
	group, ok := urltest["outbounds"].([]any)
	if !ok || len(group) != 3 {
		t.Fatalf("urltest members = %v, want both Hysteria2 endpoints and the VLESS outbound", urltest["outbounds"])
	}
	if !strings.Contains(string(config), `"vless-a"`) {
		t.Fatalf("generated config does not include VLESS in urltest group:\n%s", config)
	}
	for _, expected := range []string{
		`"type": "hysteria2"`,
		`"type": "urltest"`,
		`"tag": "proxy"`,
		`"server_name": "sni.example"`,
		`"outbounds": [`,
		`"hy2-a"`,
		`"hy2-b"`,
		`"vless-a"`,
	} {
		if !strings.Contains(string(config), expected) {
			t.Errorf("generated config missing %q:\n%s", expected, config)
		}
	}
}

func TestGetCoreAdapterNormalizesNamesAndRejectsUnknownCores(t *testing.T) {
	adapter, err := getCoreAdapter("  SING-BOX ")
	if err != nil {
		t.Fatal(err)
	}
	if adapter.Name() != "sing-box" {
		t.Fatalf("adapter name = %q, want sing-box", adapter.Name())
	}
	if _, err := getCoreAdapter("unknown"); err == nil {
		t.Fatal("unknown core was accepted")
	}
	defaultAdapter, err := getCoreAdapter("")
	if err != nil || defaultAdapter.Name() != "xray" {
		t.Fatalf("empty core adapter = %v, err = %v; want xray", defaultAdapter, err)
	}
}

func TestCoreParserRejectsInvalidPortsAndMissingRealityKeys(t *testing.T) {
	tests := []string{
		"vless://11111111-1111-4111-8111-111111111111@node.example:65536?security=tls",
		"vless://11111111-1111-4111-8111-111111111111@node.example:443?security=reality&sni=front.example",
	}
	for _, link := range tests {
		if _, err := parseVLESSForCore(link); err == nil {
			t.Errorf("invalid VLESS link was accepted: %s", link)
		}
	}
}
