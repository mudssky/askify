# 统一 Ask 入口升级：浮窗连问、Note 批注、超时自动放行、富媒体对比与 JSON 契约

## 1. 背景与定位收敛

经过首轮讨论，本任务的定位进一步收敛为一次**以 `abench ask` 为中心、以桌面置顶浮窗为主操作面**的体验升级：

- **对 Agent 侧减负**：日常交互式编程中，Agent 在聊天窗口本身就会沟通进度，单向 `notify` 多数时候用不到，而让 Agent 在 `ask` / `push` / `notify` 之间反复做工具选择反而增加心智负担。把视觉验收与多方案看图比选自然融合进 `ask` 后，**Agent 平时只需要记住 `abench ask` 这一个主力入口**（`push` / `notify` 保留向后兼容与脚本/后台长任务场景）。
- **对人类侧提效**：日常高频操作主要发生在**桌面置顶浮窗（`popup-main.ts`）**，而不是每次切回主窗口。因此单题秒回、纯文字连问、轻量 Note 与超时倒计时都应以浮窗为一等公民设计，仅在需要大图并排/卷帘对比或深度 HTML 交互时无缝展开到主窗且保留已答进度。

### 当前现状基线

- `internal/core/types.go`：`AskSpec` 仅支持单题（`Options / MultiSelect / AllowFreeText`），`AskOption` 无富媒体 `Preview`，`Feedback` 仅含单组 `SelectedOptions` 与单一 `Comment`，无超时自动放行机制；
- `cmd/abench/main.go` & `internal/server/mcp.go`：CLI 仅支持 `-o "k:label|desc"` 重复传参，无统一 JSON 输入；
- `web/src/popup-main.ts`（零 React 独立弹窗入口）：当前仅支持单题 1–4 项单选快回，不支持连问步进、轻量 Note、倒计时暂停与缩略图预览。

---

## 2. 已确认的核心产品方向

### 方向 A：对标 Claude Code 的快节奏连问 + 超时自动兜底（Timeout Auto-Proceed）

1. **交互节奏（零多余点击）**：
   - **单题单选（未在编辑 Note）**：点击选项或按数字键 `1–4` **选中即立即回复**（与 Claude Code 及当前浮窗一致），绝不强迫多点一次确认；
   - **多题连问（1–4 题一卡）**：
     - 顶部紧凑显示题签/进度（如 `1/3 认证方式`、`2/3 缓存策略`、`3/3 视觉方案`），支持随时点击回改；
     - 每道单选题选中后自动切到下一题；用户点击备注图标或按 `N` 展开 Note 时暂停自动切题，写完按 `Enter` 继续；
     - 答完最后一题时，按确认提交（或在最后汇总行一眼核对各题结果后一键 `Enter` 提交），一次回传整组结构化答案。
2. **异步超时自动处理（Async Timeout Auto-Proceed）**：
   - **解决痛点**：用户短暂离开工位或正在忙别的事时，既不想让 Agent 傻傻干等，也不想因为默认时间太短而没来得及看就被抢答；
   - **异步并行工作流（核心机制）**：
     - 当 Agent 还有其他不依赖该决策的工作可推进时，使用 `abench ask --no-wait --timeout 3m --on-timeout auto_recommended` 推送提问，并把 `abench wait <id>` 挂入后台任务，**主会话立即先去做其他事情**；
     - 阻塞强依赖场景也可前台直接等待；由于倒计时统一由**中心服务端**维护，前台等、后台挂 `wait`、或事后 `collect` 均共享同一份超时状态；
   - **时长与接管护栏**：
     - 默认超时设为人类从容可读的 **3 分钟（`180s`）**（可按需配置 `1m / 3m / 5m / 10m / 不超时`）；
     - 浮窗与主窗卡片底部显示温和的倒计时条；**一旦用户有任何交互（移动勾选、展开 Note、点击“暂停倒计时”），立刻中止倒计时，绝不抢答**；
     - 若全程无人响应，倒计时归零后由服务端自动按 `recommended` 项（若未标推荐则按首项或指定 `default`）生成结构化回执：`decision: "timeout_auto"`、`answered_by: "timeout"`，立即唤醒后台 `wait` 中的 Agent 按推荐方案继续执行，并在已处理记录中清晰标注「已超时按推荐项自动放行」供事后回看；
     - **安全红线**：携带 `--require-human`（破坏性/高风险操作）的条目**强制忽略超时自动放行**，必须等待人工显式确认。
