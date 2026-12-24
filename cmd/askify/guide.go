package main

import (
	"fmt"
	"strings"
)

// agentPromptSnippet 是放入 AGENTS.md / CLAUDE.md 的 2 行极简常驻提示词真源。
// 与 Web 设置页文案保持一致，平时不注入具体参数手册，调用时按需走 `askify guide`。
const agentPromptSnippet = `需要向用户提问拍板、结构化连问或展示截图/HTML 原型/Markdown/异构产物验收时，统一用 ` + "`askify ask`" + `（不确定参数先跑 ` + "`askify guide ask`" + `）。
发 ask 前在聊天窗口先写 1–2 行零废话核心摘要；需回复项必须阻塞等待或 ` + "`--no-wait`" + ` 后挂后台 ` + "`askify wait`" + `（可配 ` + "`--auto-timeout 3m`" + ` 无人回自动放行）。`

const guideOverview = `askify (askify) Agent 极简操作卡（统一以 askify ask 为主力入口）

高频用法（默认自动上传本地图片/HTML/Markdown/视频/3D 模型，自动附带会话上下文）：
1. 简单单题快问（1 行搞定，25s 分段长轮询自动穿透反代超时）：
   askify ask "<问题>" -o "a:方案 A（推荐）" -o "b:方案 B" --auto-timeout 3m
2. 连问（1–4 题一卡）/ 逐题 Note / 异构富媒体预览 / 改前改后对比（推荐 heredoc JSON，零 Shell 转义）：
   askify ask --json - <<'EOF'
   {"title":"登录改版确认","timeout_seconds":180,"on_timeout":"auto_recommended","questions":[
     {"id":"auth","header":"认证","question":"后台采用哪种认证？","options":[{"key":"jwt","label":"JWT（推荐）","recommended":true},{"key":"session","label":"Session"}]},
     {"id":"ui","header":"视觉","question":"界面采用哪一版？","options":[{"key":"a","label":"卡片版","preview":{"file":"./a.png"}},{"key":"b","label":"分栏原型","preview":{"file":"./dist-b"}}]}
   ]}
   EOF
3. 改前/改后图或混合文件快速验收（省略选项时自动生成「验收通过 / 打回修改」）：
   askify ask "首页导航栏修复验收" --before ./old.png --after ./new.png
   askify ask "多产物综合验收" --file ./summary.md --file ./preview.png --file ./dist-html
4. 异步并行 & 免输 ID 回收：
   发问加 --no-wait（可配 --auto-timeout 3m），立刻把 askify wait 挂进后台任务，主线程先做别的活；
   或用 askify collect 非阻塞一次性拉取本会话未消费回执。
   （单向提醒使用 askify notify，静态审阅可用 askify push）

回执 JSON 关键字段：
- decision: answered | approved | changes_requested | discuss（回到对话聊聊，暂停动工！）| timeout_auto（超时按推荐项自动放行）| dismissed
- answers: 结构化题目回执 { "<q_id>": { "selected": [...], "note": "..." } }
- winner / comment: 比选胜出项与可选总评备注

按主题细查：askify guide ask | push | bridge | share | artifact | profile | task | notify | wait | snippet`

const guideAsk = `askify ask — 统一提问、连问与异构富媒体验收入口（支持 CLI 快捷模式与 JSON 模式）

1. 简单单题（1 行快捷 CLI）：
  askify ask "选用哪种方案？" -o "a:方案 A（推荐）|说明" -o "b:方案 B" --auto-timeout 3m
  askify ask "需要启用哪些模块？" -o "auth:鉴权" -o "s3:对象存储" --multi
  askify ask "确认执行破坏性清理？" -o "yes:确认" -o "no:取消" --require-human
  askify ask "首页视觉修复验收" --before ./before.png --after ./after.png
  askify ask "混合产物验收" --file ./report.md --file ./shot.png --file ./dist-preview

2. 连问 / 选项预览 / 异构多格式混排（统一 JSON，与 MCP askify_ask 100% 同构）：
  askify ask --json - <<'EOF'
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
  --no-wait                仅入队不阻塞，返回 JSON 含 review_url（配合对话贴链接 + 后台 askify wait）
  --open / --no-open       显式控制是否打开本机浏览器（默认 never 绝不主动弹窗；可在 config.json 配 browser_open: when_no_client）
  --require-human          安全逃生舱：强制真人确认，硬性禁止 auto 模式与超时自动放行
  --serve-assets           超大 3D/视频免上传：CLI 进程内起临时 Range HTTP 服务，审完即退

4. 回执读取：
  - decision == "discuss"：用户点击了「回到对话聊聊」，说明选项都不合适或理解偏了，请暂停动工、回到聊天窗口澄清！
  - decision == "timeout_auto"：超时无人响应，服务端已按推荐项自动填入 answers，可直接按结论推进。`

