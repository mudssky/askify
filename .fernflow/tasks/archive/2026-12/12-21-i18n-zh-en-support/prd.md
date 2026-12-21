# 多语言国际化支持（i18n：首版 zh-CN / en 双语与社区 PR 友好词条架构）

## Goal

在完成项目更名为 `askify`（前置任务：`12-21-project-rename-evaluation`）之后，为面向公开开源的 Web 主端、原生桌面弹出窗以及关键桌面托盘/文档建立轻量、零重依赖的国际化（i18n）体系：首版高质量支持 **简体中文（`zh-CN`）** 与 **英文（`en`）** 双语，同时通过扁平词条结构与自动化 key 一致性校验，让社区贡献者（或借助 AI）可以极低成本提 PR 扩展繁体中文（`zh-TW`）与其他语种。

## Decisions & Scope Boundaries

1. **首版语言范围**：仅内置 **`zh-CN`** 与 **`en`** 两套语言包（以 `en` 兜底）。
   - 不在首版预先生成繁体中文或其他小语种，避免早期频繁调整界面文案时背负多语种同步维护成本。
   - 保持标准 JSON 词条结构清晰、类型安全，社区需要 `zh-TW` / `ja` / `ko` 等语种时只需新增对应 JSON 并注册即可提交 PR。
2. **前置依赖**：必须在 `12-21-project-rename-evaluation` 完成后执行，保证所有新抽取的英文与中文词条直接使用定稿名称 `askify`，避免二次返工。
3. **技术选型（已定稿）**：
   - **前端（Web 主端 + 原生桌面浮窗）**：采用 **`i18next` + `react-i18next`**。
     - React 主端使用 `useTranslation()` 响应式渲染；
     - 原生 DOM 桌面悬浮窗 `web/src/popup-main.ts` 直接调用框架无关的 `i18next.t()` 并监听 `i18next.on('languageChanged', ...)`，双端 100% 共享同一套 JSON 语言包与状态；
     - 充分利用 `i18next` 原生复数规则（`_one` / `_other`）与标准 JSON 格式，降低社区与 AI 提 PR 的门槛。
   - **Go 端（桌面托盘等）**：`desktop/` 托盘菜单仅十余条文案，使用极简静态 `map[locale][key]text` 实现，不引入重型 Go i18n 依赖；服务端错误优先返回稳定错误码或英文信息，由前端按需映射。

## Architecture & Design

### 1. 语言检测、持久化与同步
- **优先级顺序**：URL 参数（`?lang=zh-CN|en`，适配 `?embed=1` 嵌入宿主透传） → 用户显式保存的偏好（服务端用户偏好 + 本地 `localStorage` 缓存，与外观设置保持同一套跨端同步机制） → 浏览器/系统语言 `navigator.language`（命中 `zh*` 默认 `zh-CN`，其余默认 `en`）。
- **实时生效**：在「设置 → 外观与偏好」以及顶栏/登录页提供语言切换入口，切换后 Web 主端与桌面悬浮窗通过既有配置同步/存储事件即时切换，无需刷新页面；同步更新 `document.documentElement.lang`。

### 2. 词条组织与社区 PR 友好设计
- 目录建议：`web/src/i18n/`
  - `index.ts`：`i18next` 初始化、语言切换辅助函数与默认 `en` 兜底配置；
  - `i18next.d.ts`：基于 `zh-CN` / `en` 资源推导强类型 `CustomTypeOptions`，让 `t(...)` 具备完整编译期 key 检查；
  - `locales/en.json` 与 `locales/zh-CN.json`（按功能域分组：`common`、`ask`、`compare`、`artifacts`、`workspace`、`settings`、`popup`、`lightbox` 等）。
- **自动化守卫单测**（`web/src/i18n/i18n.test.ts`）：
  - **键与占位符对齐校验**：校验 `zh-CN` 与 `en` 的 key 集合 100% 一致（允许标准复数后缀按规则匹配），且带 `{{param}}` 插值的词条参数名完全一致；
  - **源码中文硬编码扫描**：扫描组件与前端业务逻辑源码（剥离注释后）禁止出现未走 i18n 的中文字符串字面量（测试文件与极少数协议字面量例外）；
  - **回退与插值行为单测**：验证默认语言检测、`en` 兜底及复数/插值渲染。
- 在 `CONTRIBUTING.md` 或 `docs/` 中补充简明的“如何新增语言（i18n PR 指南）”。

### 3. 分层覆盖范围
- **P0（必须完成）**：
  - Web 主端全量界面（审阅工作台、Ask 提问卡、对比舞台、图片灯箱、产物管理中心、多源任务与路线图、设置页、快捷键与命令面板、登录页、Toast 提示、时间/相对时间格式化）。
  - 原生桌面悬浮弹窗（`web/src/popup-main.ts`）与嵌入式降级视图（`?embed=1`）。
  - 桌面壳系统托盘与原生菜单（`desktop/` 下 6 个文件，按系统语言或同步偏好切换中英文托盘菜单）。
- **P1（开源发布配套）**：
  - 开源文档双语：`README.md`（英文主入口）+ `README.zh-CN.md`（中文完整版），顶部互链切换。
