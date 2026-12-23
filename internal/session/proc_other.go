//go:build !windows

package session

import "os/exec"

func hideCommandWindow(_ *exec.Cmd) {}
