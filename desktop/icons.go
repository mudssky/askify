package main

import _ "embed"

//go:embed assets/appicon.png
var appIconPNG []byte

//go:embed assets/tray-light.png
var trayLightPNG []byte

//go:embed assets/tray-dark.png
var trayDarkPNG []byte

//go:embed assets/tray-mac-template.png
var trayMacTemplatePNG []byte
