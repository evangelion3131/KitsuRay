package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAdoptConfigSelectsRequestedServer(t *testing.T) {
	raw := []byte(`{
		"outbounds": [
			{"tag":"proxy-cz","protocol":"vless","settings":{"vnext":[{"address":"cz.example","port":443},{"address":"de.example","port":443}]}},
			{"tag":"direct","protocol":"freedom","settings":{}}
		],
		"routing":{"rules":[
			{"type":"field","outboundTag":"proxy-cz"},
			{"type":"field","outboundTag":"direct"}
		]}
	}`)
	outboundIndex, nodeIndex := 0, 1
	cfg, err := adoptConfig(raw, &serverMetadata{
		Host:          "de.example",
		Port:          443,
		OutboundTag:   "proxy-cz",
		OutboundIndex: &outboundIndex,
		NodeKey:       "vnext",
		NodeIndex:     &nodeIndex,
	})
	if err != nil {
		t.Fatal(err)
	}

	outbounds := cfg.root["outbounds"].([]any)
	selected := outbounds[0].(map[string]any)
	settings := selected["settings"].(map[string]any)
	nodes := settings["vnext"].([]any)
	node := nodes[0].(map[string]any)
	if node["address"] != "de.example" {
		t.Fatalf("selected node = %v, want de.example", node["address"])
	}

	routing := cfg.root["routing"].(map[string]any)
	rules := routing["rules"].([]any)
	proxyRule := rules[0].(map[string]any)
	directRule := rules[1].(map[string]any)
	if proxyRule["outboundTag"] != "proxy-cz" {
		t.Fatalf("proxy routing target = %v, want selected outbound tag", proxyRule["outboundTag"])
	}
	if directRule["outboundTag"] != "direct" {
		t.Fatalf("direct routing target changed: %v", directRule["outboundTag"])
	}
}

func TestMinimalSpeedProfileKeepsOnlySelectedNodeAndServiceOutbounds(t *testing.T) {
	raw := []byte(`{
		"outbounds": [
			{"tag":"proxy-a","protocol":"vless","settings":{"vnext":[
				{"address":"a.example","port":443,"users":[{"id":"11111111-1111-4111-8111-111111111111"}]},
				{"address":"a2.example","port":443,"users":[{"id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"}]}
			]}},
			{"tag":"proxy-b","protocol":"vless","settings":{"vnext":[
				{"address":"b.example","port":443,"users":[{"id":"22222222-2222-4222-8222-222222222222"}]}
			]}},
			{"tag":"direct","protocol":"freedom","settings":{}},
			{"tag":"block","protocol":"blackhole","settings":{}}
		],
		"routing":{"rules":[{"type":"field","outboundTag":"proxy-a"}]}
	}`)
	outboundIndex, nodeIndex := 1, 0
	minimal, selected, err := minimalSpeedProfile(raw, &serverMetadata{
		OutboundIndex: &outboundIndex,
		NodeIndex:     &nodeIndex,
		NodeKey:       "vnext",
	})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(minimal, &decoded); err != nil {
		t.Fatal(err)
	}
	outbounds := decoded["outbounds"].([]any)
	if len(outbounds) != 3 {
		t.Fatalf("minimal outbound count = %d, want selected + direct + block", len(outbounds))
	}
	selectedOutbound := outbounds[0].(map[string]any)
	settings := selectedOutbound["settings"].(map[string]any)
	nodes := settings["vnext"].([]any)
	if len(nodes) != 1 || nodes[0].(map[string]any)["address"] != "b.example" {
		t.Fatalf("selected outbound nodes = %v, want only b.example", nodes)
	}
	if _, exists := decoded["routing"]; exists {
		t.Fatal("speed-test profile retained routing rules for removed outbounds")
	}
	if selected.ConfigProfile || selected.OutboundIndex == nil || *selected.OutboundIndex != 0 {
		t.Fatalf("selected metadata not normalized: %+v", selected)
	}
	for _, name := range []string{"xray", "sing-box", "mihomo"} {
		adapter, err := getCoreAdapter(name)
		if err != nil {
			t.Fatal(err)
		}
		config, err := adapter.BuildConfig("", minimal, selected, 1080)
		if err != nil {
			t.Fatalf("%s could not build minimal speed config: %v", name, err)
		}
		if strings.Contains(string(config), "a.example") ||
			strings.Contains(string(config), "a2.example") ||
			strings.Contains(string(config), "proxy-a") {
			t.Errorf("%s speed config contains an unselected server:\n%s", name, config)
		}
	}
}

