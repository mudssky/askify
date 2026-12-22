package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mudssky/askify/internal/core"
)

const (
	flagNameProfile          = "profile"
	flagNameLabel            = "label"
	jsonKeyProfileName       = "name"
	profileClearAuthSentinel = "\x00askify-clear-auth"
)

var profileValueFlags = map[string]bool{
	shareFlagSrv:  true,
	shareFlagTok:  true,
	shareFlagCfg:  true,
	flagNameLabel: true,
}

func newProfileCmd(globals *cliGlobalFlags, ioSet cliIO) *cobra.Command {
	cmd := &cobra.Command{
		Use:     flagNameProfile,
		Aliases: []string{"profiles"},
		Short:   "管理命名服务端实例档案（list / add / use / remove），与桌面端共享配置",
		GroupID: cobraGroupOps,
		RunE: func(c *cobra.Command, _ []string) error {
			return c.Help()
		},
	}
	cmd.AddCommand(
		newPassthroughCmd("list", "列出全部已保存的实例档案及当前激活状态（Token 脱敏）", "", globals, ioSet, runProfileList),
		newPassthroughCmd("add", "新增或更新命名实例档案（如 work / 公司）", "", globals, ioSet, runProfileAdd),
		newPassthroughCmd("use", "切换全局默认激活的实例档案（支持键名或显示别名）", "", globals, ioSet, runProfileUse),
		newPassthroughCmd("remove", "删除指定命名实例档案", "", globals, ioSet, runProfileRemove),
	)
	return cmd
}

type profileListItem struct {
	Name     string `json:"name"`
	Label    string `json:"label,omitempty"`
	Server   string `json:"server"`
	HasToken bool   `json:"has_token"`
	Active   bool   `json:"active"`
}

