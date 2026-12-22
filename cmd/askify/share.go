package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/mudssky/askify/internal/core"
)

const (
	shareCmdCreate = "create"
	shareCmdNew    = "new"
	shareCmdList   = "list"
	shareCmdDelete = "delete"
	shareCmdHelp   = "help"
	shareFlagHelp  = "--help"
	shareFlagSrv   = "server"
	shareFlagTok   = "token"
	shareFlagCfg   = "config"
)

type cliShareLinkResp struct {
	*core.ShareLink
	ShareURL  string `json:"share_url"`
	DirectURL string `json:"direct_url,omitempty"`
	Passcode  string `json:"passcode,omitempty"`
}

func (c *apiClient) createShareLink(ctx context.Context, req core.CreateShareLinkRequest) (*cliShareLinkResp, error) {
	var resp cliShareLinkResp
	if err := c.doJSON(ctx, "POST", "/api/shares", req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) listShareLinks(ctx context.Context, targetKind, targetID string) ([]cliShareLinkResp, error) {
	q := url.Values{}
	if strings.TrimSpace(targetKind) != "" {
		q.Set("target_kind", strings.TrimSpace(targetKind))
	}
	if strings.TrimSpace(targetID) != "" {
		q.Set("target_id", strings.TrimSpace(targetID))
	}
	path := "/api/shares"
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var resp struct {
		Shares []cliShareLinkResp `json:"shares"`
	}
	if err := c.doJSON(ctx, "GET", path, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Shares, nil
}

func (c *apiClient) revokeShareLink(ctx context.Context, shareID string) (*core.ShareLink, error) {
	var resp core.ShareLink
	if err := c.doJSON(ctx, "POST", "/api/shares/"+url.PathEscape(strings.TrimSpace(shareID))+"/revoke", nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) listShareVotes(ctx context.Context, targetID string) (map[string]any, error) {
	id := strings.TrimSpace(targetID)
	path := "/api/items/" + url.PathEscape(id) + "/share-votes"
	if strings.HasPrefix(id, "shr-") {
		path = "/api/shares/" + url.PathEscape(id) + "/votes"
	}
	var resp map[string]any
	if err := c.doJSON(ctx, "GET", path, nil, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// runShare 处理公开分享投票与拍板链接命令；
// 若首参不属于 create|list|votes|revoke|help，保持向后兼容自动回落到旧别名 runArtifactPush。
func runShare(args []string, ioSet cliIO) error {
	if len(args) == 0 {
		printShareUsage(ioSet.out)
		return nil
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	switch sub {
	case shareCmdCreate, shareCmdNew:
		return runShareCreate(args[1:], ioSet)
	case shareCmdList, "ls":
		return runShareList(args[1:], ioSet)
	case "votes", "detail", "details":
		return runShareVotes(args[1:], ioSet)
	case "revoke", "rm", shareCmdDelete:
		return runShareRevoke(args[1:], ioSet)
	case "-h", shareFlagHelp, shareCmdHelp:
		printShareUsage(ioSet.out)
		return nil
	default:
		// 向后兼容：`askify share ./file.png` 仍作为 `askify artifact push` 别名
		return runArtifactPush(args, ioSet)
	}
}

func printShareUsage(w ioWriter) {
	fmt.Fprintln(w, `askify share — 创建与管理可分享 Ask 投票/拍板链接（向后兼容旧别名 askify share <文件>）

用法:
  askify share create <item-id> [--mode vote|signoff] [--label "产品确认"] [--passcode auto|CODE] [--onetime] [--delegate] [--max-visits 10] [--ttl 24h] [--blind] [--json]
  askify share list   [--item <item-id>] [--json]
  askify share votes  <item-id|share-id> [--json]
  askify share revoke <share-id> [--json]

提示: 运行 "askify guide share" 查看给非技术决策人/产品/客户写拍板文案的 ELI5 风格卡。`)
}

type ioWriter interface {
	Write(p []byte) (n int, err error)
}

func runShareCreate(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("share create", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var (
		serverFlag   string
		tokenFlag    string
		configFlag   string
		modeFlag     string
		labelFlag    string
		passcodeFlag string
		maxVisits    int
		ttlFlag      string
		oneTime      bool
		noOneTime    bool
		delegate     bool
		showBefore   bool
		noRevote     bool
		jsonOut      bool
	)
	fs.StringVar(&serverFlag, "server", "", "服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&modeFlag, "mode", "vote", "分享模式（vote|signoff|view）")
	fs.StringVar(&labelFlag, "label", "", "拍板场景标签（如 产品确认 / 设计定稿 / 客户验收）")
	fs.StringVar(&passcodeFlag, "passcode", "", "可选安全码（留空免密；传 auto 自动生成 4 位网盘风格字母数字码）")
	fs.IntVar(&maxVisits, "max-visits", 0, "访问次数兜底上限（0 表示不限）")
	fs.StringVar(&ttlFlag, "ttl", "24h", "有效期（如 1h / 24h / 7d / 0 表示永久）")
	fs.BoolVar(&oneTime, "onetime", false, "提交拍板 1 次后自动锁定链接（signoff 模式默认开启）")
	fs.BoolVar(&noOneTime, "no-onetime", false, "关闭拍板模式默认的一次性锁定")
	fs.BoolVar(&delegate, "delegate", false, "拍板模式显式让渡选择权（对方确认后直接唤醒 Agent）")
	fs.BoolVar(&showBefore, "show-results-before-vote", false, "允许投票前即展示当前比例（默认投票后揭晓）")
	fs.BoolVar(&noRevote, "no-revote", false, "严格单次锁定（禁止同一访客改票覆盖）")
	fs.BoolVar(&jsonOut, "json", false, "以 JSON 输出结果")

	normalized := reorderFlagArgs(args, map[string]bool{
		shareFlagSrv: true, shareFlagTok: true, shareFlagCfg: true,
		"mode": true, "label": true, "passcode": true,
		"max-visits": true, "ttl": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("share create requires <item-id>")
	}
	targetID := strings.TrimSpace(fs.Arg(0))
	req, err := buildShareCreateReq(targetID, modeFlag, labelFlag, passcodeFlag, maxVisits, ttlFlag, oneTime, noOneTime, delegate, showBefore, noRevote)
	if err != nil {
		return err
	}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	resp, err := client.createShareLink(context.Background(), req)
	if err != nil {
		return err
	}
	if jsonOut {
		return writePrettyJSON(ioSet.out, resp)
	}
	printShareCreatedHuman(ioSet.out, resp)
	return nil
}

func buildShareCreateReq(
	targetID, modeFlag, labelFlag, passcodeFlag string,
	maxVisits int, ttlFlag string,
	oneTime, noOneTime, delegate, showBefore, noRevote bool,
) (core.CreateShareLinkRequest, error) {
	mode := core.ShareMode(strings.ToLower(strings.TrimSpace(modeFlag)))
	if mode == "" {
		mode = core.ShareModeVote
	}
	ttlSeconds, err := parseShareTTLSeconds(ttlFlag)
	if err != nil {
		return core.CreateShareLinkRequest{}, err
	}

	pass := strings.TrimSpace(passcodeFlag)
	autoPass := false
	if strings.EqualFold(pass, "auto") {
		pass = ""
		autoPass = true
	}

	req := core.CreateShareLinkRequest{
		TargetKind:            core.ShareTargetAsk,
		TargetID:              strings.TrimSpace(targetID),
		Mode:                  mode,
		SignoffLabel:          strings.TrimSpace(labelFlag),
		Passcode:              pass,
		AutoPasscode:          autoPass,
		MaxVisits:             maxVisits,
		TTLSeconds:            ttlSeconds,
		DelegateDecision:      delegate,
		ShowResultsBeforeVote: showBefore,
	}
	if oneTime {
		v := true
		req.OneTimeLock = &v
	} else if noOneTime {
		v := false
		req.OneTimeLock = &v
	}
	if noRevote {
		v := false
		req.AllowRevote = &v
	}
	return req, nil
}

func parseShareTTLSeconds(raw string) (int, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || s == "0" || s == "forever" || s == "none" {
		return 0, nil
	}
	if daysStr, ok := strings.CutSuffix(s, "d"); ok {
		var days int
		if _, err := fmt.Sscanf(daysStr, "%d", &days); err != nil || days < 0 {
			return 0, fmt.Errorf("invalid ttl %q", raw)
		}
		return days * 24 * 3600, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("invalid ttl %q (examples: 1h, 24h, 7d, 0)", raw)
	}
	return int(d.Seconds()), nil
}

func printShareCreatedHuman(w ioWriter, resp *cliShareLinkResp) {
	if resp == nil || resp.ShareLink == nil {
		return
	}
	fmt.Fprintf(w, "share_id:   %s (%s)\n", resp.ID, resp.Mode)
	fmt.Fprintf(w, "direct_url: %s\n", resp.DirectURL)
	if resp.Passcode != "" {
		fmt.Fprintf(w, "base_url:   %s\n", resp.ShareURL)
		fmt.Fprintf(w, "passcode:   %s\n", resp.Passcode)
	}
}

func runShareList(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("share list", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var (
		serverFlag string
		tokenFlag  string
		configFlag string
		itemFlag   string
		jsonOut    bool
	)
	fs.StringVar(&serverFlag, "server", "", "服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&itemFlag, "item", "", "按 Ask ID 过滤")
	fs.BoolVar(&jsonOut, "json", false, "以 JSON 输出")
	if err := fs.Parse(reorderFlagArgs(args, map[string]bool{
		shareFlagSrv: true, shareFlagTok: true, shareFlagCfg: true, "item": true,
	})); err != nil {
		return err
	}
	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	list, err := client.listShareLinks(context.Background(), "", itemFlag)
	if err != nil {
		return err
	}
	if jsonOut {
		return writePrettyJSON(ioSet.out, map[string]any{"shares": list})
	}
	if len(list) == 0 {
		fmt.Fprintln(ioSet.out, "(no share links)")
		return nil
	}
	for _, s := range list {
		status := "active"
		if r := s.InactiveReason(time.Now().UTC()); r != "" {
			status = r
		}
		fmt.Fprintf(ioSet.out, "%s  %-7s  %-10s  visits=%d  target=%s  %s\n", s.ID, s.Mode, status, s.VisitCount, s.TargetID, s.ShareURL)
	}
	return nil
}

func runShareVotes(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("share votes", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var (
		serverFlag string
		tokenFlag  string
		configFlag string
	)
	fs.StringVar(&serverFlag, "server", "", "服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	if err := fs.Parse(reorderFlagArgs(args, map[string]bool{
		shareFlagSrv: true, shareFlagTok: true, shareFlagCfg: true,
	})); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("share votes requires <item-id|share-id>")
	}
	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	resp, err := client.listShareVotes(context.Background(), fs.Arg(0))
	if err != nil {
		return err
	}
	return writePrettyJSON(ioSet.out, resp)
}

func runShareRevoke(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("share revoke", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var (
		serverFlag string
		tokenFlag  string
		configFlag string
		jsonOut    bool
	)
	fs.StringVar(&serverFlag, "server", "", "服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.BoolVar(&jsonOut, "json", false, "以 JSON 输出")
	if err := fs.Parse(reorderFlagArgs(args, map[string]bool{
		shareFlagSrv: true, shareFlagTok: true, shareFlagCfg: true,
	})); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("share revoke requires <share-id>")
	}
	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	revoked, err := client.revokeShareLink(context.Background(), fs.Arg(0))
	if err != nil {
		return err
	}
	if jsonOut {
		return writePrettyJSON(ioSet.out, revoked)
	}
	fmt.Fprintf(ioSet.out, "revoked %s\n", revoked.ID)
	return nil
}
