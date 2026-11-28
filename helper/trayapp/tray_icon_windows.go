//go:build windows

package main

import "github.com/getlantern/systray"

func setTrayIcon() {
	systray.SetIcon(windowsIcon)
}