3. **「回到对话聊聊」逃生舱（`decision: "discuss"`，对标 Claude `Chat about this`）**：
   - 明确区分三类自由文本意图，补齐部分 Harness（如 OMP）原生缺失的「退回讨论」路径：
     - **选中项 + 逐题 `Note`**：大方向认同选项，附带微调约束，Agent 拿到回执直接执行；
     - **自定义 `Other`**：不选预设项，直接给出明确替代方案，Agent 按用户文字执行；
     - **「回到对话聊聊」（`decision: "discuss"`，快捷键 `C`）**：选项都不满意或 Agent 理解前提有误——可快速附一句质疑或直接发送，**明确告知 Agent 暂不动工、回到聊天窗口重新探讨**。

### 方向 B：以屏幕居中置顶弹窗（`popup-main.ts`）为主力操作面

保持 `popup-main.ts` 零 React 极速启动与现有 `popup.css` 视觉语言（顶栏 3px 主题色条 + 紧凑 flat 卡片 + 无额外外框噪声），直接将其升级为高频主力作答台：

- **默认屏幕居中聚焦**：与现有 `ask_popup_position = center` 一致，日常提问直接在屏幕中央集中呈现，视线聚焦省力；
- **固定稳定宽度红线（绝不跳宽）**：弹窗采用单一固定宽度（如 `480px`，不随切题或某题有无缩略图动态忽宽忽窄），避免连问切换时的视线跳动与视觉疲劳；
- **100% 对齐 Harness 键盘流（零割裂感）**：
  - **`↑ / ↓`** 方向键高亮切换当前选项（带清晰焦点框与指示符），**`Enter`** 确认选择（多选题 `Space` 勾选、`Enter` 确认推进）；
  - **`1–4`** 数字键依然保留极速直选，与 `↑/↓ + Enter` 双轨共存；
  - **`← / →`** 切换多题连问中的上一题 / 下一题，**`N`** 展开或聚焦本题 Note（`Esc` 从输入框退回键盘导航），**`C`** 触发「回到对话聊聊」，**`P`** 暂停超时倒计时；
- **展开主窗沿用现有统一结构**：仅在需要大图并排 / 卷帘对比或深度 HTML 交互时点击「展开主窗」，直接复用现有 `agent-bench` 主工作台结构（`AskCard` + `CompareStage`）减少重复开发量，并**完整保留弹窗中已答各题与已写 Note 的草稿状态**。

### 方向 C：Note 批注能力（已明确采用「逐题一个 Note」）

- **粒度决策：逐题一个 Note，不在每个选项里堆输入框**：
  - 单选时「本题 Note」天然对应当前所选项；多选时统一写一句组合约束也更自然，避免浮窗内出现大量输入噪声；
  - 交互细节：选中某选项后，Note 输入框的 placeholder 动态提示「给已选的「xxx」补充一句备注…（可选）」，按 `N` 随时展开/聚焦；
- 回执 JSON 保持向后兼容（单题继续填充 `selected_options` / `comment`），同时新增按题归档的 `answers` 结构：
  ```json
  {
    "decision": "answered",
    "answered_by": "human",
    "answers": {
      "auth": { "selected": ["jwt"], "note": "Access Token 设 15 分钟" },
      "ui": { "selected": ["b"], "note": "按钮再大一点" }
    },
    "comment": ""
  }
  ```

### 方向 D：用 `ask` 打通异构富媒体混排与并排对比（统一 Agent 入口）

如何把原本分散在 `push`（`--before/--after`、`--file`、`--manifest`）里的视觉/原型验收能力自然并入 `ask`，并且**原生支持单次 `ask` 混合提交不同格式（图片 + HTML + Markdown + 视频 + 未来 3D 模型 `.glb`/`.gltf` 等）**？

核心是抽象一套**统一可扩展媒体块模型 `MediaAsset`**（复用现有 Blob / S3 预签名上传、`--serve-assets` 大文件流式代理、桌面端 Range 206 磁盘缓存与 `CompareStage` 渲染层），而不是为每种格式硬编码零散字段：

