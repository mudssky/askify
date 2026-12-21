# 任务/Issue 与 Ask、产物版本双向绑定闭环（含 Skill 引导与开放工作流接入）

> 本任务当前处于 **规划讨论阶段（planning）**，依赖 `12-21-unified-artifact-library` 的产物归集模型，用于将「工作区任务 / 外部 Issue ↔ Ask 决策记录 ↔ Artifact 产物及版本演进」串成完整闭环，同时让未使用 FernFlow 的外部用户也能以 Issue 或自定义任务源无缝接入。

## 1. 核心价值与闭环愿景

当前 `agent-bench` 的三大视图各自独立：
- **工作区任务 / 路线图**：看得到任务状态、PRD 与 Milestone，但看不到推进过程中做过哪些 Ask 决策、推过哪些原型/截图/报告；
- **Ask / 审阅队列与历史**：看得到逐条提问和用户答复，但缺少与具体任务/Issue 的结构化绑定；
- **产物中心（v0.3 规划中）**：能按类型/项目归集文件与原型，但如果没有「任务 + 逻辑产物槽位（`artifact_key`）」作为锚点，很难自动串联 `v1 → v2 → v3` 的迭代版本链。

打通绑定后，每个任务都将拥有一张直观的 **「审阅与产出时间线」**：
- 从 **任务详情 / 路线图** 点进去，一眼看到该任务名下全部 `abench` 操作（历次 Ask 决策结果、批注 Note、推送的原型/截图/报告，以及最新版本定稿标记）；
- 从 **Ask 卡片 / 产物中心** 点一下任务徽章，直接跳转回对应的本地 FernFlow 任务或外部 Issue 页面；
- 同一任务下多轮推送的同类产物（如 `prototype-artifact-library` 的 v1 / v2 / v3）自动聚合成版本链，支持一键并排/卷帘对比「上一版 vs 本版」。

## 2. 统一绑定模型（不强绑 FernFlow，兼顾外部 Issue 与工作流）

### 2.1 通用 `TaskRef` 协议（供 `Item` / `Ask` / `Artifact` 共用）

```json
{
  "task_ref": {
    "kind": "fernflow | github | gitlab | gitea | custom",
    "workspace_id": "agent-bench",
    "task_id": "12-21-unified-artifact-library",
    "external_ref": "owner/repo#42",
    "url": "https://github.com/owner/repo/issues/42",
    "title": "可选标题快照（远端离线时兜底展示）"
  },
  "artifact_key": "prototype-m-artifact-library",
  "artifact_version": 2
}
```

- **FernFlow 用户（零配置自动闭环）**：
  - `abench ask` / `abench artifact push` 新增 `--task <dir>`（或 `--task-ref`）；
  - 未显式传参时，可按需从当前工作区/环境变量（如 `FERNFLOW_TASK`）或 Git 分支名进行轻量推断提示，但以显式传入为准，避免误绑；
  - 若 FernFlow 任务本身已配置 `external_ref`（绑定了远端 Issue），服务端自动建立双向索引，无论在本地任务视图还是外部 Issue 视图都能看到同一批 Ask 与产物。
- **非 FernFlow / 外部开源用户（零门槛绑 Issue）**：
  - 无需安装 FernFlow Skill，只需传 `--issue owner/repo#123` 或 `--issue https://gitlab.example.com/group/proj/-/issues/123`（亦可走 `--task-ref custom:<id>`）；
  - 即使没有接本地 `.fernflow/`，只要工作区里同步了 GitHub / GitLab / Gitea 任务源（或未来通过 Webhook / CLI 推送自定义任务），就能在对应 Issue 下看到全部关联的 Ask 与产物记录。

### 2.2 与产物版本演进（Artifact Versioning）的联动

1. **按 `(task_ref, artifact_key)` 自动生成版本链**：
   - 推送产物时支持可选 `--artifact-key <logical-name>`（未传时可按文件名/规范化 slug 兜底，例如 `prototype-m-artifact-library.html`）；
   - 同一任务下相同 `artifact_key` 且 `blob_id` 变化时，自动递增 `version`（`v1 → v2 → v3`）并关联 `parent_blob_id`；若 `blob_id` 相同则复用已有版本并追加引用记录。
2. **版本对比与定稿**：
   - 在任务抽屉与产物检查器中展示版本时间轴，一键对「当前版 vs 上一版」拉起并排/卷帘对比；
   - 支持把某个版本标为 `final / 定稿`，归档任务时可汇总输出定稿产物清单与关键 Ask 决策摘要。

### 2.3 Roadmap / Milestone 级联聚合与同 Tag 跨版本视觉对比

由于任务天然归属于 **Roadmap → Milestone（如 `v0.2.0` / `v0.3.0` / `v0.4.0`）**，一旦 Ask 与产物绑定到任务/Issue，整条链路自动向上穿透闭环：

