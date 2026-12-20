//go:build !darwin && !windows

package main

func isOSScreenLocked() bool {
	return false
}
