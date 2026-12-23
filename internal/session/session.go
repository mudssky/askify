package session

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mudssky/askify/internal/core"
)

const (
	defaultMaxTurns      = 6
	defaultMaxCharsTurn  = 1200
	maxScannerLineBytes  = 4 * 1024 * 1024
	recentWindowFallback = 6 * time.Hour
)

// Options 控制会话上下文自动探测的行为。
type Options struct {
	// Explicit 可传入显式会话文件路径或会话 ID。
	Explicit string
	// AgentHint 可指定宿主 Agent（claude/codex/omp/pi/dsh/zcode）；留空时自动按环境变量和父进程识别。
	AgentHint string
	// CWD 当前工作目录，用于匹配按路径编码存放的会话目录。
	CWD string
	// HomeDir 用户主目录（默认 os.UserHomeDir()，单元测试可覆写）。
	HomeDir string
	// Env 环境变量查找函数（默认 os.Getenv，单元测试可覆写）。
	Env func(string) string
	// MaxTurns 最多保留最近多少轮 user/assistant 对话（默认 6）。
	MaxTurns int
	// MaxCharsPerTurn 单轮最大字符数（默认 1200），防止超长工具输出撑爆 items.jsonl。
	MaxCharsPerTurn int
	// AgentsViewURL 可选本机 agentsview 服务地址（如 http://127.0.0.1:8080），本地未命中时作为兜底。
	AgentsViewURL string
}

// ResolveKey 快速推导稳定的会话绑定键（session_key），供零参数 askify wait / askify collect 免输 ID 精准匹配本会话：
// 1. 显式传入 opts.Explicit；
// 2. 宿主环境变量精确会话 ID（CLAUDE_CODE_SESSION_ID / CODEX_THREAD_ID / OMP_SESSION_ID 等）；
// 3. 兜底按 hostname + 当前工作目录哈希生成隔离键，确保无环境变量的 Agent 在不同项目间不串台。
func ResolveKey(opts Options) string {
	if opts.Env == nil {
		opts.Env = os.Getenv
	}
	if exp := strings.TrimSpace(opts.Explicit); exp != "" {
		return "explicit:" + exp
	}
	if ag, sid, _ := detectSessionIDFromEnv(opts); sid != "" {
		if ag == "" {
			ag = "agent"
		}
		return ag + ":" + sid
	}
	cwd := strings.TrimSpace(opts.CWD)
	if cwd == "" {
		if wd, err := os.Getwd(); err == nil {
			cwd = wd
		}
	}
	host, _ := os.Hostname()
	sum := sha256.Sum256([]byte(strings.TrimSpace(host) + "|" + filepath.Clean(cwd)))
	return "cwd:" + hex.EncodeToString(sum[:8])
}

