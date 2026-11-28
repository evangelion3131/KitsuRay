package main

import _ "embed"

//go:embed ui/index.html
var updaterUIPage []byte

//go:embed ui/favicon.png
var updaterUIFavicon []byte
