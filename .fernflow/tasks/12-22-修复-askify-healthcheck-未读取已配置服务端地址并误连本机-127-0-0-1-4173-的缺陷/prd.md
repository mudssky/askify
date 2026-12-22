# 修复 askify healthcheck 未读取已配置服务端地址并误连本机 127.0.0.1:4173 的缺陷

## Goal

让 `askify healthcheck` 与其他 CLI 子命令保持一致，优先使用已部署/已配置的 Askify 服务端地址（`--url` > `--server` > `ASKIFY_SERVER` > 配置文件 `server`），仅在无远端配置或显式容器本机探活时回退到 `ASKIFY_LISTEN` / `http://127.0.0.1:4173/api/health`，并在输出与错误提示中清晰展示实际探测的服务端地址。

## Current Baseline

- 现状源码位于 `cmd/askify/main.go`（`runHealthcheck` 与 `defaultHealthcheckURL`）与 `cmd/askify/root.go`（`healthcheck` 子命令注册）。
- `runHealthcheck` 当前仅解析 `--url` 与 `--timeout`，忽略全局 `--config`、`--server`、`ASKIFY_SERVER` 及客户端配置文件中的 `server` 字段；未传 `--url` 时无条件回退到 `defaultHealthcheckURL(os.Getenv("ASKIFY_LISTEN"))`（即 `http://127.0.0.1:4173/api/health`）。
- 导致已配置远端部署服务的本机执行 `askify healthcheck` 时直接报 `dial tcp 127.0.0.1:4173: connect: connection refused`，而同机的 `askify artifact list` 等命令却能正常连通远端服务。
- 注意 `Dockerfile` / 容器探活场景仍依赖容器内本机探活（设置 `ASKIFY_LISTEN` 且容器内通常无客户端配置文件）。

## Requirements

1. **统一服务端地址解析优先级**：
   - `--url`（完整健康检查 URL，最高优先级，保持向后兼容）
   - `--server` 全局/局部参数（拼接 `/api/health`，兼容尾随 `/`）
   - `ASKIFY_SERVER` 环境变量
   - 客户端配置文件（`--config` 指定路径或默认配置路径中的 `server` 字段）
   - 兜底回退：`defaultHealthcheckURL(os.Getenv("ASKIFY_LISTEN"))`（保障 Docker/容器内无配置时的本机探活兼容）
2. **明确展示探测目标与状态**：
   - 探活成功与失败输出中均能清楚看出实际探测的服务端 URL（同时核对现有容器脚本或 `main_test.go` 是否依赖纯 `ok` 输出，若有契约约束则保留默认或补充 `--json` / 明确提示）。
   - 同时核查 `cmd/askify/root.go` 与 `cmd/askify/main.go` 中是否存在其他同样遗漏全局 `--server`/`--config` 解析的运维类子命令，一并补齐或明确边界。
3. **不破坏容器探活**：
   - 检查 `Dockerfile` / `compose` 中的 `HEALTHCHECK` 调用方式，确保容器内探活继续 100% 通过。

## Verification Strategy

- 在仓库根目录运行 `go test -race ./cmd/askify/...`：
  - 新增单测覆盖：`--url` 优先、`--server` 覆盖配置、`ASKIFY_SERVER` 生效、仅配置客户端 `config` 文件中的 `server` 时自动探测远端、无配置时按 `ASKIFY_LISTEN` 回退本机 `127.0.0.1:<port>/api/health`；
  - 验证错误/成功场景下目标地址展示符合预期且无回归。

## Acceptance Criteria

- [x] `askify healthcheck` 支持全局/局部 `--config`、`--server` 与环境变量 `ASKIFY_SERVER`，无 `--url` 时优先探测已配置的部署服务端地址而非硬编码回退 `127.0.0.1:4173`（并无缝支持 `--profile` / `ASKIFY_PROFILE` / 项目 `.askify.json`）。
- [x] 容器内无客户端配置文件时，按 `ASKIFY_LISTEN`（默认 `127.0.0.1:4173`）探活的既有行为保持兼容。
- [x] `cmd/askify/healthcheck_test.go` 补充上述优先级、错误 URL 展示与容器回退场景的单元测试，`go test -race ./cmd/askify/...` 全部通过。
- [x] 同步核对 `askify healthcheck --help` 文案准确反映实际解析顺序，并保留默认纯 `ok` 输出同时新增 `--json` 输出实际探测 `url` 与健康响应。

## Delivery & Evidence（2026-12-22）
- **交付文件**：`cmd/askify/main.go`（`runHealthcheck` 与 `resolveHealthcheckTargetURL`）、`cmd/askify/root.go`（更新子命令简介）、`cmd/askify/healthcheck_test.go`。
- **核查边界**：其余运维子命令中 `serve` / `guide` / `skill` / `profile` 为纯本地操作，无需连远端服务；`storage check` 已读取分层配置；`mcp` / `mode` 已走 `newAPIClient`。
- **验证证据**：`go test -race -v -run TestCLIHealthcheck ./cmd/askify/...`、`golangci-lint run --new-from-rev=HEAD ./...`（0 issues）、真实二进制 `askify healthcheck --json` 命中 `http://askify.internal/api/health` 返回 `ok: true`。
- **规范**：无需更新 — 属于 CLI 地址解析缺陷修复，未新增或修改跨模块工程规范。
