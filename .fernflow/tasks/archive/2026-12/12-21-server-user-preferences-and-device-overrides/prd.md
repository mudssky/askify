# 用户偏好服务端持久化与按 `user_id` 隔离（浏览器 / 多桌面端同步 + 本机覆盖层）

## 1. 背景与痛点

当前前端的外观排版（`appearance.ts`）、音效音量与场景开关（`sound.ts`）、提交快捷键等个人偏好全部只存放在浏览器 / WebView 各自的 `window.localStorage` 中，带来两个实际问题：

1. **跨端割裂**：在浏览器（`http://<server>`）调好暖纸主题、字号或音量，切到 Windows 桌面端（`http://127.0.0.1:41740`）或另一台 Mac 桌面端后完全不同步，容易产生「在设置里调了好像没生效」的困惑；
2. **面向 V3 多用户演进**：远期开启多用户团队模式（OIDC + 个人 PAT）时，个人偏好需要天然按用户隔离，不应混在全局 `mode.json` 里，也不应散落在客户端存储里。

---

## 2. 两层配置边界设计（核心原则）

明确区分「跟着**人**走的偏好」与「跟着**设备**走的覆盖」：

### 第一层：服务端用户偏好（按 `user_id` 持久化，全端同步）
单人模式下固定使用 `user_id = "default"`；V3 接入用户体系后由认证中间件自动注入登录用户的 `user_id`，**零表结构迁移**：

- **外观与阅读排版**：`themeMode`（`sepia` / `sheet` / `darkroom` / `system`）、`systemLightTheme`、`accentPreset`、`density`、`motion`、`fontScale`、`uiFontPreset` / `customUiFont`、`monoFontPreset` / `customMonoFont`、`markdownFontSize` / `markdownLineHeight` / `markdownWidth` / `markdownCodeWrap`、`defaultNavState`、`defaultCanvasTone`；
- **音效用户默认偏好**：`volume`（默认音量）、`onIncoming`、`onStepDone`、`onAllClear`（注：自定义上传音效绑定已在服务端 `mode.sounds` 中，后续可一并归入用户偏好或保持共享默认 + 个人覆盖）；
- **交互与工作流偏好**：`submitShortcut`（`ctrl_enter` / `enter`）、未来统一 Ask 的默认超时策略、看板自定义标签列等。

### 第二层：设备本机覆盖（留在 `localStorage` / 桌面端 `config.json`）
仅保留与具体物理机器或环境强相关的极少量覆盖项：

- **本机临时静音开关**（如工位电脑临时静音，不影响家里电脑的默认有声设置），以及可选的「本机音量覆盖」（未启用覆盖时跟随服务端用户默认音量）；
- **桌面端硬件/系统专属项**：远端连接地址、本机缓存目录与容量上限、本机勿扰开关、本机弹窗九宫格位置、低内存休眠策略（均保留在桌面端 `config.json` 中）。

---

## 3. 存储、接口与防闪烁同步方案

### 3.1 数据模型与接口（Go 后端）

- **SQLite 表结构**（`internal/core/sqlite.go`，同步扩展 `core.Repository` 接口便于未来 PostgreSQL 复用）：
  ```sql
  CREATE TABLE IF NOT EXISTS user_preferences (
    user_id    TEXT PRIMARY KEY,
    payload    TEXT NOT NULL,
    version    INTEGER NOT NULL DEFAULT 1,
    updated_at TEXT NOT NULL
  );
  ```
- **HTTP API**（`internal/server/server.go`）：
  - `GET /api/preferences`：返回当前 `user_id` 的完整偏好 JSON（若尚未落库，返回 `{ "exists": false, "preferences": null }` 供前端触发首次无感迁移）；
  - `PUT /api/preferences` / `PATCH /api/preferences`：支持整体更新或按分区合并更新（如只改 `appearance` 或 `sound`），递增 `version` 并通过 SSE 广播 `preferences.updated` 事件（仅携带 `user_id` 与 `version` 或更新后的偏好快照）。
- **身份解析预留**：封装 `resolvePreferenceUserID(r *http.Request) string`，当前恒返回 `"default"`，V3 接入用户上下文后直接读取已认证用户 ID。

### 3.2 前端防白屏首帧 + SSE 实时同步（`web/`）

1. **首帧零闪烁**：`localStorage` 保留为「只读引导缓存（Read-through Bootstrap Cache）」——页面与独立弹窗 `popup.html` 首帧仍同步从 `localStorage` 应用主题与字体，保证 0ms 无白屏；
2. **启动水合与首次无感迁移**：
   - 应用初始化时请求 `GET /api/preferences`；
   - 若服务端已有记录：以服务端为准更新内存态并回写本地引导缓存（桌面端同步刷新窗口原生底色）；
   - 若服务端尚无记录（`exists == false`）且本机 `localStorage` 已有用户改过的配置：静默 `PUT /api/preferences` 上报作为初始基线，老用户零感知升级；
3. **跨窗 / 跨端秒级联动**：
   - 修改设置时乐观更新本地 UI 与引导缓存，防抖（~200ms）写入服务端；
   - 收到 SSE `preferences.updated` 时，主窗、`popup-main.ts` 及其他已打开的浏览器/桌面端自动拉取并即时生效，无需刷新页面。

---

## 4. 实施分期

- **Phase 1（后端底座）**：`core.Repository` 与 SQLite `user_preferences` 表、`GET/PATCH /api/preferences`、SSE `preferences.updated` 广播与 Go 单元测试；
- **Phase 2（前端接入与迁移）**：`appearance.ts` / `sound.ts` / `App.tsx` / `popup-main.ts` 接入水合、首次迁移、防抖保存与 SSE 实时同步，并在 `SettingsView.tsx` 清晰标注「云端同步偏好」与「仅本机生效（如本机静音）」。

---

## 5. 待开工前确认细节

1. **音效音量归属**：默认音量同步到服务端（所有端一致），仅把「本机静音」留在本机；还是额外提供一个「本机独立音量覆盖」开关？
2. **桌面端主窗原生底色同步**：桌面端冷启动读取缓存底色时，保持现有桌面端 `config.json` 的主题底色镜像随服务端偏好同步更新即可，避免冷启动闪屏。

---

## 6. Status

- 当前阶段：`completed`（2026-12-21 已完成 SQLite `user_preferences` 表、`/api/preferences` 与 SSE `preferences.updated` 广播，以及主窗/独立弹窗首帧引导缓存与全端同步，已通过全量 Go race 与前端单测）。
