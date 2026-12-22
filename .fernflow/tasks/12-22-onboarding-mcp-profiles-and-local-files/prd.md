# 非程序员与开发者安装引导、桌面端安装 CLI、MCP 工具集开关与本机路径适配

## 1. 目标

降低非程序员 AI 用户与程序员开发者的首次接入成本，打通「双击打开桌面端 → 一键接入 MCP → 本地文件/跨机 OSS 均零心智可用」的完整闭环，同时让 MCP 工具暴露范围可按需裁剪。

## 2. 核心需求

### 2.1 安装引导与桌面端一键安装 CLI
- **面向非程序员（MCP 优先，零终端）**：
  - 桌面端内置服务端默认即开 `/mcp`；在设置页与首次连接向导提供「接入你的 AI 助手」卡片，支持一键复制或自动写入主流客户端配置（Claude Desktop、Cursor、Claude Code、通用 Streamable HTTP / stdio MCP 配置），并附带连接连通性自检按钮。
- **面向开发者（桌面端按需安装 `askify` CLI）**：
  - 不把整份 CLI 二进制硬塞进桌面安装包（避免体积翻倍），改为在桌面端设置页 / macOS 菜单栏提供「安装 `askify` 命令到 PATH」入口（按当前版本自动从 Release 或 npmmirror 拉取校验并安装到用户 PATH，类似 VS Code 的 `Install 'code' command in PATH`）。

### 2.2 MCP 工具集可视化开关与分组裁剪（已移至 v0.5 `12-22-go-stack-cobra-chi-and-mcp-sdk`）
- **决策记录**：`askify_notify` 已随 `12-22-notification-center-dnd-and-mcp` 落地；「MCP 工具分组开关（`core` / `artifacts` / `tasks` + `/mcp?groups=...`）」推迟至 v0.5 迁入官方 `github.com/modelcontextprotocol/go-sdk` 后一次性落地，避免在手写 JSON-RPC 与官方 SDK 上重复实现。

### 2.3 本机路径与跨机上传全链路适配
- **现状核查结论**：
  - 同机场景下，`askify_ask` 与 `askify_push` 已完整支持 `ref_type: "path"` + 本机绝对路径（经 `GET /api/assets/{itemId}/{assetId}` 受控代理读取，含 `filepath.Clean` 与符号链接逃逸防护，无需 OSS）。
  - 但存在两处缺口：1）`askify_push_artifact` 的 MCP schema 漏掉了 `"path"`；2）跨机 MCP 场景下，远端服务端无法读取调用方机器上的本地路径。
- **本任务补齐**：
  1. 为 `askify_push_artifact` 补齐同机 `ref_type: "path"` 支持；
  2. 新增可选配置「同机本地文件自动转存 Blob/OSS」（或由 Agent/前端按需触发快照），防止临时目录里的截图/HTML 原型被清理后历史记录失效；
  3. 增强 `askify mcp`（stdio 桥接器）：当检测到远端服务且参数包含 `ref_type: "path"` 时，自动将本机文件/目录上传为 `blob`（透明兼容服务端本地 blobs 与 S3/OSS 预签名直传）再转发给远端 `/mcp`。

## 3. 验收标准

- [x] 桌面端与设置页提供一键复制/无损合并写入主流 MCP 客户端配置（Claude Desktop / Cursor / Claude Code / Streamable HTTP / stdio）与实时连通性测试，以及「安装 `askify` 命令到 PATH」能力（设置页 + 系统托盘菜单）。
- [x] `askify_notify` 已纳入 `/mcp`；MCP 工具分组开关（`core`/`artifacts`/`tasks` + `/mcp?groups=...`）按架构决策明确移至 v0.5 `12-22-go-stack-cobra-chi-and-mcp-sdk` 在迁入官方 Go MCP SDK 后一次性实现。
- [x] 同机 MCP（含 `askify_push_artifact`）使用本机绝对路径零配置可预览（`GET /api/artifacts/{id}/raw`），支持按需转存快照（`POST /api/artifacts/{id}/snapshot`）与全局自动转存开关（`auto_snapshot_local_files`），跨机 `askify mcp` stdio 桥接器自动完成本地路径到 Blob/OSS 的透明上传。