const guidePush = `askify push — 推送截图、HTML 原型目录、Markdown 报告或 URL 供用户审阅

常用示例：
  askify push --title "首页修复验收" --before ./old.png --after ./new.png --wait
  askify push --title "新页面原型" --file ./dist-preview --wait
  askify push --title "多课时讲解" --file ./my-course --entry lessons/0001-raft.html --wait
  askify push --title "离线单文件讲解" --file ./my-course --entry lessons/0001-raft.html --bundle-single --wait
  askify push --title "方案对比" --manifest ./compare.json --wait
  askify push --title "本地开发预览" --url http://127.0.0.1:5173 --wait
  askify push --title "超大 3D 素材预览" --file ./scene.glb --serve-assets --wait

常用开关：
  --wait                   阻塞等待用户提交审阅结论（不传则立即返回含 review_url 的条目 JSON）
  --open / --no-open       显式控制是否打开本机浏览器（默认 never 不自动弹窗；SSH/无头环境自动静默降级）
  --summary "<Markdown>"   补充审阅重点或验收清单
  --batch <名称>           与同批其他条目绑定，便于统一 askify wait / collect
  --serve-assets           超大文件免上传：在 CLI 进程内起临时 Range HTTP 服务，随 --wait 结束自动关闭
  --local-ref              仅同机使用：跳过上传，改用受控本地只读路径代理

交互微应用双向回传：运行 askify guide bridge 查看 window.askify.submit(payload, summary) 协议与主题变量

manifest.json 极简结构（2..N 多方案对比）：
  {"candidates":[{"id":"a","label":"方案 A","ref":"./a.png"},{"id":"b","label":"方案 B","ref":"./b.html"}]}`

const guideNotify = `askify notify — 发送单向非阻塞通知（不进审阅 pending 队列，不占待审数字，支持折叠去重与免打扰静默）

常用示例：
  askify notify "Windows 桌面壳编译完成" -m "产物已生成，可直接测试" --level success --project askify
  askify notify "夜间构建失败" -m "测试 TestFoo 失败，已回滚" --level error --dedupe-key ci:nightly --url https://ci.example/run/42

适用边界：
- 仅用于单向汇报/提醒（不需要用户点确认或输入反馈），MCP 侧对应工具为 askify_notify；
- 同 dedupe-key 多次推送会自动折叠计数并在 60s 内防刷屏；
- 若需要用户拍板或验收，请改用 askify ask 或 askify push --wait。`

const guideWait = `askify wait / collect — 免输 ID 等待或批量拉取人工回执

核心用法：
  askify wait                        等待本会话所有 pending 条目完成并输出 JSON 数组
  askify wait --batch <名称>          仅等待指定批次的 pending 条目
  askify wait <id1> <id2>            显式等待指定条目 ID
  askify collect                     非阻塞拉取本会话所有已答复且未消费的回执（自动标记已读）
  askify collect --batch <名称>       仅拉取指定批次的未消费回执
  askify collect --peek              只看不标记已读

等待机制与纪律：
- 内置 25s 分段长轮询 + 断网/502/504 自动退避重连：既能秒级响应用户点击，又可安全穿透反代超时长时间等待。
- 单条卡点直接阻塞等；并行做其他任务时将 askify wait 放入后台任务等待自动唤醒；严禁对提问 --no-wait 后直接结束回合。`

