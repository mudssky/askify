package core

// 应用级品牌、契约与前缀真源常量。
// 所有 CLI、环境变量、项目配置、数据库文件、Item ID、认证 Cookie/Header、
// 缓存响应头、MCP 工具与桌面产物命名均从此处派生，避免字面量散落在各子包中发生漂移。
const (
	AppName             = "askify"
	AppDisplayName      = "Askify"
	AppBundleID         = "io.github.mudssky.askify"
	CLIName             = "askify"
	EnvPrefix           = "ASKIFY_"
	ItemIDPrefix        = "ask"
	DBFileName          = "askify.db"
	ProjectConfigFile   = ".askify.json"
	AuthCookieName      = "askify_token"
	AuthHeaderName      = "X-Askify-Token"
	CacheHeaderName     = "X-Askify-Cache"
	MCPServerName       = "askify"
	MCPToolPrefix       = "askify_"
	DesktopBinaryPrefix = "askify-desktop-"
	S3DefaultPrefix     = "askify"
)

// EnvKey 拼接统一前缀的环境变量名（如 EnvKey("TOKEN") -> "ASKIFY_TOKEN"）。
func EnvKey(suffix string) string {
	return EnvPrefix + suffix
}

// MCPToolName 拼接统一前缀的 MCP 工具名（如 MCPToolName("ask") -> "askify_ask"）。
func MCPToolName(suffix string) string {
	return MCPToolPrefix + suffix
}
