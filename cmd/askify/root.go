package main

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

const (
	cobraGroupReview   = "review"
	cobraGroupPlanning = "planning"
	cobraGroupOps      = "ops"
	cmdUseDoc          = "doc"
)

type cliGlobalFlags struct {
	server  string
	token   string
	config  string
	profile string
}

// newRootCmd 构建基于 spf13/cobra 的完整 askify CLI 命令树：
// - 根命令统一声明 --server / --token / --config PersistentFlags；
// - 自动提供一致的 --help 分组文档与 `askify completion bash|zsh|fish|powershell` 补全脚本；
// - 完整挂载全部顶层与嵌套子命令，为后续 CLI 遥测埋点提供统一执行入口。
func newRootCmd(ioSet cliIO) *cobra.Command {
	globals := &cliGlobalFlags{}

	root := &cobra.Command{
		Use:           "askify",
		Short:         "面向多 AI Agent 协作的独立审阅台、集中 Ask 与通知中枢",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	root.SetIn(ioSet.in)
	root.SetOut(ioSet.out)
	root.SetErr(ioSet.err)
	root.SetVersionTemplate("askify {{.Version}}\n")

	root.PersistentFlags().StringVar(&globals.server, "server", "", "服务端地址（默认读取配置或 http://127.0.0.1:4173）")
	root.PersistentFlags().StringVar(&globals.token, "token", "", "服务端访问 Token")
	root.PersistentFlags().StringVar(&globals.config, "config", "", "配置文件路径")
	root.PersistentFlags().StringVar(&globals.profile, flagNameProfile, "", "指定命名实例档案（键名或别名，如 work / 公司；不传则走默认配置）")
	root.Flags().BoolP("version", "v", false, "打印版本号")

	root.AddGroup(
		&cobra.Group{ID: cobraGroupReview, Title: "审阅、提问与通知:"},
		&cobra.Group{ID: cobraGroupPlanning, Title: "工作区、路线图与任务:"},
		&cobra.Group{ID: cobraGroupOps, Title: "服务、接入与运维:"},
	)

	// 兼容 `askify version` 子命令
	versionCmd := &cobra.Command{
		Use:     "version",
		Short:   "打印当前 askify 版本号",
		GroupID: cobraGroupOps,
		Run: func(cmd *cobra.Command, _ []string) {
			fmt.Fprintf(cmd.OutOrStdout(), "askify %s\n", version)
		},
	}
	root.AddCommand(versionCmd)

	// --- 审阅、提问与通知 ---
	root.AddCommand(
		newPassthroughCmd("ask", "发起提问拍板或结构化连问（支持阻塞等待回执）", cobraGroupReview, globals, ioSet, runAsk),
		newPassthroughCmd("push", "推送单产物或 2..N 方案对比进入审阅台", cobraGroupReview, globals, ioSet, runPush),
		newPassthroughCmd("notify", "发送单向非阻塞提醒到通知中心（不占待审队列）", cobraGroupReview, globals, ioSet, runNotify),
		newPassthroughCmd("list", "查询待处理（pending）或历史审阅条目", cobraGroupReview, globals, ioSet, runList),
		newPassthroughCmd("wait", "分段长轮询等待一个或多个条目的人类回执", cobraGroupReview, globals, ioSet, runWait),
		newPassthroughCmd("collect", "免 ID 批量拉取本会话/批次已完成但未消费的回执", cobraGroupReview, globals, ioSet, runCollect),
		newPassthroughCmd("feedback", "查询单个条目的最新反馈回执", cobraGroupReview, globals, ioSet, runFeedback),
		newPassthroughCmd("reply", "由脚本或主 Agent 提交代答回执或升级转人工", cobraGroupReview, globals, ioSet, runReply),
		newArtifactCmd(globals, ioSet),
		newShareCmd(globals, ioSet),
	)

	// --- 工作区、路线图与任务 ---
	root.AddCommand(
		newWorkspaceCmd(globals, ioSet),
		newRoadmapCmd(globals, ioSet),
		newMilestoneCmd(globals, ioSet),
		newTaskCmd(globals, ioSet),
		newTaskSourceCmd(globals, ioSet),
	)

	// --- 服务、接入与运维 ---
	root.AddCommand(
		newPassthroughCmd("serve", "启动 Askify HTTP/SSE/MCP 控制面服务端", cobraGroupOps, globals, ioSet, runServe),
		newPassthroughCmd("mode", "查看或切换全局/项目路由模式与队列调度策略", cobraGroupOps, globals, ioSet, runMode),
		newPassthroughCmd("mcp", "启动 Stdio ↔ Streamable HTTP MCP 桥接器", cobraGroupOps, globals, ioSet, runMCP),
		newPassthroughCmd("guide", "输出面向 AI Agent 的极简用法速查卡或提示词片段", cobraGroupOps, globals, ioSet, runGuide),
		newPassthroughCmd("open", "在浏览器打开工作台或指定审阅条目链接（SSH/无头环境自动输出直达链接）", cobraGroupReview, globals, ioSet, runOpen),
		newProfileCmd(globals, ioSet),
		newSkillCmd(globals, ioSet),
		newStorageCmd(globals, ioSet),
		newDBCmd(globals, ioSet),
		newUpdateCmd(globals, ioSet),
		newPassthroughCmd("healthcheck", "探测已配置服务端（--url / --server / --profile / 配置文件）或容器本机健康状态", cobraGroupOps, globals, ioSet, runHealthcheck),
	)

	return root
}

func injectGlobalFlags(globals *cliGlobalFlags, args []string) []string {
	if globals == nil {
		return args
	}
	var prefix []string
	if strings.TrimSpace(globals.server) != "" {
		prefix = append(prefix, "--server", globals.server)
	}
	if strings.TrimSpace(globals.token) != "" {
		prefix = append(prefix, "--token", globals.token)
	}
	if strings.TrimSpace(globals.config) != "" {
		prefix = append(prefix, "--config", globals.config)
	}
	if len(prefix) == 0 {
		return args
	}
	out := make([]string, 0, len(prefix)+len(args))
	out = append(out, prefix...)
	out = append(out, args...)
	return out
}

func isHelpOnlyArgs(args []string) bool {
	return len(args) == 1 && (args[0] == "-h" || args[0] == shareFlagHelp)
}

func newPassthroughCmd(
	use, short, groupID string,
	globals *cliGlobalFlags,
	ioSet cliIO,
	fn func([]string, cliIO) error,
) *cobra.Command {
	return &cobra.Command{
		Use:                use,
		Short:              short,
		GroupID:            groupID,
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if isHelpOnlyArgs(args) {
				return fn(args, ioSet)
			}
			resolved, err := resolvePassthroughArgs(cmd.CommandPath(), globals, args)
			if err != nil {
				return err
			}
			return fn(resolved, ioSet)
		},
	}
}

