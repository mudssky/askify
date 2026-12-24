# 产物支持原地重推与内容更新（保留 ID 与分享链接状态）

## Goal

支持对已有产物原地重推新文件、目录归档或内联内容，保持 `artifact_id`、已有 `/s/{code}` 分享短链、提取码、PV/UV 统计、任务关联、文件夹归类与置顶状态完全不变，彻底替代「删旧推新导致外发链接失效」的笨拙做法。

## Pain Points & Motivation

- 推送讲解页、原型或汇报稿并外发 `/s/{code}` 分享链接后，经常需要修正文案、数据或排版细节；
- 当前仅支持更新产物元信息（标题/摘要/标签/目录），不支持原地替换实际内容（`ref` / `blob_id` / `content` / `size` / `filename`）；
- 若采用「删除旧产物 + 重新推送新产物」，会导致：
  1. 原有 `/s/{code}` 链接立刻失效或指向旧产物；
  2. 既有分享配置（提取码、TTL、访问上限、外壳形态）与 PV/UV 访客统计全部丢失；
  3. 关联任务、文件夹、置顶和定稿状态需要重新维护。

## Candidate Design（待讨论确认）

1. **后端接口（复用现有 Blob 上传秒传链路）**：
   - 扩展 `PATCH /api/artifacts/{id}` 或新增 `PUT /api/artifacts/{id}/content`：允许更新 `ref_type`、`ref`（新 `blob_id` / URL）、`content`（内联）、`filename`、`mime`、`size`、`kind`（可选），同时刷新 `updated_at` 并广播 SSE 变更；
   - **公开分享无感生效**：由于 `ShareLink` 按 `target_id = artifact.ID` 动态解析当前产物，替换内容后已有 `/s/{code}` 与 `/api/share/{code}/media/{assetId}` 会自动指向新内容（需核对 `Cache-Control` 与多文件归档 `entry` 缓存一致性）。
2. **CLI 入口**：
   - `askify artifact push --update <artifact-id> --file <path>`（或新增 `askify artifact update <artifact-id> --file <path>` 别名），复跑上传与内容替换，并输出同一 `artifact_id` 与最新预览链接。
3. **Web 产物库入口**：
   - 在产物详情面板支持「替换文件 / 重新上传」，拖拽或选文件后直接原地覆盖并立即刷新预览。
4. **旧内容与版本策略（待确认）**：
   - **选项 A（极简原地覆盖 · 推荐首期）**：仅记录最新 `blob_id`（外加可选 `revision` 递增计数），原 blob 走既有引用计数/清理策略，最小改动最快落地；
   - **选项 B（带轻量历史修订）**：在产物对象保留 `revisions[]` 列表（记录历史 `blob_id`、更新时间与备注），支持一键回滚到上一版。

## Open Questions

1. 首期是否先采用 **选项 A（原地覆盖 + revision 计数）**，还是需要同时保留 **选项 B（历史修订与回滚）**？
2. CLI 语法更偏好 `askify artifact push --replace <id> --file ...` 还是独立子命令 `askify artifact update <id> --file ...`（或者两者都支持）？
3. 已被标记为「定稿（final）」的产物在原地替换内容时，是否需要提示确认或自动保留/清除定稿标记？

## Verification Strategy（待定稿后细化）

- Go 单测：覆盖原地替换单文件/目录/内联内容、保持 `artifact_id` 与分享短链/PV/UV 统计不变、多用户越权拦截（非所有者 403/404）、分享媒体代理立即返回新内容。
- CLI 与前端单测：覆盖重推参数解析与产物库替换上传流程。

## Acceptance Criteria

- [x] 支持通过 CLI（`askify artifact update <id> <path>` / `askify artifact push --replace <id>`）与 Web 产物库（「重推替换」按钮）对已有产物原地重推新内容。
- [x] 重推后 `artifact_id`、文件夹、置顶、定稿态、任务关联、已有 `/s/{code}` 分享短链及 PV/UV 统计完全保持不变，`revision` 递增且刷新 `updated_at`。
- [x] 访问既有 `/s/{code}` 分享链接立即展示最新内容，多用户归属权校验严格拦截越权替换。

## Verification Evidence

- Go：`go vet ./...` 与 `go test -race ./...` 全包通过（覆盖 `PUT /api/artifacts/{id}/content` 原地替换、既有 `/s/{code}` 短链返回新内容且 PV 累计保留、CLI `askify artifact update` 原地重推）。
- Web：`biome check`（0 error）、Vitest（31 files / 132 tests）与 `tsc --noEmit && vite build` 全部通过。

