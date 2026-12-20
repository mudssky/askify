# 桌面壳防白屏与后台低内存策略：原生底色同步、首帧显现、软导航与可选 WebView 释放

## Goal

在 Wails v3 桌面壳与纯 Go 回环网关层彻底消除主窗/弹窗打开及跳转时的瞬间白屏，并在不改变默认秒开体验的前提下，向内存吃紧的设备提供可选的后台 WebView 释放与降载能力。

## Requirements

### 1. 桌面壳防白屏闭环（WebView2 / WKWebView）
- **原生窗体底色与当前皮肤同步**：
  - 在 `internal/core/config.go` 的 `DesktopConfig` 中新增持久化主题字段（如 `theme: sheet | sepia | darkroom`），通过 `/_desktop/api/prefs` 接收前端同步的有效皮肤。
  - `desktop/main.go` 与 `desktop/popup.go` 在创建或重建主窗、置顶弹窗时，按当前皮肤设置对应的原生 `BackgroundColour`（`sheet` `#f3f6f8` / `sepia` `#f1ece2` / `darkroom` `#0e1013`），消除暗色模式下系统默认白底或弹窗固定浅底导致的闪烁。
- **主窗「先隐身 → 首帧就绪再显现」**：
  - `desktop/main.go` 创建主窗时统一 `Hidden: true`（非 `--minimized` 场景下标记待显现）；前端首屏挂载并完成初始外观应用后，向回环网关发送 `/_desktop/api/main/ready` 通知桌面壳 `Show()` + `Focus()`。
  - 保留 1.2s–1.5s 超时兜底显现机制，确保对接旧版远端前端或异常网络时窗口绝不会永久隐身。
- **主窗已开时条目跳转走 SSE 软导航（免整页重载）**：
  - 当主窗已存在且处于当前网关工作台页面、用户点击系统通知或置顶弹窗跳转到指定 `item_id` 时，不再直接调用 `win.SetURL(gw + "/?item=...")` 触发整页刷新，改为通过回环网关 SSE 通道推送 `desktop.focus_item` 事件，前端直接切换选中条目并激活工作台标签；仅当主窗未加载/处于向导页或已休眠销毁时才通过 URL 导航创建加载。

### 2. 可选后台低内存策略（默认不释放，整合进统一设置页桌面区）
- **默认策略保持零体验损耗**：
  - 在 `DesktopConfig` 中新增 `background_memory_mode`（枚举：`keep` 默认 / `idle` / `aggressive`）、`idle_release_minutes`（`idle` 模式闲置分钟数，默认 5，可配如 2 / 5 / 15 / 30）以及 `popup_idle_release`（布尔，默认 `false`，可选开启弹窗隐藏后闲置 3 分钟自动销毁）。
  - **默认行为**：`background_memory_mode = keep` 且 `popup_idle_release = false`，保持现有「关闭到托盘仅隐藏、随时秒开」的极速体验，不强制释放。
- **主窗 WebView 按需释放与无感重建**：
  - `idle` 模式下主窗隐藏到托盘后启动防抖计时器，超过设定分钟数且窗口仍不可见时安全关闭并销毁主窗 WebView 实例；`aggressive` 模式下关闭到托盘后立即销毁主窗 WebView；期间若用户重新唤起主窗则取消计时器。
  - 销毁主窗后，纯 Go 控制面（托盘图标/角标、SSE 事件流、系统通知、置顶弹窗、本地回环网关与磁盘缓存）必须 100% 持续正常工作。
  - 用户通过托盘菜单、Dock 点击、二次启动单实例唤醒或点击弹窗/通知「打开主窗」时，按需重建主窗（走本地缓存 + 防白屏首帧显现），并自动恢复上次离开时的标签页、工作区选择与主要视图状态（由前端写入 `localStorage`）。
- **前端可见性降载 + Go 运行时内存归还 + 状态可观测**：
  - 前端监听 `visibilitychange`，在页面不可见且超过短宽限期后卸载非活跃重型预览（如离屏原型 iframe）以降低常驻占用。
  - Go 侧在销毁主窗/弹窗 WebView 或手动触发释放后调用 `debug.FreeOSMemory()`；评估合理的 `debug.SetMemoryLimit` 软上限避免堆膨胀。
  - 在 `/_desktop/api/status` 返回主窗/弹窗 WebView 状态（`active` / `released`）及当前后台内存策略；在 `SettingsView` 桌面端设置区提供策略选择器、状态展示及「立即释放后台内存」手动按钮（隐藏状态下可由托盘菜单或设置页触发弹窗回收）。

## Verification Strategy

- **Go 单元测试**（`go -C agents/agent-bench test -race ./...`）：
  - `DesktopConfig` 新字段默认值（确认默认 `keep`、`popup_idle_release=false`）、边界值校验与 JSON 持久化兼容旧配置文件；
  - `internal/desktop/` 回环网关 `/_desktop/api/main/ready`、偏好更新 `/_desktop/api/prefs`、SSE `desktop.focus_item` 广播及主窗/弹窗闲置释放状态机（含唤起取消计时器与并发安全测试）。
- **前端单元测试**（`pnpm --dir agents/agent-bench/web test`）：覆盖 `desktop.focus_item` 软导航处理、视图现场恢复存取与后台策略配置提交。
- **真机人工核验**（Windows WebView2 / macOS WKWebView）：
  - `darkroom` 主题下冷启动主窗、点击系统通知/弹窗跳转条目，肉眼确认无白屏闪烁且免整页重载；
  - 默认配置下关闭到托盘再打开保持秒开；切至 `idle` / `aggressive` 并开启弹窗闲置回收后，在任务管理器 / 活动监视器验证 WebView 进程释放与内存显著回落，同时验证托盘通知、置顶弹窗与重新打开主窗恢复现场均正常。

## Acceptance Criteria

- [x] 主窗与置顶弹窗按同步后的皮肤设置原生 `BackgroundColour`，且主窗通过 `Hidden: true` + `/_desktop/api/main/ready`（含 1.5s 超时兜底）首帧就绪后再显现，消除暗色模式下启动白屏。
- [x] 主窗已处于工作台时，点击弹窗或系统通知跳转指定条目通过回环网关 SSE（`/_desktop/api/events`）软导航切换，不触发整页白屏重载。
- [x] 桌面端默认策略为 `keep`（不释放），保持既有极速唤起体验；用户可在统一设置页自由切换 `keep` / `idle`（可配闲置时长）/ `aggressive` 及弹窗闲置自动回收开关，并查看 WebView 存活状态与手动释放。
- [x] 开启释放策略并释放主窗 WebView 后，纯 Go 托盘、SSE 监听、系统通知与置顶弹窗持续正常；重新打开主窗可按需重建并从 `localStorage` 恢复上次所在视图。
- [x] 全量 Go（`-race`）、前端单测（25/25）、Vite 构建、`abench` 与 Windows 桌面壳交叉编译均通过，根目录 `go.mod` 保持零 Wails / CGO 依赖。
- [x] macOS 真机原机编译签名运行并验证 `/_desktop/api/status` 返回新字段及连接正常。

## Delivery & Spec Review

- **本地提交（`agents/agent-bench`）**：`170449e`、`f009c84`
- **规范**：无需更新 — 严格遵循 `AGENTS.md` 单一控制面、零 Wails JS 绑定与桌面子模块隔离红线，`task spec match` 未命中需要修订或淘汰的活跃规范。
