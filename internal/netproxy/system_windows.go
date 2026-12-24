//go:build windows

package netproxy

import "golang.org/x/sys/windows/registry"

const windowsInternetSettingsKey = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

func loadSystemProxyConfig() SystemConfig {
	k, err := registry.OpenKey(registry.CURRENT_USER, windowsInternetSettingsKey, registry.QUERY_VALUE)
	if err != nil {
		return SystemConfig{}
	}
	defer k.Close()

	enabled, _, err := k.GetIntegerValue("ProxyEnable")
	if err != nil || enabled == 0 {
		return SystemConfig{}
	}
	server, _, err := k.GetStringValue("ProxyServer")
	if err != nil || server == "" {
		return SystemConfig{}
	}
	override, _, _ := k.GetStringValue("ProxyOverride")
	return ParseWindowsProxyServer(server, override)
}
