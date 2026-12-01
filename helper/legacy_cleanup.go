package main

import "strings"

func isLegacyExecutablePath(imagePath string) bool {
	normalized := strings.ToLower(strings.ReplaceAll(imagePath, "/", "\\"))
	parts := strings.Split(normalized, "\\")
	if len(parts) < 2 || parts[len(parts)-2] != "vless-eevee" {
		return false
	}
	switch parts[len(parts)-1] {
	case "helper.exe", "tray.exe", "vless-eevee-updater.exe", "xray.exe", "sing-box.exe", "mihomo.exe":
		return true
	default:
		return false
	}
}
