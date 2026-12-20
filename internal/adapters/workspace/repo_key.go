package workspace

import (
	"bufio"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// DetectGitRepoKey 只读读取指定仓库根目录自身的 .git/config（兼容 submodule / worktree 的 gitdir 指针），
// 提取 origin（缺失时取首个 remote）的远端地址并归一化为严格脱敏的逻辑仓库标识（如 "github.com/org/repo"）。
// 若目录不是独立 Git 仓库或无有效远端地址，返回空字符串（不向上越界到父仓，避免子仓与父仓误合并）。
func DetectGitRepoKey(rootPath string) string {
	cfgPath := resolveGitConfigPath(rootPath)
	if cfgPath == "" {
		return ""
	}
	rawURL := parseGitRemoteURL(cfgPath)
	if rawURL == "" {
		return ""
	}
	return NormalizeGitRemoteURL(rawURL)
}

// resolveGitConfigPath 定位 rootPath 自身对应的 git config 文件路径。
func resolveGitConfigPath(rootPath string) string {
	gitEntry := filepath.Join(rootPath, ".git")
	info, err := os.Lstat(gitEntry)
	if err != nil {
		return ""
	}
	var gitDir string
	if info.IsDir() {
		gitDir = gitEntry
	} else if info.Mode().IsRegular() {
		// submodule 或 worktree 的 .git 文件包含 "gitdir: <path>"
		data, err := os.ReadFile(gitEntry)
		if err != nil {
			return ""
		}
		line := strings.TrimSpace(string(data))
		if !strings.HasPrefix(strings.ToLower(line), "gitdir:") {
			return ""
		}
		target := strings.TrimSpace(line[len("gitdir:"):])
		if target == "" {
			return ""
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(rootPath, target)
		}
		gitDir = filepath.Clean(target)
	} else {
		return ""
	}

	// worktree 的 gitdir 下存在 commondir 文件指向主 .git 目录（含真正的 config）
	if commonBytes, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil {
		commonRel := strings.TrimSpace(string(commonBytes))
		if commonRel != "" {
			commonDir := commonRel
			if !filepath.IsAbs(commonDir) {
				commonDir = filepath.Join(gitDir, commonDir)
			}
			cand := filepath.Join(filepath.Clean(commonDir), "config")
			if st, err := os.Stat(cand); err == nil && !st.IsDir() {
				return cand
			}
		}
	}

	cand := filepath.Join(gitDir, "config")
	if st, err := os.Stat(cand); err == nil && !st.IsDir() {
		return cand
	}
	return ""
}

// parseGitRemoteURL 从 .git/config 解析 remote URL（优先 origin，其次首个出现的 remote）。
func parseGitRemoteURL(cfgPath string) string {
	f, err := os.Open(cfgPath)
	if err != nil {
		return ""
	}
	defer f.Close()

	var (
		inRemote    bool
		remoteName  string
		originURL   string
		fallbackURL string
	)

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inRemote = false
			remoteName = ""
			inner := strings.TrimSpace(line[1 : len(line)-1])
			if strings.HasPrefix(strings.ToLower(inner), "remote ") {
				rest := strings.TrimSpace(inner[len("remote "):])
				rest = strings.Trim(rest, `"`)
				if rest != "" {
					inRemote = true
					remoteName = rest
				}
			}
			continue
		}
		if !inRemote {
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(line[:eq]))
		if key != "url" {
			continue
		}
		val := strings.TrimSpace(line[eq+1:])
		if val == "" {
			continue
		}
		if remoteName == "origin" {
			originURL = val
			break
		}
		if fallbackURL == "" {
			fallbackURL = val
		}
	}

	if originURL != "" {
		return originURL
	}
	return fallbackURL
}

// NormalizeGitRemoteURL 将任意 Git 远端地址归一化为脱敏逻辑仓库键（host/path，全小写）。
// 规则：
// - 彻底剥离协议（https/http/ssh/git）、端口、认证信息（user:token@）、查询参数、锚点与 .git 后缀；
// - 兼容 SCP 风格 SSH（如 git@github.com:Org/Repo.git -> github.com/org/repo）；
// - 本地路径（file:// 或绝对/相对路径）返回空字符串，不作为跨机合并键。
func NormalizeGitRemoteURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// 排除明显的本地文件系统路径或 file://
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "file://") ||
		strings.HasPrefix(s, "/") ||
		strings.HasPrefix(s, "./") ||
		strings.HasPrefix(s, "../") ||
		strings.HasPrefix(s, "~") {
		return ""
	}
	// 排除 Windows 盘符路径（如 C:\repo 或 C:/repo）
	if len(s) >= 2 && s[1] == ':' && ((s[0] >= 'a' && s[0] <= 'z') || (s[0] >= 'A' && s[0] <= 'Z')) {
		return ""
	}

	var host, repoPath string
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil {
			return ""
		}
		scheme := strings.ToLower(u.Scheme)
		if scheme != "http" && scheme != "https" && scheme != "ssh" && scheme != "git" {
			return ""
		}
		host = strings.ToLower(strings.TrimSpace(u.Hostname()))
		repoPath = u.Path
	} else {
		// SCP 风格：[user@]host:org/repo[.git]
		colon := strings.IndexByte(s, ':')
		if colon <= 0 {
			return ""
		}
		hostPart := s[:colon]
		if strings.Contains(hostPart, "/") {
			return ""
		}
		// 彻底剥离 user / token@
		if at := strings.LastIndexByte(hostPart, '@'); at >= 0 {
			hostPart = hostPart[at+1:]
		}
		host = strings.ToLower(strings.TrimSpace(hostPart))
		repoPath = s[colon+1:]
		// 去掉可能混入的 query/fragment
		if q := strings.IndexAny(repoPath, "?#"); q >= 0 {
			repoPath = repoPath[:q]
		}
	}

	if host == "" || strings.ContainsAny(host, " \t\r\n@") {
		return ""
	}

	repoPath = strings.TrimSpace(repoPath)
	repoPath = strings.Trim(repoPath, "/")
	if strings.HasSuffix(strings.ToLower(repoPath), ".git") {
		repoPath = repoPath[:len(repoPath)-4]
		repoPath = strings.Trim(repoPath, "/")
	}
	if repoPath == "" || strings.Contains(repoPath, "..") || strings.ContainsAny(repoPath, " \t\r\n\\") {
		return ""
	}

	return host + "/" + strings.ToLower(repoPath)
}

// SanitizeRepoKey 对外部或跨机传入的 repo_key 做兜底校验与脱敏：
// - 若传入完整 Git URL，自动走 NormalizeGitRemoteURL 脱敏；
// - 若已是标准 "host/path" 形态，确认不含认证信息/控制字符/穿越段后归一化为小写返回。
func SanitizeRepoKey(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") || strings.Contains(s, ":") {
		return NormalizeGitRemoteURL(s)
	}
	if strings.ContainsAny(s, "@?#\\ \t\r\n") || strings.Contains(s, "..") {
		return ""
	}
	s = strings.Trim(s, "/")
	slash := strings.IndexByte(s, '/')
	if slash <= 0 || slash >= len(s)-1 {
		return ""
	}
	host := s[:slash]
	rest := s[slash+1:]
	if strings.HasSuffix(strings.ToLower(rest), ".git") {
		rest = strings.Trim(rest[:len(rest)-4], "/")
	}
	if host == "" || rest == "" {
		return ""
	}
	return strings.ToLower(host + "/" + rest)
}
