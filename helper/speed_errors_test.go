package main

import (
	"errors"
	"strings"
	"testing"
)

func TestSOCKSConnectFailureCategories(t *testing.T) {
	tests := []struct {
		name         string
		code         byte
		output       string
		wantStatus   string
		wantCategory string
	}{
		{
			name: "server refused connection", code: 1,
			output:     "dial tcp: connection refused",
			wantStatus: "server_unavailable", wantCategory: "server_unavailable",
		},
		{
			name: "TLS handshake failure", code: 1,
			output:     "\x1b[31mTLS handshake failed\x1b[0m",
			wantStatus: "handshake_failed", wantCategory: "handshake_failed",
		},
		{
			name: "unknown cause", code: 1,
			wantStatus: "upstream_failed", wantCategory: "upstream_failed",
		},
		{
			name: "SOCKS network unreachable", code: 3,
			wantStatus: "server_unavailable", wantCategory: "server_unavailable",
		},
		{
			name: "unsupported command", code: 7,
			wantStatus: "unsupported_by_core", wantCategory: "unsupported_by_core",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := socksConnectFailure(test.code, test.output)
			var failure *speedFailure
			if !errors.As(err, &failure) {
				t.Fatalf("error %T does not wrap speedFailure", err)
			}
			if failure.status != test.wantStatus || speedCategoryForStatus(failure.status) != test.wantCategory {
				t.Fatalf("status/category = %q/%q, want %q/%q",
					failure.status, speedCategoryForStatus(failure.status), test.wantStatus, test.wantCategory)
			}
		})
	}
}

func TestCoreOutputFailureCategories(t *testing.T) {
	tests := []struct {
		output string
		want   string
	}{
		{"\x1b[31mFATAL\x1b[0m decode config: unknown field transport.seqKey", "unsupported_by_core"},
		{"TLS handshake failed: invalid certificate", "handshake_failed"},
		{"dial tcp: connection refused", "server_unavailable"},
		{"remote proxy returned an undocumented error", "upstream_failed"},
	}
	for _, test := range tests {
		if got := coreOutputFailureStatus(test.output); got != test.want {
			t.Errorf("coreOutputFailureStatus(%q) = %q, want %q", test.output, got, test.want)
		}
	}
}

func TestSanitizeSpeedReasonRemovesANSIEntitiesAndPrivateEndpoints(t *testing.T) {
	input := "\x1b[31mFATAL\x1b[0m decode config at &quot;~/.config/vless-eevee/speed-123.json&quot;: " +
		"unknown field \"seqKey\" on node.example:443"
	got := sanitizeSpeedReason(input)
	for _, forbidden := range []string{"\x1b", "&quot;", "~/.config", "speed-123.json", "node.example", "443"} {
		if strings.Contains(got, forbidden) {
			t.Errorf("sanitized speed reason contains %q: %s", forbidden, got)
		}
	}
	for _, expected := range []string{"FATAL", "\"seqKey\"", "[путь]", "[адрес]"} {
		if !strings.Contains(got, expected) {
			t.Errorf("sanitized speed reason missing %q: %s", expected, got)
		}
	}
}
