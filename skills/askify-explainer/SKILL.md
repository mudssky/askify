---
name: askify-explainer
description: "Generate interactive, zero-dependency single-file HTML visual explainers for technical deep-dives, executive/colleague briefings, ELI5 plain-language walkthroughs, diff reviews, or slide-style presentations using a lightweight reusable kit. Use when 用户要求图解项目或代码架构、做交互可视化页面解释原理、给领导汇报或给非技术同事宣讲、用 ELI5 大白话讲清楚复杂机制、对比改造前后 diff、做投屏讲解页、或生成单文件交互讲解页。"
compatibility: Requires python3 (standard library only); optional askify CLI for pushing the compiled HTML to the Askify workbench.
---

# askify-explainer

把复杂代码、架构、协议、方案或改造压缩成**零外网依赖的单文件交互图解页**，既支持研发向技术深潜，也支持面向领导、跨部门同事与零基础受众的通俗汇报和 ELI5 类比讲解，让模型把算力集中在「按受众讲透」而不是重复手写 CSS 和交互脚本。

## 分工边界

- **本 Skill 负责**：核实源码/事实、按受众选定讲解视角、编写极简 `*.src.html`、编译为离线单文件 HTML，并在目标环境可用时交给交付通道展示；若无外部交付工具，直接输出本地单文件 HTML 路径供浏览器打开。
- **交付与 HITL 队列**：推送到 Askify 工作台、等待拍板回执或生成对外外链归对应交付 Skill（如 `askify`）；若未安装或本机无 `askify`，直接返回编译后的本地 HTML 文件路径即可。
- **长期课程体系**：多会话间隔重复学习工作区归教学类 Skill，本 Skill 聚焦单次高信息密度的交互可视化讲解。
- **口径冲突**：工程与业务事实均以目标项目既有代码、配置与文档为准。

## 受众视角与按需叠加

**默认严格一页一个视角**，避免同时维护多套图导致错位或信息过载；**仅当用户明确要求「一页多视角 / 同时给研发和老板看」时**，才在顶层用 `data-tabs` 拆分视角。

### 1. 主视角（3 选 1，决定抽象层级与语言风格）

| 主视角 | 适用受众与场景 | 表达与内容重点 |
|---|---|---|
| `tech`（默认） | 研发、架构师、Code Review、源码梳理 | 模块架构图 + 链路/状态机 Stepper + 真实源码路径（`.ex-code-ref`）与工程约束。 |
| `brief` | 领导汇报、产品/设计/运营等跨部门同事宣讲 | **结论与价值先行**，用业务流或前后对比图替代内部模块图，默认隐藏源码路径，必要术语顺手转译为业务影响；面向领导偏重「痛点 → 收益 / 成本 / 风险 / 拍板点」，面向同事偏重「全链路协作 / 职责边界 / 变化点」。 |
| `eli5` | 完全零技术背景的老板、客户、外行朋友，或 1 分钟快速建立直觉 | **生活化类比驱动**（如餐厅后厨、快递中转站、图书馆借书等日常画面映射核心机制），严禁未解释的技术黑话与缩写，零代码路径，追求一眼拍大腿听懂。 |

### 2. 按需叠加开关（不提不启用，可与任意主视角组合）

- **`+ diff`（变更对比）**：涉及 PR、架构改造或版本升级时启用；用 `.ex-grid-2` 与 `.ex-chip` 呈现「改前 vs 改后」结构差异、影响面与回滚边界（如 `tech + diff` 做重构评审，`brief + diff` 给领导讲改造收益）。
- **`+ external`（对外脱敏）**：发给客户、甲方或外部公开场合时自动生效；严禁出现内部项目代号、源码路径、内网地址或未收敛的内部技术债，只保留可见交付成果与改前/改后效果对比。
- **`+ deck`（投屏讲演）**：用于开会共享屏幕或现场宣讲时启用；在 `<html>` 上附加 `data-density="deck"` 放大字号与留白，严格「大图少字」（每步 ≤ 3 条短句），把 `data-stepper` 当幻灯片按 `← / →` 逐页推进。

## 核心设计铁律（超越纯文字的 4 板斧）