const guideArtifact = `askify artifact / share — 统一产物中心（非阻塞直推文件/原型/报告/链接，不占待审红点）

常用示例：
  askify share ./dist-preview --title "新页面原型" --project my-app --tags ui,v2 --task tsk-20261221-001
  askify artifact push ./my-course --entry lessons/0001-raft.html --title "Raft 课时" --folder learn
  askify artifact push ./my-course --entry lessons/0001-raft.html --bundle-single --title "Raft 离线单文件"
  askify artifact push ./report.md --title "压测报告" --task tsk-20261221-001 --final
  askify artifact update art-20261221-001 ./report-v2.md  # 原地重推覆盖内容，保留 ID 与已有 /s/{code} 分享链接
  askify artifact push --url https://example.com/demo --title "在线预览" --issue owner/repo#42
  askify artifact list --roadmap v1 --milestone m1 --json
  askify artifact download art-20261221-001 -o ./out/
  askify artifact copy art-20261221-001 --to work --folder /demos --share readonly
  askify artifact delete art-20261221-001

适用边界：
- 仅用于沉淀可复用产物与分享链接（不阻塞等待人类答复）；
- 传 --task <id>（内置 tsk-* 自动反查工作区与标题）或 --issue <ref|url>（亦可用 ASKIFY_TASK / FERNFLOW_TASK 环境变量兜底）即可把 Ask/产物自动汇总到对应任务时间线；
- 审阅与提问过程中附带的截图、原型、文档与批注附件也会自动投影进产物库，并按 blob_id 去重聚合。`

const guideTask = `askify task / roadmap / milestone / workspace — 内置原生可写任务与路线图系统

1. 创建内置工作区与路线图 / 里程碑：
  askify workspace create my-app --name "My App" --desc "原生内置项目"
  askify roadmap create --ws my-app --id v1 --title "V1 演进路线" --checkpoint-policy milestone
  askify milestone create --ws my-app --roadmap v1 --id m1 --title "M1 MVP" --version v0.1.0 --checkpoint required

2. 创建与流转任务（支持全局顺序号 tsk-YYYYMMDD-NNN、6 状态、独立归档、多文档）：
  askify task create --ws my-app --title "实现支付接口" --status in_progress --priority P1 --roadmap v1 --milestone m1 --doc-file prd.md:./prd.md
  askify task create --ws quick-ws --auto-create-ws --title "临时验证任务"
  askify task list --ws my-app --scope active
  askify task get tsk-20261221-001 --json
  askify task update tsk-20261221-001 --status completed --checkpoint skip
  askify task archive tsk-20261221-001

3. 管理任务名下多篇 Markdown 文档（prd.md / design.md / notes.md 等）：
  askify task doc set tsk-20261221-001 design.md --title "技术方案" --file ./design.md
  askify task doc list tsk-20261221-001
  askify task doc get tsk-20261221-001 design.md
  askify task doc rm tsk-20261221-001 design.md

说明：内置系统严格与本地 FernFlow/Trellis 及外部 GitLab/GitHub/Gitea 只读采集源隔离，写入只读工作区会返回 403。`

const guideShare = `askify share — 对外投票、拍板链接与受众文案风格卡（厚 CLI · 薄 Skill）

1. 高频命令：
  # 一步发问并生成免密一次性拍板链接（推荐发给指定决策人）
  askify ask "<标题>" -o "a:方案 A（推荐）" -o "b:方案 B" --share signoff --share-label "产品确认" --no-wait

  # 生成带百度网盘风格 4 位字母数字提取码的群投票链接（返回免输 #code= 直达链接与分离提取码）
  askify share create <item-id> --mode vote --passcode auto --max-visits 50 --ttl 24h

  # 让渡选择权（拍板后直接唤醒终端 Agent，自动 1 次拍板锁定）
  askify share create <item-id> --mode signoff --label "最终拍板" --delegate --ttl 24h

  # 查看投票汇总与设备明细 / 吊销链接
  askify share list --item <item-id>
  askify share votes <item-id>
  askify share revoke <share-id>

2. 对外拍板受众文案风格指南（发给非技术人员前，务必按受众重写标题、摘要与选项）：
  [eli5 · 默认拍板推荐：假设对方零技术背景 / 像给 5 岁孩童讲清楚]
  - 严禁出现技术黑话与缩写（不要写 SQLite / WAL / SSE / CGO / JWT / DTO / 重构 / 鉴权中间件等）；
  - 摘要严格用 3 句大白话写清：① 用生活类比说明我们在做什么；② 各方案在「效果 / 耗时 / 风险」上的直观差别；③ 为什么推荐某一项；
  - 每个选项只写「选它以后你会看到什么变化」，确保非技术人员 30 秒扫完就能直接点选拍板。

  [product · 产品 / 设计协作]
  - 聚焦用户操作路径、界面直观差异、边界体验与上线节奏，优先附带截图或可点 HTML 原型。

  [client · 外部客户 / 甲方验收]
  - 聚焦可见交付成果、改前/改后对比图与明确验收项，保持克制清晰、零内部项目代号。

  [tech · 技术同行评审]
  - 保留架构取舍、数据一致性、安全边界与长期维护成本分析。`

