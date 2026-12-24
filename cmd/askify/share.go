package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/mdp/qrterminal/v3"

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
	shareFlagTitle = "title"
)

type cliShareLinkResp struct {
	*core.ShareLink
	ShareURL    string                   `json:"share_url"`
	DirectURL   string                   `json:"direct_url,omitempty"`
	Passcode    string                   `json:"passcode,omitempty"`
	TargetTitle string                   `json:"target_title,omitempty"`
	Status      string                   `json:"status,omitempty"`
	Analytics   *core.ShareLinkAnalytics `json:"analytics,omitempty"`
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

func (c *apiClient) renewShareLink(ctx context.Context, shareID string, req core.RenewShareLinkRequest) (*cliShareLinkResp, error) {
	var resp cliShareLinkResp
	if err := c.doJSON(ctx, "POST", "/api/shares/"+url.PathEscape(strings.TrimSpace(shareID))+"/renew", req, &resp); err != nil {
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
	case "renew", "extend":
		return runShareRenew(args[1:], ioSet)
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
	fmt.Fprintln(w, `askify share — 创建与管理可分享 Ask 投票/拍板及全形态只读链接（向后兼容旧别名 askify share <文件>）

用法:
  askify share create <target-id> [--kind ask|artifact|compare|task] [--mode vote|signoff|view] [--shell frameless|slim] [--title "标题"] [--compare id1,id2] [--label "产品确认"] [--passcode auto|CODE] [--onetime] [--delegate] [--max-visits 10] [--ttl 24h] [--no-decision] [--qr] [--json]
  askify share list   [--kind ask|artifact|compare|task] [--item <target-id>] [--json]
  askify share votes  <item-id|share-id> [--json]
  askify share renew  <share-id> [--ttl 24h] [--max-visits 20] [--unlock] [--json]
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
		kindFlag     string
		titleFlag    string
		compareFlag  string
		modeFlag     string
		shellFlag    string
		labelFlag    string
		passcodeFlag string
		maxVisits    int
		ttlFlag      string
		oneTime      bool
		noOneTime    bool
		delegate     bool
		showBefore   bool
		noRevote     bool
		noDecision   bool
		qrOut        bool
		jsonOut      bool
	)
	fs.StringVar(&serverFlag, "server", "", "服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&kindFlag, "kind", "", "分享目标类型（ask|artifact|compare|task，默认自动推断）")
	fs.StringVar(&titleFlag, "title", "", "可选自定义分享标题")
	fs.StringVar(&compareFlag, "compare", "", "多方案对比快照的产物 ID 列表（逗号分隔，自动使用 kind=compare）")
	fs.StringVar(&modeFlag, "mode", "", "分享模式（vote|signoff|view，留空按目标自动选择）")
	fs.StringVar(&shellFlag, "shell", "", "单 HTML 产物公开页外壳形态（frameless 默认无壳+顶部HUD | slim 精简顶条外壳）")
	fs.StringVar(&labelFlag, "label", "", "拍板场景标签（如 产品确认 / 设计定稿 / 客户验收）")
	fs.StringVar(&passcodeFlag, "passcode", "", "可选安全码（留空免密；传 auto 自动生成 4 位网盘风格字母数字码）")
	fs.IntVar(&maxVisits, "max-visits", 0, "访问次数兜底上限（0 表示不限；省略时继承设置页默认策略）")
	fs.StringVar(&ttlFlag, "ttl", "", "有效期（如 1h / 24h / 7d / 30d / 1y / 0 表示永久；省略时继承设置页默认策略）")
	fs.BoolVar(&oneTime, "onetime", false, "提交拍板 1 次后自动锁定链接（signoff 模式默认开启）")
	fs.BoolVar(&noOneTime, "no-onetime", false, "关闭拍板模式默认的一次性锁定")
	fs.BoolVar(&delegate, "delegate", false, "拍板模式显式让渡选择权（对方确认后直接唤醒 Agent）")
	fs.BoolVar(&showBefore, "show-results-before-vote", false, "允许投票前即展示当前比例（默认投票后揭晓）")
	fs.BoolVar(&noRevote, "no-revote", false, "严格单次锁定（禁止同一访客改票覆盖）")
	fs.BoolVar(&noDecision, "no-decision", false, "只读复盘模式隐藏最终决策结论（默认展示脱敏结论）")
	fs.BoolVar(&qrOut, "qr", false, "在终端打印可直接扫码的半块字符二维码")
	fs.BoolVar(&jsonOut, "json", false, "以 JSON 输出结果")

	normalized := reorderFlagArgs(args, map[string]bool{
		shareFlagSrv: true, shareFlagTok: true, shareFlagCfg: true,
		flagNameKind: true, shareFlagTitle: true, "compare": true,
		"mode": true, "shell": true, "label": true, "passcode": true,
		"max-visits": true, "ttl": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	targetID, compareIDs, err := parseShareCreateTargets(fs, compareFlag)
	if err != nil {
		return err
	}
	explicitFlags := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) {
		explicitFlags[f.Name] = true
	})

	req, err := buildShareCreateReq(shareCreateOptions{
		targetKind: kindFlag,
		targetID:   targetID,
		title:      titleFlag,
		compareIDs: compareIDs,
		mode:       modeFlag,
		shell:      shellFlag,
		label:      labelFlag,
		passcode:   passcodeFlag,
		maxVisits:  maxVisits,
		ttl:        ttlFlag,
		oneTime:    oneTime,
		noOneTime:  noOneTime,
		delegate:   delegate,
		showBefore: showBefore,
		noRevote:   noRevote,
		noDecision: noDecision,
	})
	if err != nil {
		return err
	}
	return submitAndPrintShareCreate(ioSet, newAPIClient(serverFlag, tokenFlag, configFlag), req, explicitFlags, jsonOut, qrOut)
}

func parseShareCreateTargets(fs *flag.FlagSet, compareFlag string) (string, []string, error) {
	targetID := ""
	if fs.NArg() > 0 {
		targetID = strings.TrimSpace(fs.Arg(0))
	}
	var compareIDs []string
	for part := range strings.SplitSeq(compareFlag, ",") {
		if clean := strings.TrimSpace(part); clean != "" {
			compareIDs = append(compareIDs, clean)
		}
	}
	if targetID == "" && len(compareIDs) < 2 {
		return "", nil, errors.New("share create requires <target-id> or --compare id1,id2")
	}
	return targetID, compareIDs, nil
}

func submitAndPrintShareCreate(
	ioSet cliIO,
	client *apiClient,
	req core.CreateShareLinkRequest,
	explicitFlags map[string]bool,
	jsonOut, qrOut bool,
) error {
	ctx := context.Background()
	defaults := core.DefaultShareDefaultsConfig()
	if modeCfg, mErr := client.getMode(ctx); mErr == nil && modeCfg.ShareDefaults != nil {
		defaults = core.NormalizeShareDefaultsConfig(modeCfg.ShareDefaults)
	}
	applyShareDefaultsToReq(&req, defaults, explicitFlags)

	resp, err := client.createShareLink(ctx, req)
	if err != nil {
		return err
	}
	if jsonOut {
		return writePrettyJSON(ioSet.out, resp)
	}
	printShareCreatedHuman(ioSet.out, resp, qrOut)
	return nil
}

type shareCreateOptions struct {
	targetKind string
	targetID   string
	title      string
	compareIDs []string
	mode       string
	shell      string
	label      string
	passcode   string
	maxVisits  int
	ttl        string
	oneTime    bool
	noOneTime  bool
	delegate   bool
	showBefore bool
	noRevote   bool
	noDecision bool
}

func buildShareCreateReq(opts shareCreateOptions) (core.CreateShareLinkRequest, error) {
	kind := core.ShareTargetKind(strings.ToLower(strings.TrimSpace(opts.targetKind)))
	if kind == "" && len(opts.compareIDs) >= 2 {
		kind = core.ShareTargetCompare
	}
	if kind == "" {
		kind = core.ShareTargetAsk
	}
	mode := core.ShareMode(strings.ToLower(strings.TrimSpace(opts.mode)))
	shell := core.ShareShell(strings.ToLower(strings.TrimSpace(opts.shell)))
	ttlSeconds, err := parseShareTTLSeconds(opts.ttl)
	if err != nil {
		return core.CreateShareLinkRequest{}, err
	}

	pass := strings.TrimSpace(opts.passcode)
	autoPass := false
	if strings.EqualFold(pass, "auto") {
		pass = ""
		autoPass = true
	}

	req := core.CreateShareLinkRequest{
		TargetKind:            kind,
		TargetID:              strings.TrimSpace(opts.targetID),
		Title:                 strings.TrimSpace(opts.title),
		CompareArtifactIDs:    opts.compareIDs,
		Mode:                  mode,
		Shell:                 shell,
		SignoffLabel:          strings.TrimSpace(opts.label),
		Passcode:              pass,
		AutoPasscode:          autoPass,
		MaxVisits:             opts.maxVisits,
		TTLSeconds:            ttlSeconds,
		DelegateDecision:      opts.delegate,
		ShowResultsBeforeVote: opts.showBefore,
	}
	if opts.oneTime {
		v := true
		req.OneTimeLock = &v
	} else if opts.noOneTime {
		v := false
		req.OneTimeLock = &v
	}
	if opts.noRevote {
		v := false
		req.AllowRevote = &v
	}
	if opts.noDecision {
		v := false
		req.IncludeDecision = &v
	}
	return req, nil
}

func applyShareDefaultsToReq(req *core.CreateShareLinkRequest, defaults *core.ShareDefaultsConfig, explicit map[string]bool) {
	if req == nil || defaults == nil {
		return
	}
	isReadonly := req.Mode == core.ShareModeView ||
		req.TargetKind == core.ShareTargetArtifact ||
		req.TargetKind == core.ShareTargetCompare ||
		(req.TargetKind == core.ShareTargetTask && req.Mode == "")

	if !explicit["ttl"] {
		if isReadonly {
			req.TTLSeconds = defaults.ReadonlyTTLSeconds
		} else {
			req.TTLSeconds = defaults.InteractiveTTLSeconds
		}
	}
	if !explicit["max-visits"] {
		if isReadonly {
			req.MaxVisits = defaults.ReadonlyMaxVisits
		} else {
			req.MaxVisits = defaults.InteractiveMaxVisits
		}
	}
	if !explicit["passcode"] && defaults.UsePasscode {
		req.AutoPasscode = true
	}
	if !explicit["label"] && req.SignoffLabel == "" && defaults.SignoffLabel != "" {
		req.SignoffLabel = defaults.SignoffLabel
	}
	if !explicit["onetime"] && !explicit["no-onetime"] && req.OneTimeLock == nil {
		v := defaults.OneTimeLock
		req.OneTimeLock = &v
	}
	if !explicit["delegate"] && defaults.DelegateDecision {
		req.DelegateDecision = true
	}
	if !explicit["show-results-before-vote"] && defaults.ShowResultsBeforeVote {
		req.ShowResultsBeforeVote = true
	}
	if !explicit["no-decision"] && req.IncludeDecision == nil {
		v := defaults.IncludeDecision
		req.IncludeDecision = &v
	}
}

func parseShareTTLSeconds(raw string) (int, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || s == "0" || s == "forever" || s == "none" {
		return 0, nil
	}
	if yearsStr, ok := strings.CutSuffix(s, "y"); ok {
		var years int
		if _, err := fmt.Sscanf(yearsStr, "%d", &years); err != nil || years < 0 {
			return 0, fmt.Errorf("invalid ttl %q", raw)
		}
		return years * 365 * 24 * 3600, nil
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
		return 0, fmt.Errorf("invalid ttl %q (examples: 1h, 24h, 7d, 30d, 1y, 0)", raw)
	}
	return int(d.Seconds()), nil
}

func printShareCreatedHuman(w ioWriter, resp *cliShareLinkResp, showQR bool) {
	if resp == nil || resp.ShareLink == nil {
		return
	}
	fmt.Fprintf(w, "share_id:   %s (%s)\n", resp.ID, resp.Mode)
	fmt.Fprintf(w, "direct_url: %s\n", resp.DirectURL)
	if resp.Passcode != "" {
		fmt.Fprintf(w, "base_url:   %s\n", resp.ShareURL)
		fmt.Fprintf(w, "passcode:   %s\n", resp.Passcode)
	}
	if showQR {
		qrTarget := strings.TrimSpace(resp.DirectURL)
		if qrTarget == "" {
			qrTarget = strings.TrimSpace(resp.ShareURL)
		}
		if qrTarget != "" {
			fmt.Fprintln(w)
			qrterminal.GenerateHalfBlock(qrTarget, qrterminal.L, w)
		}
	}
}

func runShareList(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("share list", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var (
		serverFlag string
		tokenFlag  string
		configFlag string
		kindFlag   string
		itemFlag   string
		jsonOut    bool
	)
	fs.StringVar(&serverFlag, "server", "", "服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&kindFlag, "kind", "", "按目标类型过滤（ask|artifact|compare|task）")
	fs.StringVar(&itemFlag, "item", "", "按目标 ID 过滤")
	fs.BoolVar(&jsonOut, "json", false, "以 JSON 输出")
	if err := fs.Parse(reorderFlagArgs(args, map[string]bool{
		shareFlagSrv: true, shareFlagTok: true, shareFlagCfg: true, flagNameKind: true, "item": true,
	})); err != nil {
		return err
	}
	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	list, err := client.listShareLinks(context.Background(), kindFlag, itemFlag)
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
		status := s.Status
		if status == "" {
			status = "active"
			if r := s.InactiveReason(time.Now().UTC()); r != "" {
				status = r
			}
		}
		uv := s.VisitCount
		if s.Analytics != nil {
			uv = s.Analytics.UV
		}
		fmt.Fprintf(ioSet.out, "%s  %-8s %-7s  %-10s  pv=%d uv=%d  target=%s  %s\n",
			s.ID, s.TargetKind, s.Mode, status, s.VisitCount, uv, s.TargetID, s.ShareURL)
	}
	return nil
}

func runShareRenew(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("share renew", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var (
		serverFlag string
		tokenFlag  string
		configFlag string
		ttlFlag    string
		maxVisits  int
		unlock     bool
		jsonOut    bool
	)
	fs.StringVar(&serverFlag, "server", "", "服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&ttlFlag, "ttl", "24h", "续期时长（如 24h / 7d / 0 表示永久）")
	fs.IntVar(&maxVisits, "max-visits", -1, "调整访问次数上限（0 表示不限，负数表示保持不变）")
	fs.BoolVar(&unlock, "unlock", false, "同时解除一次性锁定")
	fs.BoolVar(&jsonOut, "json", false, "以 JSON 输出")
	if err := fs.Parse(reorderFlagArgs(args, map[string]bool{
		shareFlagSrv: true, shareFlagTok: true, shareFlagCfg: true, "ttl": true, "max-visits": true,
	})); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("share renew requires <share-id>")
	}
	ttlSec, err := parseShareTTLSeconds(ttlFlag)
	if err != nil {
		return err
	}
	req := core.RenewShareLinkRequest{TTLSeconds: &ttlSec}
	if maxVisits >= 0 {
		req.MaxVisits = &maxVisits
	}
	if unlock {
		req.Unlock = &unlock
	}
	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	renewed, err := client.renewShareLink(context.Background(), fs.Arg(0), req)
	if err != nil {
		return err
	}
	if jsonOut {
		return writePrettyJSON(ioSet.out, renewed)
	}
	fmt.Fprintf(ioSet.out, "renewed %s (%s)  %s\n", renewed.ID, renewed.Status, renewed.ShareURL)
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
