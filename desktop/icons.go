package main

import _ "embed"

//go:embed assets/appicon.png
var appIconPNG []byte

//go:embed assets/win-logo-44.png
var winLogo44PNG []byte

//go:embed assets/win-logo-50.png
var winLogo50PNG []byte

//go:embed assets/win-logo-150.png
var winLogo150PNG []byte

//go:embed assets/tray-light.png
var trayLightPNG []byte

//go:embed assets/tray-dark.png
var trayDarkPNG []byte

//go:embed assets/tray-mac-template.png
var trayMacTemplatePNG []byte