- **P2（按需/低侵入处理）**：
  - Go CLI `--help` 与服务端报错文案（`cmd/` 下约 16 个文件）：公开开源默认英文帮助文案更符合全球开发者习惯，或按需提供极简双语开关（开工前再最终确认 CLI 默认语言策略）。

## Open Questions（开工前确认即可）

1. **CLI `--help` 默认语言**：开源后 CLI 帮助与错误输出是统一改成英文（主流 Go CLI 惯例），还是根据系统 `LANG` 环境变量在中/英之间自动切换？
2. **开源主 `README.md`**：开源时是否采用「`README.md` 为英文、`README.zh-CN.md` 为中文」的常见开源布局？

## Verification

- **词条一致性单测**：`cd web && pnpm test` 通过，包含 `i18n.test.ts` 对全量 key 对齐、插值参数一致性和语言回退的校验。
- **类型与构建门禁**：`cd web && pnpm typecheck && pnpm build` 零错误通过，且不引入显著首屏包体积膨胀。
- **核心界面人工/浏览器双语走查**：在 `en` 与 `zh-CN` 两种语言下逐页核查主工作台、Ask 卡片、图片灯箱、产物中心、任务看板、设置页及桌面悬浮弹窗，确保无硬编码残留中文、无英文长文案撑爆按钮/顶栏布局。
- **Go 端验证**：`go test -race ./...` 通过（含桌面托盘菜单文案切换单元测试）。

## Delivery & Evidence（2026-12-22）

- **分批提交记录（`agents/askify`，分支 `main`）**：
  1. `55601da`：搭建 `i18next` + `react-i18next` 双语底座（`web/src/i18n/`、强类型 `i18next.d.ts`）、顶栏语言切换按钮与跨端/跨窗偏好同步（支持 `?lang=`、`localStorage`、服务端用户偏好、`navigator.language` 与 `en` 兜底）。
  2. `50d3d87`：完成 `web/src/lib/` 全部工具层（11 个模块）双语词条抽取并补齐中英双语单元测试。
  3. `9b87b9c`：完成 4 个文档/代码查看器（`DocxViewer` / `CodeViewer` / `PptxViewer` / `TableViewer`）与 6 个通用基础组件（`SearchableSelect` / `SearchableMultiSelect` / `SessionContextPanel` / `CelebrationFX` / `DecisionBar` / `ShortcutModal`）双语化。
  4. `463136f`：完成 `PrototypeFrame`、`MediaAssetRenderer`、`MarkdownRenderer`、`ImageLightboxModal`、`SyncLookbackPicker`、`TaskTimeRangePicker` 双语化。
  5. `af322be`：新增 `internal/desktop/i18n.go` 与 `internal/desktop/i18n_test.go`（零外部依赖静态中英双语词典），改造 `desktop/tray.go`、`desktop/main.go`、`desktop/popup.go` 的托盘菜单、macOS 应用菜单、弹窗标题与本地通知文案。
  6. `6af4e4c`：建立开源双语文档入口（英文主 `README.md` 含 3 步社区翻译 PR 指南 + 中文 `README.zh-CN.md`），并将 `skills/agent-bench` 同步重命名为 `skills/askify`。
  7. `d8a8bed`：完成审阅台、顶栏、设置页（在 `sec-theme` 区块新增 `LOCALE_OPTIONS` 界面语言切换控件）、产物库、路线图、内置工作区弹窗与外部任务源等 11 个核心组件双语化。
  8. `2f6b1d3`：完成主应用框架 `App.tsx` 与零 React 原生桌面悬浮窗 `popup-main.ts` 双语化。
  9. `90adfd5`：完成 `WorkspaceView.tsx` 双语化并在 `web/src/i18n/i18n.test.ts` 启用全仓 AST 中文硬编码扫描与 `en.json` 中文泄漏守卫单测。
- **实测证据**：
  - `cd web && pnpm test`：16 个测试文件 / **78 条用例全部通过**（含 `i18n.test.ts` 6 条守卫测试：37 个命名空间中英键 100% 对齐、占位符 100% 一致、`en.json` 0 泄漏、全仓前端非测试源码 AST 扫描 0 硬编码中文）。
  - `cd web && pnpm typecheck && pnpm build`：零类型错误，Vite 生产构建 4.79s 成功（Web 主端与 `popup` 入口均正常产出）。
  - `go test -race ./...`：全部 9 个 Go 测试包通过（含 `internal/desktop/i18n_test.go`）。
  - `CGO_ENABLED=0 go build ./cmd/askify` 与 Windows 桌面端交叉编译全部通过。
- **方案差异与后续可选事项**：
  - Go CLI `--help` 文本（P2 可选项）本次未改动，保持现有可用形态，待后续公开开源前按需统一为英文。
- **规范**：无需更新 — 本次严格遵循既有前后端零桌面绑定、Wails 子模块隔离与前端测试约定，未引入冲突规则；若后续希望将「前端源码零硬编码中文 AST 守卫」沉淀为项目级长期 Spec，可在归档后另行写入 `.fernflow/spec/`。
