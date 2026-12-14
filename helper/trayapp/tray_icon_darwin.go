//go:build darwin

package main

import "github.com/energye/systray"

func setTrayIcon() {
	systray.SetIcon(icon)
}