// Resolve 自动定位当前调用 askify 的编码 Agent 会话，并摘取最近若干轮对话上下文。
// 定位优先级：
// 1. 显式 --session 路径或 ID；
// 2. 宿主环境变量精确匹配（CLAUDE_CODE_SESSION_ID / CODEX_THREAD_ID / OMP_SESSION_ID 等）；
// 3. 识别宿主 Agent + 当前 CWD 编码目录 + 最近修改时间（mtime）；
// 4. 若配置了 AgentsViewURL，回退向本机 agentsview HTTP API 查询最近会话。
// 找不到或解析失败时返回 nil（best-effort，绝不阻塞主流程）。
func Resolve(ctx context.Context, opts Options) *core.SessionContext {
	if opts.Env == nil {
		opts.Env = os.Getenv
	}
	if opts.HomeDir == "" {
		if h, err := os.UserHomeDir(); err == nil {
			opts.HomeDir = h
		}
	}
	if opts.CWD == "" {
		if wd, err := os.Getwd(); err == nil {
			opts.CWD = wd
		}
	}
	if opts.MaxTurns <= 0 {
		opts.MaxTurns = defaultMaxTurns
	}
	if opts.MaxCharsPerTurn <= 0 {
		opts.MaxCharsPerTurn = defaultMaxCharsTurn
	}
	if opts.AgentsViewURL == "" {
		opts.AgentsViewURL = strings.TrimSpace(opts.Env(core.EnvKey("AGENTSVIEW_URL")))
	}

	// 1. 显式传入本地文件路径
	if exp := strings.TrimSpace(opts.Explicit); exp != "" {
		if info, err := os.Stat(exp); err == nil && !info.IsDir() {
			agent := strings.ToLower(strings.TrimSpace(opts.AgentHint))
			if agent == "" {
				agent = guessAgentFromPath(exp)
			}
			if sc := parseSessionFile(exp, agent, "flag", opts); sc != nil {
				return sc
			}
		}
	}

	// 2. 精确会话 ID（来自显式 --session 或宿主注入的环境变量）
	envAgent, envSessionID, matchedBy := detectSessionIDFromEnv(opts)
	if envSessionID != "" {
		order := candidateAgents(envAgent, opts.AgentHint, opts.Env)
		for _, ag := range order {
			if fp := findSessionFileByID(ag, envSessionID, opts); fp != "" {
				if sc := parseSessionFile(fp, ag, matchedBy, opts); sc != nil {
					if sc.SessionID == "" {
						sc.SessionID = envSessionID
					}
					return sc
				}
			}
		}
	}

	// 3. 按宿主提示（环境变量/父进程名）+ CWD + 最新 mtime 匹配
	preferred := candidateAgents(envAgent, opts.AgentHint, opts.Env)
	if fp, ag := findLatestSessionByCWD(preferred, opts); fp != "" {
		if sc := parseSessionFile(fp, ag, "cwd_mtime", opts); sc != nil {
			return sc
		}
	}

	// 4. 可选 agentsview HTTP 兜底（覆盖 Cursor / Aider / Gemini CLI 等更多 Agent）
	if opts.AgentsViewURL != "" {
		if sc := queryAgentsViewFallback(ctx, opts); sc != nil {
			return sc
		}
	}
	return nil
}

func detectSessionIDFromEnv(opts Options) (agent string, sessionID string, matchedBy string) {
	if exp := strings.TrimSpace(opts.Explicit); exp != "" {
		return strings.ToLower(strings.TrimSpace(opts.AgentHint)), exp, "flag"
	}
	envPairs := []struct {
		key   string
		agent string
	}{
		{"CLAUDE_CODE_SESSION_ID", "claude"},
		{"CODEX_THREAD_ID", "codex"},
		{"CODEX_SESSION_ID", "codex"},
		{"OMP_SESSION_ID", "omp"},
		{"PI_SESSION_ID", "pi"},
		{"DSH_SESSION_ID", "dsh"},
		{"ZCODE_SESSION_ID", "zcode"},
	}
	for _, p := range envPairs {
		if val := strings.TrimSpace(opts.Env(p.key)); val != "" {
			return p.agent, val, "env:" + p.key
		}
	}
	return "", "", ""
}

func candidateAgents(envAgent, hint string, getenv func(string) string) []string {
	all := []string{"claude", "codex", "omp", "pi", "dsh", "zcode"}
	var ordered []string
	seen := map[string]bool{}
	add := func(a string) {
		a = normalizeAgentName(a)
		if a != "" && !seen[a] {
			seen[a] = true
			ordered = append(ordered, a)
		}
	}

	add(envAgent)
	add(hint)

	// 根据常见宿主标记环境变量推测当前调用者
	if getenv("CLAUDECODE") != "" || getenv("CLAUDE_PID") != "" {
		add("claude")
	}
	if getenv("CODEX_HOME") != "" || getenv("CODEX_SANDBOX") != "" {
		add("codex")
	}
	if getenv("OMP_AGENT_DIR") != "" {
		add("omp")
	}
	if getenv("PI_CODING_AGENT_DIR") != "" {
		add("pi")
	}
	if getenv("DSH_HOME") != "" {
		add("dsh")
	}
	if getenv("ZCODE_HOME") != "" {
		add("zcode")
	}

	// 读取 Linux 父进程链辅助判断宿主（跨平台安全降级）
	for _, procName := range inspectParentProcessNames() {
		add(procName)
	}

	for _, a := range all {
		add(a)
	}
	return ordered
}

