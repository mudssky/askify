package core

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"
)

// ShareTargetKind 表示公开分享链接绑定的目标对象类型。
type ShareTargetKind string

const (
	ShareTargetAsk      ShareTargetKind = "ask"
	ShareTargetArtifact ShareTargetKind = "artifact"
	ShareTargetCompare  ShareTargetKind = "compare"
	ShareTargetTask     ShareTargetKind = "task"
)

// IsValid 判断分享目标类型是否合法。
func (k ShareTargetKind) IsValid() bool {
	switch k {
	case ShareTargetAsk, ShareTargetArtifact, ShareTargetCompare, ShareTargetTask:
		return true
	default:
		return false
	}
}

// ShareMode 表示公开分享链接的交互模式。
type ShareMode string

const (
	ShareModeVote    ShareMode = "vote"
	ShareModeSignoff ShareMode = "signoff"
	ShareModeView    ShareMode = "view"
)

// IsValid 判断分享交互模式是否合法。
func (m ShareMode) IsValid() bool {
	switch m {
	case ShareModeVote, ShareModeSignoff, ShareModeView:
		return true
	default:
		return false
	}
}

var (
	// ErrShareInactive 表示分享链接已失效、被吊销、已过期、已锁定或耗尽访问次数。
	ErrShareInactive = errors.New("share link is inactive")
	// ErrAlreadyVoted 表示严格单次模式下该访客已提交过投票。
	ErrAlreadyVoted = errors.New("voter has already submitted")
)

// ShareShell 表示单产物公开分享页的默认外壳形态。
type ShareShell string

const (
	// ShareShellFrameless 默认无壳直出 + 顶部居中可收起 HUD 拉条，适合独立讲解页与汇报页。
	ShareShellFrameless ShareShell = "frameless"
	// ShareShellSlim 36px 精简单行全幅外壳，适合需要常驻视口切换（1280/820/390）的 UI 原型评审。
	ShareShellSlim ShareShell = "slim"
)

// IsValid 判断外壳形态是否合法（空字符串代表沿用默认 frameless）。
func (s ShareShell) IsValid() bool {
	switch s {
	case "", ShareShellFrameless, ShareShellSlim:
		return true
	default:
		return false
	}
}

// Effective 返回规范化后的生效外壳形态，默认返回 ShareShellFrameless。
func (s ShareShell) Effective() ShareShell {
	if s == ShareShellSlim {
		return ShareShellSlim
	}
	return ShareShellFrameless
}

// ShareLink 表示单条受控公开分享链接的元数据与访问治理配置。
type ShareLink struct {
	ID                    string          `json:"id"`
	OwnerUserID           string          `json:"owner_user_id,omitempty"`
	ShortCode             string          `json:"short_code"`
	TargetKind            ShareTargetKind `json:"target_kind"`
	TargetID              string          `json:"target_id"`
	Title                 string          `json:"title,omitempty"`
	CompareArtifactIDs    []string        `json:"compare_artifact_ids,omitempty"`
	IncludeDecision       bool            `json:"include_decision,omitempty"`
	Mode                  ShareMode       `json:"mode"`
	Shell                 ShareShell      `json:"shell,omitempty"`
	SignoffLabel          string          `json:"signoff_label,omitempty"`
	HasPasscode           bool            `json:"has_passcode"`
	PasscodeHash          string          `json:"-"`
	Salt                  string          `json:"-"`
	MaxVisits             int             `json:"max_visits"`
	VisitCount            int             `json:"visit_count"`
	OneTimeLock           bool            `json:"one_time_lock"`
	DelegateDecision      bool            `json:"delegate_decision"`
	AllowRevote           bool            `json:"allow_revote"`
	ShowResultsBeforeVote bool            `json:"show_results_before_vote"`
	ExpiresAt             *time.Time      `json:"expires_at,omitempty"`
	RevokedAt             *time.Time      `json:"revoked_at,omitempty"`
	LockedAt              *time.Time      `json:"locked_at,omitempty"`
	CreatedAt             time.Time       `json:"created_at"`
	UpdatedAt             time.Time       `json:"updated_at"`
}

// Clone 深拷贝 ShareLink，防止并发读写串改。
func (l *ShareLink) Clone() *ShareLink {
	if l == nil {
		return nil
	}
	cp := *l
	if l.CompareArtifactIDs != nil {
		cp.CompareArtifactIDs = append([]string(nil), l.CompareArtifactIDs...)
	}
	if l.ExpiresAt != nil {
		t := *l.ExpiresAt
		cp.ExpiresAt = &t
	}
	if l.RevokedAt != nil {
		t := *l.RevokedAt
		cp.RevokedAt = &t
	}
	if l.LockedAt != nil {
		t := *l.LockedAt
		cp.LockedAt = &t
	}
	return &cp
}

// InactiveReason 返回分享链接当前不可用的原因码；可用时返回空字符串。
func (l *ShareLink) InactiveReason(now time.Time) string {
	if l == nil {
		return "not_found"
	}
	if l.RevokedAt != nil {
		return "revoked"
	}
	if l.ExpiresAt != nil && now.After(*l.ExpiresAt) {
		return "expired"
	}
	if l.LockedAt != nil {
		return "locked"
	}
	if l.MaxVisits > 0 && l.VisitCount >= l.MaxVisits {
		return "max_visits_reached"
	}
	return ""
}

// CreateShareLinkRequest 定义创建公开分享链接的请求参数。
type CreateShareLinkRequest struct {
	OwnerUserID           string          `json:"-"`
	TargetKind            ShareTargetKind `json:"target_kind"`
	TargetID              string          `json:"target_id"`
	Title                 string          `json:"title,omitempty"`
	CompareArtifactIDs    []string        `json:"compare_artifact_ids,omitempty"`
	IncludeDecision       *bool           `json:"include_decision,omitempty"`
	Mode                  ShareMode       `json:"mode"`
	Shell                 ShareShell      `json:"shell,omitempty"`
	SignoffLabel          string          `json:"signoff_label,omitempty"`
	Passcode              string          `json:"passcode,omitempty"`
	AutoPasscode          bool            `json:"auto_passcode,omitempty"`
	MaxVisits             int             `json:"max_visits,omitempty"`
	TTLSeconds            int             `json:"ttl_seconds,omitempty"`
	OneTimeLock           *bool           `json:"one_time_lock,omitempty"`
	DelegateDecision      bool            `json:"delegate_decision,omitempty"`
	AllowRevote           *bool           `json:"allow_revote,omitempty"`
	ShowResultsBeforeVote bool            `json:"show_results_before_vote,omitempty"`
}