func newArtifactCmd(globals *cliGlobalFlags, ioSet cliIO) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "artifact",
		Aliases: []string{"artifacts"},
		Short:   "管理统一产物中心（直推、检索、下载、跨实例复制与删除）",
		GroupID: cobraGroupReview,
		RunE: func(c *cobra.Command, _ []string) error {
			return c.Help()
		},
	}
	updateCmd := newPassthroughCmd("update", "原地重推更新已有产物的内容（保留 ID、归类与已有 /s/{code} 分享链接）", "", globals, ioSet, runArtifactUpdate)
	updateCmd.Aliases = []string{"replace", "repush"}
	downloadCmd := newPassthroughCmd("download", "导出下载产物到本地（目录原型默认安全解压，可加 --archive 保留压缩包）", "", globals, ioSet, runArtifactDownload)
	downloadCmd.Aliases = []string{"pull"}
	copyCmd := newPassthroughCmd("copy", "将指定产物跨实例定向复制到目标档案（支持 --to <profile|url> 与 --share readonly）", "", globals, ioSet, runArtifactCopy)
	copyCmd.Aliases = []string{"cp"}
	cmd.AddCommand(
		newPassthroughCmd("push", "直推独立产物（文件/目录/URL/Markdown）至产物库", "", globals, ioSet, runArtifactPush),
		updateCmd,
		newPassthroughCmd("list", "按类型/项目/标签/关键词检索产物库", "", globals, ioSet, runArtifactList),
		downloadCmd,
		copyCmd,
		newPassthroughCmd("delete", "删除指定独立产物", "", globals, ioSet, runArtifactDelete),
	)
	return cmd
}