func runProfileList(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("profile list", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var (
		configFlag string
		asJSON     bool
	)
	bindIgnoredProfileGlobalFlags(fs, &configFlag)
	fs.BoolVar(&asJSON, "json", false, "以 JSON 格式输出")
	if err := fs.Parse(reorderFlagArgs(args, profileValueFlags)); err != nil {
		return err
	}

	cfgPath := resolveConfigPath(configFlag)
	cfg, err := core.LoadConfig(cfgPath)
	if err != nil {
		return err
	}

	keys := cfg.SortedProfileKeys()
	items := make([]profileListItem, 0, len(keys))
	for _, k := range keys {
		p := cfg.Profiles[k]
		items = append(items, profileListItem{
			Name:     k,
			Label:    p.Label,
			Server:   p.Server,
			HasToken: strings.TrimSpace(p.Token) != "",
			Active:   strings.EqualFold(cfg.ActiveProfile, k),
		})
	}

	if asJSON {
		return writePrettyJSON(ioSet.out, map[string]any{
			"config_path":    cfgPath,
			"active_profile": cfg.ActiveProfile,
			shareFlagSrv:     cfg.Server,
			"has_token":      strings.TrimSpace(cfg.Token) != "",
			"profiles":       items,
		})
	}

	if len(items) == 0 {
		fmt.Fprintf(ioSet.out, "配置文件 %s 尚未保存命名实例档案。\n", cfgPath)
		if cfg.Server != "" {
			fmt.Fprintf(ioSet.out, "当前默认服务端: %s\n", cfg.Server)
		}
		fmt.Fprintln(ioSet.out, "提示: 运行 `askify profile add work --server http://... --token ... --label 公司` 新增档案。")
		return nil
	}

	fmt.Fprintf(ioSet.out, "实例档案 (%s):\n", cfgPath)
	for _, it := range items {
		mark := " "
		if it.Active {
			mark = "*"
		}
		labelText := ""
		if it.Label != "" {
			labelText = fmt.Sprintf(" [%s]", it.Label)
		}
		tokenTag := "no-token"
		if it.HasToken {
			tokenTag = "token-saved"
		}
		fmt.Fprintf(ioSet.out, " %s %-14s%-12s %s (%s)\n", mark, it.Name, labelText, it.Server, tokenTag)
	}
	return nil
}

func runProfileAdd(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("profile add", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var (
		configFlag string
		serverFlag string
		tokenFlag  string
		labelFlag  string
		useFlag    bool
		asJSON     bool
	)
	fs.StringVar(&configFlag, shareFlagCfg, "", "配置文件路径（默认 ~/.config/askify/config.json）")
	fs.StringVar(&serverFlag, shareFlagSrv, "", "实例服务端地址（必填，如 http://askify.corp.internal）")
	fs.StringVar(&tokenFlag, shareFlagTok, "", "访问 Token（可选；编辑同地址档案留空时沿用原 Token）")
	fs.StringVar(&labelFlag, flagNameLabel, "", "可选显示别名（如 家里 / 公司，支持 --profile 直接匹配）")
	fs.BoolVar(&useFlag, "use", false, "保存后立即设为全局默认激活档案")
	fs.BoolVar(&asJSON, "json", false, "以 JSON 格式输出")
	if err := fs.Parse(reorderFlagArgs(args, profileValueFlags)); err != nil {
		return err
	}

	if fs.NArg() < 1 {
		return errors.New("用法: askify profile add <name> --server <url> [--token <tok>] [--label <别名>] [--use]")
	}
	name := fs.Arg(0)

	cfgPath := resolveConfigPath(configFlag)
	cfg, err := core.LoadConfig(cfgPath)
	if err != nil {
		return err
	}
	canonicalKey, err := cfg.UpsertProfile(name, labelFlag, serverFlag, tokenFlag, useFlag)
	if err != nil {
		return err
	}
	if err := core.SaveConfig(cfgPath, cfg); err != nil {
		return err
	}
	prof := cfg.Profiles[canonicalKey]
	if asJSON {
		return writePrettyJSON(ioSet.out, map[string]any{
			"config_path":      cfgPath,
			jsonKeyProfileName: canonicalKey,
			flagNameLabel:      prof.Label,
			shareFlagSrv:       prof.Server,
			"has_token":        strings.TrimSpace(prof.Token) != "",
			"active":           strings.EqualFold(cfg.ActiveProfile, canonicalKey),
			"active_profile":   cfg.ActiveProfile,
		})
	}
	fmt.Fprintf(ioSet.out, "已保存实例档案 %s -> %s", canonicalKey, prof.Server)
	if prof.Label != "" {
		fmt.Fprintf(ioSet.out, " [%s]", prof.Label)
	}
	if strings.EqualFold(cfg.ActiveProfile, canonicalKey) {
		fmt.Fprint(ioSet.out, " (当前默认)")
	}
	fmt.Fprintln(ioSet.out)
	return nil
}

func runProfileUse(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("profile use", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var (
		configFlag string
		asJSON     bool
	)
	bindIgnoredProfileGlobalFlags(fs, &configFlag)
	fs.BoolVar(&asJSON, "json", false, "以 JSON 格式输出")
	if err := fs.Parse(reorderFlagArgs(args, profileValueFlags)); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return errors.New("用法: askify profile use <name|label>")
	}
	cfgPath := resolveConfigPath(configFlag)
	cfg, err := core.LoadConfig(cfgPath)
	if err != nil {
		return err
	}
	key, prof, err := cfg.UseProfile(fs.Arg(0))
	if err != nil {
		return err
	}
	if err := core.SaveConfig(cfgPath, cfg); err != nil {
		return err
	}
	if asJSON {
		return writePrettyJSON(ioSet.out, map[string]any{
			"config_path":    cfgPath,
			"active_profile": key,
			flagNameLabel:    prof.Label,
			shareFlagSrv:     prof.Server,
			"has_token":      strings.TrimSpace(prof.Token) != "",
		})
	}
	fmt.Fprintf(ioSet.out, "已切换默认实例档案 -> %s (%s)\n", key, prof.Server)
	return nil
}

func runProfileRemove(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("profile remove", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var (
		configFlag string
		asJSON     bool
	)
	bindIgnoredProfileGlobalFlags(fs, &configFlag)
	fs.BoolVar(&asJSON, "json", false, "以 JSON 格式输出")
	if err := fs.Parse(reorderFlagArgs(args, profileValueFlags)); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return errors.New("用法: askify profile remove <name|label>")
	}
	cfgPath := resolveConfigPath(configFlag)
	cfg, err := core.LoadConfig(cfgPath)
	if err != nil {
		return err
	}
	removedKey, err := cfg.DeleteProfile(fs.Arg(0))
	if err != nil {
		return err
	}
	if err := core.SaveConfig(cfgPath, cfg); err != nil {
		return err
	}
	if asJSON {
		return writePrettyJSON(ioSet.out, map[string]any{
			"config_path":    cfgPath,
			"removed":        removedKey,
			"active_profile": cfg.ActiveProfile,
		})
	}
	fmt.Fprintf(ioSet.out, "已删除实例档案 %s\n", removedKey)
	return nil
}

func bindIgnoredProfileGlobalFlags(fs *flag.FlagSet, configFlag *string) {
	var ignoredServer, ignoredToken string
	fs.StringVar(&ignoredServer, shareFlagSrv, "", "")
	fs.StringVar(&ignoredToken, shareFlagTok, "", "")
	fs.StringVar(configFlag, shareFlagCfg, "", "配置文件路径（默认 ~/.config/askify/config.json）")
}

// extractProfileFlag 从子命令参数中提取并剥离 --profile（支持 --profile work 与 --profile=work），
// 使现有 35+ 子命令的 flag.FlagSet 无需逐一声明 --profile。
func extractProfileFlag(args []string) (string, []string, error) {
	var profileVal string
	cleaned := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			cleaned = append(cleaned, args[i:]...)
			break
		}
		if arg == "--profile" || arg == "-profile" {
			if i+1 >= len(args) {
				return "", nil, errors.New("flag needs an argument: --profile")
			}
			profileVal = strings.TrimSpace(args[i+1])
			i++
			continue
		}
		if v, ok := strings.CutPrefix(arg, "--profile="); ok {
			profileVal = strings.TrimSpace(v)
			continue
		}
		if v, ok := strings.CutPrefix(arg, "-profile="); ok {
			profileVal = strings.TrimSpace(v)
			continue
		}
		cleaned = append(cleaned, arg)
	}
	return profileVal, cleaned, nil
}

