package main

import (
	"fmt"
	"strings"
)

// agentPromptSnippet 是放入 AGENTS.md / CLAUDE.md 的 2 行极简常驻提示词真源。
// 与 Web 设置页文案保持一致，平时不注入具体参数手册，调用时按需走 `abench guide`。
const agentPromptSnippet = `需要向用户提问拍板、展示截图/原型/报告或发送单向提醒时，用 ` + "`abench`" + `（不确定参数先跑 ` + "`abench guide`" + `）。
发 ask/push 前在聊天窗口先写 1–2 行零废话核心摘要；需回复项必须阻塞等待或挂后台 ` + "`abench wait`" + `，纯提醒走 ` + "`abench notify`" + `。`

const guideOverview = `agent-bench (abench) Agent 极简操作卡

高频命令（默认自动上传资产、自动绑定当前会话上下文）：
1. 提问拍板（默认 25s 分段长轮询等待回执，自动穿透反代超时与瞬断）：
   abench ask "<问题>" -o "a:方案 A（推荐）" -o "b:方案 B" --allow-text
2. 推送产物审阅（截图 / HTML 目录 / Markdown / URL / 多方案对比）：
   abench push --title "<标题>" --file <路径> --wait
   abench push --title "<标题>" --before <旧图> --after <新图> --wait
   abench push --title "<标题>" --manifest <manifest.json> --wait
3. 单向非阻塞提醒（不进审阅 pending 队列，适合进度汇报/构建完成/异常告警）：
   abench notify "<标题>" -m "<说明>" --level info|success|warn|error --project <项目>
4. 批量免输 ID 回收：
   连续推送均加 --no-wait（可选 --batch <名>），推完后统一执行：
   abench wait                  # 阻塞等待本会话全部待审项（也可放进后台任务自动唤醒）
   abench collect               # 非阻塞一次性拉取本会话未消费回执

协作与等待纪律：
- 聊天留脉络（少废话）：调用 ask/push 前在当前聊天窗口先输出 1–2 行极简摘要（核心问题/选项 + 已推工作台），拿到回执后一句话确认结论并直接执行。
- 严禁遗弃提问：需要用户回复的 ask/push 绝不 --no-wait 后直接结束回合；单条直接等，并行干活时把 abench wait 挂进后台任务自动唤醒；不需要回复的消息改用 abench notify。
- 一次发多条先加 --no-wait 全部推完，再用一条 abench wait 统一等待，避免用户只看到第一条。

回执 JSON 关键字段：
- decision: approved | changes_requested | answered | dismissed
- selected_options: 选中项 key 数组；winner: 胜出方案 ID；comment: 用户批注

按主题细查：abench guide ask | push | notify | wait | snippet`

const guideAsk = `abench ask — 向用户发起提问确认卡（默认阻塞等待回执、自动附带最近会话上下文）

常用示例：
  abench ask "选用哪种方案？" -o "a:方案 A（推荐）|说明" -o "b:方案 B" --allow-text
  abench ask "需要启用哪些模块？" -o "auth:鉴权" -o "s3:对象存储" --multi
  abench ask "确认执行破坏性清理？" -o "yes:确认" -o "no:取消" --require-human

常用开关：
  --summary "<Markdown>"   补充背景说明（支持 Mermaid / 数学公式 / 代码块）
  --no-wait                仅入队不阻塞（一次连续提多个问题时使用，随后统一 abench wait）
  --batch <名称>           为本批提问打标签，便于 abench wait/collect --batch 回收
  --priority urgent|high   覆盖默认优先级（ask 默认自动提权为 high）
  --require-human          安全逃生舱：即使服务端处于 auto 模式也强制人工确认

回执读取：stdout 输出纯净 JSON，按 feedback.decision / selected_options / comment 继续执行。`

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

func runGuide(args []string, ioSet cliIO) error {
	topic := ""
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			fmt.Fprintln(ioSet.out, "用法: abench guide [ask|push|notify|wait|snippet]")
			return nil
		}
		if strings.HasPrefix(arg, "-") {
			return fmt.Errorf("unknown flag %q (用法: abench guide [ask|push|notify|wait|snippet])", arg)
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
	case "notify":
		fmt.Fprintln(ioSet.out, guideNotify)
		return nil
	case "wait", "collect", "batch":
		fmt.Fprintln(ioSet.out, guideWait)
		return nil
	case "snippet", "prompt":
		fmt.Fprintln(ioSet.out, agentPromptSnippet)
		return nil
	default:
		return fmt.Errorf("unknown guide topic %q (可用主题: ask, push, notify, wait, snippet)", topic)
	}
}
