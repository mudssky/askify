# 自托管开局模式引导、桌面端多用户直连登录与自托管文档补齐

## 1. 背景与设计原则

随着 `12-21-multi-user-team-mode` 与 `12-22-goose-pgx-sqlc-dual-db` 落地，Askify 已同时具备单人零配置与团队多用户（Argon2id 本地账号、邀请注册、批量导入、可选钉钉 OAuth 2.0、个人 PAT、按人硬隔离、SQLite / PostgreSQL 双库）能力，但在首次部署与桌面端接入环节仍有三处体验断点：

1. **自托管开局缺乏可见入口**：未显式配置 `ASKIFY_AUTH_MODE=multi-user` 时默认静默进入单人模式，新部署自托管的用户不知道存在多用户模式、也找不到入口；
2. **桌面端连接多用户实例不够顺手**：桌面端虽支持多命名档案（Profiles）混连单人服与多人服，但新增连接时仅提供手动粘贴 Token 输入框，尚未自动探测远端 `auth_mode` 并直接提供「账号密码登录 / 钉钉登录」自动签发设备 PAT；
3. **主文档对部署形态说明不足**：中英文主 `README` 尚未清晰对比「单人模式 vs 多用户模式」「SQLite vs PostgreSQL」与「桌面端混连单人/多人/本地独立实例」。

### 已确认的架构红线（克制不复杂化）

- **采用「开局一次性引导」（类似 New API），不做「运行时随意热切换」**：
  - 避免在多人实例运行中途切回单人带来的隐私暴露和权限边界模糊；
  - 选定一次写入 `config.json` 后即固定，普通成员在 Web 端永远看不到模式切换或团队管理概念。
- **零打扰老实例与本机开发**：
  - 本机回环（`127.0.0.1` / 桌面端 Local 独立模式）：永远跳过向导，保持 10 秒零配置开箱体验；
  - 环境变量已显式固定（`ASKIFY_AUTH_MODE` 或 `ASKIFY_TOKEN` / `--token`）或已有历史 `config.json` `token` / 已有 `users` 记录的升级实例：永远跳过向导，零破坏兼容。

---

## 2. 范围拆解

### 2.1 全新自托管开局一次性模式引导（First-Run Mode Wizard）

1. **触发判定条件（全部满足才进入开局引导）**：
   - 非 loopback 监听（如 `0.0.0.0:4173`）；
   - 未设置 `ASKIFY_AUTH_MODE` 环境变量；
   - 未通过 CLI `--token`、`ASKIFY_TOKEN` 环境变量或既有 `config.json` 配置过 `token` 或 `auth.mode`；
   - 数据库 `users` 表为空。
2. **服务端契约**：
   - `GET /api/auth/status` 与 `GET /api/health` 在未初始化态返回 `needs_mode_choice: true`；此时未授权 `/api/*` 请求仍返回 `401`，浏览器访问 SPA 放行渲染开局选择页。
   - 新增 `POST /api/auth/init-mode`（仅在 `needs_mode_choice == true` 时允许调用，初始化完成后永久返回 `409 Conflict`）：
     - **`mode: "multi-user"`**：同时接收初始管理员 `username`、`display_name`、`password`，创建首个 `admin` 账号、自动认领历史单人数据、写入 `config.json`（`auth.mode = "multi-user"`）、签发 `askify_session` Cookie 并返回用户信息；
     - **`mode: "single"`**：生成（或接受自定义）单人访问 Token，写入 `config.json`（`auth.mode = "single"` + `token`）、种入 `HttpOnly` `askify_token` Cookie，并一次性返回明文 Token 供用户复制给 CLI / 桌面端。
   - 认证中间件 `authMiddleware()` 改为按请求读取动态态（`setup` / `single` / `multi-user`），完成开局初始化后**零重启立即生效**。
3. **Web 端引导页（扩展 `AuthGatePage.tsx`）**：
   - 复用 `DESIGN.md` 暖纸/暗房 token 与现有微动效规范，提供清晰的两张模式选择卡：
     - **多用户模式（推荐用于自托管）**：说明“账号密码登录、按人独立隔离、支持邀请成员与钉钉 OAuth、匿名分享照常可用”；
     - **单人模式**：说明“仅个人使用、单一访问令牌、无登录页与成员管理”。
   - 选「多用户」直接平滑切到创建初始管理员表单；选「单人」展示生成好的 Token（含一键复制按钮）并点击「进入工作台」。