// CreateShareLinkResult 包含新建链接及仅在创建瞬间返回一次的明文安全码（若启用）。
type CreateShareLinkResult struct {
	Link     *ShareLink `json:"link"`
	Passcode string     `json:"passcode,omitempty"`
}

// ShareVote 表示访客通过公开分享链接提交的单条投票或拍板记录。
// 严格隔离在独立表 share_votes 中，默认绝不触碰所有者对 Agent 的真实决策。
type ShareVote struct {
	ID            string                    `json:"id"`
	ShareID       string                    `json:"share_id"`
	ItemID        string                    `json:"item_id"`
	VoterKeyHash  string                    `json:"-"`
	DeviceFPHash  string                    `json:"device_fp_hash,omitempty"`
	DeviceShortID string                    `json:"device_short_id,omitempty"`
	DeviceAlias   string                    `json:"device_alias,omitempty"`
	VoterLabel    string                    `json:"voter_label,omitempty"`
	Role          string                    `json:"role"` // "voter" | "signoff"
	Answers       map[string]QuestionAnswer `json:"answers,omitempty"`
	Note          string                    `json:"note,omitempty"`
	IPHash        string                    `json:"-"`
	UASummary     string                    `json:"ua_summary,omitempty"`
	RevoteCount   int                       `json:"revote_count"`
	CreatedAt     time.Time                 `json:"created_at"`
	UpdatedAt     time.Time                 `json:"updated_at"`
}

// Clone 深拷贝 ShareVote。
func (v *ShareVote) Clone() *ShareVote {
	if v == nil {
		return nil
	}
	cp := *v
	if v.Answers != nil {
		cp.Answers = make(map[string]QuestionAnswer, len(v.Answers))
		for k, ans := range v.Answers {
			ansCopy := ans
			if ans.Selected != nil {
				ansCopy.Selected = append([]string(nil), ans.Selected...)
			}
			cp.Answers[k] = ansCopy
		}
	}
	return &cp
}

// SubmitShareVoteRequest 定义访客提交公开投票或拍板时的核心请求载荷。
type SubmitShareVoteRequest struct {
	ShareCode  string                    `json:"-"`
	ItemID     string                    `json:"item_id,omitempty"`
	VoterSeed  string                    `json:"-"`
	DeviceFP   string                    `json:"device_fp,omitempty"`
	VoterLabel string                    `json:"voter_label,omitempty"`
	Answers    map[string]QuestionAnswer `json:"answers,omitempty"`
	OptionKey  string                    `json:"option_key,omitempty"`
	Note       string                    `json:"note,omitempty"`
	ClientIP   string                    `json:"-"`
	UserAgent  string                    `json:"-"`
}

// SubmitShareVoteResult 返回落盘后的投票记录、是否改票以及是否触发了让渡决策唤醒 Agent。
type SubmitShareVoteResult struct {
	Vote             *ShareVote        `json:"vote"`
	UpdatedExisting  bool              `json:"updated_existing"`
	LinkLocked       bool              `json:"link_locked"`
	DelegatedToAgent bool              `json:"delegated_to_agent"`
	Summary          *ShareVoteSummary `json:"summary"`
}

