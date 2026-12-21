# 远期 V3：可选多人团队协作与组织级交互数据洞察

> 完整设计方案见 `docs/roadmap-v3-multi-user-team.md`。本任务仅作远期规划留档，避免单人阶段过早引入账号与权限复杂度。

## 1. 启动前提

- 单人单机 / 个人中心服核心体验已经充分打磨稳定；
- 出现明确的多人团队采用方，并确认其企业认证方式（OIDC / ForwardAuth）与数据合规边界。

## 2. 分期概览

- **Phase 1**：`auth_mode=multi-user` 开关、OIDC / ForwardAuth + 个人 PAT、队列按 `owner_user_id` 隔离、基于 `core.Repository` 的 PostgreSQL 实现；
- **Phase 2**：审阅转交（`--reviewer`）、项目可见性、受权限保护的团队共享链接；
- **Phase 3**：脱敏后的组织级 HITL 决策漏斗、多模型胜出率与 Spec 效能洞察导出。

## 3. Status

- 当前阶段：`planning`（P3 远期预留，暂不排期）。