func normalizeAgentName(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case s == "":
		return ""
	case strings.Contains(s, "claude"):
		return "claude"
	case strings.Contains(s, "codex"):
		return "codex"
	case s == "omp" || strings.Contains(s, "oh-my-pi"):
		return "omp"
	case s == "pi" || strings.HasPrefix(s, "pi-"):
		return "pi"
	case strings.Contains(s, "dsh"):
		return "dsh"
	case strings.Contains(s, "zcode"):
		return "zcode"
	default:
		return ""
	}
}

func inspectParentProcessNames() []string {
	var names []string
	pid := os.Getppid()
	for depth := 0; depth < 6 && pid > 1; depth++ {
		commBytes, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm")
		if err != nil {
			break
		}
		names = append(names, strings.TrimSpace(string(commBytes)))
		statBytes, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		if err != nil {
			break
		}
		statStr := string(statBytes)
		rparen := strings.LastIndex(statStr, ")")
		if rparen < 0 || rparen+2 >= len(statStr) {
			break
		}
		fields := strings.Fields(statStr[rparen+2:])
		if len(fields) < 2 {
			break
		}
		nextPID, err := strconv.Atoi(fields[1])
		if err != nil || nextPID == pid {
			break
		}
		pid = nextPID
	}
	return names
}

func agentSessionRoot(agent string, opts Options) string {
	home := opts.HomeDir
	switch agent {
	case "claude":
		if d := strings.TrimSpace(opts.Env("CLAUDE_CONFIG_DIR")); d != "" {
			return filepath.Join(d, "projects")
		}
		return filepath.Join(home, ".claude", "projects")
	case "codex":
		if d := strings.TrimSpace(opts.Env("CODEX_HOME")); d != "" {
			return filepath.Join(d, "sessions")
		}
		return filepath.Join(home, ".codex", "sessions")
	case "omp":
		if d := strings.TrimSpace(opts.Env("OMP_AGENT_DIR")); d != "" {
			return filepath.Join(d, "sessions")
		}
		return filepath.Join(home, ".omp", "agent", "sessions")
	case "pi":
		if d := strings.TrimSpace(opts.Env("PI_CODING_AGENT_DIR")); d != "" {
			return filepath.Join(d, "sessions")
		}
		return filepath.Join(home, ".pi", "agent", "sessions")
	case "dsh":
		if d := strings.TrimSpace(opts.Env("DSH_HOME")); d != "" {
			return filepath.Join(d, "sessions")
		}
		return filepath.Join(home, ".dsh", "sessions")
	case "zcode":
		if d := strings.TrimSpace(opts.Env("ZCODE_HOME")); d != "" {
			return filepath.Join(d, "cli", "rollout")
		}
		return filepath.Join(home, ".zcode", "cli", "rollout")
	default:
		return ""
	}
}

func findSessionFileByID(agent, sessionID string, opts Options) string {
	root := agentSessionRoot(agent, opts)
	if root == "" {
		return ""
	}
	if _, err := os.Stat(root); err != nil {
		return ""
	}

	needle := strings.ToLower(strings.TrimSpace(sessionID))
	var bestPath string
	var bestMod time.Time

	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "cache" || name == "backup" {
				return filepath.SkipDir
			}
			return nil
		}
		if !isSessionCandidateFile(agent, p) {
			return nil
		}
		if !strings.Contains(strings.ToLower(p), needle) {
			return nil
		}
		info, statErr := d.Info()
		if statErr != nil {
			return nil
		}
		if bestPath == "" || info.ModTime().After(bestMod) {
			bestPath = p
			bestMod = info.ModTime()
		}
		return nil
	})
	return bestPath
}

type scoredFile struct {
	path      string
	agent     string
	cwdMatch  bool
	agentRank int
	modTime   time.Time
}

