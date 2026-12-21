package main

import (
	"fmt"
	"strings"
)

// agentPromptSnippet 是放入 AGENTS.md / CLAUDE.md 的 2 行极简常驻提示词真源。
// 与 Web 设置页文案保持一致，平时不注入具体参数手册，调用时按需走 `abench guide`。
const agentPromptSnippet = `需要向用户提问拍板、结构化连问或展示截图/HTML 原型/Markdown/异构产物验收时，统一用 ` + "`abench ask`" + `（不确定参数先跑 ` + "`abench guide ask`" + `）。
发 ask 前在聊天窗口先写 1–2 行零废话核心摘要；需回复项必须阻塞等待或 ` + "`--no-wait`" + ` 后挂后台 ` + "`abench wait`" + `（可配 ` + "`--auto-timeout 3m`" + ` 无人回自动放行）。`

const guideOverview = `agent-bench (abench) Agent 极简操作卡（统一以 abench ask 为主力入口）

高频用法（默认自动上传本地图片/HTML/Markdown/视频/3D 模型，自动附带会话上下文）：
1. 简单单题快问（1 行搞定，25s 分段长轮询自动穿透反代超时）：
   abench ask "<问题>" -o "a:方案 A（推荐）" -o "b:方案 B" --auto-timeout 3m
2. 连问（1–4 题一卡）/ 逐题 Note / 异构富媒体预览 / 改前改后对比（推荐 heredoc JSON，零 Shell 转义）：
   abench ask --json - <<'EOF'
   {"title":"登录改版确认","timeout_seconds":180,"on_timeout":"auto_recommended","questions":[
     {"id":"auth","header":"认证","question":"后台采用哪种认证？","options":[{"key":"jwt","label":"JWT（推荐）","recommended":true},{"key":"session","label":"Session"}]},
     {"id":"ui","header":"视觉","question":"界面采用哪一版？","options":[{"key":"a","label":"卡片版","preview":{"file":"./a.png"}},{"key":"b","label":"分栏原型","preview":{"file":"./dist-b"}}]}
   ]}
   EOF
3. 改前/改后图或混合文件快速验收（省略选项时自动生成「验收通过 / 打回修改」）：
   abench ask "首页导航栏修复验收" --before ./old.png --after ./new.png
   abench ask "多产物综合验收" --file ./summary.md --file ./preview.png --file ./dist-html
4. 异步并行 & 免输 ID 回收：
   发问加 --no-wait（可配 --auto-timeout 3m），立刻把 abench wait 挂进后台任务，主线程先做别的活；
   或用 abench collect 非阻塞一次性拉取本会话未消费回执。
   （单向提醒 abench notify 与旧版 abench push 均保留兼容，按需使用）

回执 JSON 关键字段：
- decision: answered | approved | changes_requested | discuss（回到对话聊聊，暂停动工！）| timeout_auto（超时按推荐项自动放行）| dismissed
- answers: 多题结构化回执 { "<q_id>": { "selected": [...], "note": "..." } }
- selected_options / comment / winner: 兼容单题与比选回执

按主题细查：abench guide ask | push | artifact | notify | wait | snippet`

