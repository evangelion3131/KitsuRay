package main

import (
	"fmt"
	"html"
	"regexp"
	"strings"
)

var (
	coreANSISequence = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07]*(?:\x07|\x1b\\))`)
	speedURLPattern  = regexp.MustCompile(`(?i)\bhttps?://[^\s"'<>]+`)
	speedUnixPath    = regexp.MustCompile(`(?:~|/(?:home|Users|tmp|var|etc|opt|root)/)[^\s"'<>]+`)
	speedWindowsPath = regexp.MustCompile(`[A-Za-z]:[\\/][^\s"'<>]+`)
	speedIPAddress   = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}(?::\d{1,5})?\b`)
	speedDomain      = regexp.MustCompile(`(?i)\b(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}(?::\d{1,5})?\b`)
)

func stripCoreANSI(value string) string {
	return coreANSISequence.ReplaceAllString(value, "")
}

func sanitizeSpeedReason(value string) string {
	value = html.UnescapeString(stripCoreANSI(value))
	value = speedURLPattern.ReplaceAllString(value, "[адрес]")
	value = speedUnixPath.ReplaceAllString(value, "[путь]")
	value = speedWindowsPath.ReplaceAllString(value, "[путь]")
	value = speedIPAddress.ReplaceAllString(value, "[адрес]")
	value = speedDomain.ReplaceAllString(value, "[адрес]")
	value = strings.Join(strings.Fields(value), " ")
	runes := []rune(value)
	if len(runes) > 500 {
		value = string(runes[len(runes)-500:])
	}
	return strings.TrimSpace(value)
}

func speedCategoryForStatus(status string) string {
	switch status {
	case "proxy_unreachable":
		return "proxy_unreachable"
	case "server_unavailable":
		return "server_unavailable"
	case "handshake_failed", "unsupported_by_core", "config_invalid", "upstream_failed":
		return status
	case "rate_limited", "timeout", "core_failed":
		return status
	case "network_error":
		return "upstream_failed"
	default:
		return status
	}
}

func coreOutputFailureStatus(output string) string {
	text := strings.ToLower(stripCoreANSI(output))
	switch {
	case strings.Contains(text, "unknown field"),
		strings.Contains(text, "unsupported transport"),
		strings.Contains(text, "unsupported network"),
		strings.Contains(text, "not support"),
		strings.Contains(text, "не поддерж"):
		return "unsupported_by_core"
	case strings.Contains(text, "tls"),
		strings.Contains(text, "reality"),
		strings.Contains(text, "handshake"),
		strings.Contains(text, "certificate"),
		strings.Contains(text, "authentication"),
		strings.Contains(text, "unauthorized"),
		strings.Contains(text, "invalid user"),
		strings.Contains(text, "invalid uuid"):
		return "handshake_failed"
	case strings.Contains(text, "connection refused"),
		strings.Contains(text, "i/o timeout"),
		strings.Contains(text, "timed out"),
		strings.Contains(text, "no route to host"),
		strings.Contains(text, "network unreachable"),
		strings.Contains(text, "network is unreachable"),
		strings.Contains(text, "host unreachable"),
		strings.Contains(text, "host is unreachable"),
		strings.Contains(text, "no such host"),
		strings.Contains(text, "name resolution"):
		return "server_unavailable"
	default:
		return "upstream_failed"
	}
}

func socksConnectFailure(code byte, coreOutput string) error {
	status := "upstream_failed"
	switch code {
	case 0x03, 0x04, 0x05:
		status = "server_unavailable"
	case 0x07, 0x08:
		status = "unsupported_by_core"
	case 0x01:
		status = coreOutputFailureStatus(coreOutput)
	}
	reason := fmt.Sprintf("SOCKS CONNECT отклонён (код %d)", code)
	if strings.TrimSpace(coreOutput) != "" {
		reason += "; " + stripCoreANSI(coreOutput)
	}
	if status == "server_unavailable" {
		return newRetryableSpeedFailure(status, reason, nil)
	}
	return newSpeedFailure(status, reason, nil)
}