1. **统一 `MediaAsset` 结构与异构混排**：
   - 整卡级 `attachments[]`、题级 `attachments[]`、选项级 `preview`（支持单个对象或数组）全部采用统一契约：
     ```json
     {
       "kind": "image | html | markdown | code | video | audio | model | url | file",
       "label": "可选标题",
       "file": "./scene.glb",
       "url": "https://...",
       "content": "# 内联 Markdown 或代码",
       "mime": "model/gltf-binary",
       "meta": { "viewport": "mobile" }
     }
     ```
   - **支持任意跨题 / 同题混排**：例如第 1 题附带 Markdown 架构说明 + Mermaid 图，第 2 题对比 2 张截图，第 3 题选项 A 是静态设计图、选项 B 是可交互 HTML 原型，甚至同一题同时附带一张参考图和一个 `.glb` 3D 模型文件；
   - **自动类型推断 + 按单资产粒度分流传输**：Agent 省略 `kind` 时由 CLI 根据扩展名/目录自动推断（图片 / HTML 文件或目录 / `.md` / `.mp4`/`.webm` / `.glb`/`.gltf`）；混合提交时小资产直传 Blob/S3，超大视频/模型可按单资产粒度走 S3 直传或 `--serve-assets` 临时 Range 流（桌面端自动命中 SHA-256 LRU Range 206 本地缓存）；
   - **前端可插拔渲染器注册表（Renderer Registry）**：按 `kind` / `mime` 分发渲染（`ImageViewer` / `PrototypeFrame` / `MarkdownView` / `VideoPlayer` / 未来按需懒加载 `ModelViewer`，不影响主包体积），遇到暂不支持的未知格式优雅降级为「文件元信息卡 + 下载/打开」，绝不报错白屏。
2. **选项级富媒体预览（覆盖原 `push --manifest` 多方案比选）**：
   - 在主窗（`AskCard`）中：聚焦/选中某个选项时，右侧分栏实时按渲染器展示对应图片、HTML 沙箱（桌面/平板/手机视口）、Markdown/Mermaid 或模型预览；
   - 当某道题有 **2+ 个选项携带富媒体预览**时，顶部提供一键切换「并排对比」按钮，直接复用 `CompareStage`（画廊 / 上下 / 左右分屏；仅双图时自动启用 1v1 卷帘 Wipe 滑块；支持「左图右 HTML」「左 Markdown 右原型」异构同屏），选定胜出方案后直接回填为该题所选选项。
3. **题级对比/附件（覆盖原 `push --before --after` 与单产物验收）**：
   - 支持在提问 JSON 中直接传 `compare: { before: "./old.png", after: "./new.png" }` 或混合 `attachments: [{ file: "./report.md" }, { file: "./preview.png" }, { file: "./demo-html" }]`；
   - 若调用方未显式传 `options`，服务端自动补全默认二元验收选项：`approved`（通过） / `changes_requested`（打回修改）+ 备注框；
   - 审阅界面直接呈现完整的媒体画布 / 对比台 + 底部快选/批注区，实现「一次命令既能看多格式混合产物，又能拿结构化验收结论」。
4. **命令面收敛策略**：
   - **Agent 主推唯一核心入口**：`abench ask`（单题快捷 CLI + 复杂/连问/异构多格式 JSON）；
   - **`abench push`**：完全保留向后兼容（底层与 `ask` 共享同构渲染与存储），不再作为 Agent 首选负担；
   - **`abench notify`**：保留用于后台长任务/CI/脚本单向提醒，在 Agent 常驻提示词（`abench guide snippet`）中退居可选补充，平时默认不主动打扰。

---

## 3. JSON 输入 vs CLI 命令参数 vs MCP 对 Agent 的易用度评估

| 维度 | 传统 CLI Flags（`abench ask "..." -o "k:v"`） | CLI JSON 输入（`abench ask --json - <<'EOF'` / `--spec file.json`） | MCP 原生工具调用（`agent_bench_ask`） |
| --- | --- | --- | --- |
| **简单单题** | **极佳**：1 行最省 token，人也可手敲 | 略啰嗦 | **极佳**：原生结构化参数 |
| **连问 + Note + 多行预览** | **很差**：嵌套参数与 Shell 引号/换行转义极易出错 | **极佳**：LLM 最擅长输出 JSON，`<<'EOF'` 零 Shell 转义 | **极佳**：Schema 强约束 |
| **本地图片 / HTML 自动上传** | **天然支持** | **天然支持**：CLI 自动扫描 `file` 字段直传 Blob/S3 并替换为 `blob_id` | **有限**：远端 `/mcp` 无法直接读取工作机本地文件 |
| **常驻上下文开销** | 极低 | 低（按需 `abench guide ask` 查示例） | 中（完整 Schema 常驻工具列表） |

