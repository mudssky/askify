package core

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"
)

// ErrProfileNotFound 表示请求的命名实例档案不存在。
var ErrProfileNotFound = errors.New("profile not found")

// ServerProfile 描述一个命名的 Askify 服务端实例连接档案（CLI 与桌面端共享）。
type ServerProfile struct {
	Label  string `json:"label,omitempty"`
	Server string `json:"server"`
	Token  string `json:"token,omitempty"`
}

// ValidateProfileName 校验并规范化命名档案键名（禁止空白、路径分隔符与前导短横线）。
func ValidateProfileName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", fmt.Errorf("%w: profile name cannot be empty", ErrInvalidInput)
	}
	if len([]rune(name)) > 64 {
		return "", fmt.Errorf("%w: profile name exceeds 64 characters", ErrInvalidInput)
	}
	if name == "." || name == ".." || strings.HasPrefix(name, "-") {
		return "", fmt.Errorf("%w: invalid profile name %q", ErrInvalidInput, raw)
	}
	for _, r := range name {
		if unicode.IsSpace(r) || r == '/' || r == '\\' || r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("%w: profile name %q contains invalid character", ErrInvalidInput, raw)
		}
	}
	return name, nil
}

// NormalizeProfileServer 规范化档案服务端地址（补齐协议前缀并去除尾斜杠）。
func NormalizeProfileServer(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("%w: profile server url cannot be empty", ErrInvalidInput)
	}
	lower := strings.ToLower(s)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		s = "http://" + s
	}
	return strings.TrimRight(s, "/"), nil
}

