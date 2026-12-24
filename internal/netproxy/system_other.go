//go:build !windows && !darwin

package netproxy

func loadSystemProxyConfig() SystemConfig {
	return SystemConfig{}
}
