//go:build darwin

package netproxy

import (
	"context"
	"os/exec"
	"time"
)

func loadSystemProxyConfig() SystemConfig {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	out, err := exec.CommandContext(ctx, "scutil", "--proxy").Output()
	if err != nil || len(out) == 0 {
		return SystemConfig{}
	}
	return ParseScutilProxyOutput(string(out))
}
