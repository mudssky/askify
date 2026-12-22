# macOS 桌面端真机验收与公开开源发布准备

## 1. 目标

在核心功能打磨完成后，完成跨平台桌面端验收与公开开源发布的最后准备，确保外部开发者 clone 或下载 Release 后 5 分钟内丝滑上手。

## 2. 核心清单

1. **macOS 桌面端真机验收**：
   - 在 macOS 实机验证 `make desktop-mac` 打包、ad-hoc 签名、系统托盘菜单、原生通知与居中置顶浮窗交互（全屏 Space / 多显示器场景）；
   - 验证桌面自更新在 macOS 上的下载、校验与替换流程。
2. **高质量展示素材（README / Docs）**：
   - 录制 3–4 段精简 GIF / 高清截图：居中弹窗键盘流秒回、改前/改后卷帘对比与 HTML 多视口原型、暖纸护眼阅读模式、产物库与画框批注。
3. **开源合规与自动化发布**：
   - 全仓库敏感词、硬编码路径与历史提交体检；
   - 补齐 GitHub Actions 自动化构建发布（Linux/macOS/Windows `askify` 单二进制 + Windows/macOS 桌面端 + `SHA256SUMS`）；
   - 完善 `CONTRIBUTING.md`、中英文文档入口与快速体验 Demo 脚本。

## 3. Status

- 当前阶段：`planning`（第二梯队，待第一梯队核心能力成型后推进）。