// SortedProfileKeys 返回按字典序稳定排列的全部实例档案键名。
func (c Config) SortedProfileKeys() []string {
	if len(c.Profiles) == 0 {
		return nil
	}
	keys := make([]string, 0, len(c.Profiles))
	for k := range c.Profiles {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ResolveProfile 按键名或显示别名（Label，忽略大小写）查找实例档案。
func (c Config) ResolveProfile(query string) (string, ServerProfile, bool) {
	q := strings.TrimSpace(query)
	if q == "" || len(c.Profiles) == 0 {
		return "", ServerProfile{}, false
	}
	if prof, ok := c.Profiles[q]; ok {
		return q, prof, true
	}
	for _, k := range c.SortedProfileKeys() {
		if strings.EqualFold(k, q) {
			return k, c.Profiles[k], true
		}
	}
	for _, k := range c.SortedProfileKeys() {
		prof := c.Profiles[k]
		if lbl := strings.TrimSpace(prof.Label); lbl != "" && strings.EqualFold(lbl, q) {
			return k, prof, true
		}
	}
	return "", ServerProfile{}, false
}

// FormatAvailableProfiles 返回便于错误提示自引导的可用档案摘要（如 `home [家里], work [公司]`）。
func (c Config) FormatAvailableProfiles() string {
	keys := c.SortedProfileKeys()
	if len(keys) == 0 {
		return "none"
	}
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		lbl := strings.TrimSpace(c.Profiles[k].Label)
		if lbl != "" && !strings.EqualFold(lbl, k) {
			parts = append(parts, fmt.Sprintf("%s [%s]", k, lbl))
		} else {
			parts = append(parts, k)
		}
	}
	return strings.Join(parts, ", ")
}

// UnknownProfileError 构造带可用档案列表的错误，减少 Agent 与用户额外执行 list 的往返。
func (c Config) UnknownProfileError(query string) error {
	return fmt.Errorf("%w: %q (available: %s)", ErrProfileNotFound, strings.TrimSpace(query), c.FormatAvailableProfiles())
}

// UpsertProfile 新增或更新一个命名实例档案：
// - 若此前尚未建立任何档案但已有顶层 server，自动先保留原有连接为 "default" 档案以免丢失；
// - 若编辑已有档案且新 token 为空、地址未变，自动沿用原 token；
// - 若 activate 为 true（或成为首个档案且此前无活跃档案），同步设为 active_profile 并刷新顶层 server/token。
func (c *Config) UpsertProfile(name, label, rawServer, rawToken string, activate bool) (string, error) {
	cleanName, err := ValidateProfileName(name)
	if err != nil {
		return "", err
	}
	cleanServer, err := NormalizeProfileServer(rawServer)
	if err != nil {
		return "", err
	}
	cleanLabel := strings.TrimSpace(label)
	cleanToken := strings.TrimSpace(rawToken)

	if c.Profiles == nil {
		c.Profiles = map[string]ServerProfile{}
	}

	// 首次引入 profiles 时自动保留历史顶层 server+token 为 default，避免老配置被静默丢弃。
	if len(c.Profiles) == 0 && strings.TrimSpace(c.Server) != "" {
		if existingServer, normErr := NormalizeProfileServer(c.Server); normErr == nil &&
			!strings.EqualFold(cleanName, "default") && existingServer != cleanServer {
			c.Profiles["default"] = ServerProfile{
				Server: existingServer,
				Token:  strings.TrimSpace(c.Token),
			}
			if c.ActiveProfile == "" {
				c.ActiveProfile = "default"
			}
		}
	}

	// 若命中已有键（忽略大小写），沿用其规范键名，并在地址未变且未传新 token 时保留旧 token。
	canonicalKey := cleanName
	for k, existing := range c.Profiles {
		if strings.EqualFold(k, cleanName) {
			canonicalKey = k
			if cleanToken == "" && strings.TrimRight(strings.TrimSpace(existing.Server), "/") == cleanServer {
				cleanToken = strings.TrimSpace(existing.Token)
			}
			if cleanLabel == "" {
				cleanLabel = strings.TrimSpace(existing.Label)
			}
			break
		}
	}

	prof := ServerProfile{
		Label:  cleanLabel,
		Server: cleanServer,
		Token:  cleanToken,
	}
	c.Profiles[canonicalKey] = prof

	if activate || strings.EqualFold(c.ActiveProfile, canonicalKey) || (c.ActiveProfile == "" && len(c.Profiles) == 1) {
		c.ActiveProfile = canonicalKey
		c.Server = prof.Server
		c.Token = prof.Token
	}
	return canonicalKey, nil
}

// UseProfile 切换全局默认激活档案并同步顶层 server/token。
func (c *Config) UseProfile(query string) (string, ServerProfile, error) {
	key, prof, ok := c.ResolveProfile(query)
	if !ok {
		return "", ServerProfile{}, c.UnknownProfileError(query)
	}
	c.ActiveProfile = key
	c.Server = prof.Server
	c.Token = prof.Token
	return key, prof, nil
}

// DeleteProfile 删除指定命名档案；若删除的是当前激活档案，清空 active_profile（保留当前连接配置直到下次切换）。
func (c *Config) DeleteProfile(query string) (string, error) {
	key, _, ok := c.ResolveProfile(query)
	if !ok {
		return "", c.UnknownProfileError(query)
	}
	delete(c.Profiles, key)
	if strings.EqualFold(c.ActiveProfile, key) {
		c.ActiveProfile = ""
	}
	if len(c.Profiles) == 0 {
		c.Profiles = nil
	}
	return key, nil
}

// FindProfileByServer 查找与给定地址规范化后匹配的第一个档案键名。
func (c Config) FindProfileByServer(rawServer string) (string, bool) {
	norm, err := NormalizeProfileServer(rawServer)
	if err != nil {
		return "", false
	}
	for _, k := range c.SortedProfileKeys() {
		if pNorm, pErr := NormalizeProfileServer(c.Profiles[k].Server); pErr == nil && pNorm == norm {
			return k, true
		}
	}
	return "", false
}

type configLayerFlags struct {
	setServer  bool
	setToken   bool
	setProfile bool
	profileVal string
}

// normalizeProfiles 清洗并规范化从多层配置合并后的命名实例档案，过滤非法键名或空地址项。
func normalizeProfiles(cfg *Config) {
	if len(cfg.Profiles) == 0 {
		return
	}
	cleaned := make(map[string]ServerProfile, len(cfg.Profiles))
	for rawKey, p := range cfg.Profiles {
		cleanKey, err := ValidateProfileName(rawKey)
		if err != nil {
			continue
		}
		cleanServer, err := NormalizeProfileServer(p.Server)
		if err != nil {
			continue
		}
		cleaned[cleanKey] = ServerProfile{
			Label:  strings.TrimSpace(p.Label),
			Server: cleanServer,
			Token:  strings.TrimSpace(p.Token),
		}
	}
	if len(cleaned) == 0 {
		cfg.Profiles = nil
		return
	}
	cfg.Profiles = cleaned
}

// applyResolvedProfile 按「显式覆盖 > 环境变量 > 项目 .askify.json > 全局 config.json」应用已选定的实例档案，
// 仅在同层及更高层未显式指定 server/token 时注入档案对应值；切换档案时完整覆盖 token 防止跨实例凭据串用。
func applyResolvedProfile(cfg *Config, globalFlags, projectFlags, envFlags, overrideFlags configLayerFlags) error {
	type profileLayer struct {
		flags          configLayerFlags
		ignoreNotFound bool
		higherServer   bool
		higherToken    bool
	}
	layers := []profileLayer{
		{
			flags:        overrideFlags,
			higherServer: overrideFlags.setServer,
			higherToken:  overrideFlags.setToken,
		},
		{
			flags:        envFlags,
			higherServer: overrideFlags.setServer || envFlags.setServer,
			higherToken:  overrideFlags.setToken || envFlags.setToken,
		},
		{
			flags:        projectFlags,
			higherServer: overrideFlags.setServer || envFlags.setServer || projectFlags.setServer,
			higherToken:  overrideFlags.setToken || envFlags.setToken || projectFlags.setToken,
		},
		{
			flags:          globalFlags,
			ignoreNotFound: true,
			higherServer:   overrideFlags.setServer || envFlags.setServer || projectFlags.setServer,
			higherToken:    overrideFlags.setToken || envFlags.setToken || projectFlags.setToken,
		},
	}

	for _, layer := range layers {
		if !layer.flags.setProfile {
			continue
		}
		key, prof, ok := cfg.ResolveProfile(layer.flags.profileVal)
		if !ok {
			if layer.ignoreNotFound {
				return nil
			}
			return cfg.UnknownProfileError(layer.flags.profileVal)
		}
		cfg.ActiveProfile = key
		if !layer.higherServer {
			cfg.Server = prof.Server
		}
		if !layer.higherToken {
			cfg.Token = prof.Token
		}
		return nil
	}
	return nil
}