func findLatestSessionByCWD(agents []string, opts Options) (string, string) {
	cwd := filepath.Clean(opts.CWD)
	var hits []scoredFile

	for rank, agent := range agents {
		root := agentSessionRoot(agent, opts)
		if root == "" {
			continue
		}
		if _, err := os.Stat(root); err != nil {
			continue
		}
		agentHits := scanAgentSessions(agent, root, cwd, rank)
		hits = append(hits, agentHits...)
	}

	if len(hits) == 0 {
		return "", ""
	}

	// 排序优先级：精确 CWD 命中优先 -> 时间越新越靠前 -> 宿主优先序越靠前
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].cwdMatch != hits[j].cwdMatch {
			return hits[i].cwdMatch
		}
		// 若时间差在 15 秒内，优先选择父进程/环境变量识别出的宿主 Agent
		diff := hits[i].modTime.Sub(hits[j].modTime)
		if diff < 0 {
			diff = -diff
		}
		if diff <= 15*time.Second && hits[i].agentRank != hits[j].agentRank {
			return hits[i].agentRank < hits[j].agentRank
		}
		return hits[i].modTime.After(hits[j].modTime)
	})

	top := hits[0]
	// 若连 CWD 都没命中，只在极近时间窗口内接受兜底，避免错拉几天前的无关会话
	if !top.cwdMatch && time.Since(top.modTime) > recentWindowFallback {
		return "", ""
	}
	return top.path, top.agent
}

func scanAgentSessions(agent, root, cwd string, rank int) []scoredFile {
	var out []scoredFile
	encodedCWD := encodeCWDVariants(cwd)

	// 对目录名直接编码 CWD 的 Agent，先定向扫描匹配目录，极大降低大目录遍历开销
	switch agent {
	case "claude", "omp", "pi", "dsh":
		entries, err := os.ReadDir(root)
		if err != nil {
			return nil
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			dirName := e.Name()
			matched := dirMatchesCWD(dirName, encodedCWD)
			if !matched {
				continue
			}
			subRoot := filepath.Join(root, dirName)
			_ = filepath.WalkDir(subRoot, func(p string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return nil
				}
				if !isSessionCandidateFile(agent, p) {
					return nil
				}
				info, statErr := d.Info()
				if statErr != nil {
					return nil
				}
				out = append(out, scoredFile{
					path:      p,
					agent:     agent,
					cwdMatch:  true,
					agentRank: rank,
					modTime:   info.ModTime(),
				})
				return nil
			})
		}
		return out

	case "codex":
		// Codex 按 YYYY/MM/DD 分目录存放，仅扫描最近修改的若干文件再核对 session_meta.cwd
		type rawFile struct {
			path string
			mod  time.Time
		}
		var recent []rawFile
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if !isSessionCandidateFile(agent, p) {
				return nil
			}
			info, statErr := d.Info()
			if statErr != nil {
				return nil
			}
			recent = append(recent, rawFile{path: p, mod: info.ModTime()})
			return nil
		})
		sort.Slice(recent, func(i, j int) bool { return recent[i].mod.After(recent[j].mod) })
		limit := 16
		if len(recent) < limit {
			limit = len(recent)
		}
		for _, rf := range recent[:limit] {
			metaCWD := peekCodexCWD(rf.path)
			out = append(out, scoredFile{
				path:      rf.path,
				agent:     agent,
				cwdMatch:  metaCWD != "" && filepath.Clean(metaCWD) == cwd,
				agentRank: rank,
				modTime:   rf.mod,
			})
		}
		return out

	case "zcode":
		entries, err := os.ReadDir(root)
		if err != nil {
			return nil
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			p := filepath.Join(root, e.Name())
			if !isSessionCandidateFile(agent, p) {
				continue
			}
			info, statErr := e.Info()
			if statErr != nil {
				continue
			}
			out = append(out, scoredFile{
				path:      p,
				agent:     agent,
				cwdMatch:  false,
				agentRank: rank,
				modTime:   info.ModTime(),
			})
		}
		return out
	}
	return nil
}