const guideTopicShare = "share"

const guideProfile = `askify profile — 命名服务端实例档案管理（CLI 与桌面端共享 ~/.config/askify/config.json）

1. 管理实例档案：
  askify profile list
  askify profile add work --server https://askify.example.com --token <TOK> --label 公司
  askify profile use work
  askify profile remove work

2. 日常使用（零额外步骤）：
  - 不指定 --profile 时自动沿用项目 .askify.json（如 {"profile":"work"}，不落明文 Token）或全局默认实例；
  - 临时跨推另一实例时，在任意命令前后加 --profile <键名|别名>（例如 --profile 公司 或 --profile work）。`

const guideBridge = `askify guide bridge — 双向交互微应用桥接协议（Askify Interactive Bridge v1）

适用 4 类高 ROI 场景（自然语言/普通单选难以替代）：
  1. 视觉 / 动效 / 主题实时调参板（拖拽预览后把精确 CSS/Token JSON 回传改代码）
  2. 批量数据 / 评测结果交互筛选器（本地排序过滤 50~200 行数据并回传勾选 ID 数组）
  3. 批量素材快捷键打标 / 复核台（1/2/3 与 J/K 极速打标后打包提交）
  4. What-if 试算器 & 交互式原理演练（改参数看曲线跳动并确认最终参数）

用法：
  askify push --title "圆角与阴影调参台" --file ./tuner.html --wait

页面内极简接入（同源 HTML 自动注入 window.askify 与 --askify-* 主题变量，零样板）：
  <style>
    body { background: var(--askify-ground); color: var(--askify-text); font-family: var(--askify-font-sans); }
    button { background: var(--askify-accent); color: var(--askify-accent-fg); }
  </style>
  <script>
    async function confirmParams() {
      await window.askify.submit({ radius: 12, blur: 8 }, '确认圆角 12px、模糊 8px');
    }
  </script>

纯 postMessage 协议（跨源 URL 同样可用）：
  - 宿主在加载后发送 { type: 'askify:init', nonce, theme, vars, readonly }（页面亦可发 { type: 'askify:ready' } 主动拉取）；
  - 主题切换时宿主实时推送 { type: 'askify:theme', nonce, theme, vars }；
  - 页面提交 { type: 'askify:submit', nonce, payload, summary, decision? }，宿主回传 { type: 'askify:ack', ok, error? }；
  - 提交成功后结构化 JSON 写入回执的 feedback.data（敏感键自动脱敏为 ***），立即唤醒阻塞中的 askify push --wait。`

func runGuide(args []string, ioSet cliIO) error {
	topic := ""
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			fmt.Fprintln(ioSet.out, "用法: askify guide [ask|push|bridge|share|artifact|profile|task|notify|wait|snippet]")
			return nil
		}
		if strings.HasPrefix(arg, "-") {
			return fmt.Errorf("unknown flag %q (用法: askify guide [ask|push|bridge|share|artifact|profile|task|notify|wait|snippet])", arg)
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
	case "bridge", "microapp", "ui":
		fmt.Fprintln(ioSet.out, guideBridge)
		return nil
	case "artifact", "artifacts":
		fmt.Fprintln(ioSet.out, guideArtifact)
		return nil
	case guideTopicShare, "vote", "signoff":
		fmt.Fprintln(ioSet.out, guideShare)
		return nil
	case flagNameProfile, "profiles":
		fmt.Fprintln(ioSet.out, guideProfile)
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
		return fmt.Errorf("unknown guide topic %q (可用主题: ask, push, bridge, share, artifact, profile, task, notify, wait, snippet)", topic)
	}
}