1. **按 Roadmap / Milestone 筛选产物**：在产物中心可直接按 `Roadmap` / `Milestone` 过滤，一键汇总某个版本周期内所有任务的原型、报告与验收产物，便于发版前复盘与整理 Release Notes。
2. **结构化 Tag 与版本验收截图归档**：
   - 推送产物或审阅定稿时支持自定义标签（如 `--tag release-screenshot`、`--tag acceptance`、`--tag workbench-home`）；
   - 每个任务/版本验收完成后顺手将最终界面截图推上去并打上固定 Tag，长期沉淀为每个版本的「可视化验收档案」。
3. **跨版本同 Tag 直观对比**：
   - 支持按同一 Tag（如 `acceptance` + 同一页面槽位）跨 Milestone 筛选出 `v0.2` / `v0.3` / `v0.4` 的验收截图，一键送入并排/卷帘对比台，直观回看产品各个版本的演进变化。

## 3. Skill 引导与开放任务源工作流接入

1. **`abench` / `fern-flow` Skill 更新**：
   - 在 `agent-bench` 使用 Skill 规范中明确推荐：当 Agent 正在执行某个任务或修复某个 Issue 时，调用 `abench ask` / `abench artifact push` 尽量附带 `--task` 或 `--issue`（以及迭代原型时的 `--artifact-key`），让人工审阅天然沉淀到任务上下文；
   - 保持向后兼容：未传 `--task` / `--issue` 的临时提问仍完全可用，归入「未关联任务的临时审阅」，并支持事后在 UI 中一键补绑到某个任务。
2. **面向外部团队的开放工作流接入（评估边界）**：
   - 评估将现有 `TaskProvider` 扩展为更清晰的开放接入规范（例如支持通用的 JSON/HTTP Task Source 或轻量 `abench task sync` 推送协议），让使用 Jira / Linear / Notion / 自研任务系统或自定义 Agent 工作流的外部开发者，也能把自己的任务列表接入 `agent-bench`，并与 Ask / 产物双向绑定；
   - 仍坚持 `agent-bench` 「只读观测 + 审阅聚合、不抢外部任务系统写路径」的核心边界。

## 4. 待讨论决策项

1. **绑定字段是放在 `Item` 上统一继承，还是允许单个 Artifact 独立覆盖？**
   - 建议：`Item`（Ask / Push）和独立 `Artifact` 均支持 `task_ref`，Ask 内附带的 Artifact 默认继承所属 Item 的 `task_ref`，也支持在产物中心事后手动补绑/改绑。
2. **版本链（`artifact_key`）的默认归并策略**：
   - 仅在显式传 `--artifact-key` 时建版本链，还是同一任务下同名文件自动串成 `v1/v2/v3`？（推荐：优先 `--artifact-key`，未传时在同一任务内按同名文件软归并并允许解绑）
3. **自动推断的边界**：
   - `abench` CLI 是否需要读取当前 Git 分支名（如 `feat/issue-42-...`）或 `.fernflow` 状态做自动推断，还是主要靠 Skill 显式传 `--task` / `--issue` + 环境变量兜底，防止多任务并行时串台？
4. **外部工作流开放接入的切入优先级**：
   - Phase 1 先覆盖 `fernflow + github/gitlab/gitea issue + custom_id`；Phase 2 再评估是否暴露通用 Custom Task Source / Webhook 接入协议。
5. **自定义字段 / 扩展元数据（延后讨论，需做复杂度取舍）**：
   - 推产物时若支持自定义字段（如扁平 `meta: Record<string, string>`）配合动态筛选，灵活度会很高，但也会明显抬高数据模型、筛选 UI 与维护复杂度；
   - **当前暂不做实现承诺**：先用轻量、低复杂度的「固定核心字段 + `tags`」观察真实使用频率，后续再评估是否真的需要自定义字段、或是否做到“只存只展示、不做重型动态筛选器”即可。

## 5. 初步验收标准（讨论定稿后细化）

- [ ] `abench ask` 与独立产物推送支持 `--task` / `--issue` / `--artifact-key` 参数，Item 与 Artifact 元数据持久化 `task_ref` 与版本关系。
- [ ] 工作区任务详情抽屉新增「关联 Ask 与产物」区块，按时间线展示该任务名下的所有 Ask 决策与产物版本链，支持一键回跳审阅或拉起版本对比。
- [ ] Ask 详情页与产物中心展示所属任务/Issue 徽章，支持点击跳转及对未绑定条目进行事后补绑。
- [ ] 同步更新 `abench` / `fern-flow` Skill 文档，引导 Agent 优先绑定任务或 Issue，并产出外部工作流接入协议评估结论。