func isSessionCandidateFile(agent, p string) bool {
	base := strings.ToLower(filepath.Base(p))
	switch agent {
	case "dsh":
		return strings.HasSuffix(base, ".jsonl") || strings.HasSuffix(base, ".jsonl.zstd")
	case "zcode":
		return strings.HasPrefix(base, "model-io-sess_") && strings.HasSuffix(base, ".jsonl")
	default:
		return strings.HasSuffix(base, ".jsonl") && base != "changes.jsonl"
	}
}

func encodeCWDVariants(cwd string) []string {
	clean := filepath.Clean(cwd)
	slashDash := strings.ReplaceAll(clean, string(filepath.Separator), "-")
	slashDash = strings.ReplaceAll(slashDash, "/", "-")
	trimmed := strings.TrimPrefix(slashDash, "-")
	variants := []string{
		slashDash,
		"--" + trimmed + "--",
	}
	// omp 常见形式：省略 /home/<user> 后的短路径编码，如 -projects-dev-workspace
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		cleanHome := filepath.Clean(home)
		if strings.HasPrefix(clean, cleanHome+string(filepath.Separator)) {
			rel := strings.TrimPrefix(clean, cleanHome)
			relDash := strings.ReplaceAll(rel, string(filepath.Separator), "-")
			variants = append(variants, relDash, "--"+strings.TrimPrefix(relDash, "-")+"--")
		}
	}
	return variants
}

func dirMatchesCWD(dirName string, variants []string) bool {
	for _, v := range variants {
		if v != "" && dirName == v {
			return true
		}
	}
	return false
}

func peekCodexCWD(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 32*1024), maxScannerLineBytes)
	for i := 0; i < 6 && sc.Scan(); i++ {
		var row struct {
			Type    string `json:"type"`
			Payload struct {
				CWD string `json:"cwd"`
			} `json:"payload"`
		}
		if json.Unmarshal(sc.Bytes(), &row) == nil && row.Type == "session_meta" && row.Payload.CWD != "" {
			return row.Payload.CWD
		}
	}
	return ""
}

func guessAgentFromPath(p string) string {
	lower := strings.ToLower(filepath.ToSlash(p))
	switch {
	case strings.Contains(lower, "/.claude/"):
		return "claude"
	case strings.Contains(lower, "/.codex/"):
		return "codex"
	case strings.Contains(lower, "/.omp/"):
		return "omp"
	case strings.Contains(lower, "/.pi/"):
		return "pi"
	case strings.Contains(lower, "/.dsh/"):
		return "dsh"
	case strings.Contains(lower, "/.zcode/"):
		return "zcode"
	default:
		return "generic"
	}
}

func parseSessionFile(path, agent, matchedBy string, opts Options) *core.SessionContext {
	reader, closer, err := openSessionStream(path)
	if err != nil {
		return nil
	}
	defer closer()

	var (
		sessionID string
		cwd       string
		turns     []core.SessionTurn
	)

	sc := bufio.NewScanner(reader)
	sc.Buffer(make([]byte, 64*1024), maxScannerLineBytes)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			continue
		}

		// 捕获元数据
		if sessionID == "" {
			sessionID = extractMetaSessionID(obj)
		}
		if cwd == "" {
			cwd = extractMetaCWD(obj)
		}

		// 解析单行消息
		parsed := extractTurnsFromObject(agent, obj)
		for _, t := range parsed {
			text := strings.TrimSpace(t.Text)
			if text == "" {
				continue
			}
			t.Text = truncateRunes(text, opts.MaxCharsPerTurn)
			turns = append(turns, t)
		}
	}

	if len(turns) == 0 {
		return nil
	}
	if len(turns) > opts.MaxTurns {
		turns = turns[len(turns)-opts.MaxTurns:]
	}
	if sessionID == "" {
		sessionID = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	if cwd == "" {
		cwd = opts.CWD
	}

	return &core.SessionContext{
		Agent:      agent,
		SessionID:  sessionID,
		CWD:        cwd,
		SourcePath: path,
		MatchedBy:  matchedBy,
		Turns:      turns,
	}
}

