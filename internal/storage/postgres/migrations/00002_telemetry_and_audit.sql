-- +goose Up
-- Agent CLI/MCP 零正文遥测事件表与只追加敏感操作审计日志表（PostgreSQL 原生 TIMESTAMPTZ / BOOLEAN / JSONB）

CREATE TABLE IF NOT EXISTS telemetry_events (
    id             TEXT PRIMARY KEY,
    created_at     TIMESTAMPTZ NOT NULL,
    entry          TEXT NOT NULL,
    agent          TEXT NOT NULL DEFAULT 'unknown',
    command        TEXT NOT NULL,
    ok             BOOLEAN NOT NULL DEFAULT TRUE,
    exit_code      INTEGER NOT NULL DEFAULT 0,
    error_code     TEXT NOT NULL DEFAULT '',
    duration_ms    BIGINT NOT NULL DEFAULT 0,
    human_wait_ms  BIGINT NOT NULL DEFAULT 0,
    auto_released  BOOLEAN NOT NULL DEFAULT FALSE,
    asset_kind     TEXT NOT NULL DEFAULT '',
    user_id        TEXT NOT NULL DEFAULT '',
    username       TEXT NOT NULL DEFAULT '',
    auth_source    TEXT NOT NULL DEFAULT '',
    token_id       TEXT NOT NULL DEFAULT '',
    device_id      TEXT NOT NULL DEFAULT '',
    device_name    TEXT NOT NULL DEFAULT '',
    device_fp_hash TEXT NOT NULL DEFAULT '',
    host           TEXT NOT NULL DEFAULT '',
    os             TEXT NOT NULL DEFAULT '',
    arch           TEXT NOT NULL DEFAULT '',
    client_version TEXT NOT NULL DEFAULT '',
    meta           JSONB NOT NULL DEFAULT '{}'::jsonb
);
CREATE INDEX IF NOT EXISTS idx_telemetry_created ON telemetry_events(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_telemetry_user_created ON telemetry_events(user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_telemetry_device_created ON telemetry_events(device_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_telemetry_agent_created ON telemetry_events(agent, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_telemetry_ok_created ON telemetry_events(ok, created_at DESC);

CREATE TABLE IF NOT EXISTS audit_logs (
    id             TEXT PRIMARY KEY,
    created_at     TIMESTAMPTZ NOT NULL,
    category       TEXT NOT NULL,
    action         TEXT NOT NULL,
    result         TEXT NOT NULL DEFAULT 'success',
    actor_user_id  TEXT NOT NULL DEFAULT '',
    actor_username TEXT NOT NULL DEFAULT '',
    actor_role     TEXT NOT NULL DEFAULT '',
    auth_source    TEXT NOT NULL DEFAULT '',
    token_id       TEXT NOT NULL DEFAULT '',
    device_id      TEXT NOT NULL DEFAULT '',
    device_name    TEXT NOT NULL DEFAULT '',
    device_fp_hash TEXT NOT NULL DEFAULT '',
    client_ip_hash TEXT NOT NULL DEFAULT '',
    user_agent     TEXT NOT NULL DEFAULT '',
    target_type    TEXT NOT NULL DEFAULT '',
    target_id      TEXT NOT NULL DEFAULT '',
    summary        TEXT NOT NULL DEFAULT '',
    meta           JSONB NOT NULL DEFAULT '{}'::jsonb
);
CREATE INDEX IF NOT EXISTS idx_audit_created ON audit_logs(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_category_created ON audit_logs(category, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_action_created ON audit_logs(action, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_actor_created ON audit_logs(actor_user_id, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS audit_logs;
DROP TABLE IF EXISTS telemetry_events;
