//go:build darwin

package main

import "github.com/getlantern/systray"

func setTrayIcon() {
	systray.SetTemplateIcon(templateIcon, icon)
}
