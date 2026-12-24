---
name: askify
description: >-
  Use `askify` instead of terminal Ask UI whenever the agent needs the user to
  make a decision, review screenshots (before/after visual diff), preview HTML prototypes or
  Markdown reports, compare 2..N design candidates, send non-blocking notifications, or collect
  HITL feedback.
  Triggers on: asking clarifying/decision questions, UI/visual acceptance, prototype review,
  pushing artifacts, sending status alerts, or waiting/collecting feedback.
---

# askify

本 Skill 是极薄发现入口，不重复维护完整参数文档；所有用法真源由本机 `askify` 二进制提供。

## 使用规则

1. **默认以 `askify ask` 作为唯一主力入口**（单题快捷 CLI、1–4 题结构化连问 JSON、异构截图/HTML/Markdown/3D 产物验收均可通过 `askify ask` 一次完成）；不确定参数时拉取与当前二进制匹配的精简操作卡：
   ```bash
   askify guide ask
   # 全部主题：askify guide | askify guide ask | push | notify | wait
   ```
2. **发往工作台前，聊天窗口必须留 1–2 行极简摘要（零废话，纯 CLI 用户优先给链接）**：
   - 调用 `askify ask` 前，先在当前对话用 1–2 行说出核心问题/方案与已推工作台，避免 CLI 聊天记录出现“空白断点”；
   - 若用户未装桌面端（纯 CLI + 浏览器场景）或采用 `--no-wait`，请把回执 JSON 中的 `review_url` 直接贴在对话里让用户按需点击，**绝不强行加 `--open` 弹浏览器打断用户**；
   - 拿到回执后用一句话确认用户结论并直接执行下一步。
3. **严禁遗弃提问（必须形成回执闭环）**：
   - 单条卡点默认阻塞等待（`askify ask` 默认 25s 分段长轮询等待，自动穿透反代超时与瞬断）；
   - 需要并行做其他独立工作时，使用 `askify ask --no-wait`（可配 `--auto-timeout 3m` 无人响应自动按推荐项放行），并**必须**立刻把 `askify wait` 挂进后台任务等待唤醒，绝不发完问题就结束回合不管；
   - 一次推多条审阅项时，先全部 `--no-wait` 推完，再用一条 `askify wait` 统一回收；
   - 仅需单向后台进度提醒/告警（不需要用户回复）时，才按需使用 `askify notify`（支持 `--dedupe-key` 折叠去重）或 MCP 工具 `askify_notify`。
4. **正在推进明确任务或 Issue 时顺手绑定上下文**：
   - 调用 `askify ask` 或 `askify artifact push` 时优先附带 `--task <任务ID>`（内置 `tsk-*` 会自动反查工作区与标题）或 `--issue <owner/repo#N|URL>`（亦可用环境变量 `ASKIFY_TASK` / `FERNFLOW_TASK` 兜底），让审阅记录与产物自动汇总进任务时间线。
5. **对外发投票或请人拍板（产品 / 负责人 / 客户）**：
   - 先运行 `askify guide share` 获取分享命令与受众风格卡；面对非技术决策人默认采用 `eli5` 大白话风格改写标题与选项（禁绝技术黑话），再通过 `askify ask --share vote|signoff` 或 `askify share create` 输出免密直达链接与可选提取码。
6. **收到回执 JSON 后**：
   - 若 `decision == "discuss"`（用户点了「回到对话聊聊」），说明选项不满意或理解有偏差，**立即暂停动工并回到聊天窗口澄清**；
   - 其他终态（`answered` / `approved` / `changes_requested` / `timeout_auto`）按 `answers`、`winner`、`comment` 及交互微应用回传的 `data` 继续执行。
7. **交互式调参 / 批量筛选 / 快捷键打标 / What-if 试算微应用**：
   - 遇到自然语言或普通单选难以表达的连续调参、50+ 行数据筛选或批量打标场景，运行 `askify guide bridge` 获取极简桥接片段，通过 `askify push --file ./tool.html --wait` 推送并在页面内调 `window.askify.submit(payload, summary)` 回传结构化 JSON。