func TestAdoptConfigPreservesFullProfileRouting(t *testing.T) {
	raw := []byte(`{
		"outbounds": [
			{"tag":"proxy-a","protocol":"vless","settings":{"vnext":[{"address":"a.example","port":443}]}},
			{"tag":"proxy-b","protocol":"vless","settings":{"vnext":[{"address":"b.example","port":443}]}},
			{"tag":"direct","protocol":"freedom","settings":{}}
		],
		"routing":{"rules":[{"type":"field","balancerTag":"auto"}],
			"balancers":[{"tag":"auto","selector":["proxy-a","proxy-b"]}]}
	}`)
	cfg, err := adoptConfig(raw, &serverMetadata{Name: "Auto", ConfigProfile: true})
	if err != nil {
		t.Fatal(err)
	}

	outbounds := cfg.root["outbounds"].([]any)
	if len(outbounds) != 3 {
		t.Fatalf("outbound count = %d, want all 3 profile outbounds", len(outbounds))
	}
	routing := cfg.root["routing"].(map[string]any)
	rules := routing["rules"].([]any)
	if got := rules[0].(map[string]any)["balancerTag"]; got != "auto" {
		t.Fatalf("profile routing balancer = %v, want auto", got)
	}
}

func TestAdoptConfigRoutesBalancerRulesToSelectedServer(t *testing.T) {
	raw := []byte(`{
		"outbounds":[
			{"tag":"cz","protocol":"vless","settings":{"vnext":[{"address":"cz.example","port":443}]}},
			{"tag":"de","protocol":"vless","settings":{"vnext":[{"address":"de.example","port":443}]}}
		],
		"routing":{
			"rules":[{"type":"field","balancerTag":"auto"}],
			"balancers":[{"tag":"auto","selector":["cz","de"]}]
		}
	}`)
	outboundIndex := 1
	cfg, err := adoptConfig(raw, &serverMetadata{
		OutboundIndex: &outboundIndex,
		Host:          "de.example",
		Port:          443,
	})
	if err != nil {
		t.Fatal(err)
	}

	routing := cfg.root["routing"].(map[string]any)
	rule := routing["rules"].([]any)[0].(map[string]any)
	if rule["outboundTag"] != "de" {
		t.Fatalf("balancer route target = %v, want de", rule["outboundTag"])
	}
	if _, exists := rule["balancerTag"]; exists {
		t.Fatal("selected-server route still uses the automatic balancer")
	}
}

func TestAdoptConfigRewritesProxyRulesToSelectedOutbound(t *testing.T) {
	raw := []byte(`{
		"outbounds":[
			{"tag":"cz","protocol":"vless","settings":{"vnext":[{"address":"cz.example","port":443}]}},
			{"tag":"de","protocol":"vless","settings":{"vnext":[{"address":"de.example","port":443}]}},
			{"tag":"direct","protocol":"freedom","settings":{}}
		],
		"routing":{"rules":[
			{"type":"field","outboundTag":"cz"},
			{"type":"field","outboundTag":"direct"}
		]}
	}`)
	outboundIndex := 1
	cfg, err := adoptConfig(raw, &serverMetadata{OutboundIndex: &outboundIndex})
	if err != nil {
		t.Fatal(err)
	}

	selected := cfg.root["outbounds"].([]any)[0].(map[string]any)
	if selected["tag"] != "de" {
		t.Fatalf("first outbound = %v, want selected outbound de", selected["tag"])
	}
	routing := cfg.root["routing"].(map[string]any)
	rules := routing["rules"].([]any)
	if got := rules[0].(map[string]any)["outboundTag"]; got != "de" {
		t.Fatalf("proxy routing target = %v, want selected outbound de", got)
	}
	if got := rules[1].(map[string]any)["outboundTag"]; got != "direct" {
		t.Fatalf("direct routing target changed: %v", got)
	}
}

func TestConnectionKeyDiffersForSelectedNodesInSameConfig(t *testing.T) {
	outboundIndex, czechNode, germanNode := 0, 0, 1
	config := json.RawMessage(`{"outbounds":[{"protocol":"vless"}]}`)
	base := request{
		Cmd:    "start",
		Config: config,
		Server: &serverMetadata{OutboundIndex: &outboundIndex, NodeIndex: &czechNode},
	}
	germany := base
	germany.Server = &serverMetadata{OutboundIndex: &outboundIndex, NodeIndex: &germanNode}
	if connectionKey(base) == connectionKey(germany) {
		t.Fatal("different selected nodes have the same connection key")
	}
}
