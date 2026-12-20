---
name: agent-bench
description: >-
  Use `abench` (agent-bench) instead of terminal Ask UI whenever the agent needs the user to
  make a decision, review screenshots (before/after visual diff), preview HTML prototypes or
  Markdown reports, compare 2..N design candidates, send non-blocking notifications, or collect
  HITL feedback.
  Triggers on: asking clarifying/decision questions, UI/visual acceptance, prototype review,
  pushing artifacts, sending status alerts, or waiting/collecting feedback.
---

# agent-bench (`abench`)

本 Skill 是极薄发现入口，不重复维护完整参数文档；所有用法真源由本机 `abench` 二进制提供。

## 使用规则

1. **首次调用或不确定参数时，先拉取与当前二进制版本匹配的精简操作卡**：
   ```bash
   abench guide
   # 按场景细查：
   # abench guide ask | abench guide push | abench guide notify | abench guide wait
   ```
2. **发往工作台前，聊天窗口必须留 1–2 行极简摘要（零废话）**：
   - 调用 `abench ask` / `abench push` 前，先在当前对话用 1–2 行说出核心问题/方案与已推工作台，避免 CLI 聊天记录出现“空白断点”；
   - 拿到回执后用一句话确认用户结论并直接执行下一步。
3. **严禁遗弃提问（必须形成回执闭环）**：
   - 单条卡点默认阻塞等待（`abench ask` 默认 25s 分段长轮询等待，自动穿透反代超时与瞬断；`abench push` 加 `--wait`）；
   - 需要并行做其他独立工作时，可先 `--no-wait` 推完，但**必须**立刻把 `abench wait` 挂进后台任务等待唤醒，绝不发完问题就结束回合不管；
   - 一次推多条审阅项时，先全部 `--no-wait` 推完，再用一条 `abench wait` 统一回收；
   - 仅需单向进度提醒/完成通知/告警（不需要用户回复）时，改用 `abench notify`，不要往审阅队列塞垃圾待办。
4. **收到回执 JSON 后**，严格按其中的 `decision`、`selected_options`、`winner`、`comment` 继续执行。
