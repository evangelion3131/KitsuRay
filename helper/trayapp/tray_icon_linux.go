//go:build linux

package main

import (
	_ "embed"

	"github.com/energye/systray"
)

//go:embed icon_linux.png
var linuxIcon []byte

func setTrayIcon() {
	systray.SetIcon(linuxIcon)
	systray.SetIconName("/usr/share/pixmaps/kitsuray.png")
}