// openSessionStream 支持明文 .jsonl 以及 dsh 使用的 .jsonl.zstd（优先调用系统 zstd 零 CGO 流式解压）。
func openSessionStream(path string) (io.Reader, func(), error) {
	if strings.HasSuffix(strings.ToLower(path), ".zstd") || strings.HasSuffix(strings.ToLower(path), ".zst") {
		cmd := exec.Command("zstd", "-dc", path)
		hideCommandWindow(cmd)
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return nil, func() {}, err
		}
		if err := cmd.Start(); err != nil {
			return nil, func() {}, err
		}
		return stdout, func() {
			_ = stdout.Close()
			_ = cmd.Wait()
		}, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, func() {}, err
	}
	return f, func() { _ = f.Close() }, nil
}

func extractMetaSessionID(obj map[string]any) string {
	for _, key := range []string{"sessionId", "session_id"} {
		if s, ok := obj[key].(string); ok && s != "" {
			return s
		}
	}
	if t, _ := obj["type"].(string); t == "session" {
		if id, ok := obj["id"].(string); ok && id != "" {
			return id
		}
	}
	if payload, ok := obj["payload"].(map[string]any); ok {
		if id, ok := payload["id"].(string); ok && id != "" {
			return id
		}
	}
	return ""
}

func extractMetaCWD(obj map[string]any) string {
	if s, ok := obj["cwd"].(string); ok && s != "" {
		return s
	}
	if payload, ok := obj["payload"].(map[string]any); ok {
		if s, ok := payload["cwd"].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

func extractTurnsFromObject(agent string, obj map[string]any) []core.SessionTurn {
	typ, _ := obj["type"].(string)
	ts, _ := obj["timestamp"].(string)

	// 1. Claude Code: {type: "user"|"assistant", message: {role, content}}
	if typ == "user" || typ == "assistant" {
		if isMeta, _ := obj["isMeta"].(bool); isMeta {
			return nil
		}
		if msg, ok := obj["message"].(map[string]any); ok {
			role, _ := msg["role"].(string)
			if role == "" {
				role = typ
			}
			if role == "user" || role == "assistant" {
				if text := extractTextContent(msg["content"]); text != "" {
					return []core.SessionTurn{{Role: role, Text: text, Timestamp: ts}}
				}
			}
		}
	}

	// 2. omp / pi / dsh 通用消息行: {type: "message", message: {role: "user"|"assistant", content}}
	if typ == "message" {
		if msg, ok := obj["message"].(map[string]any); ok {
			role, _ := msg["role"].(string)
			if role == "user" || role == "assistant" {
				if text := extractTextContent(msg["content"]); text != "" {
					return []core.SessionTurn{{Role: role, Text: text, Timestamp: ts}}
				}
			}
		}
	}

	// 3. Codex: {type: "response_item", payload: {type: "message", role: "user"|"assistant", content: [...]}}
	if typ == "response_item" {
		if payload, ok := obj["payload"].(map[string]any); ok {
			if pt, _ := payload["type"].(string); pt == "message" {
				role, _ := payload["role"].(string)
				if role == "user" || role == "assistant" {
					if text := extractTextContent(payload["content"]); text != "" {
						return []core.SessionTurn{{Role: role, Text: text, Timestamp: ts}}
					}
				}
			}
		}
	}

	// 4. zcode model_io: {type: "model_io", request: {messages: [...]}, response: {text: "..."}}
	if typ == "model_io" || agent == "zcode" {
		var out []core.SessionTurn
		if ts == "" {
			ts, _ = obj["completedAt"].(string)
		}
		if req, ok := obj["request"].(map[string]any); ok {
			if msgs, ok := req["messages"].([]any); ok {
				// 取该次请求中最新一条 user 消息即可避免重复展开全历史
				for i := len(msgs) - 1; i >= 0; i-- {
					if m, ok := msgs[i].(map[string]any); ok {
						if r, _ := m["role"].(string); r == "user" {
							if txt := extractTextContent(m["content"]); txt != "" {
								out = append(out, core.SessionTurn{Role: "user", Text: txt, Timestamp: ts})
							}
							break
						}
					}
				}
			}
		}
		if resp, ok := obj["response"].(map[string]any); ok {
			if txt, ok := resp["text"].(string); ok && strings.TrimSpace(txt) != "" {
				out = append(out, core.SessionTurn{Role: "assistant", Text: txt, Timestamp: ts})
			}
		}
		return out
	}

	// 5. 兜底通用格式: 顶层直接有 role + content
	if role, ok := obj["role"].(string); ok && (role == "user" || role == "assistant") {
		if txt := extractTextContent(obj["content"]); txt != "" {
			return []core.SessionTurn{{Role: role, Text: txt, Timestamp: ts}}
		}
	}

	return nil
}

func extractTextContent(raw any) string {
	switch v := raw.(type) {
	case string:
		return strings.TrimSpace(v)
	case []any:
		var parts []string
		for _, item := range v {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			bt, _ := m["type"].(string)
			// 跳过 tool_use / tool_result / thinking 噪声，只提取人可读文本块
			if bt != "" && bt != "text" && bt != "input_text" && bt != "output_text" {
				continue
			}
			if txt, ok := m["text"].(string); ok && strings.TrimSpace(txt) != "" {
				parts = append(parts, strings.TrimSpace(txt))
			}
		}
		return strings.Join(parts, "\n")
	default:
		return ""
	}
}

func truncateRunes(s string, maxChars int) string {
	runes := []rune(s)
	if len(runes) <= maxChars {
		return s
	}
	return string(runes[:maxChars]) + "…"
}

// queryAgentsViewFallback 通过标准 HTTP API 尝试从本机运行的 agentsview 拉取最近匹配会话作为兜底。
func queryAgentsViewFallback(ctx context.Context, opts Options) *core.SessionContext {
	base := strings.TrimRight(strings.TrimSpace(opts.AgentsViewURL), "/")
	if base == "" {
		return nil
	}
	client := &http.Client{Timeout: 1500 * time.Millisecond}

	listURL := base + "/api/v1/sessions?limit=5"
	if opts.CWD != "" {
		listURL += "&project=" + url.QueryEscape(filepath.Base(opts.CWD))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, listURL, nil)
	if err != nil {
		return nil
	}
	resp, err := client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			_ = resp.Body.Close()
		}
		return nil
	}
	defer resp.Body.Close()

	var listPayload struct {
		Sessions []struct {
			ID    string `json:"id"`
			Agent string `json:"agent"`
		} `json:"sessions"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&listPayload); err != nil || len(listPayload.Sessions) == 0 {
		return nil
	}

	top := listPayload.Sessions[0]
	msgReq, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v1/sessions/"+url.PathEscape(top.ID)+"/messages?limit=20", nil)
	if err != nil {
		return nil
	}
	msgResp, err := client.Do(msgReq)
	if err != nil || msgResp.StatusCode != http.StatusOK {
		if msgResp != nil {
			_ = msgResp.Body.Close()
		}
		return nil
	}
	defer msgResp.Body.Close()

	var msgPayload struct {
		Messages []struct {
			Role      string `json:"role"`
			Content   string `json:"content"`
			Timestamp string `json:"timestamp"`
		} `json:"messages"`
	}
	if err := json.NewDecoder(io.LimitReader(msgResp.Body, 1024*1024)).Decode(&msgPayload); err != nil {
		return nil
	}

	var turns []core.SessionTurn
	for _, m := range msgPayload.Messages {
		if m.Role != "user" && m.Role != "assistant" {
			continue
		}
		txt := strings.TrimSpace(m.Content)
		if txt == "" {
			continue
		}
		turns = append(turns, core.SessionTurn{
			Role:      m.Role,
			Text:      truncateRunes(txt, opts.MaxCharsPerTurn),
			Timestamp: m.Timestamp,
		})
	}
	if len(turns) == 0 {
		return nil
	}
	if len(turns) > opts.MaxTurns {
		turns = turns[len(turns)-opts.MaxTurns:]
	}
	return &core.SessionContext{
		Agent:     top.Agent,
		SessionID: top.ID,
		CWD:       opts.CWD,
		MatchedBy: "agentsview",
		Turns:     turns,
	}
}
