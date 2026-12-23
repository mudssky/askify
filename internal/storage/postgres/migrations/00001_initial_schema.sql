-- +goose Up
-- Askify PostgreSQL 统一存储基线迁移（主库 + 多用户认证 + 工作区投影）
-- 采用 PostgreSQL 原生类型（JSONB / TIMESTAMPTZ / BOOLEAN / TSVECTOR GIN 全文索引）

CREATE TABLE IF NOT EXISTS items (
    id          TEXT PRIMARY KEY,
    kind        TEXT NOT NULL,
    status      TEXT NOT NULL,
    priority    TEXT NOT NULL DEFAULT 'normal',
    project     TEXT NOT NULL DEFAULT '',
    host        TEXT NOT NULL DEFAULT '',
    source      TEXT NOT NULL DEFAULT '',
    title       TEXT NOT NULL,
    search_text TEXT NOT NULL DEFAULT '',
    search_tsv  TSVECTOR GENERATED ALWAYS AS (to_tsvector('simple', coalesce(search_text, ''))) STORED,
    payload     JSONB NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_items_status_created ON items(status, created_at);
CREATE INDEX IF NOT EXISTS idx_items_project ON items(project);
CREATE INDEX IF NOT EXISTS idx_items_host ON items(host);
CREATE INDEX IF NOT EXISTS idx_items_search_tsv ON items USING GIN (search_tsv);

CREATE TABLE IF NOT EXISTS user_preferences (
    user_id    TEXT PRIMARY KEY,
    payload    JSONB NOT NULL,
    version    BIGINT NOT NULL DEFAULT 1,
    updated_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE IF NOT EXISTS standalone_artifacts (
    id         TEXT PRIMARY KEY,
    kind       TEXT NOT NULL,
    project    TEXT NOT NULL DEFAULT '',
    pinned     BOOLEAN NOT NULL DEFAULT FALSE,
    payload    JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_standalone_artifacts_created ON standalone_artifacts(created_at);
CREATE INDEX IF NOT EXISTS idx_standalone_artifacts_project ON standalone_artifacts(project);

CREATE TABLE IF NOT EXISTS artifact_folders (
    path       TEXT PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE IF NOT EXISTS notices (
    id           TEXT PRIMARY KEY,
    level        TEXT NOT NULL DEFAULT 'info',
    project      TEXT NOT NULL DEFAULT '',
    source       TEXT NOT NULL DEFAULT '',
    group_key    TEXT NOT NULL DEFAULT '',
    read         BOOLEAN NOT NULL DEFAULT FALSE,
    deferred     BOOLEAN NOT NULL DEFAULT FALSE,
    payload      JSONB NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL,
    last_seen_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_notices_last_seen ON notices(last_seen_at DESC);
CREATE INDEX IF NOT EXISTS idx_notices_read_seen ON notices(read, last_seen_at DESC);
CREATE INDEX IF NOT EXISTS idx_notices_group_key ON notices(group_key, last_seen_at DESC);

CREATE TABLE IF NOT EXISTS share_meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS share_links (
    id          TEXT PRIMARY KEY,
    short_code  TEXT UNIQUE NOT NULL,
    target_kind TEXT NOT NULL,
    target_id   TEXT NOT NULL,
    payload     JSONB NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_share_links_target ON share_links(target_kind, target_id);

CREATE TABLE IF NOT EXISTS share_votes (
    id             TEXT PRIMARY KEY,
    share_id       TEXT NOT NULL,
    item_id        TEXT NOT NULL,
    voter_key_hash TEXT NOT NULL,
    device_fp_hash TEXT NOT NULL DEFAULT '',
    role           TEXT NOT NULL DEFAULT 'voter',
    payload        JSONB NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL,
    updated_at     TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_share_votes_item ON share_votes(item_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_share_votes_share ON share_votes(share_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS voter_device_aliases (
    device_fp_hash TEXT PRIMARY KEY,
    payload        JSONB NOT NULL,
    updated_at     TIMESTAMPTZ NOT NULL
);

CREATE TABLE IF NOT EXISTS share_visits (
    id              TEXT PRIMARY KEY,
    share_id        TEXT NOT NULL,
    visitor_fp_hash TEXT NOT NULL,
    ua_summary      TEXT NOT NULL DEFAULT '',
    device_class    TEXT NOT NULL DEFAULT 'desktop',
    visited_at      TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_share_visits_share_time ON share_visits(share_id, visited_at DESC);

CREATE TABLE IF NOT EXISTS users (
    id                TEXT PRIMARY KEY,
    username          TEXT UNIQUE NOT NULL,
    display_name      TEXT NOT NULL DEFAULT '',
    avatar_url        TEXT NOT NULL DEFAULT '',
    role              TEXT NOT NULL DEFAULT 'member',
    password_hash     TEXT NOT NULL DEFAULT '',
    dingtalk_union_id TEXT,
    dingtalk_open_id  TEXT NOT NULL DEFAULT '',
    disabled          BOOLEAN NOT NULL DEFAULT FALSE,
    created_at        TIMESTAMPTZ NOT NULL,
    updated_at        TIMESTAMPTZ NOT NULL,
    last_login_at     TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_dingtalk_union
    ON users(dingtalk_union_id)
    WHERE dingtalk_union_id IS NOT NULL AND dingtalk_union_id <> '';

CREATE TABLE IF NOT EXISTS user_sessions (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL,
    token_hash   TEXT UNIQUE NOT NULL,
    user_agent   TEXT NOT NULL DEFAULT '',
    expires_at   TIMESTAMPTZ NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL,
    last_seen_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_user_sessions_user ON user_sessions(user_id);

CREATE TABLE IF NOT EXISTS user_tokens (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL,
    name         TEXT NOT NULL,
    prefix       TEXT NOT NULL,
    token_hash   TEXT UNIQUE NOT NULL,
    last_used_at TIMESTAMPTZ,
    expires_at   TIMESTAMPTZ,
    revoked_at   TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_user_tokens_user ON user_tokens(user_id);

CREATE TABLE IF NOT EXISTS user_invites (
    id                 TEXT PRIMARY KEY,
    code               TEXT UNIQUE NOT NULL,
    role               TEXT NOT NULL DEFAULT 'member',
    note               TEXT NOT NULL DEFAULT '',
    max_uses           INTEGER NOT NULL DEFAULT 1,
    used_count         INTEGER NOT NULL DEFAULT 0,
    created_by_user_id TEXT NOT NULL DEFAULT '',
    expires_at         TIMESTAMPTZ,
    revoked_at         TIMESTAMPTZ,
    created_at         TIMESTAMPTZ NOT NULL
);

CREATE TABLE IF NOT EXISTS ws_workspaces (
    id             TEXT PRIMARY KEY,
    owner_user_id  TEXT NOT NULL DEFAULT '',
    name           TEXT NOT NULL,
    description    TEXT NOT NULL DEFAULT '',
    rel_path       TEXT NOT NULL DEFAULT '',
    repo_key       TEXT NOT NULL DEFAULT '',
    kind           TEXT NOT NULL,
    data_dir_name  TEXT NOT NULL,
    source_host    TEXT NOT NULL DEFAULT '',
    source_mode    TEXT NOT NULL DEFAULT 'local',
    last_synced_at TEXT NOT NULL DEFAULT '',
    created_at     TEXT NOT NULL DEFAULT '',
    updated_at     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_ws_workspaces_repo_key ON ws_workspaces(repo_key);

CREATE TABLE IF NOT EXISTS ws_tasks (
    workspace_id      TEXT NOT NULL,
    rel_dir           TEXT NOT NULL,
    dir_name          TEXT NOT NULL,
    archived          BOOLEAN NOT NULL DEFAULT FALSE,
    archive_month     TEXT NOT NULL DEFAULT '',
    id                TEXT NOT NULL,
    name              TEXT NOT NULL,
    title             TEXT NOT NULL,
    description       TEXT NOT NULL DEFAULT '',
    status            TEXT NOT NULL,
    priority          TEXT NOT NULL DEFAULT '',
    scope             TEXT NOT NULL DEFAULT '',
    author            TEXT NOT NULL DEFAULT '',
    assignee          TEXT NOT NULL DEFAULT '',
    roadmap           TEXT NOT NULL DEFAULT '',
    milestone         TEXT NOT NULL DEFAULT '',
    checkpoint        TEXT NOT NULL DEFAULT '',
    labels_json       JSONB NOT NULL DEFAULT '[]'::jsonb,
    parent            TEXT NOT NULL DEFAULT '',
    depends_on_json   JSONB NOT NULL DEFAULT '[]'::jsonb,
    repos_json        JSONB NOT NULL DEFAULT '[]'::jsonb,
    branch            TEXT NOT NULL DEFAULT '',
    source_kind       TEXT NOT NULL DEFAULT '',
    external_id       TEXT NOT NULL DEFAULT '',
    external_url      TEXT NOT NULL DEFAULT '',
    external_ref_json TEXT NOT NULL DEFAULT '',
    created_at        TEXT NOT NULL DEFAULT '',
    updated_at        TEXT NOT NULL DEFAULT '',
    completed_at      TEXT NOT NULL DEFAULT '',
    docs_json         JSONB NOT NULL DEFAULT '[]'::jsonb,
    source_host       TEXT NOT NULL DEFAULT '',
    content_hash      TEXT NOT NULL DEFAULT '',
    mtime_ns          BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (workspace_id, rel_dir)
);
CREATE INDEX IF NOT EXISTS idx_ws_tasks_ws_arch ON ws_tasks(workspace_id, archived, archive_month);
CREATE INDEX IF NOT EXISTS idx_ws_tasks_ws_status ON ws_tasks(workspace_id, status);
CREATE INDEX IF NOT EXISTS idx_ws_tasks_ws_dirname ON ws_tasks(workspace_id, dir_name);
CREATE INDEX IF NOT EXISTS idx_ws_tasks_source_kind ON ws_tasks(source_kind);
CREATE INDEX IF NOT EXISTS idx_ws_tasks_updated_at ON ws_tasks(updated_at);
CREATE INDEX IF NOT EXISTS idx_ws_tasks_ws_milestone ON ws_tasks(workspace_id, milestone);
CREATE INDEX IF NOT EXISTS idx_ws_tasks_id ON ws_tasks(id);

CREATE TABLE IF NOT EXISTS ws_specs (
    workspace_id    TEXT NOT NULL,
    rel_path        TEXT NOT NULL,
    title           TEXT NOT NULL,
    status          TEXT NOT NULL,
    scope           TEXT NOT NULL DEFAULT '',
    repos_json      JSONB NOT NULL DEFAULT '[]'::jsonb,
    last_verified   TEXT NOT NULL DEFAULT '',
    has_frontmatter BOOLEAN NOT NULL DEFAULT FALSE,
    legacy_format   BOOLEAN NOT NULL DEFAULT FALSE,
    size_bytes      BIGINT NOT NULL DEFAULT 0,
    line_count      INTEGER NOT NULL DEFAULT 0,
    oversized       BOOLEAN NOT NULL DEFAULT FALSE,
    template_stub   BOOLEAN NOT NULL DEFAULT FALSE,
    unverified      BOOLEAN NOT NULL DEFAULT FALSE,
    stale           BOOLEAN NOT NULL DEFAULT FALSE,
    issues_json     JSONB NOT NULL DEFAULT '[]'::jsonb,
    content_hash    TEXT NOT NULL DEFAULT '',
    mtime_ns        BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (workspace_id, rel_path)
);

CREATE TABLE IF NOT EXISTS ws_roadmaps (
    workspace_id      TEXT NOT NULL,
    id                TEXT NOT NULL,
    slug              TEXT NOT NULL DEFAULT '',
    title             TEXT NOT NULL,
    description       TEXT NOT NULL DEFAULT '',
    status            TEXT NOT NULL DEFAULT 'active',
    scope             TEXT NOT NULL DEFAULT '',
    naming            TEXT NOT NULL DEFAULT 'custom',
    checkpoint_policy TEXT NOT NULL DEFAULT 'milestone',
    created_at        TEXT NOT NULL DEFAULT '',
    updated_at        TEXT NOT NULL DEFAULT '',
    external_ref_json TEXT NOT NULL DEFAULT '',
    doc_path          TEXT NOT NULL DEFAULT '',
    doc_summary       TEXT NOT NULL DEFAULT '',
    milestones_json   JSONB NOT NULL DEFAULT '[]'::jsonb,
    content_hash      TEXT NOT NULL DEFAULT '',
    mtime_ns          BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (workspace_id, id)
);

CREATE TABLE IF NOT EXISTS ws_docs (
    workspace_id TEXT NOT NULL,
    kind         TEXT NOT NULL,
    rel_path     TEXT NOT NULL,
    task_rel_dir TEXT NOT NULL DEFAULT '',
    title        TEXT NOT NULL DEFAULT '',
    content      TEXT NOT NULL,
    size_bytes   BIGINT NOT NULL DEFAULT 0,
    content_hash TEXT NOT NULL DEFAULT '',
    mtime_ns     BIGINT NOT NULL DEFAULT 0,
    updated_at   TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (workspace_id, kind, rel_path)
);
CREATE INDEX IF NOT EXISTS idx_ws_docs_task ON ws_docs(workspace_id, kind, task_rel_dir);

CREATE TABLE IF NOT EXISTS ws_events (
    workspace_id TEXT NOT NULL,
    event_id     TEXT NOT NULL,
    ts           TEXT NOT NULL,
    action       TEXT NOT NULL,
    subaction    TEXT NOT NULL DEFAULT '',
    duration_ms  DOUBLE PRECISION NOT NULL DEFAULT 0,
    ok           BOOLEAN NOT NULL DEFAULT TRUE,
    exit_code    INTEGER NOT NULL DEFAULT 0,
    error_type   TEXT NOT NULL DEFAULT '',
    error_code   TEXT NOT NULL DEFAULT '',
    host         TEXT NOT NULL DEFAULT '',
    cwd_rel      TEXT NOT NULL DEFAULT '',
    scope        TEXT NOT NULL DEFAULT '',
    repos_json   JSONB NOT NULL DEFAULT '[]'::jsonb,
    task_id      TEXT NOT NULL DEFAULT '',
    args_json    JSONB NOT NULL DEFAULT '[]'::jsonb,
    payload_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    PRIMARY KEY (workspace_id, event_id)
);
CREATE INDEX IF NOT EXISTS idx_ws_events_ws_ts ON ws_events(workspace_id, ts DESC);

CREATE TABLE IF NOT EXISTS ws_file_state (
    workspace_id TEXT NOT NULL,
    file_kind    TEXT NOT NULL,
    rel_path     TEXT NOT NULL,
    size_bytes   BIGINT NOT NULL DEFAULT 0,
    mtime_ns     BIGINT NOT NULL DEFAULT 0,
    content_hash TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (workspace_id, file_kind, rel_path)
);

CREATE TABLE IF NOT EXISTS ws_sequences (
    prefix TEXT PRIMARY KEY,
    seq    INTEGER NOT NULL DEFAULT 0
);

-- +goose Down
DROP TABLE IF EXISTS ws_sequences;
DROP TABLE IF EXISTS ws_file_state;
DROP TABLE IF EXISTS ws_events;
DROP TABLE IF EXISTS ws_docs;
DROP TABLE IF EXISTS ws_roadmaps;
DROP TABLE IF EXISTS ws_specs;
DROP TABLE IF EXISTS ws_tasks;
DROP TABLE IF EXISTS ws_workspaces;
DROP TABLE IF EXISTS user_invites;
DROP TABLE IF EXISTS user_tokens;
DROP TABLE IF EXISTS user_sessions;
DROP TABLE IF EXISTS users;
DROP TABLE IF EXISTS share_visits;
DROP TABLE IF EXISTS voter_device_aliases;
DROP TABLE IF EXISTS share_votes;
DROP TABLE IF EXISTS share_links;
DROP TABLE IF EXISTS share_meta;
DROP TABLE IF EXISTS notices;
DROP TABLE IF EXISTS artifact_folders;
DROP TABLE IF EXISTS standalone_artifacts;
DROP TABLE IF EXISTS user_preferences;
DROP TABLE IF EXISTS items;
