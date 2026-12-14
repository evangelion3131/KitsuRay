//go:build windows

package main

import "github.com/energye/systray"

func setTrayIcon() {
	systray.SetIcon(windowsIcon)
}