func newShareCmd(globals *cliGlobalFlags, ioSet cliIO) *cobra.Command {
	cmd := &cobra.Command{
		Use:                "share",
		Short:              "管理 Ask 投票分享与全形态只读分享链接",
		GroupID:            cobraGroupReview,
		DisableFlagParsing: true,
		RunE: func(c *cobra.Command, args []string) error {
			if len(args) == 0 || isHelpOnlyArgs(args) {
				return c.Help()
			}
			resolved, err := resolvePassthroughArgs(c.CommandPath(), globals, args)
			if err != nil {
				return err
			}
			return runShare(resolved, ioSet)
		},
	}
	cmd.AddCommand(
		newPassthroughCmd("create", "创建可分享投票或只读分享链接", "", globals, ioSet, runShareCreate),
		newPassthroughCmd("list", "列出已创建的分享链接与访问统计", "", globals, ioSet, runShareList),
		newPassthroughCmd("renew", "续期指定分享链接的有效期或配额", "", globals, ioSet, runShareRenew),
		newPassthroughCmd("votes", "查看指定分享链接的投票明细", "", globals, ioSet, runShareVotes),
		newPassthroughCmd("revoke", "吊销指定分享链接", "", globals, ioSet, runShareRevoke),
	)
	return cmd
}

func newStorageCmd(globals *cliGlobalFlags, ioSet cliIO) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "storage",
		Short:   "检查本地或 S3/RustFS 对象存储配置",
		GroupID: cobraGroupOps,
		RunE: func(c *cobra.Command, _ []string) error {
			return c.Help()
		},
	}
	cmd.AddCommand(
		newPassthroughCmd("check", "一键探活本地存储或 S3/RustFS 预签名直传", "", globals, ioSet, runStorageCheck),
	)
	return cmd
}

func newDBCmd(globals *cliGlobalFlags, ioSet cliIO) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "db",
		Short:   "数据库运维与跨引擎迁移工具（SQLite → PostgreSQL）",
		GroupID: cobraGroupOps,
		RunE: func(c *cobra.Command, _ []string) error {
			return c.Help()
		},
	}
	cmd.AddCommand(
		newPassthroughCmd("migrate-to-postgres", "将本地 SQLite（askify.db + workspaces.db）原子迁移至 PostgreSQL", "", globals, ioSet, runDBMigrateToPostgres),
	)
	return cmd
}

func newWorkspaceCmd(globals *cliGlobalFlags, ioSet cliIO) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "workspace",
		Short:   "管理内置工作区或按哈希增量同步本地 FernFlow/Trellis 工作区",
		GroupID: cobraGroupPlanning,
		RunE: func(c *cobra.Command, _ []string) error {
			return c.Help()
		},
	}
	cmd.AddCommand(
		newPassthroughCmd("create", "创建内置可写工作区", "", globals, ioSet, runWorkspaceCreate),
		newPassthroughCmd("list", "列出工作区摘要", "", globals, ioSet, runWorkspaceList),
		newPassthroughCmd("update", "更新内置工作区信息", "", globals, ioSet, runWorkspaceUpdate),
		newPassthroughCmd("delete", "删除内置工作区", "", globals, ioSet, runWorkspaceDelete),
		newPassthroughCmd("sync", "按哈希增量同步本地工作区到中心服务端", "", globals, ioSet, runWorkspaceSync),
		newPassthroughCmd("hook-snippet", "输出 Agent / Git 非阻塞自动同步 Hook 模板", "", globals, ioSet, runWorkspaceHookSnippet),
	)
	return cmd
}

