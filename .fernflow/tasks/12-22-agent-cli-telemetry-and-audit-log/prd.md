# Agent CLI/MCP 遥测包与敏感操作审计日志

## 1. 背景与定位

- **阶段归属**：已前移至 `v0-7-multi-user-and-team-auth`（开源首发前基础观测与安全留痕收官），继续严格保持单人零配置开箱体验。
- **核心优先级分层**：
  1. **第一优先——Agent 侧 CLI / MCP 本地遥测**：`askify` 的高频调用方是各类编码与通用 AI Agent（Claude Code / Codex / OpenCode / Claude Desktop / Cursor）。只有看清不同模型与 Harness 实际怎么调用 CLI/MCP、哪些参数总传错、哪些子命令报错率高、人工平均多久回复，才能精准反哺优化 CLI 参数、MCP Schema 和 Skill 引导。
  2. **第二梯队——人类敏感操作审计日志**：人在桌面端/Web 端的日常高频操作（切皮肤、翻页看图）无需过度打点，仅针对关键安全与权责边界动作留存不可篡改的审计轨迹。

## 2. 核心设计草案

### 2.1 Agent 使用 CLI / MCP 遥测（优先落地）
- **采集维度（严格脱敏、零私人正文）**：
  - **账户与凭据来源**：`user_id`（单人模式为 `local` / 空）、`username`（仅服务端展示关联）、`auth_source`（`none` / `token` / `session` / `pat`）、`token_id`（仅 PAT 前缀/ID，绝不记明文 Secret）；
  - **设备与运行环境**：`device_id`（桌面端复用现有设备标识 / CLI 可选本机稳定匿名 ID）、`device_name`、`host`、`os`、`arch`、`client_version`；
  - **调用来源**：`agent`（claude / codex / opencode / mcp / unknown）、调用入口（`cli` / `mcp` / `http` / `desktop`）、子命令或工具名（如 `ask` / `push` / `artifact push` / `askify_ask`）；
  - **执行指标**：退出码 / 错误分类（如参数校验失败、超时、鉴权失败、路径越界）、耗时、等待人工回复时长、是否触发超时自动放行、资产类型分布（图片 / HTML / Markdown）；
  - **隐私与降级红线**：默认仅落当前实例数据库（SQLite / PostgreSQL 双库统一，可一键关闭 `ASKIFY_TELEMETRY=0`），严禁采集提问正文、选项内容、文件路径或凭据；遥测写入必须异步/静默降级，绝不影响业务输出与退出码。
- **观测视图**：复用工作区 Telemetry / 统计面板风格，提供按账户、设备、Agent 类型、命令频次、报错 TopN、平均等待时长与超时率的轻量统计卡片（多用户模式下普通用户仅看本人数据，管理员可按账户/设备全局查看）。

### 2.2 人类敏感操作审计日志
- 仅记录高敏感度与权责相关事件（`audit_logs` 表，只追加不覆盖），每条均绑定 **操作者账户**（`actor_user_id` / `auth_source`）与 **设备/来源上下文**（`device_id` / `client_ip` 或脱敏来源 / `user_agent`）：
  - 安全与访问控制：切换公网安全模式、轮换访问 Token、变更外部任务源凭据、修改本地允许根路径白名单；
  - 分享与授权拍板：创建/吊销公开分享链接、开启「让渡选择权」的领导拍板链接及其最终生效回执（记录拍板人标识、时间、IP 哈希、原选项与批示）；
  - 破坏性操作：批量删除历史条目或产物、清空缓存/数据归档。
- 支持按时间、操作类型、操作者筛选与 JSONL/CSV 导出。

## 3. 验收标准（规划态）

- [ ] `askify` CLI 与 `/mcp` 具备低开销、可关闭、零正文采集的本地调用遥测，并在 WebUI 提供 Agent 使用习惯与报错分析统计视图。
- [ ] 为公网安全、Token 轮换、让渡选择权拍板生效与破坏性删除等敏感操作提供只追加的 `audit_logs` 审计留痕与筛选导出。