const guideAsk = `abench ask — 统一提问、连问与异构富媒体验收入口（支持 CLI 快捷模式与 JSON 模式）

1. 简单单题（1 行快捷 CLI）：
  abench ask "选用哪种方案？" -o "a:方案 A（推荐）|说明" -o "b:方案 B" --auto-timeout 3m
  abench ask "需要启用哪些模块？" -o "auth:鉴权" -o "s3:对象存储" --multi
  abench ask "确认执行破坏性清理？" -o "yes:确认" -o "no:取消" --require-human
  abench ask "首页视觉修复验收" --before ./before.png --after ./after.png
  abench ask "混合产物验收" --file ./report.md --file ./shot.png --file ./dist-preview

2. 连问 / 选项预览 / 异构多格式混排（统一 JSON，与 MCP agent_bench_ask 100% 同构）：
  abench ask --json - <<'EOF'
  {
    "title": "登录与原型确认",
    "timeout_seconds": 180,
    "on_timeout": "auto_recommended",
    "questions": [
      {
        "id": "auth",
        "header": "认证方式",
        "question": "后台 API 优先采用哪种认证方案？",
        "options": [
          { "key": "jwt", "label": "JWT + Refresh Cookie", "desc": "无状态扩展友好", "recommended": true },
          { "key": "session", "label": "服务端 Session", "desc": "踢人下线即时生效" }
        ]
      },
      {
        "id": "ui",
        "header": "登录页原型",
        "question": "视觉布局采用哪一版？",
        "options": [
          { "key": "a", "label": "居中卡片版", "preview": { "file": "./login-a.png" } },
          { "key": "b", "label": "分栏可交互原型", "preview": { "file": "./dist-login-b" } }
        ]
      }
    ]
  }
  EOF

3. 常用开关：
  --json <PATH|->          从 JSON 文件或标准输入读取（CLI 自动上传其中所有本地 file 路径）
  --auto-timeout 3m        无人交互达到 3 分钟时由服务端按推荐项自动放行（用户一碰即暂停，绝不抢答）
  --on-timeout <策略>      auto_recommended（默认）| auto_first | wait
  --no-wait                仅入队不阻塞，配合后台 abench wait 实现主线程并行干活
  --require-human          安全逃生舱：强制真人确认，硬性禁止 auto 模式与超时自动放行
  --serve-assets           超大 3D/视频免上传：CLI 进程内起临时 Range HTTP 服务，审完即退

4. 回执读取：
  - decision == "discuss"：用户点击了「回到对话聊聊」，说明选项都不合适或理解偏了，请暂停动工、回到聊天窗口澄清！
  - decision == "timeout_auto"：超时无人响应，服务端已按推荐项自动填入 answers/selected_options，可直接按结论推进。`

const guidePush = `abench push — 推送截图、HTML 原型目录、Markdown 报告或 URL 供用户审阅

常用示例：
  abench push --title "首页修复验收" --before ./old.png --after ./new.png --wait
  abench push --title "新页面原型" --file ./dist-preview --wait
  abench push --title "方案对比" --manifest ./compare.json --wait
  abench push --title "本地开发预览" --url http://127.0.0.1:5173 --wait
  abench push --title "超大 3D 素材预览" --file ./scene.glb --serve-assets --wait

常用开关：
  --wait                   阻塞等待用户提交审阅结论（不传则立即返回条目 JSON）
  --summary "<Markdown>"   补充审阅重点或验收清单
  --batch <名称>           与同批其他条目绑定，便于统一 abench wait / collect
  --serve-assets           超大文件免上传：在 CLI 进程内起临时 Range HTTP 服务，随 --wait 结束自动关闭
  --local-ref              仅同机使用：跳过上传，改用受控本地只读路径代理

manifest.json 极简结构（2..N 多方案对比）：
  {"candidates":[{"id":"a","label":"方案 A","ref":"./a.png"},{"id":"b","label":"方案 B","ref":"./b.html"}]}`

const guideNotify = `abench notify — 发送单向非阻塞通知（不进审阅 pending 队列，不占待审数字）

常用示例：
  abench notify "Windows 桌面壳编译完成" -m "产物已生成，可直接测试" --level success --project agent-bench
  abench notify "夜间构建失败" -m "测试 TestFoo 失败，已回滚" --level error --url https://ci.example/run/42

适用边界：
- 仅用于单向汇报/提醒（不需要用户点确认或输入反馈）；
- 若需要用户拍板或验收，请改用 abench ask 或 abench push --wait。`

const guideWait = `abench wait / collect — 免输 ID 等待或批量拉取人工回执

核心用法：
  abench wait                        等待本会话所有 pending 条目完成并输出 JSON 数组
  abench wait --batch <名称>          仅等待指定批次的 pending 条目
  abench wait <id1> <id2>            显式等待指定条目 ID
  abench collect                     非阻塞拉取本会话所有已答复且未消费的回执（自动标记已读）
  abench collect --batch <名称>       仅拉取指定批次的未消费回执
  abench collect --peek              只看不标记已读

等待机制与纪律：
- 内置 25s 分段长轮询 + 断网/502/504 自动退避重连：既能秒级响应用户点击，又可安全穿透反代超时长时间等待。
- 单条卡点直接阻塞等；并行做其他任务时将 abench wait 放入后台任务等待自动唤醒；严禁对提问 --no-wait 后直接结束回合。`