// VoterDeviceAlias 存储所有者对匿名设备指纹的私有称呼备注（仅所有者侧展示，绝不用于鉴权）。
type VoterDeviceAlias struct {
	DeviceFPHash  string    `json:"device_fp_hash"`
	DeviceShortID string    `json:"device_short_id"`
	Alias         string    `json:"alias"`
	Note          string    `json:"note,omitempty"`
	UASummary     string    `json:"ua_summary,omitempty"`
	FirstSeenAt   time.Time `json:"first_seen_at"`
	LastSeenAt    time.Time `json:"last_seen_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// Clone 深拷贝 VoterDeviceAlias。
func (a *VoterDeviceAlias) Clone() *VoterDeviceAlias {
	if a == nil {
		return nil
	}
	cp := *a
	return &cp
}

// ShareOptionStat 汇总单个选项的得票数与百分比（供杂志进度条渲染）。
type ShareOptionStat struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Count   int    `json:"count"`
	Percent int    `json:"percent"`
}

// ShareQuestionStat 汇总单个问题的各分支票数分布。
type ShareQuestionStat struct {
	QuestionID string            `json:"question_id"`
	Question   string            `json:"question"`
	TotalVotes int               `json:"total_votes"`
	Options    []ShareOptionStat `json:"options"`
}

// ShareSignoffRecord 表示最新一条拍板模式的独立签章记录。
type ShareSignoffRecord struct {
	VoteID       string                    `json:"vote_id"`
	ShareID      string                    `json:"share_id"`
	SignoffLabel string                    `json:"signoff_label,omitempty"`
	ActorLabel   string                    `json:"actor_label"`
	DeviceAlias  string                    `json:"device_alias,omitempty"`
	Answers      map[string]QuestionAnswer `json:"answers,omitempty"`
	SelectedText string                    `json:"selected_text,omitempty"`
	Note         string                    `json:"note,omitempty"`
	Delegated    bool                      `json:"delegated"`
	DecidedAt    time.Time                 `json:"decided_at"`
}

// ShareVoteSummary 汇总单条 Ask（或单条分享链接）的全部投票统计与最新拍板签章。
type ShareVoteSummary struct {
	ItemID        string              `json:"item_id"`
	TotalVotes    int                 `json:"total_votes"`
	NotesCount    int                 `json:"notes_count"`
	TotalVisits   int                 `json:"total_visits"`
	ActiveLinks   int                 `json:"active_links"`
	Questions     []ShareQuestionStat `json:"questions"`
	LatestSignoff *ShareSignoffRecord `json:"latest_signoff,omitempty"`
}

// netdiskPasscodeAlphabet 剔除易混淆字符 0/O/1/I/l 的百度网盘风格安全码字符集。
const netdiskPasscodeAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

// GenerateSharePasscode 生成指定长度的字母数字随机提取码（默认 4 位，不含 0/O/1/I/l）。
func GenerateSharePasscode(length int) string {
	if length < 4 {
		length = 4
	}
	if length > 8 {
		length = 8
	}
	alphabetLen := big.NewInt(int64(len(netdiskPasscodeAlphabet)))
	var b strings.Builder
	b.Grow(length)
	for range length {
		n, err := rand.Int(rand.Reader, alphabetLen)
		if err != nil {
			b.WriteByte(netdiskPasscodeAlphabet[0])
			continue
		}
		b.WriteByte(netdiskPasscodeAlphabet[n.Int64()])
	}
	return b.String()
}

// GenerateShareCode 生成 128-bit 不可预测 URL-safe 短码（防遍历）。
func GenerateShareCode() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate share code: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func randomHex(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// HashSharePasscode 使用单链接盐值对提取码进行归一化（去空格、忽略大小写）SHA-256 哈希。
func HashSharePasscode(salt, passcode string) string {
	norm := strings.ToLower(strings.TrimSpace(passcode))
	sum := sha256.Sum256([]byte("askify-pass:" + salt + ":" + norm))
	return hex.EncodeToString(sum[:])
}

// VerifySharePasscode 常量时间校验提取码是否匹配。
func VerifySharePasscode(link *ShareLink, passcode string) bool {
	if link == nil || !link.HasPasscode {
		return true
	}
	got := HashSharePasscode(link.Salt, passcode)
	return subtle.ConstantTimeCompare([]byte(got), []byte(link.PasscodeHash)) == 1
}

// MatchVoterKeyHash 常量时间校验访客 Cookie 种子是否匹配某条投票记录的防重哈希。
func MatchVoterKeyHash(salt, voterSeed, voterKeyHash string) bool {
	if strings.TrimSpace(voterSeed) == "" || strings.TrimSpace(voterKeyHash) == "" {
		return false
	}
	sum := sha256.Sum256([]byte("voter:" + salt + ":" + strings.TrimSpace(voterSeed)))
	got := hex.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(got), []byte(strings.TrimSpace(voterKeyHash))) == 1
}

// IsLinkPreviewCrawler 识别常见聊天软件（微信、钉钉、企微、飞书、Telegram、Slack 等）的卡片预览爬虫，
// 避免分享链接发进群或私聊时还没被真人点开就被预览抓取耗尽访问次数。
func IsLinkPreviewCrawler(ua string) bool {
	low := strings.ToLower(strings.TrimSpace(ua))
	if low == "" {
		return false
	}
	crawlers := []string{
		"bot", "spider", "crawler", "preview", "whatsapp", "telegrambot",
		"slackbot", "discordbot", "facebookexternalhit", "twitterbot",
		"linkedinbot", "feishubot", "larkurl", "dingtalkbot", "wechaturl",
		"curl/", "wget/",
	}
	for _, token := range crawlers {
		if strings.Contains(low, token) {
			return true
		}
	}
	return false
}

// SummarizeUserAgent 将冗长 User-Agent 压缩为易读的「系统 + 浏览器/客户端」摘要。
func SummarizeUserAgent(ua string) string {
	low := strings.ToLower(strings.TrimSpace(ua))
	if low == "" {
		return "Unknown"
	}
	osName := "Desktop"
	switch {
	case strings.Contains(low, "iphone") || strings.Contains(low, "ipad") || strings.Contains(low, "ios"):
		osName = "iOS"
	case strings.Contains(low, "android"):
		osName = "Android"
	case strings.Contains(low, "mac os x") || strings.Contains(low, "macintosh"):
		osName = "macOS"
	case strings.Contains(low, "windows"):
		osName = "Windows"
	case strings.Contains(low, "linux"):
		osName = "Linux"
	}

	appName := "Browser"
	switch {
	case strings.Contains(low, "micromessenger"):
		appName = "WeChat"
	case strings.Contains(low, "dingtalk"):
		appName = "DingTalk"
	case strings.Contains(low, "lark") || strings.Contains(low, "feishu"):
		appName = "Feishu"
	case strings.Contains(low, "edg/") || strings.Contains(low, "edge/"):
		appName = "Edge"
	case strings.Contains(low, "firefox/"):
		appName = "Firefox"
	case strings.Contains(low, "chrome/") || strings.Contains(low, "crios/"):
		appName = "Chrome"
	case strings.Contains(low, "safari/"):
		appName = "Safari"
	}
	return osName + " " + appName
}

// SignSharePassCookie 为已通过安全码校验的分享链接签发 HMAC-SHA256 Cookie 值。
func (s *Store) SignSharePassCookie(link *ShareLink) string {
	if link == nil {
		return ""
	}
	s.mu.RLock()
	salt := s.shareInstanceSalt
	s.mu.RUnlock()
	mac := hmac.New(sha256.New, []byte(salt))
	_, _ = mac.Write([]byte("share-pass:" + link.ID + ":" + link.PasscodeHash))
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifySharePassCookie 校验访客提交的安全码解锁 Cookie 是否合法。
func (s *Store) VerifySharePassCookie(link *ShareLink, cookieVal string) bool {
	if link == nil || !link.HasPasscode {
		return true
	}
	if strings.TrimSpace(cookieVal) == "" {
		return false
	}
	expected := s.SignSharePassCookie(link)
	return subtle.ConstantTimeCompare([]byte(strings.TrimSpace(cookieVal)), []byte(expected)) == 1
}

func normalizeUniqueIDs(raw []string) []string {
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, id := range raw {
		clean := strings.TrimSpace(id)
		if clean == "" || seen[clean] {
			continue
		}
		seen[clean] = true
		out = append(out, clean)
	}
	return out
}

func (s *Store) validateShareTarget(ownerUserID string, kind ShareTargetKind, targetID string, compareIDs []string) error {
	switch kind {
	case ShareTargetAsk:
		if _, ok := s.GetItemForUser(ownerUserID, targetID); !ok {
			return fmt.Errorf("%w: item %s", ErrNotFound, targetID)
		}
	case ShareTargetArtifact:
		if _, found := s.GetArtifactForUser(ownerUserID, targetID, true, nil); !found {
			return fmt.Errorf("%w: artifact %s", ErrNotFound, targetID)
		}
	case ShareTargetCompare:
		if len(compareIDs) < 2 {
			return fmt.Errorf("%w: compare share requires at least 2 distinct artifact IDs", ErrInvalidInput)
		}
		for _, cid := range compareIDs {
			if _, found := s.GetArtifactForUser(ownerUserID, cid, true, nil); !found {
				return fmt.Errorf("%w: compare artifact %s", ErrNotFound, cid)
			}
		}
	case ShareTargetTask:
	}
	return nil
}

func (s *Store) resolveCreateShareParams(req CreateShareLinkRequest, idSuffix string) (ShareTargetKind, ShareMode, string, []string, error) {
	kind := req.TargetKind
	if kind == "" {
		if len(req.CompareArtifactIDs) >= 2 {
			kind = ShareTargetCompare
		} else {
			kind = ShareTargetAsk
		}
	}
	if !kind.IsValid() {
		return "", "", "", nil, fmt.Errorf("%w: invalid target_kind %q", ErrInvalidInput, kind)
	}
	compareIDs := normalizeUniqueIDs(req.CompareArtifactIDs)
	targetID := strings.TrimSpace(req.TargetID)
	if kind == ShareTargetCompare && targetID == "" {
		targetID = "cmp-" + idSuffix
	}
	if targetID == "" {
		return "", "", "", nil, fmt.Errorf("%w: target_id is required", ErrInvalidInput)
	}
	mode := req.Mode
	if mode == "" {
		mode = s.defaultShareMode(kind, targetID)
	}
	if !mode.IsValid() {
		return "", "", "", nil, fmt.Errorf("%w: invalid mode %q", ErrInvalidInput, mode)
	}
	mode = s.enforceShareMode(kind, targetID, mode)
	shell := ShareShell(strings.ToLower(strings.TrimSpace(string(req.Shell))))
	if !shell.IsValid() {
		return "", "", "", nil, fmt.Errorf("%w: invalid shell %q", ErrInvalidInput, req.Shell)
	}
	return kind, mode, targetID, compareIDs, nil
}

// ItemSupportsShareVoting 判断待审项是否支持公开征集投票或拍板模式：
// 仅当条目尚未终态且包含至少 2 个可选项（单题选项、多题中任一题选项或候选方案）时允许互动投票/拍板，
// 纯自由文本、单选项及已终态条目统一收敛为只读复盘。
func ItemSupportsShareVoting(it *Item) bool {
	if it == nil || it.Status.IsTerminal() {
		return false
	}
	if len(it.Candidates) >= 2 {
		return true
	}
	if it.Ask == nil {
		return false
	}
	if len(it.Ask.Options) >= 2 {
		return true
	}
	for _, q := range it.Ask.Questions {
		if len(q.Options) >= 2 {
			return true
		}
	}
	return false
}

func (s *Store) enforceShareMode(kind ShareTargetKind, targetID string, mode ShareMode) ShareMode {
	switch kind {
	case ShareTargetArtifact, ShareTargetCompare, ShareTargetTask:
		return ShareModeView
	case ShareTargetAsk:
		if mode == ShareModeView {
			return ShareModeView
		}
		s.mu.RLock()
		it := s.items[targetID]
		s.mu.RUnlock()
		if it != nil && !ItemSupportsShareVoting(it) {
			return ShareModeView
		}
		return mode
	default:
		return mode
	}
}

func (s *Store) defaultShareMode(kind ShareTargetKind, targetID string) ShareMode {
	switch kind {
	case ShareTargetArtifact, ShareTargetCompare, ShareTargetTask:
		return ShareModeView
	case ShareTargetAsk:
		s.mu.RLock()
		it := s.items[targetID]
		s.mu.RUnlock()
		if !ItemSupportsShareVoting(it) {
			return ShareModeView
		}
		return ShareModeVote
	default:
		return ShareModeVote
	}
}

// CreateShareLink 创建一条可分享链接（支持投票 / 拍板 / 全形态只读模式、可选网盘风格安全码、一次性锁定与 TTL）。
func (s *Store) CreateShareLink(req CreateShareLinkRequest) (*CreateShareLinkResult, error) {
	idSuffix, err := randomHex(6)
	if err != nil {
		return nil, fmt.Errorf("generate share id: %w", err)
	}
	kind, mode, targetID, compareIDs, err := s.resolveCreateShareParams(req, idSuffix)
	if err != nil {
		return nil, err
	}
	if err := s.validateShareTarget(req.OwnerUserID, kind, targetID, compareIDs); err != nil {
		return nil, err
	}
	code, err := GenerateShareCode()
	if err != nil {
		return nil, err
	}
	salt, err := randomHex(16)
	if err != nil {
		return nil, fmt.Errorf("generate share salt: %w", err)
	}
	rawPasscode, err := resolveSharePasscode(req.Passcode, req.AutoPasscode)
	if err != nil {
		return nil, err
	}

	link := buildNewShareLink(idSuffix, code, salt, rawPasscode, kind, mode, targetID, compareIDs, req, s.now().UTC())
	if err := s.repo.UpsertShareLink(link); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.shareLinks[link.ID] = link.Clone()
	s.shareCodeIndex[link.ShortCode] = link.ID
	s.mu.Unlock()

	s.publishShareEvent(targetID)
	return &CreateShareLinkResult{Link: link.Clone(), Passcode: rawPasscode}, nil
}

func resolveSharePasscode(raw string, auto bool) (string, error) {
	pass := strings.TrimSpace(raw)
	if pass == "" && auto {
		pass = GenerateSharePasscode(4)
	}
	if pass != "" && (len(pass) < 4 || len(pass) > 16) {
		return "", fmt.Errorf("%w: passcode length must be between 4 and 16 characters", ErrInvalidInput)
	}
	return pass, nil
}

func buildNewShareLink(
	idSuffix, code, salt, rawPasscode string,
	kind ShareTargetKind, mode ShareMode, targetID string, compareIDs []string,
	req CreateShareLinkRequest, now time.Time,
) *ShareLink {
	oneTimeLock := mode == ShareModeSignoff
	if req.OneTimeLock != nil {
		oneTimeLock = *req.OneTimeLock
	}
	allowRevote := mode == ShareModeVote
	if req.AllowRevote != nil {
		allowRevote = *req.AllowRevote
	}
	if mode == ShareModeSignoff && oneTimeLock {
		allowRevote = false
	}
	includeDecision := mode == ShareModeView
	if req.IncludeDecision != nil {
		includeDecision = *req.IncludeDecision
	}
	var expiresAt *time.Time
	if req.TTLSeconds > 0 {
		t := now.Add(time.Duration(req.TTLSeconds) * time.Second)
		expiresAt = &t
	}
	shell := ShareShell(strings.ToLower(strings.TrimSpace(string(req.Shell))))
	if kind == ShareTargetArtifact && shell == "" {
		shell = ShareShellFrameless
	}
	link := &ShareLink{
		ID:                    "shr-" + idSuffix,
		OwnerUserID:           strings.TrimSpace(req.OwnerUserID),
		ShortCode:             code,
		TargetKind:            kind,
		TargetID:              targetID,
		Title:                 strings.TrimSpace(req.Title),
		CompareArtifactIDs:    compareIDs,
		IncludeDecision:       includeDecision,
		Mode:                  mode,
		Shell:                 shell,
		SignoffLabel:          strings.TrimSpace(req.SignoffLabel),
		HasPasscode:           rawPasscode != "",
		Salt:                  salt,
		MaxVisits:             max(0, req.MaxVisits),
		OneTimeLock:           oneTimeLock,
		DelegateDecision:      mode == ShareModeSignoff && req.DelegateDecision,
		AllowRevote:           allowRevote,
		ShowResultsBeforeVote: req.ShowResultsBeforeVote,
		ExpiresAt:             expiresAt,
		CreatedAt:             now,
		UpdatedAt:             now,
	}
	if rawPasscode != "" {
		link.PasscodeHash = HashSharePasscode(salt, rawPasscode)
	}
	return link
}

// GetShareLinkByID 按 ID 获取分享链接。
func (s *Store) GetShareLinkByID(id string) (*ShareLink, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	l, ok := s.shareLinks[strings.TrimSpace(id)]
	if !ok {
		return nil, false
	}
	return l.Clone(), true
}

// GetShareLinkByCode 按短码获取分享链接。
func (s *Store) GetShareLinkByCode(code string) (*ShareLink, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.shareCodeIndex[strings.TrimSpace(code)]
	if !ok {
		return nil, false
	}
	l, ok := s.shareLinks[id]
	if !ok {
		return nil, false
	}
	return l.Clone(), true
}

// ListShareLinks 按目标类型与目标 ID 列出分享链接（按创建时间倒序）。
func (s *Store) ListShareLinks(targetKind ShareTargetKind, targetID string) []*ShareLink {
	s.mu.RLock()
	defer s.mu.RUnlock()
	tid := strings.TrimSpace(targetID)
	out := make([]*ShareLink, 0)
	for _, l := range s.shareLinks {
		if targetKind != "" && l.TargetKind != targetKind {
			continue
		}
		if tid != "" && l.TargetID != tid {
			continue
		}
		out = append(out, l.Clone())
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out
}

// RevokeShareLink 一键吊销指定分享链接。
func (s *Store) RevokeShareLink(id string) (*ShareLink, error) {
	s.mu.Lock()
	l, ok := s.shareLinks[strings.TrimSpace(id)]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: share link %s", ErrNotFound, id)
	}
	now := s.now().UTC()
	cp := l.Clone()
	cp.RevokedAt = &now
	cp.UpdatedAt = now
	if err := s.repo.UpsertShareLink(cp); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.shareLinks[cp.ID] = cp.Clone()
	s.mu.Unlock()
	s.publishShareEvent(cp.TargetID)
	return cp.Clone(), nil
}

// RecordShareVisit 递增分享链接访问计数（自动忽略聊天软件预览爬虫）。
func (s *Store) RecordShareVisit(code, userAgent string) (*ShareLink, error) {
	return s.RecordShareVisitDetailed(code, userAgent, "", "")
}

type shareVoteContext struct {
	link         *ShareLink
	item         *Item
	instanceSalt string
	now          time.Time
}

func (s *Store) loadActiveShareVoteContextLocked(code, reqItemID, visitorSeed string) (*shareVoteContext, error) {
	shareID, ok := s.shareCodeIndex[strings.TrimSpace(code)]
	if !ok {
		return nil, fmt.Errorf("%w: share link", ErrNotFound)
	}
	link := s.shareLinks[shareID].Clone()
	now := s.now().UTC()
	if reason := s.shareFollowupReasonLocked(link, visitorSeed, now); reason != "" {
		return nil, fmt.Errorf("%w: %s", ErrShareInactive, reason)
	}
	if link.Mode == ShareModeView {
		return nil, fmt.Errorf("%w: view-only share link does not accept votes", ErrInvalidInput)
	}
	if link.TargetKind != ShareTargetAsk {
		return nil, fmt.Errorf("%w: only ask share links accept votes", ErrInvalidInput)
	}
	itemID := link.TargetID
	if requested := strings.TrimSpace(reqItemID); requested != "" && requested != itemID {
		return nil, fmt.Errorf("%w: vote target differs from share target", ErrInvalidInput)
	}
	item, exists := s.items[itemID]
	if !exists || item == nil || !OwnerMatches(item.OwnerUserID, link.OwnerUserID) {
		return nil, fmt.Errorf("%w: item %s", ErrNotFound, itemID)
	}
	return &shareVoteContext{
		link:         link,
		item:         item.Clone(),
		instanceSalt: s.shareInstanceSalt,
		now:          now,
	}, nil
}

type hashedVoteIdent struct {
	voterKeyHash  string
	deviceFPHash  string
	deviceShortID string
	ipHash        string
}

func computeVoteHashes(linkSalt, instanceSalt string, req SubmitShareVoteRequest) hashedVoteIdent {
	voterSeed := strings.TrimSpace(req.VoterSeed)
	if voterSeed == "" {
		voterSeed = strings.TrimSpace(req.DeviceFP) + "|" + strings.TrimSpace(req.ClientIP)
	}
	voterSum := sha256.Sum256([]byte("voter:" + linkSalt + ":" + voterSeed))
	out := hashedVoteIdent{voterKeyHash: hex.EncodeToString(voterSum[:])}

	fpRaw := strings.TrimSpace(req.DeviceFP)
	if fpRaw == "" {
		fpRaw = voterSeed
	}
	if fpRaw != "" {
		fpSum := sha256.Sum256([]byte("device:" + instanceSalt + ":" + fpRaw))
		out.deviceFPHash = hex.EncodeToString(fpSum[:])
		out.deviceShortID = out.deviceFPHash[:4]
	}
	if ip := strings.TrimSpace(req.ClientIP); ip != "" {
		ipSum := sha256.Sum256([]byte("ip:" + linkSalt + ":" + ip))
		out.ipHash = hex.EncodeToString(ipSum[:])
	}
	return out
}

func (s *Store) prepareShareVoteLocked(
	vctx *shareVoteContext,
	ident hashedVoteIdent,
	answers map[string]QuestionAnswer,
	voterLabel, note, uaSummary string,
) (*ShareVote, bool, error) {
	role := "voter"
	if vctx.link.Mode == ShareModeSignoff {
		role = "signoff"
	}

	var existing *ShareVote
	for _, v := range s.shareVotes {
		if v.ShareID == vctx.link.ID && v.ItemID == vctx.item.ID && v.VoterKeyHash == ident.voterKeyHash {
			existing = v.Clone()
			break
		}
	}

	if existing != nil && !vctx.link.AllowRevote {
		return nil, false, fmt.Errorf("%w: duplicate vote rejected by share policy", ErrAlreadyVoted)
	}
	if existing != nil {
		existing.Answers = answers
		existing.Note = note
		if voterLabel != "" {
			existing.VoterLabel = voterLabel
		}
		if ident.deviceFPHash != "" {
			existing.DeviceFPHash = ident.deviceFPHash
			existing.DeviceShortID = ident.deviceShortID
		}
		existing.UASummary = uaSummary
		existing.IPHash = ident.ipHash
		existing.RevoteCount++
		existing.UpdatedAt = vctx.now
		return existing, true, nil
	}

	idSuffix, err := randomHex(6)
	if err != nil {
		return nil, false, fmt.Errorf("generate vote id: %w", err)
	}
	return &ShareVote{
		ID:            "vot-" + idSuffix,
		ShareID:       vctx.link.ID,
		ItemID:        vctx.item.ID,
		VoterKeyHash:  ident.voterKeyHash,
		DeviceFPHash:  ident.deviceFPHash,
		DeviceShortID: ident.deviceShortID,
		VoterLabel:    voterLabel,
		Role:          role,
		Answers:       answers,
		Note:          note,
		IPHash:        ident.ipHash,
		UASummary:     uaSummary,
		CreatedAt:     vctx.now,
		UpdatedAt:     vctx.now,
	}, false, nil
}

func delegatedSignoffFeedback(item *Item, actor, note string, answers map[string]QuestionAnswer, now time.Time) Feedback {
	fbReq := Feedback{
		DecidedAt:  now,
		Decision:   StatusAnswered,
		AnsweredBy: "share_signoff:" + actor,
		Answers:    answers,
		Comment:    note,
	}
	if item.Kind != KindAsk {
		fbReq.Decision = StatusApproved
		for _, ans := range answers {
			if len(ans.Selected) > 0 {
				fbReq.Winner = ans.Selected[0]
				break
			}
		}
	}
	return fbReq
}

func resolveSignoffActorLabel(voterLabel, alias, signoffLabel string) string {
	for _, cand := range []string{voterLabel, alias, signoffLabel} {
		if strings.TrimSpace(cand) != "" {
			return strings.TrimSpace(cand)
		}
	}
	return "signoff"
}

// SubmitShareVote 提交访客公开投票或拍板记录，处理防重/改票、一次性锁定及可选让渡唤醒 Agent。
func (s *Store) SubmitShareVote(req SubmitShareVoteRequest) (*SubmitShareVoteResult, error) {
	// 与访问、续期、撤销和人工答复共用 Store 写锁，避免旧快照回写。
	s.mu.Lock()
	result, decided, err := s.submitShareVoteLocked(req)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if decided != nil {
		s.bus.Publish(Event{Type: EventItemUpdated, Item: decided, Timestamp: decided.UpdatedAt})
	}
	s.publishShareEvent(result.Vote.ItemID)
	result.Summary = s.GetItemShareSummary(result.Vote.ItemID)
	return result, nil
}

func (s *Store) submitShareVoteLocked(req SubmitShareVoteRequest) (*SubmitShareVoteResult, *Item, error) {
	vctx, err := s.loadActiveShareVoteContextLocked(req.ShareCode, req.ItemID, req.VoterSeed)
	if err != nil {
		return nil, nil, err
	}
	answers := normalizeVoteAnswers(vctx.item, req.Answers, req.OptionKey, req.Note)
	note := strings.TrimSpace(req.Note)
	if len(answers) == 0 && note == "" {
		return nil, nil, fmt.Errorf("%w: please select an option or provide a note", ErrInvalidInput)
	}

	ident := computeVoteHashes(vctx.link.Salt, vctx.instanceSalt, req)
	voterLabel := strings.TrimSpace(req.VoterLabel)
	vote, updatedExisting, err := s.prepareShareVoteLocked(vctx, ident, answers, voterLabel, note, SummarizeUserAgent(req.UserAgent))
	if err != nil {
		return nil, nil, err
	}
	changes := StoreChanges{Vote: vote}
	if vctx.link.Mode == ShareModeSignoff && vctx.link.OneTimeLock {
		vctx.link.LockedAt = &vctx.now
		vctx.link.UpdatedAt = vctx.now
		changes.Link = vctx.link
	}
	alias := ""
	if a := s.deviceAliases[vote.DeviceFPHash]; a != nil && vote.DeviceFPHash != "" {
		alias = a.Alias
	}
	var decided *Item
	if vctx.link.Mode == ShareModeSignoff && vctx.link.DelegateDecision {
		if vctx.item.Status.IsTerminal() {
			return nil, nil, ErrAlreadyDecided
		}
		actor := resolveSignoffActorLabel(voterLabel, alias, vctx.link.SignoffLabel)
		fb := delegatedSignoffFeedback(vctx.item, actor, note, answers, vctx.now)
		decided = itemWithFeedback(vctx.item, fb, vctx.now)
		changes.Items = []*Item{decided}
	}
	if err := s.repo.CommitChanges(changes); err != nil {
		return nil, nil, err
	}
	s.shareVotes[vote.ID] = vote.Clone()
	if changes.Link != nil {
		s.shareLinks[vctx.link.ID] = vctx.link
	}
	if decided != nil {
		s.installDecisionLocked(decided)
		decided = decided.Clone()
	}
	vote.DeviceAlias = alias
	return &SubmitShareVoteResult{
		Vote:             vote,
		UpdatedExisting:  updatedExisting,
		LinkLocked:       changes.Link != nil,
		DelegatedToAgent: decided != nil,
	}, decided, nil
}

func normalizeVoteAnswers(item *Item, raw map[string]QuestionAnswer, optionKey, note string) map[string]QuestionAnswer {
	out := make(map[string]QuestionAnswer)
	for qid, ans := range raw {
		qKey := strings.TrimSpace(qid)
		if qKey == "" {
			continue
		}
		cleaned := make([]string, 0, len(ans.Selected))
		for _, s := range ans.Selected {
			if t := strings.TrimSpace(s); t != "" {
				cleaned = append(cleaned, t)
			}
		}
		if len(cleaned) > 0 || strings.TrimSpace(ans.Note) != "" {
			out[qKey] = QuestionAnswer{
				Selected: cleaned,
				Note:     strings.TrimSpace(ans.Note),
			}
		}
	}
	if len(out) == 0 && strings.TrimSpace(optionKey) != "" {
		defaultQID := "q1"
		if item != nil && item.Ask != nil && len(item.Ask.Questions) > 0 && strings.TrimSpace(item.Ask.Questions[0].ID) != "" {
			defaultQID = strings.TrimSpace(item.Ask.Questions[0].ID)
		}
		out[defaultQID] = QuestionAnswer{
			Selected: []string{strings.TrimSpace(optionKey)},
			Note:     strings.TrimSpace(note),
		}
	}
	return out
}

// ListItemShareVotes 返回单条 Ask 下全部投票与拍板明细（按更新时间倒序，已自动关联设备别名）。
func (s *Store) ListItemShareVotes(itemID string) []*ShareVote {
	s.mu.RLock()
	defer s.mu.RUnlock()
	tid := strings.TrimSpace(itemID)
	out := make([]*ShareVote, 0)
	for _, v := range s.shareVotes {
		if v.ItemID != tid {
			continue
		}
		cp := v.Clone()
		if cp.DeviceFPHash != "" {
			if a, ok := s.deviceAliases[cp.DeviceFPHash]; ok && a != nil {
				cp.DeviceAlias = a.Alias
			}
		}
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

// ListShareVotesByShareID 返回单条分享链接下的全部投票与拍板明细。
func (s *Store) ListShareVotesByShareID(shareID string) []*ShareVote {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sid := strings.TrimSpace(shareID)
	out := make([]*ShareVote, 0)
	for _, v := range s.shareVotes {
		if v.ShareID != sid {
			continue
		}
		cp := v.Clone()
		if cp.DeviceFPHash != "" {
			if a, ok := s.deviceAliases[cp.DeviceFPHash]; ok && a != nil {
				cp.DeviceAlias = a.Alias
			}
		}
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

type shareQuestionSkeleton struct {
	id      string
	title   string
	options []AskOption
}

func buildShareQuestionSkeletons(item *Item) ([]shareQuestionSkeleton, map[string]string) {
	var skeletons []shareQuestionSkeleton
	switch {
	case item != nil && item.Ask != nil && len(item.Ask.Questions) > 0:
		for idx, q := range item.Ask.Questions {
			qid := strings.TrimSpace(q.ID)
			if qid == "" {
				qid = fmt.Sprintf("q%d", idx+1)
			}
			skeletons = append(skeletons, shareQuestionSkeleton{id: qid, title: q.Question, options: q.Options})
		}
	case item != nil && item.Ask != nil && len(item.Ask.Options) > 0:
		skeletons = append(skeletons, shareQuestionSkeleton{id: "q1", title: item.Title, options: item.Ask.Options})
	case item != nil && len(item.Candidates) > 0:
		opts := make([]AskOption, 0, len(item.Candidates))
		for _, c := range item.Candidates {
			opts = append(opts, AskOption{Key: c.ID, Label: c.Label})
		}
		skeletons = append(skeletons, shareQuestionSkeleton{id: "q1", title: item.Title, options: opts})
	}
	labels := make(map[string]string)
	for _, sk := range skeletons {
		for _, opt := range sk.options {
			labels[opt.Key] = opt.Label
		}
	}
	return skeletons, labels
}

func computeShareQuestionStats(skeletons []shareQuestionSkeleton, votes []*ShareVote) []ShareQuestionStat {
	out := make([]ShareQuestionStat, 0, len(skeletons))
	for _, sk := range skeletons {
		counts := make(map[string]int, len(sk.options))
		qVotes := 0
		for _, v := range votes {
			ans, ok := lookupVoteAnswerForQuestion(v.Answers, sk.id, len(skeletons) == 1)
			if !ok || len(ans.Selected) == 0 {
				continue
			}
			qVotes++
			for _, sel := range ans.Selected {
				counts[sel]++
			}
		}
		optStats := make([]ShareOptionStat, 0, len(sk.options))
		for _, opt := range sk.options {
			c := counts[opt.Key]
			pct := 0
			if qVotes > 0 {
				pct = (c*100 + qVotes/2) / qVotes
			}
			optStats = append(optStats, ShareOptionStat{Key: opt.Key, Label: opt.Label, Count: c, Percent: pct})
		}
		out = append(out, ShareQuestionStat{
			QuestionID: sk.id,
			Question:   sk.title,
			TotalVotes: qVotes,
			Options:    optStats,
		})
	}
	return out
}

func lookupVoteAnswerForQuestion(answers map[string]QuestionAnswer, qid string, singleQuestion bool) (QuestionAnswer, bool) {
	if ans, ok := answers[qid]; ok {
		return ans, true
	}
	if singleQuestion && len(answers) == 1 {
		for _, single := range answers {
			return single, true
		}
	}
	return QuestionAnswer{}, false
}

func buildLatestSignoffRecord(
	votes []*ShareVote,
	linkByID map[string]*ShareLink,
	deviceAliases map[string]*VoterDeviceAlias,
	optionLabels map[string]string,
) *ShareSignoffRecord {
	for _, v := range votes {
		if v.Role != "signoff" {
			continue
		}
		alias := ""
		if a := deviceAliases[v.DeviceFPHash]; a != nil {
			alias = a.Alias
		}
		actor := resolveSignoffActorLabel(v.VoterLabel, alias, "")
		if actor == "signoff" && v.DeviceShortID != "" {
			actor = "#" + v.DeviceShortID
		}
		signoffLabel := ""
		delegated := false
		if l := linkByID[v.ShareID]; l != nil {
			signoffLabel = l.SignoffLabel
			delegated = l.DelegateDecision
		}
		var chosenLabels []string
		for _, ans := range v.Answers {
			for _, k := range ans.Selected {
				if lbl := optionLabels[k]; lbl != "" {
					chosenLabels = append(chosenLabels, lbl)
				} else {
					chosenLabels = append(chosenLabels, k)
				}
			}
		}
		return &ShareSignoffRecord{
			VoteID:       v.ID,
			ShareID:      v.ShareID,
			SignoffLabel: signoffLabel,
			ActorLabel:   actor,
			DeviceAlias:  alias,
			Answers:      v.Clone().Answers,
			SelectedText: strings.Join(chosenLabels, " / "),
			Note:         v.Note,
			Delegated:    delegated,
			DecidedAt:    v.UpdatedAt,
		}
	}
	return nil
}

// GetItemShareSummary 聚合计算单条 Ask 的杂志进度条投票统计、访问量与最新拍板签章。
func (s *Store) GetItemShareSummary(itemID string) *ShareVoteSummary {
	s.mu.RLock()
	defer s.mu.RUnlock()
	tid := strings.TrimSpace(itemID)
	item := s.items[tid]
	now := s.now().UTC()

	summary := &ShareVoteSummary{
		ItemID:    tid,
		Questions: []ShareQuestionStat{},
	}

	linkByID := make(map[string]*ShareLink, len(s.shareLinks))
	for _, l := range s.shareLinks {
		if l.TargetKind == ShareTargetAsk && l.TargetID == tid {
			summary.TotalVisits += l.VisitCount
			if l.InactiveReason(now) == "" {
				summary.ActiveLinks++
			}
		}
		linkByID[l.ID] = l
	}

	votes := make([]*ShareVote, 0)
	for _, v := range s.shareVotes {
		if v.ItemID == tid {
			votes = append(votes, v)
			if strings.TrimSpace(v.Note) != "" {
				summary.NotesCount++
			}
		}
	}
	sort.Slice(votes, func(i, j int) bool {
		return votes[i].UpdatedAt.After(votes[j].UpdatedAt)
	})
	summary.TotalVotes = len(votes)

	skeletons, optionLabels := buildShareQuestionSkeletons(item)
	summary.Questions = computeShareQuestionStats(skeletons, votes)
	summary.LatestSignoff = buildLatestSignoffRecord(votes, linkByID, s.deviceAliases, optionLabels)
	return summary
}

// UpsertVoterDeviceAlias 为匿名设备指纹设置或更新所有者私有别名（绝不用于鉴权）。
func (s *Store) UpsertVoterDeviceAlias(fpHash, alias, note, uaSummary string) (*VoterDeviceAlias, error) {
	hash := strings.TrimSpace(fpHash)
	if hash == "" {
		return nil, fmt.Errorf("%w: device_fp_hash is required", ErrInvalidInput)
	}
	cleanAlias := strings.TrimSpace(alias)
	if cleanAlias == "" {
		if err := s.DeleteVoterDeviceAlias(hash); err != nil {
			return nil, err
		}
		return nil, nil
	}

	now := s.now().UTC()
	s.mu.RLock()
	existing := s.deviceAliases[hash]
	s.mu.RUnlock()

	shortID := hash
	if len(shortID) > 4 {
		shortID = shortID[:4]
	}
	rec := &VoterDeviceAlias{
		DeviceFPHash:  hash,
		DeviceShortID: shortID,
		Alias:         cleanAlias,
		Note:          strings.TrimSpace(note),
		UASummary:     strings.TrimSpace(uaSummary),
		FirstSeenAt:   now,
		LastSeenAt:    now,
		UpdatedAt:     now,
	}
	if existing != nil {
		rec.FirstSeenAt = existing.FirstSeenAt
		if rec.UASummary == "" {
			rec.UASummary = existing.UASummary
		}
	}

	if err := s.repo.UpsertDeviceAlias(rec); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.deviceAliases[hash] = rec.Clone()
	s.mu.Unlock()
	s.publishShareEvent("")
	return rec.Clone(), nil
}

// DeleteVoterDeviceAlias 清除指定设备指纹的别名备注。
func (s *Store) DeleteVoterDeviceAlias(fpHash string) error {
	hash := strings.TrimSpace(fpHash)
	if hash == "" {
		return fmt.Errorf("%w: device_fp_hash is required", ErrInvalidInput)
	}
	if err := s.repo.DeleteDeviceAlias(hash); err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	s.mu.Lock()
	delete(s.deviceAliases, hash)
	s.mu.Unlock()
	s.publishShareEvent("")
	return nil
}

// ListVoterDeviceAliases 列出所有已标注的设备别名。
func (s *Store) ListVoterDeviceAliases() []*VoterDeviceAlias {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*VoterDeviceAlias, 0, len(s.deviceAliases))
	for _, a := range s.deviceAliases {
		out = append(out, a.Clone())
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

func (s *Store) publishShareEvent(itemID string) {
	s.bus.Publish(Event{
		Type:        EventShareUpdated,
		ShareItemID: strings.TrimSpace(itemID),
		Timestamp:   s.now().UTC(),
	})
}
