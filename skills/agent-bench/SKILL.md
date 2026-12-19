---
name: agent-bench
description: >-
  Use `abench` (agent-bench) instead of terminal Ask UI whenever the agent needs the user to
  make a decision, review screenshots (before/after visual diff), preview HTML prototypes or
  Markdown reports, compare 2..N design candidates, or collect HITL feedback asynchronously.
  Triggers on: asking clarifying/decision questions, UI/visual acceptance, prototype review,
  pushing artifacts to agent-bench, or waiting/collecting human review feedback.
---

# agent-bench (`abench`)

本 Skill 是极薄发现入口，不重复维护完整参数文档；所有用法真源由本机 `abench` 二进制提供。

## 使用规则

1. **首次调用或不确定参数时，先拉取与当前二进制版本匹配的精简操作卡**：
   ```bash
   abench guide
   # 按场景细查（按需二选一）：
   # abench guide ask | abench guide push | abench guide wait
   ```
2. **默认等待回执，不要擅自猜测继续**：
   - 单条卡点默认等待用户回复（`abench ask` 默认等待，`abench push` 加 `--wait`）；
   - 一次需要发多条时，先全部加 `--no-wait` 推完，再用一条 `abench wait` 统一等待；
   - 若等待因超时退出，告知用户去工作台处理，待用户回复后跑 `abench collect` 免输 ID 拉回全部回执。
3. **收到回执 JSON 后**，严格按其中的 `decision`、`selected_options`、`winner`、`comment` 继续执行。