### 推荐方案：双轨互补 + Schema 100% 同构

1. **简单单题继续一行 CLI**：
   ```bash
   abench ask "缓存上限设多大？" -o "2g:2 GB（推荐）" -o "5g:5 GB" --timeout 3m
   ```
2. **连问 / 带图 / HTML / 改前改后统一走 JSON（heredoc stdin 或文件）**：
   ```bash
   abench ask --json - <<'EOF'
   {
     "title": "登录页与认证方案确认",
     "timeout_seconds": 180,
     "on_timeout": "auto_recommended",
     "questions": [
       {
         "id": "auth",
         "header": "认证方式",
         "question": "后台 API 优先采用哪种认证方案？",
         "options": [
           { "key": "jwt", "label": "JWT + Refresh Cookie", "desc": "无状态扩展友好", "recommended": true },
           { "key": "session", "label": "服务端 Session", "desc": "随时踢下线更直接" }
         ]
       },
       {
         "id": "ui",
         "header": "登录页原型",
         "question": "视觉布局采用哪一版？",
         "options": [
           { "key": "a", "label": "居中卡片版", "preview": { "type": "image", "file": "./login-a.png" } },
           { "key": "b", "label": "左右分栏版", "preview": { "type": "html", "file": "./dist-login-b" } }
         ]
       }
     ]
   }
   EOF
   ```
3. **改前/改后一键验收也可直接走 `ask`**：
   ```bash
   abench ask --json - <<'EOF'
   {
     "title": "首页导航栏样式修复验收",
     "compare": { "before": "./before.png", "after": "./after.png" }
   }
   EOF
   ```
4. **CLI `--json` 与 MCP `agent_bench_ask` 共享同一份 JSON Schema**，CLI 额外负责自动上传本地 `file` 资产，并在 JSON 字段不合法时返回明确字段级修复提示。

---

## 4. 数据契约演进草案（向后兼容）

- **`AskSpec`（`internal/core/types.go`）**：
  - 保留原有 `Options / MultiSelect / AllowFreeText`（旧单题零破坏）；
  - 新增统一 `MediaAsset` 结构体（`Kind / Label / RefType / Ref / AssetID / Content / Mime / Meta`），整卡 `Attachments []MediaAsset`、题级 `Attachments []MediaAsset`、选项级 `Previews []MediaAsset`（JSON 反序列化同时兼容单个 `preview` 对象与 `previews` 数组）全部复用同一模型；
  - 新增 `Questions []AskQuestion`（每个含 `ID / Header / Question / Options / MultiSelect / AllowFreeText / Compare / Attachments`）；
  - 新增超时策略字段：`TimeoutSeconds int`、`OnTimeout string`（`"wait" | "auto_recommended" | "auto_first"`）、`AutoDecideAt *time.Time`。
- **服务端超时调度器（`internal/core/`）**：
  - 对带 `AutoDecideAt` 的 `pending` 条目由中心服务端统一计时（而非 CLI 本地计时，确保多端状态一致、CLI 断线重连后结果一致）；
  - 提供轻量端点 `POST /api/items/{id}/pause-timeout`（用户开始交互或点暂停时即时清空 `AutoDecideAt` 并通过 SSE 同步到所有端）。
- **浮窗 → 主窗草稿无缝接力**：
  - 浮窗中作答到一半点击「展开主窗」时，可通过轻量草稿接口（如 `PUT /api/items/{id}/draft`）或桌面回环网关内存态传递未提交的 `answers` 与 `notes`，确保切窗零丢失。

---

## 5. 待细化确认细节（开工前敲定）

1. **超时自动放行的默认开关与时长**：
   - 默认全局开启（默认 `3m` 或 `5m` 无人互动按推荐项放行，可随时在设置页调整或关闭），还是默认关闭、由 Agent 传 `--timeout` 开启？
2. **多题连问最后一题的提交动作**：
   - 选项 A：多题答完最后一题后弹出 1 行紧凑汇总条，按 `Enter` / 点「提交全部」发出（防误触，且方便最后一刻补 Note）；
   - 选项 B：若全是单选且未展开 Note，选完最后一题也直接提交（极致流畅）。

---

## 6. Status

- 当前阶段：`planning`（已吸收第一轮产品共识：浮窗为主力操作面、Claude 式选完即回 + 超时自动兜底、统一 `abench ask` 为 Agent 核心入口并打通视觉对比；待确认第 5 节 3 个细节后即可拆解实施阶段）。
