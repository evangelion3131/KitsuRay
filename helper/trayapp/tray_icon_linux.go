//go:build linux

package main

import "github.com/getlantern/systray"

func setTrayIcon() {
	systray.SetIcon(icon)
}