### 2.2 桌面端连接远端自动探测 `auth_mode` 与多用户直连换 PAT

1. **服务端支持密码直换设备 PAT**：
   - 新增 `POST /api/auth/token`（多用户模式下开放，限流防爆破）：校验 `username` + `password`（Argon2id），账号启用且校验通过后直接签发一条带设备名的个人访问令牌 `askify_pat_...`（返回 `{ token, plaintext, user }`），供桌面端与 CLI 免浏览器完成登录接入。
2. **桌面本地网关扩展（`internal/desktop/gateway.go`）**：
   - 新增 `POST /_desktop/probe`：由桌面端 Go 侧探测远端 `/api/health` 与 `/api/auth/status`（规避 WebView CORS），返回 `{ reachable, version, auth_mode, needs_setup, needs_mode_choice, dingtalk_enabled, error }`；
   - 新增 `POST /_desktop/auth/password-login`：接收 `{ server, username, password, profile_name, label, activate }`，向远端 `/api/auth/token` 换取设备 PAT，自动写入对应命名 Profile 并按需激活重连；
   - 复用已有 `/_desktop/auth/callback` 回环端点，将「钉钉一键登录」按钮接入桌面端 Profile 表单与初始引导页（`setup_page.go`）。
3. **桌面端连接 UI（`DesktopProfilesSection.tsx` & `setup_page.go`）**：
   - 填写远端 URL 后自动（或点击「检测服务端」）探测服务端模式：
     - `auth_mode === "none"`：提示免鉴权，直接保存连接；
     - `auth_mode === "token"`：展示标准单人访问 Token 输入框；
     - `auth_mode === "multi-user"`：展示简洁标签切换——**账号密码登录**（直接换取并保存设备 PAT）、**钉钉一键登录**（当远端 `dingtalk_enabled === true` 时显示）、**粘贴已有 PAT**（高级兜底）；
     - 若远端 `needs_mode_choice` 或 `needs_setup` 为真：提示「服务端尚未初始化，请先在浏览器打开完成首次引导」并提供一键打开链接。
   - 完整支持在一个桌面端内无缝混连**本机独立模式（Local）+ 单人自托管档案 + 多用户团队档案**。

### 2.3 自托管文档补齐

1. 更新 `README.md` 与 `README.zh-CN.md` 的自托管章节：
   - 清晰列出 **单人模式（Single-user）vs 多用户模式（Multi-user）** 的适用场景、开局引导流程与环境变量锁定方式（`ASKIFY_AUTH_MODE` / `ASKIFY_TOKEN`）；
   - 清晰列出 **SQLite（默认零依赖）vs PostgreSQL（`ASKIFY_DB_DRIVER=postgres` + `ASKIFY_DATABASE_URL`）** 选型对照；
   - 补充 **桌面端与 CLI 多实例混连指南**（本机独立 + 个人单人服 + 公司多人服一键切换）并指向 `docs/deploy-multi-user-dingtalk.md`。
2. 开源卫生自检：确保文档、示例与测试中零私有主机名、零内网路径、零凭据字面量。

---

## 3. 验收标准

- [x] 全新非 loopback 自托管启动（未配 `ASKIFY_AUTH_MODE` / `ASKIFY_TOKEN` / 历史 `config.json`）进入开局引导，选「多用户」创建管理员或选「单人」生成 Token 均零重启生效并持久化；重复调用 `POST /api/auth/init-mode` 返回 `409`。
- [x] 本机 loopback 启动、已有 `config.json` 的旧单人实例、以及显式配置 `ASKIFY_AUTH_MODE` / `ASKIFY_TOKEN` 的实例均跳过开局引导，100% 零回归。
- [x] `POST /api/auth/token` 与桌面本地网关 `/_desktop/probe`、`/_desktop/auth/password-login` 在 Go `-race` 单测中完整覆盖（含单人服、多人服密码换 PAT、禁用账号拒绝、钉钉登录开关探测）。
- [x] 桌面端 `DesktopProfilesSection` 与 `setup_page` 支持按远端模式自适应展示连接表单，Playwright E2E 覆盖全新自托管开局选模式流程。
- [x] `README.md`、`README.zh-CN.md` 与 `docs/deploy-multi-user-dingtalk.md` 同步更新，通过 `go test -race ./...`、`golangci-lint`、前端 `biome` / `tsc` / `vitest` 与 `betterleaks` 检查。
