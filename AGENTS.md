# agent-bench 开发规范

本仓库为面向开源的独立本地 AI 研发工作台（Go + React/TS 单二进制，CLI：`abench`）。

## 架构红线

1. **单一控制面**：`abench serve` 是唯一写盘与状态真源，CLI 与 MCP 均通过服务接口或共享 `internal/core/` 协作，不产生双写分叉。
2. **前后端零桌面绑定**：`web/` 前端始终仅通过标准 HTTP + SSE 与服务端通信，禁止写入 Wails 专有 JS 绑定，保证 V1 浏览器与 V2 Wails 壳运行 100% 同一套前端代码。
3. **桌面壳子模块隔离**：V2 桌面壳基于 **Wails v3.1.0**（禁止混入 Wails v2 API），独立维护在 `desktop/` Go 子模块（`desktop/go.mod`）中；根目录 `go.mod`、`abench` CLI 与容器构建严禁引入任何 Wails 或 CGO 依赖；跨平台纯 Go 桌面运行时、回环网关与内容寻址 LRU 磁盘缓存放在 `internal/desktop/` 与 `internal/cache/`，以便在无 GUI 环境通过 `go test -race` 完整验证。
4. **默认只记引用（Reference-first）**：默认不复制待审截图或原型文件；本地资源代理必须严格校验 `item_id + asset_id` 登记表、`filepath.Clean`、根目录白名单与拒绝符号链接逃逸。
5. **与外部框架解耦**：不重写 FernFlow / Trellis 校验或写盘逻辑，一律通过 `internal/adapters/` 只读消费其稳定 JSON / JSONL 契约。
6. **视觉与设计系统**：前端界面开发须遵循根目录 `DESIGN.md` 中的 token、色板、字号阶梯与克制用色约定；页面层不写死杂乱颜色与任意字号。
7. **开源卫生红线**：严禁提交任何私有主机名、内网地址、公司项目名称、个人绝对路径或凭据。

## 测试约定

- Go 核心逻辑（状态机、路径白名单安全校验、SSE 广播、鉴权中间件、MCP/HTTP 处理器、Adapter 解析）均须具备 `go test ./...` 单元测试。
- 前端主要测试核心交互逻辑、对比器状态、筛选与通用工具函数，不编写纯样式或静态 DOM 结构测试。
