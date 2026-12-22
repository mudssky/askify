package main

import (
	"flag"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mudssky/askify/internal/skills"
)

var skillValueFlags = map[string]bool{
	"scope":      true,
	"dir":        true,
	shareFlagSrv: true,
	shareFlagTok: true,
	shareFlagCfg: true,
}

func newSkillCmd(globals *cliGlobalFlags, ioSet cliIO) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "skill",
		Aliases: []string{"skills"},
		Short:   "离线管理内置官方 Agent Skills（list / install / update / uninstall）",
		GroupID: cobraGroupOps,
		RunE: func(c *cobra.Command, _ []string) error {
			return c.Help()
		},
	}
	cmd.AddCommand(
		newPassthroughCmd("list", "列出内置官方 Skill 清单及当前环境安装状态", "", globals, ioSet, runSkillList),
		newPassthroughCmd("install", "安装核心 Skill（默认）或按名称/--all 安装可选 Skill", "", globals, ioSet, runSkillInstall),
		newPassthroughCmd("update", "升级已安装的官方 Skill（自动跳过未安装的可选 Skill）", "", globals, ioSet, runSkillUpdate),
		newPassthroughCmd("uninstall", "卸载指定官方 Skill 并清理受管宿主软链", "", globals, ioSet, runSkillUninstall),
	)
	return cmd
}

