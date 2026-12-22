---
name: askify-explainer
description: "Generate interactive, zero-dependency single-file HTML visual explainers for codebases, architectures, algorithms, protocols, or diffs using a lightweight reusable kit. Use when 用户要求图解项目或代码架构、做交互可视化页面解释原理、把复杂流程或 diff 讲清楚、或生成单文件交互讲解页。"
compatibility: Requires python3 (standard library only); optional askify CLI for pushing the compiled HTML to the Askify workbench.
---

# askify-explainer

把复杂代码、架构、协议或算法压缩成**零外网依赖的单文件交互图解页**，让模型把算力集中在「把原理讲透」而不是重复手写 CSS 和交互脚本。

## 分工边界

- **本 Skill 负责**：调研源码/事实、设计图解结构、编写极简 `*.src.html`、编译为离线单文件 HTML，并在目标环境可用时交给交付通道展示；若无外部交付工具，直接输出本地单文件 HTML 路径供浏览器打开。
- **交付与 HITL 队列**：推送到 Askify 工作台、等待回执或对外分享归对应交付 Skill；若未安装或本机无 `askify`，直接返回编译后的本地 HTML 文件路径即可。
- **长期课程体系**：多会话间隔重复学习工作区归教学类 Skill，本 Skill 聚焦单次高信息密度的交互可视化讲解。
- **口径冲突**：视觉与工程事实均以目标项目既有代码与规范为准。

## 核心设计铁律（超越纯文字的 3 板斧）

1. **首屏见图（Figure-First）**：第一屏必须是**核心结构 SVG 图 + 一句话总纲**，禁止上来铺三大段背景文字。
2. **图文双向联动高亮（Linked Hover）**：把 SVG 区域包裹在 `data-link-scope` 内；图节点标 `data-node="id"`、连线标 `data-edge="id"`，正文术语或卡片标 `data-highlight="id"`（支持逗号分隔多 ID），悬停或点击即可双向高亮。
3. **动态流程必须用单步推演器（Stepper）**：涉及请求链路、状态机、并发或算法执行步骤时，用 `data-stepper` 做 `上一步 / 下一步` 交互推演（每个面板用 `data-lit="n1,e1"` 联动点亮对应 SVG 节点与路径），禁止写成冗长编号段落。
4. **代码级真实溯源（克制不堆大段源码）**：解释具体项目时，先读源码核实模块与路径，在关键卡片中标注真实相对路径（`<span class="ex-code-ref">path/file.go</span>`），禁止凭印象编造文件名或流程，也不要把大段无高亮源码塞进图解页干扰阅读。

## 执行步骤

1. **摸清事实**：阅读目标源码、配置或资料，提炼「1 句总定位 + 1 张核心结构图 + 1–2 条动态主链路 + 关键边界/约束」。
   - 完成条件：每个待画节点和步骤都能对应到已核实的源码或事实。
2. **编写极简源文件 `*.src.html`**：
   - 将文件写到用户指定目录或当前工作区合适路径（不写入本 Skill 安装目录）。
   - 页面头部放 `<!-- @kit:css -->`，底部放 `<!-- @kit:js -->`，`<html lang="zh-CN" data-theme="sepia">` 默认采用护眼暖米主题，并在顶栏提供 `data-theme-pick="sepia|sheet|darkroom"` 切换按钮。
   - 只写语义 HTML、内联 SVG（使用 `var(--askify-*)` 语义色，绝不写死刺眼白底）和必要内容，不重复手写排版 CSS 或切换/高亮/步进脚本。
   - 若某页确实需要额外定制 CSS/JS，可写成同目录相对文件，编译时会自动内联。
   - 完成条件：源文件包含首屏图解、至少一处双向联动高亮或单步推演器，且无外部 CDN 链接。
3. **编译为离线单文件 HTML**：
   ```bash
   python3 -B "<skill-dir>/scripts/build_explainer.py" <topic>.src.html -o <topic>.html
   ```
   - 脚本会自动注入 `assets/explainer-kit.css`、`assets/explainer-kit.js` 并内联本地相对 CSS/JS，产出 100% 离线可双击打开的单文件 HTML。
   - 完成条件：退出码为 `0` 且目标单文件存在、大小合理。
4. **交付展示**：
   - 若本机检测到 `askify` 可用且服务在线：按场景选择推送方式——长效知识讲解优先用 `askify artifact push`（或用户明确想立即弹窗查看时用 `askify push --title ... --file <topic>.html`）；
   - 若无 `askify`：直接返回单文件相对路径供用户浏览器打开。
   - 完成条件：用户在工作台或本地路径可直接打开查看，且对话中附带 2–3 句精简导读。

## Kit 标记速查

- **皮肤切换**：`data-theme-pick="sepia|sheet|darkroom"`（自动兼容 URL `?theme=...` 与宿主 `postMessage`）。
- **图文联动**：父容器 `data-link-scope`，图元 `data-node="a"` / `data-edge="a"`，文字或卡片 `data-highlight="a"`（可写 `"a,b"`）。
- **单步推演**：容器 `data-stepper`，步骤按钮 `data-step-btn`，翻页按钮 `data-step-prev` / `data-step-next`，计数 `data-step-counter`，面板 `data-step-panel data-lit="n1,e1"`。
- **选项卡**：容器 `data-tabs`，按钮 `data-tab-btn="id"`，面板 `data-tab-pane="id"`。
