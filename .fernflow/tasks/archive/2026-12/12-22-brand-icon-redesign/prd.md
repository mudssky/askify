# Askify 品牌图标重设计讨论（Web / 桌面端 / 托盘全套视觉标识）

## Goal

更名 `Askify` 后的全新品牌图标与多端视觉标识讨论：替换旧 `agent-bench` 时期沿用的青蓝分栏方块图标与顶栏 `ab` 占位文字徽标，设计一套既契合「Ask / 审阅 / 拍板」产品心智、又与三套工作纸主题（Sheet / Sepia / Darkroom）协调统一的开源品牌图标，并落地到 Web、macOS、Windows 与托盘全端。

## Current State（现状盘点）

1. **桌面端主图标**：沿用 `agent-bench` 时期圆角青蓝底 + 白色分栏几何块图标（偏“工作台/看板布局”意象，与 `Askify` 名称辨识度弱）。
2. **顶栏品牌徽标**：`web/src/components/AppTopBar.tsx:188-193` 仍残留早期 `ab` 字母方块占位。
3. **Web Favicon & 托盘图标**：需统一成同一套视觉符号，且兼顾 16×16 / 22×22 极小尺寸（macOS 菜单栏单色 Template 图标、Windows 浅/深色任务栏、浏览器标签页）。

## Discussion Directions（待讨论的视觉方向）

1. **方向 A：字母标 × 问答/拍板隐喻（Lettermark `A`）**
   - 以极简几何 `A` 为骨架，融入「气泡 / 勾选 / 对焦窗」之一作为负空间记忆点，开源识别度高、缩小到 16px 依然锐利。
2. **方向 B：审阅对比 × 拍板印章（Split / Decision Mark）**
   - 保留“一分为二对比 + 确认选中”的视觉语义，比旧分栏块更精炼、有主次焦点（例如左侧微弱、右侧高亮确认或卷帘斜切）。
3. **方向 C：柔和对话气泡 × 亮起信号（Ask Ping / Beacon）**
   - 呼应“多 Agent 遇到分叉向人类轻柔提问”的桌面弹窗体验，视觉更轻盈亲和，适合做桌面角标与未读态徽章（可与红点/数字叠加）。
4. **配色与材质基调**：
   - 是否延续现有克制石板青/墨蓝主色（适配 `DESIGN.md` 工作纸审美），还是在 macOS Big Sur+ Squircle 规范下采用温润微渐变 / 纸感立体高光？

## Round 1 Decision（2026-12-22 已收敛）

- **选定核心方向**：**方案 A · 字母 A × 拍板折笔（Lettermark Check）**
  - 用户评语：A 更有品牌感、更大气，且在 macOS 菜单栏托盘里视觉清晰耐看（相比之下 B 偏具象应用感）。
- **选定主色调**：**暖纸森绿（`#1f6f54` 系深森绿渐变）+ 暖琥珀金（`#fcd34d`）点缀**，与 Askify 工作纸审美契合且在开发工具生态中极具辨识度。
- **下一步（Round 2 精修定稿）**：围绕「A × 暖纸森绿」制作 4 个笔触/构图/材质精修变体并排确认，定稿后统一生成全端资产（SVG / Favicon / 顶栏 Logo / `.icns` / `.ico` / 托盘三态 PNG）。

## Round 2 & Round 3 Final Decision（2026-12-22 最终定稿）

- **Round 2 骨架定稿**：**A2 · 破框飞勾动感版**（字母 `A` 骨架 + 右上破框折笔飞勾）
- **Round 3 配色同屏比选定稿**：在 4 套配色（深森绿 / 工作纸青蓝 / Go 科技青 / 纯净白底）中最终拍板 **方案 2 · 工作纸青蓝（`#24839b → #1b6c80 → #104452` + 纯白 `#ffffff` A 骨架 + 冰青薄荷 `#5eead4 → #cffafe` 破框飞勾）**，与 Askify 默认 Sheet 主题主色 `#1b6c80` 保持 100% 视觉同源，避免亮青的廉价感与暖橙黄在冷调工作纸界面里的跳色感。
- **顶栏主题联动**：应用内顶栏 `<AskifyMark />` 由 `web/src/tokens.css` 的 `--askify-mark-*` 语义变量驱动，自动随 `Sheet`（青蓝 + 冰青薄荷）、`Sepia`（森绿 + 暖琥珀金）、`Darkroom`（深炭玻璃 + 翡翠绿）三套皮肤联动换色。
- **落地策略**：全端替换（Web / 桌面端 / 托盘三态 / macOS `AppIcon.icns`）并重新构建发布上线。

## Deliverable Surface Checklist（已落地）

- [x] `web/public/favicon.svg` / `favicon.ico`（16/32/48px）/ `apple-touch-icon.png`（180px）并接入 `web/index.html` 与 `web/popup.html`（`theme-color: #1b6c80`）
- [x] `web/src/components/AskifyMark.tsx` 主题联动品牌 SVG 组件（消费 `web/src/tokens.css` 中 `--askify-mark-*` 变量）并替换 `web/src/components/AppTopBar.tsx` 残留的 `ab` 占位块
- [x] `desktop/assets/appicon.svg` & `appicon.png`（1024×1024，含 macOS 原生 Squircle 安全边距）并更新 `desktop/scripts/build-macos-app.sh` 支持 `@2x` Retina `AppIcon.icns`
- [x] 桌面端系统托盘三态图标：`desktop/assets/tray-mac-template.png`（44×44 单色 Template）、`tray-light.png`（64×64 深青蓝 `#155868` + 青绿 `#0d9488`）、`tray-dark.png`（64×64 纯白 `#ffffff` + 薄荷 `#5eead4`）

> 可选后续（公开开源前另建项补齐）：Windows `.syso` PE 图标资源嵌入与 GitHub Social Preview 横幅。

## Next Step（建议推进方式）

1. 先聊定偏好的视觉意象（方向 A / B / C 或混合）与色彩风格；
2. 用 SVG 生成 3–4 组真实多尺寸预览（含 macOS Dock 模拟、16px 托盘模拟、浅/深色顶栏模拟），通过 `askify ask` 推送到工作台进行并排交互对比拍板；
3. 选定后一次性生成全端图标资产并提交发布。
