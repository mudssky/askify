package workspace

import (
	"os"
	"strings"
)

const (
	// EnvHostID 允许显式指定本机同步主机标识，优先级高于 os.Hostname()，
	// 用于容器或无固定主机名环境下保持跨重启一致的 source_host。
	EnvHostID = "ASKIFY_HOST_ID"

	// defaultContainerLocalHost 在容器未显式配置固定 hostname 或 ASKIFY_HOST_ID 时，
	// 替代 Docker/OCI 生成的一次性 12 位十六进制随机容器短 ID，避免每次重建触发假跨机护栏。
	defaultContainerLocalHost = "local"
)

// ResolveHostID 返回当前节点用于工作区同步的主机标识（优先读取 ASKIFY_HOST_ID，缺省回退 os.Hostname）。
func ResolveHostID() string {
	if envHost := strings.TrimSpace(os.Getenv(EnvHostID)); envHost != "" {
		return envHost
	}
	h, err := os.Hostname()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(h)
}

func resolveLocalHostID() string {
	if envHost := strings.TrimSpace(os.Getenv(EnvHostID)); envHost != "" {
		return envHost
	}
	h, err := os.Hostname()
	if err != nil {
		return ""
	}
	return normalizeLocalHostID(h, inContainerEnv())
}

func normalizeLocalHostID(rawHost string, inContainer bool) string {
	host := strings.TrimSpace(rawHost)
	if inContainer && isEphemeralContainerHost(host) {
		return defaultContainerLocalHost
	}
	return host
}

func inContainerEnv() bool {
	for _, marker := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(marker); err == nil {
			return true
		}
	}
	return false
}

// isEphemeralContainerHost 判断主机名是否符合 Docker/OCI 未配置 hostname 时生成的
// 默认 12 位小写十六进制容器短 ID（如 "cab1a5d77e68"）。
func isEphemeralContainerHost(host string) bool {
	if len(host) != 12 {
		return false
	}
	for i := range len(host) {
		c := host[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// isCrossHostSync 判断某条既有任务记录与本次同步批次是否属于不同主机来源。
//
// 约束：
//  1. 真正的跨机协同（例如另一台开发机 CLI remote 推送的任务）必须保持严格防误删 / 防旧覆盖保护；
//  2. 服务端本地只读挂载扫描（source_mode == "local"）若遇到历史随机 12 位容器 ID 或默认容器占位标识
//     "local"，视为同一服务端本地挂载在容器重建 / 固定 hostname 迁移前留下的记录，不触发跨机拦截。
func isCrossHostSync(existingHost, incomingHost, incomingSourceMode string) bool {
	existing := strings.TrimSpace(existingHost)
	incoming := strings.TrimSpace(incomingHost)
	if existing == "" || incoming == "" || existing == incoming {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(incomingSourceMode), "local") &&
		(isEphemeralContainerHost(existing) || existing == defaultContainerLocalHost) {
		return false
	}
	return true
}
