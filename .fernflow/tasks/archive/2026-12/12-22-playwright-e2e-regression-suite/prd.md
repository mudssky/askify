# 浏览器端到端（Playwright E2E）核心流程回归与自动截图统一

## 1. 目标

对照 `/project-standards`（`technology-stacks.md` 指定 Playwright 为浏览器端到端回归标准），针对纯 Vitest 单测难以覆盖的真实浏览器交互建立轻量、快速、稳定的 Playwright E2E 回归套件，并统一替代手写 CDP 截图脚本。

## 2. 核心覆盖场景（高价值冒烟集，控制在 1 分钟内跑完）

1. **审阅与全屏沉浸闭环**：
   - 多方案 Ask 选项预览进入真全屏 → 顶部居中 HUD 1.6s 自动收起 → 悬停/点击展开切换同组方案 → 拖拽停靠吸附记忆 → 退出后聚焦同步；
   - 改前/改后卷帘拖拽对比与截图画框批注（`1/2/3` 坐标回传）。
2. **公开分享域硬隔离与投票闭环（`/s/{code}`）**：
   - 带主 Token 的服务端环境下，未登录访客访问 `/` 与 `/api/items` 返回 `401`，访问 `/s/{code}` 正常渲染；
   - `#code=` 免输直达链接自动静默解锁并抹除地址栏参数；
   - 访客提交投票 → 杂志进度条揭晓 → 改票覆盖不重复计数 → 一次性拍板自动锁定；
   - 所有者端打开全员明细、行内标记匿名设备别名并刷新验证持久化。
3. **官网与 README 高清双主题实机截图统一生成**：
   - 将现有 `scripts/capture-screenshots.sh` 的 CDP 手写逻辑收敛到 Playwright 截图脚本，确保产品界面更新后一条命令复现最新高清双主题截图。
4. **Go 侧顺手技术债收敛（可选同批评估）**：
   - 按 `project-standards/go-libraries.md` 评估将 `internal/server/mcp.go` 迁移到官方 `github.com/modelcontextprotocol/go-sdk`、用 `golang.org/x/time/rate` 替换手写限流桶，以及为 `askify share create --qr` 接入 `github.com/mdp/qrterminal/v3` 终端扫码。

## 3. 验收标准

- [x] `web/` 接入 Playwright 配置与核心 E2E 冒烟用例，支持针对临时隔离 `askify serve` 一键执行并接入 CI；
- [x] 核心交互（全屏 HUD、公开分享隔离与投票、画框批注、产物中心虚拟目录路径深链）回归全绿；
- [x] 高清双主题产品截图可通过 Playwright 脚本一键复现；
- [x] `askify share create --qr` 接入 `github.com/mdp/qrterminal/v3` 终端半块字符二维码输出（含单测且不污染 `--json`）。

## 4. 实际交付与验证记录（2026-12-22）

- **Playwright E2E 回归套件**：新增 `web/playwright.config.ts`、`web/vitest.config.ts`、`web/e2e/global-setup.ts`、`web/e2e/global-teardown.ts`、`web/e2e/helpers/{chromium,server}.ts` 与 3 组 4 条核心冒烟用例（`review-fullscreen-and-annotate.spec.ts`、`public-share-isolation.spec.ts`、`artifact-folders.spec.ts`）；接入 `Makefile`（`make test-e2e` / `make screenshots`）与 `.github/workflows/ci.yml`（`web-e2e` Job）。
- **E2E 首轮即捕获并修复的 2 个真实 UI 缺陷**：
  1. `web/src/components/AskCard.tsx`：选项预览 `MediaAssetRenderer` 原 `key` 包含 `focusedOpt?.key`，导致在真全屏 HUD 切换同组方案时组件被卸载重挂、意外退出全屏；改为稳定槽位 key 后切方案保持真全屏连续流畅。
  2. `web/src/components/CompareStage.tsx`：卷帘（Wipe）紧凑模式下的纯图标“画框批注”按钮缺少 `aria-label` 与 `title`，已补齐无障碍标签与悬浮提示。
- **双主题高清截图统一**：新增 `web/e2e/capture-screenshots.mjs` 并重写 `scripts/capture-screenshots.sh`，移除手写原生 CDP WebSocket 胶水，验证输出 4 张 `2880×1800`（2x DPI）双主题 PNG。
- **Go 侧技术债闭环**：`internal/server/mcp.go`（官方 `modelcontextprotocol/go-sdk`）与 `x/time/rate` 已在前序 `12-22-go-stack-cobra-chi-and-mcp-sdk` 完成；本任务收尾补齐 `askify share create --qr`（`github.com/mdp/qrterminal/v3`）及 `cmd/askify/share_test.go` 回归单测。
- **实测结果**：`golangci-lint run --new-from-rev=origin/main ./...`（0 issues）、`go test -race ./...` 全绿、`desktop` Windows `go vet` & `go mod verify` 通过、`pnpm typecheck` & Vitest（28 files / 121 tests）全绿、`ASKIFY_E2E_REBUILD_WEB=1 pnpm test:e2e`（4 passed，含重新构建 23.3s）。
