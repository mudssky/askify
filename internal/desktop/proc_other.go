//go:build !windows

package desktop

import "os/exec"

func hideCommandWindow(_ *exec.Cmd) {}
