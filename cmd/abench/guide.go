package main

import (
	"fmt"
	"strings"
)

// agentPromptSnippet 是放入 AGENTS.md / CLAUDE.md 的 2 行极简常驻提示词真源。
// 与 Web 设置页文案保持一致，平时不注入具体参数手册，调用时按需走 `abench guide`。
const agentPromptSnippet = `需要向用户提问拍板、展示截图/原型/报告或对比多方案时，用 ` + "`abench`" + ` 替代终端 Ask UI。
不确定参数先运行 ` + "`abench guide`" + `（或 ` + "`abench guide ask|push|wait`" + `）；默认等待回执后直接继续，不要擅自猜测。`

const guideOverview = `agent-bench (abench) Agent 极简操作卡

高频命令（默认自动上传资产、自动绑定当前会话上下文）：
1. 提问拍板（默认阻塞等待回执）：
   abench ask "<问题>" -o "a:方案 A（推荐）" -o "b:方案 B" --allow-text
2. 推送单产物展示（截图 / HTML 目录 / Markdown / URL）：
   abench push --title "<标题>" --file <路径> --wait
   abench push --title "<标题>" --url <URL> --wait
3. 推送多方案对比（改前改后或 2..N 方案）：
   abench push --title "<标题>" --before <旧图> --after <新图> --wait
   abench push --title "<标题>" --manifest <manifest.json> --wait
4. 批量免输 ID 回收：
   连续推送均加 --no-wait（可选 --batch <名>），推完后统一执行：
   abench wait                  # 阻塞等待本会话全部待审项
   abench collect               # 非阻塞一次性拉取本会话未消费回执

等待纪律：
- 单条卡点默认等待回执（ask 默认等待，push 加 --wait），拿到结果后直接继续，不要擅自猜测。
- 一次发多条先加 --no-wait 全部推完，再用一条 abench wait 统一等待，避免用户只能看到第一条。
- 若等待因命令超时退出，告知用户去工作台审阅，待用户回复后跑 abench collect 免输 ID 拉回全部回执。

回执 JSON 关键字段：
- decision: approved | changes_requested | answered | dismissed
- selected_options: 选中项 key 数组；winner: 胜出方案 ID；comment: 用户批注

按主题细查：abench guide ask | push | wait | snippet`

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

const guideWait = `abench wait / collect — 免输 ID 等待或批量拉取人工回执

核心用法：
  abench wait                        等待本会话所有 pending 条目完成并输出 JSON 数组
  abench wait --batch <名称>          仅等待指定批次的 pending 条目
  abench wait <id1> <id2>            显式等待指定条目 ID
  abench collect                     非阻塞拉取本会话所有已答复且未消费的回执（自动标记已读）
  abench collect --batch <名称>       仅拉取指定批次的未消费回执
  abench collect --peek              只看不标记已读

等待纪律：
- 单条直接等；多条先 --no-wait 批量推完再统一 abench wait。
- 若等待命令超时退出，告知用户去工作台处理；用户通知已完成时跑 abench collect 一次拉回全部回执。`

func runGuide(args []string, ioSet cliIO) error {
	topic := ""
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			fmt.Fprintln(ioSet.out, "用法: abench guide [ask|push|wait|snippet]")
			return nil
		}
		if strings.HasPrefix(arg, "-") {
			return fmt.Errorf("unknown flag %q (用法: abench guide [ask|push|wait|snippet])", arg)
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
	case "wait", "collect", "batch":
		fmt.Fprintln(ioSet.out, guideWait)
		return nil
	case "snippet", "prompt":
		fmt.Fprintln(ioSet.out, agentPromptSnippet)
		return nil
	default:
		return fmt.Errorf("unknown guide topic %q (可用主题: ask, push, wait, snippet)", topic)
	}
}
