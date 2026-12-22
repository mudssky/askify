# macOS 桌面端真机验收与正式公开发版检查单

## 1. 目标

在开源工程基建（`12-22-oss-engineering-readiness`）完成后，于正式公开仓库与首个 GitHub Release 打标前，完成 macOS 桌面端真机验收与最终公开发布检查。

> 说明：开源工程基建（CI/Release/社区文档/版本注入/开箱脚本）已拆分至 `12-22-oss-engineering-readiness` 先行落地；截图/GIF/宣传视频/官网已拆分至 `12-22-oss-showcase-media-and-site` 后置到核心爆点完成后执行。

## 2. 核心清单

1. **macOS 桌面端真机验收**：
   - 在 macOS 实机验证 `make desktop-mac` 打包、ad-hoc 签名、系统托盘菜单、原生通知与居中置顶浮窗/托盘角入场动效（含全屏 Space 与多显示器场景）；
   - 验证桌面自更新在 macOS 上的下载、SHA-256 校验与替换流程。
2. **正式公开发版检查单（Go-Live Checklist）**：
   - 核对 GitHub Public 仓库配置（分支保护、Required Checks、Topics、Description、License 识别）；
   - 最终复跑 `betterleaks` 全历史体检与公开发布 Tag 演练（验证 `.github/workflows/release.yml` 产出全平台二进制、GHCR 多架构镜像与 `SHA256SUMS.txt`；国内下载走 `12-22-npm-package-and-cn-mirror-distribution` 的 npm/npmmirror 零成本方案，不额外维护 Gitee 或 Docker 国内镜像）；
   - 确认 `CHANGELOG.md` 首个公开版本节与 Release Notes 内容。

## 3. Status

- 当前阶段：`in_progress`（2026-12-22 已完成自动化公开发布前预检：
  - [x] `betterleaks git` 全历史扫描（8.92 MB）：`no leaks found`；
  - [x] `CHANGELOG.md` 补齐 v0.4–v0.6 全部已交付功能摘要；
  - [x] 清洗测试文件中的私有域名/主机名占位符（`askify.internal` → `askify.example.com`，`disk:ser8` → `disk:node-1`）；
  - [x] 核对开源工程件齐全（`LICENSE` / 中英文 `README` / `SECURITY` / `CONTRIBUTING` / `ci.yml` / `release.yml` / `site/` / `npm/askify/`）；
  - [ ] 待真机完成：macOS 实机验证桌面自更新、托盘/顶栏多实例切换与全屏 Space 浮窗；
  - [ ] 待拍板执行：对齐版本号、切换 GitHub Public 仓库配置并打首个公开 Release Tag）。
