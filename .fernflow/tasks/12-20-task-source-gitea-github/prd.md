# Gitea 与 GitHub Issues 任务源扩展（后置）

## Goal

在子任务 1（统一 `TaskProvider` 契约与多维筛选）和子任务 2（GitLab 闭环与设置页源管理 UI）验证稳定后，复用同一套接口与前端管理面板扩展接入 **Gitea Issues**（兼容自托管 Gitea/Forgejo）与 **GitHub Issues** 只读增量同步。

> 本任务为**后置独立扩展任务**，待 GitLab 主链路落地并经真机验证后再按需推进。

## Requirements

### 1. Gitea Issues Provider（`internal/adapters/tasksource/gitea.go`）
- 采用官方 Go SDK `code.gitea.io/sdk/gitea`（2026-05 已发布至 `v0.25.1`）对接 Gitea/Forgejo：
  - 支持全局拉取「指派给我 + 我创建的」合并去重，兼容按 `owner/repo` 范围限定；
  - 增量拉取（`since` 参数 + 内容哈希），同步 Issue 正文为 `issue.md`、评论为 `comments.md`；
  - 复用配置驱动的标签→看板列/优先级映射与只读外链跳转。

### 2. GitHub Issues Provider（`internal/adapters/tasksource/github.go`）
- 采用官方 Go SDK `github.com/google/go-github`（2026-10 已发布至 `v93.0.0`，兼容 GitHub.com 与 GitHub Enterprise `base_url`）：
  - 支持全局拉取「指派给我 + 我创建的」（过滤掉 `IsPullRequest()` 条目，只保留纯 Issue），支持按仓库列表限定；
  - 复用 SDK 内置分页与 `since` 增量拉取及限流退避保护；
  - 同步正文与评论至抽屉，复用统一标签→看板状态映射。

### 3. 设置页与看板多源集成
- 在子任务 2 的设置页「外部任务源」面板的平台类型下拉中启用 `Gitea` 与 `GitHub` 选项（附各自测试连接端点校验）；
- 全局任务看板的来源筛选芯片自动支持 `Gitea` 与 `GitHub` 来源徽标与外链图标。

## Verification Strategy

- **Go 单元测试**（`go -C agents/agent-bench test -race ./...`）：
  - `httptest.Server` 分别覆盖 Gitea（全局搜索合并去重、分页、评论、鉴权）与 GitHub（`Link` 分页、PR 过滤、限流容错、正文与评论同步）；
- **前端构建与回归**：`pnpm --dir agents/agent-bench/web test && pnpm --dir agents/agent-bench/web build`。

## Acceptance Criteria

- [ ] Gitea Provider 可接入自托管 Gitea/Forgejo 实例，默认合并拉取「指派给我 + 我创建的」只读 Issue 并在看板与抽屉中正常展示。
- [ ] GitHub Provider 可接入 GitHub.com / GHE，正确过滤 PR、支持 `Link` 分页与增量同步。
- [ ] 设置页可统一管理 GitLab / Gitea / GitHub 数据源与测试连接，全局看板来源筛选无缝联动。
- [ ] 全量 Go（`-race`）与前端单测、构建通过，严守开源卫生红线。