func peekClientConnectionFlags(args []string) (serverVal, tokenVal, configVal string) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		next := func() string {
			if i+1 < len(args) {
				i++
				return strings.TrimSpace(args[i])
			}
			return ""
		}
		switch {
		case arg == "--server" || arg == "-server":
			serverVal = next()
		case strings.HasPrefix(arg, "--server="):
			serverVal = strings.TrimSpace(strings.TrimPrefix(arg, "--server="))
		case arg == "--token" || arg == "-token":
			tokenVal = next()
		case strings.HasPrefix(arg, "--token="):
			tokenVal = strings.TrimSpace(strings.TrimPrefix(arg, "--token="))
		case arg == "--config" || arg == "-config":
			configVal = next()
		case strings.HasPrefix(arg, "--config="):
			configVal = strings.TrimSpace(strings.TrimPrefix(arg, "--config="))
		}
	}
	return serverVal, tokenVal, configVal
}

func shouldSkipProfileResolution(cmdPath string) bool {
	fields := strings.Fields(strings.TrimSpace(cmdPath))
	if len(fields) < 2 {
		return false
	}
	switch fields[1] {
	case "serve", "guide", flagNameProfile, "skill":
		return true
	default:
		return false
	}
}

// resolvePassthroughArgs 合并根级全局标志并按需解析 --profile，将命中的档案地址与 Token 注入子命令参数。
// 对于不连远端服务的本地子命令（serve / guide / skill / profile），跳过档案解析。
func resolvePassthroughArgs(cmdPath string, globals *cliGlobalFlags, args []string) ([]string, error) {
	argProfile, strippedArgs, err := extractProfileFlag(args)
	if err != nil {
		return nil, err
	}
	merged := injectGlobalFlags(globals, strippedArgs)
	if shouldSkipProfileResolution(cmdPath) {
		return merged, nil
	}

	profileQuery := ""
	if globals != nil {
		profileQuery = strings.TrimSpace(globals.profile)
	}
	if argProfile != "" {
		profileQuery = argProfile
	}

	explicitServer, explicitToken, explicitConfig := peekClientConnectionFlags(merged)
	wd, _ := os.Getwd()
	projCfg := ""
	if wd != "" {
		projCfg = core.FindProjectConfigPath(wd)
	}

	if profileQuery == "" {
		// 即使未传 --profile，若环境变量 ASKIFY_PROFILE 或项目 .askify.json 写了不存在的档案名，也尽早明确报错。
		if _, loadErr := core.LoadLayeredConfig(resolveConfigPath(explicitConfig), projCfg, os.Getenv); errors.Is(loadErr, core.ErrProfileNotFound) {
			return nil, loadErr
		}
		return merged, nil
	}

	cfg, err := core.LoadConfig(resolveConfigPath(explicitConfig))
	if err != nil {
		return nil, err
	}
	if projCfg != "" {
		if projLoaded, projErr := core.LoadConfig(projCfg); projErr == nil && len(projLoaded.Profiles) > 0 {
			for k, v := range projLoaded.Profiles {
				if cfg.Profiles == nil {
					cfg.Profiles = map[string]core.ServerProfile{}
				}
				cfg.Profiles[k] = v
			}
		}
	}

	_, prof, ok := cfg.ResolveProfile(profileQuery)
	if !ok {
		return nil, cfg.UnknownProfileError(profileQuery)
	}

	var prefix []string
	if explicitServer == "" && prof.Server != "" {
		prefix = append(prefix, "--server", prof.Server)
	}
	if explicitToken == "" {
		if strings.TrimSpace(prof.Token) != "" {
			prefix = append(prefix, "--token", strings.TrimSpace(prof.Token))
		} else {
			prefix = append(prefix, "--token", profileClearAuthSentinel)
		}
	}
	if len(prefix) == 0 {
		return merged, nil
	}
	out := make([]string, 0, len(prefix)+len(merged))
	out = append(out, prefix...)
	out = append(out, merged...)
	return out, nil
}