func newRoadmapCmd(globals *cliGlobalFlags, ioSet cliIO) *cobra.Command {
	cmd := &cobra.Command{
		Use:     flagNameRoadmap,
		Aliases: []string{"roadmaps"},
		Short:   "管理内置路线图",
		GroupID: cobraGroupPlanning,
		RunE: func(c *cobra.Command, _ []string) error {
			return c.Help()
		},
	}
	cmd.AddCommand(
		newPassthroughCmd("create", "创建内置路线图", "", globals, ioSet, runRoadmapCreate),
		newPassthroughCmd("list", "列出路线图", "", globals, ioSet, runRoadmapList),
		newPassthroughCmd("get", "查看路线图详情", "", globals, ioSet, runRoadmapGet),
		newPassthroughCmd("update", "更新路线图", "", globals, ioSet, runRoadmapUpdate),
		newPassthroughCmd("delete", "删除路线图", "", globals, ioSet, runRoadmapDelete),
	)
	return cmd
}

func newMilestoneCmd(globals *cliGlobalFlags, ioSet cliIO) *cobra.Command {
	cmd := &cobra.Command{
		Use:     flagNameMilestone,
		Aliases: []string{"milestones"},
		Short:   "管理内置路线图里程碑",
		GroupID: cobraGroupPlanning,
		RunE: func(c *cobra.Command, _ []string) error {
			return c.Help()
		},
	}
	cmd.AddCommand(
		newPassthroughCmd("create", "创建里程碑", "", globals, ioSet, runMilestoneCreate),
		newPassthroughCmd("update", "更新里程碑", "", globals, ioSet, runMilestoneUpdate),
		newPassthroughCmd("delete", "删除里程碑", "", globals, ioSet, runMilestoneDelete),
	)
	return cmd
}

func newTaskCmd(globals *cliGlobalFlags, ioSet cliIO) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "task",
		Aliases: []string{"tasks"},
		Short:   "管理内置任务与任务文档",
		GroupID: cobraGroupPlanning,
		RunE: func(c *cobra.Command, _ []string) error {
			return c.Help()
		},
	}
	docCmd := &cobra.Command{
		Use:   cmdUseDoc,
		Short: "管理任务关联的多篇 Markdown 文档",
		RunE: func(c *cobra.Command, _ []string) error {
			return c.Help()
		},
	}
	docCmd.AddCommand(
		newPassthroughCmd("list", "列出任务文档", "", globals, ioSet, runTaskDocList),
		newPassthroughCmd("get", "读取任务文档正文", "", globals, ioSet, runTaskDocGet),
		newPassthroughCmd("set", "创建或覆盖任务文档", "", globals, ioSet, runTaskDocSet),
		newPassthroughCmd("delete", "删除任务文档", "", globals, ioSet, runTaskDocDelete),
	)
	cmd.AddCommand(
		newPassthroughCmd("create", "创建内置任务", "", globals, ioSet, runTaskCreate),
		newPassthroughCmd("list", "列出任务", "", globals, ioSet, runTaskList),
		newPassthroughCmd("get", "查看任务详情及关联文档", "", globals, ioSet, runTaskGet),
		newPassthroughCmd("update", "更新任务状态、优先级或里程碑绑定", "", globals, ioSet, runTaskUpdate),
		newPassthroughCmd("archive", "归档或恢复任务", "", globals, ioSet, runTaskArchive),
		newPassthroughCmd("delete", "删除任务", "", globals, ioSet, runTaskDelete),
		docCmd,
	)
	return cmd
}

func newTaskSourceCmd(globals *cliGlobalFlags, ioSet cliIO) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "task-source",
		Aliases: []string{"tasksource"},
		Short:   "管理与同步外部只读任务源（GitLab / GitHub / Gitea）",
		GroupID: cobraGroupPlanning,
		RunE: func(c *cobra.Command, _ []string) error {
			return c.Help()
		},
	}
	cmd.AddCommand(
		newPassthroughCmd("list", "列出已配置的外部任务源", "", globals, ioSet, runTaskSourceList),
		newPassthroughCmd("test", "测试外部任务源连通性与鉴权", "", globals, ioSet, runTaskSourceTest),
		newPassthroughCmd("sync", "执行外部任务源增量/全量同步", "", globals, ioSet, runTaskSourceSync),
		newPassthroughCmd("watch", "常驻轮询外部任务源并推送变更", "", globals, ioSet, runTaskSourceWatch),
	)
	return cmd
}
