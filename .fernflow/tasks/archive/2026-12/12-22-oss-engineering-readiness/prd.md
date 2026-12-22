# 开源仓库工程基建、自动化发布与开箱体验准备

## 1. 目标

在展示素材（截图 / GIF / 演示视频）与官网宣发之前，先把 `askify` 公开开源仓库的**工程侧基建**一次性打牢，确保外部开发者 clone 或下载 Release 后 5 分钟内即可顺滑运行、构建与参与贡献，同时避免发版阶段踩版本注入、跨平台构建或开源合规的坑。

## 2. 核心交付清单

1. **开源社区标配与安全文档**：
   - `CONTRIBUTING.md`：开发环境要求（Go / Node / pnpm）、本地启动与 `make qa` 质量门禁、前端与 Go 测试边界、i18n 多语言贡献步骤、PR 提交规范。
   - `SECURITY.md`：漏洞私密披露流程，以及 `askify` 的核心安全模型说明（回环免鉴权 vs 跨机 Token/Cookie 鉴权、路径白名单与符号链接防护、外部源只读边界）。
   - `CHANGELOG.md`：采用 Keep a Changelog 格式沉淀当前 `Unreleased` 核心特性基线，为首个公开 `v0.x` Tag 做好准备。
   - `.github/ISSUE_TEMPLATE/`（`bug_report.yml`、`feature_request.yml`、`config.yml`）与 `.github/PULL_REQUEST_TEMPLATE.md`。
2. **版本号注入统一与 CI / Release 自动化**：
   - 修复 `cmd/askify/main.go` 中 `const version` 改为 `var version`，在 `Makefile`、`Dockerfile`、`desktop/scripts/build-macos-app.sh` 统一支持 `-ldflags "-X main.version=..."` 注入。
   - 补齐 `.github/workflows/ci.yml` 中的 `desktop-check` 任务（校验 `desktop/go.mod` 与 Windows 零 CGO 交叉编译），防止桌面壳回归。
   - 新增 `.github/workflows/release.yml`：支持 `v*` Tag 触发及 `workflow_dispatch` 干跑演练，自动构建多平台 `askify` 单二进制（Linux amd64/arm64、macOS amd64/arm64、Windows amd64）与桌面端（Windows amd64、macOS arm64/amd64），生成 `SHA256SUMS` 并发布 GitHub Release（默认草稿/可配置）。
3. **开箱体验与中英文文档对齐**：
   - 新增标准开箱即用的 `compose.example.yml`（单容器零私有配置部署示例）。
   - 新增零额外依赖的离线体验脚本 `scripts/demo.sh`（调用本地 `askify` 一次性演示 Ask 拍板、改前/改后 SVG 对比、交互式 HTML 原型与非阻塞 Notify 通知）。
   - 同步更新 `README.md` 与 `README.zh-CN.md`：补齐 Docker 快速启动、最新已落地能力（统一产物库、截图画框批注、内置路线图、桌面窗口路由与动效）、移除过时路线图状态、挂接 `CONTRIBUTING.md` / `SECURITY.md` / `CHANGELOG.md`。
4. **开源卫生终检**：
   - 全仓（含工作树与 Git 历史）执行 `betterleaks` 零泄漏核验，确认源码、文档、脚本、CI 中零私有主机名、零内网地址、零个人绝对路径。

## 3. 明确不做（已拆分后置）

- 高清截图、GIF、演示视频与项目官网/文档站 → 拆分至 `12-22-oss-showcase-media-and-site`（待核心爆点功能完成后统一制作）。
- macOS 实机签名/通知/全屏 Space 验收与最终 Public 仓库推送 → 留在 `12-21-macos-verification-and-oss-launch`。

## 4. 验收标准

- [x] `CONTRIBUTING.md`、`SECURITY.md`、`CHANGELOG.md`、`compose.example.yml`、`scripts/demo.sh` 及 `.github/` 模板与 `release.yml`（含 `windows/arm64` CLI 与 GHCR 多架构 Docker 镜像）完整就绪。
- [x] `askify --version` 支持构建期 `-ldflags "-X main.version=..."` 注入并有单元测试覆盖。
- [x] 静态嵌入瘦身（KaTeX `.woff2` 裁剪 + `web/dist/assets/*.{js,css,svg}` 预压缩 `.gz` + Go 透明直出/解压与单测）落地生效。
- [x] `make qa`、`make desktop-check`、`scripts/demo.sh` 离线冒烟与 `betterleaks` 工作树/历史扫描全部通过。
