//go:build !windows

package desktop

func detectOSLocale() string {
	return ""
}