func runSkillList(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("skill list", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var (
		scope   string
		dir     string
		asJSON  bool
		noLinks bool
	)
	bindIgnoredGlobalFlags(fs)
	fs.StringVar(&scope, "scope", string(skills.ScopeGlobal), "作用域（global|project）")
	fs.StringVar(&dir, "dir", "", "自定义 Skill 安装根目录（覆盖默认 .agents/skills）")
	fs.BoolVar(&noLinks, "no-links", false, "跳过探测宿主软链状态")
	fs.BoolVar(&asJSON, "json", false, "以 JSON 格式输出")
	if err := fs.Parse(reorderFlagArgs(args, skillValueFlags)); err != nil {
		return err
	}

	mgr, err := skills.NewManager(skills.Options{
		Scope:     skills.Scope(strings.TrimSpace(scope)),
		BaseDir:   dir,
		Version:   version,
		LinkHosts: !noLinks,
	})
	if err != nil {
		return err
	}
	items, err := mgr.List()
	if err != nil {
		return err
	}
	if asJSON {
		return writePrettyJSON(ioSet.out, map[string]any{
			"scope":    mgr.Scope(),
			"base_dir": mgr.BaseDir(),
			"skills":   items,
		})
	}

	fmt.Fprintf(ioSet.out, "Skills 目录 (%s): %s\n", mgr.Scope(), mgr.BaseDir())
	for _, st := range items {
		tierLabel := string(st.Tier)
		if st.Default {
			tierLabel += ",default"
		}
		fmt.Fprintf(ioSet.out, "  %-18s [%-12s] %-13s %s\n", st.Name, tierLabel, st.State, st.Summary)
		if len(st.Links) > 0 {
			fmt.Fprintf(ioSet.out, "    links: %s\n", strings.Join(st.Links, ", "))
		}
		if len(st.LocalChanges) > 0 {
			fmt.Fprintf(ioSet.out, "    local changes: %s\n", strings.Join(st.LocalChanges, ", "))
		}
	}
	return nil
}

func runSkillInstall(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("skill install", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var (
		scope      string
		dir        string
		installAll bool
		noLinks    bool
		force      bool
		asJSON     bool
	)
	bindIgnoredGlobalFlags(fs)
	fs.StringVar(&scope, "scope", string(skills.ScopeGlobal), "作用域（global|project）")
	fs.StringVar(&dir, "dir", "", "自定义 Skill 安装根目录（覆盖默认 .agents/skills）")
	fs.BoolVar(&installAll, "all", false, "安装全部内置官方 Skill（含 optional）")
	fs.BoolVar(&noLinks, "no-links", false, "仅落盘实体目录，不创建宿主软链（如 ~/.claude/skills）")
	fs.BoolVar(&force, "force", false, "强制覆盖本地已修改或未受管目录")
	fs.BoolVar(&asJSON, "json", false, "以 JSON 格式输出")
	if err := fs.Parse(reorderFlagArgs(args, skillValueFlags)); err != nil {
		return err
	}

	mgr, err := skills.NewManager(skills.Options{
		Scope:     skills.Scope(strings.TrimSpace(scope)),
		BaseDir:   dir,
		Version:   version,
		LinkHosts: !noLinks,
		Force:     force,
	})
	if err != nil {
		return err
	}
	results, err := mgr.Install(fs.Args(), installAll)
	if err != nil {
		return err
	}
	return renderSkillActionResults(ioSet, mgr, results, asJSON)
}

func runSkillUpdate(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("skill update", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var (
		scope   string
		dir     string
		noLinks bool
		force   bool
		asJSON  bool
	)
	bindIgnoredGlobalFlags(fs)
	fs.StringVar(&scope, "scope", string(skills.ScopeGlobal), "作用域（global|project）")
	fs.StringVar(&dir, "dir", "", "自定义 Skill 安装根目录（覆盖默认 .agents/skills）")
	fs.BoolVar(&noLinks, "no-links", false, "不维护宿主软链")
	fs.BoolVar(&force, "force", false, "强制覆盖本地已修改或未受管目录")
	fs.BoolVar(&asJSON, "json", false, "以 JSON 格式输出")
	if err := fs.Parse(reorderFlagArgs(args, skillValueFlags)); err != nil {
		return err
	}

	mgr, err := skills.NewManager(skills.Options{
		Scope:     skills.Scope(strings.TrimSpace(scope)),
		BaseDir:   dir,
		Version:   version,
		LinkHosts: !noLinks,
		Force:     force,
	})
	if err != nil {
		return err
	}
	results, err := mgr.Update(fs.Args())
	if err != nil {
		return err
	}
	if len(results) == 0 && !asJSON {
		fmt.Fprintln(ioSet.out, "当前没有已安装的官方 Skill 可升级；可运行 `askify skill install` 安装。")
		return nil
	}
	return renderSkillActionResults(ioSet, mgr, results, asJSON)
}

func runSkillUninstall(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("skill uninstall", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var (
		scope   string
		dir     string
		noLinks bool
		asJSON  bool
	)
	bindIgnoredGlobalFlags(fs)
	fs.StringVar(&scope, "scope", string(skills.ScopeGlobal), "作用域（global|project）")
	fs.StringVar(&dir, "dir", "", "自定义 Skill 安装根目录（覆盖默认 .agents/skills）")
	fs.BoolVar(&noLinks, "no-links", false, "跳过清理宿主软链")
	fs.BoolVar(&asJSON, "json", false, "以 JSON 格式输出")
	if err := fs.Parse(reorderFlagArgs(args, skillValueFlags)); err != nil {
		return err
	}

	mgr, err := skills.NewManager(skills.Options{
		Scope:     skills.Scope(strings.TrimSpace(scope)),
		BaseDir:   dir,
		Version:   version,
		LinkHosts: !noLinks,
	})
	if err != nil {
		return err
	}
	results, err := mgr.Uninstall(fs.Args())
	if err != nil {
		return err
	}
	return renderSkillActionResults(ioSet, mgr, results, asJSON)
}

// bindIgnoredGlobalFlags 接收 Cobra 注入的根级 --server/--token/--config 标志，
// 避免用户在 `askify --server ... skill list` 写法下因未知标志报错。
func bindIgnoredGlobalFlags(fs *flag.FlagSet) {
	var ignoredServer, ignoredToken, ignoredConfig string
	fs.StringVar(&ignoredServer, shareFlagSrv, "", "")
	fs.StringVar(&ignoredToken, shareFlagTok, "", "")
	fs.StringVar(&ignoredConfig, shareFlagCfg, "", "")
}

func renderSkillActionResults(ioSet cliIO, mgr *skills.Manager, results []skills.ActionResult, asJSON bool) error {
	if asJSON {
		return writePrettyJSON(ioSet.out, map[string]any{
			"scope":    mgr.Scope(),
			"base_dir": mgr.BaseDir(),
			"results":  results,
		})
	}
	for _, r := range results {
		if r.Skipped {
			fmt.Fprintf(ioSet.out, "skip %-18s (%s)\n", r.Name, r.Reason)
			continue
		}
		fmt.Fprintf(ioSet.out, "%-11s %-18s -> %s\n", r.Action, r.Name, r.Path)
		for _, link := range r.Links {
			fmt.Fprintf(ioSet.out, "  link: %s\n", link)
		}
	}
	return nil
}