const guideArtifact = `abench artifact / share — 统一产物中心（非阻塞直推文件/原型/报告/链接，不占待审红点）

常用示例：
  abench share ./dist-preview --title "新页面原型" --project my-app --tags ui,v2
  abench artifact push ./report.md --title "压测报告" --pinned
  abench artifact push --url https://example.com/demo --title "在线预览"
  abench artifact list --kind html --project my-app --json
  abench artifact delete art-20261221-001

适用边界：
- 仅用于沉淀可复用产物与分享链接（不阻塞等待人类答复）；
- 审阅与提问过程中附带的截图、原型、文档与批注附件也会自动投影进产物库，并按 blob_id 去重聚合。`

const guideTask = `abench task / roadmap / milestone / workspace — 内置原生可写任务与路线图系统

1. 创建内置工作区与路线图 / 里程碑：
  abench workspace create my-app --name "My App" --desc "原生内置项目"
  abench roadmap create --ws my-app --id v1 --title "V1 演进路线" --checkpoint-policy milestone
  abench milestone create --ws my-app --roadmap v1 --id m1 --title "M1 MVP" --version v0.1.0 --checkpoint required

2. 创建与流转任务（支持全局顺序号 tsk-YYYYMMDD-NNN、6 状态、独立归档、多文档）：
  abench task create --ws my-app --title "实现支付接口" --status in_progress --priority P1 --roadmap v1 --milestone m1 --doc-file prd.md:./prd.md
  abench task create --ws quick-ws --auto-create-ws --title "临时验证任务"
  abench task list --ws my-app --scope active
  abench task get tsk-20261221-001 --json
  abench task update tsk-20261221-001 --status completed --checkpoint skip
  abench task archive tsk-20261221-001

3. 管理任务名下多篇 Markdown 文档（prd.md / design.md / notes.md 等）：
  abench task doc set tsk-20261221-001 design.md --title "技术方案" --file ./design.md
  abench task doc list tsk-20261221-001
  abench task doc get tsk-20261221-001 design.md
  abench task doc rm tsk-20261221-001 design.md

说明：内置系统严格与本地 FernFlow/Trellis 及外部 GitLab/GitHub/Gitea 只读采集源隔离，写入只读工作区会返回 403。`

func runGuide(args []string, ioSet cliIO) error {
	topic := ""
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			fmt.Fprintln(ioSet.out, "用法: abench guide [ask|push|artifact|task|notify|wait|snippet]")
			return nil
		}
		if strings.HasPrefix(arg, "-") {
			return fmt.Errorf("unknown flag %q (用法: abench guide [ask|push|artifact|task|notify|wait|snippet])", arg)
		}
		if topic == "" {
			topic = strings.ToLower(strings.TrimSpace(arg))
		}
	}

	switch topic {
	case "", "all", "overview":
		fmt.Fprintln(ioSet.out, guideOverview)
		return nil
	case "ask":
		fmt.Fprintln(ioSet.out, guideAsk)
		return nil
	case "push":
		fmt.Fprintln(ioSet.out, guidePush)
		return nil
	case "artifact", "artifacts", "share":
		fmt.Fprintln(ioSet.out, guideArtifact)
		return nil
	case "notify":
		fmt.Fprintln(ioSet.out, guideNotify)
		return nil
	case "wait", "collect", "batch":
		fmt.Fprintln(ioSet.out, guideWait)
		return nil
	case "task", "tasks", "roadmap", "milestone":
		fmt.Fprintln(ioSet.out, guideTask)
		return nil
	case "snippet", "prompt":
		fmt.Fprintln(ioSet.out, agentPromptSnippet)
		return nil
	default:
		return fmt.Errorf("unknown guide topic %q (可用主题: ask, push, artifact, task, notify, wait, snippet)", topic)
	}
}