1. **首屏见图（Figure-First）**：第一屏必须是**核心结构/业务/类比 SVG 图 + 一句话总纲**，禁止上来铺三大段背景文字。
2. **图文双向联动高亮（Linked Hover）**：把 SVG 区域包裹在 `data-link-scope` 内；图节点标 `data-node="id"`、连线标 `data-edge="id"`，正文术语或卡片标 `data-highlight="id"`（支持逗号分隔多 ID），悬停或点击即可双向高亮。
3. **动态流程必须用单步推演器（Stepper）**：涉及请求链路、业务流程、状态机、类比故事或算法步骤时，用 `data-stepper` 做 `上一步 / 下一步` 交互推演（每个面板用 `data-lit="n1,e1"` 联动点亮对应 SVG 节点与路径），禁止写成冗长编号段落。
4. **真实事实溯源（按视角分级展示）**：**所有视角均须先读源码/资料核实事实，禁止凭印象编造**；`tech` 模式在关键卡片标出真实相对路径（`<span class="ex-code-ref" data-code-src="path/file.go:10-40">file.go:10-40</span>`，编译时加 `--root <repo-root>` 即可自动截取并内联对应源码片段，读者点击徽章就能直接在侧滑抽屉里看真实源码与复制，不用手动翻目录），`brief` / `eli5` / `+ external` 模式默认隐藏源码路径与内部实现细节，只呈现经核实的业务或类比结论。

## 执行步骤

1. **定视角与摸清事实**：根据受众选定 1 个主视角（研发向默认 `tech`；给领导/同事汇报宣讲用 `brief`；要求大白话/零基础/ELI5 用 `eli5`）及所需的叠加开关（`diff` / `external` / `deck`），阅读目标源码、配置或资料，提炼「1 句总定位 + 1 张核心图 + 1–2 条动态主链路 + 关键边界/结论」。
   - 完成条件：视角与开关明确，每个待画节点和步骤都能对应到已核实的源码或事实。
2. **编写极简源文件 `*.src.html`**：
   - 将文件写到用户指定目录或当前工作区合适路径（不写入本 Skill 安装目录）。
   - 页面头部放 `<!-- @kit:css -->`，底部放 `<!-- @kit:js -->`，`<html lang="zh-CN" data-theme="sepia">` 默认采用护眼暖米主题（启用 `+ deck` 时附加 `data-density="deck"`），并在顶栏提供 `data-theme-pick="sepia|sheet|darkroom"` 切换按钮。
   - 只写语义 HTML、内联 SVG（使用 `var(--askify-*)` 语义色，绝不写死刺眼白底）和必要内容，不重复手写排版 CSS 或切换/高亮/步进脚本。
   - 若某页确实需要额外定制 CSS/JS，可写成同目录相对文件，编译时会自动内联。
   - 完成条件：源文件符合所选视角与开关约束、包含首屏图解与至少一处双向联动高亮或单步推演器，且无外部 CDN 链接。
3. **编译为离线单文件 HTML**：
   ```bash
   python3 -B "<skill-dir>/scripts/build_explainer.py" <topic>.src.html -o <topic>.html [--root <repo-root>]
   ```
   - 脚本会自动注入 `assets/explainer-kit.css`、`assets/explainer-kit.js` 并内联本地相对 CSS/JS；当提供 `--root <repo-root>` 时，还会安全截取页面中声明的 `data-code-src="rel/path:start-end"`（或与真实文件匹配的 `.ex-code-ref`）源码片段打包进离线单文件，供内置源码抽屉随时点开查看。
   - 完成条件：退出码为 `0` 且目标单文件存在、大小合理。
4. **交付展示**：
   - 若本机检测到 `askify` 可用且服务在线：长效知识讲解优先用 `askify artifact push`（或立即弹窗查看时用 `askify push --title ... --file <topic>.html`）；若面向领导、跨部门同事或客户远程审阅，可顺手配合 `askify share create` 生成免密/提取码外链；
   - 若无 `askify`：直接返回单文件相对路径供用户浏览器打开。
   - 完成条件：用户在工作台、外链或本地路径可直接打开查看，且对话中附带 2–3 句匹配对应受众口吻的精简导读。

## Kit 标记速查

- **皮肤切换**：`data-theme-pick="sepia|sheet|darkroom"`（自动兼容 URL `?theme=...` 与宿主 `postMessage`）。
- **投屏排版**：`<html lang="zh-CN" data-theme="sepia" data-density="deck">`（仅 `+ deck` 投屏讲演时启用，放大字号与留白）。
- **图文联动**：父容器 `data-link-scope`，图元 `data-node="a"` / `data-edge="a"`，文字或卡片 `data-highlight="a"`（可写 `"a,b"`）。
- **单步推演**：容器 `data-stepper`，步骤按钮 `data-step-btn`，翻页按钮 `data-step-prev` / `data-step-next`，计数 `data-step-counter`，面板 `data-step-panel data-lit="n1,e1"`（支持全局键盘 `← / →` 翻页）。
- **选项卡**：容器 `data-tabs`，按钮 `data-tab-btn="id"`，面板 `data-tab-pane="id"`（仅按需或明确要求多视角时使用）。
- **源码抽屉**：给 `.ex-code-ref`（或任意元素）标 `data-code-src="rel/path.go:10-40"`（支持逗号分隔多段如 `:10-25,80-95`），编译时加 `--root <repo-root>` 即可生成可点击查看的侧滑源码抽屉（支持上下文高亮、复制与 `Esc` / `←` / `→` 切换）。
