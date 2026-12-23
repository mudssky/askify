-- +goose Up
-- Askify SQLite 工作区投影与内置原生项目库基线迁移（幂等 IF NOT EXISTS，支持历史旧库平滑接管）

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
    archived          INTEGER NOT NULL DEFAULT 0,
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
    labels_json       TEXT NOT NULL DEFAULT '[]',
    parent            TEXT NOT NULL DEFAULT '',
    depends_on_json   TEXT NOT NULL DEFAULT '[]',
    repos_json        TEXT NOT NULL DEFAULT '[]',
    branch            TEXT NOT NULL DEFAULT '',
    source_kind       TEXT NOT NULL DEFAULT '',
    external_id       TEXT NOT NULL DEFAULT '',
    external_url      TEXT NOT NULL DEFAULT '',
    external_ref_json TEXT NOT NULL DEFAULT '',
    created_at        TEXT NOT NULL DEFAULT '',
    updated_at        TEXT NOT NULL DEFAULT '',
    completed_at      TEXT NOT NULL DEFAULT '',
    docs_json         TEXT NOT NULL DEFAULT '[]',
    source_host       TEXT NOT NULL DEFAULT '',
    content_hash      TEXT NOT NULL DEFAULT '',
    mtime_ns          INTEGER NOT NULL DEFAULT 0,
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
    repos_json      TEXT NOT NULL DEFAULT '[]',
    last_verified   TEXT NOT NULL DEFAULT '',
    has_frontmatter INTEGER NOT NULL DEFAULT 0,
    legacy_format   INTEGER NOT NULL DEFAULT 0,
    size_bytes      INTEGER NOT NULL DEFAULT 0,
    line_count      INTEGER NOT NULL DEFAULT 0,
    oversized       INTEGER NOT NULL DEFAULT 0,
    template_stub   INTEGER NOT NULL DEFAULT 0,
    unverified      INTEGER NOT NULL DEFAULT 0,
    stale           INTEGER NOT NULL DEFAULT 0,
    issues_json     TEXT NOT NULL DEFAULT '[]',
    content_hash    TEXT NOT NULL DEFAULT '',
    mtime_ns        INTEGER NOT NULL DEFAULT 0,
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
    milestones_json   TEXT NOT NULL DEFAULT '[]',
    content_hash      TEXT NOT NULL DEFAULT '',
    mtime_ns          INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (workspace_id, id)
);

CREATE TABLE IF NOT EXISTS ws_docs (
    workspace_id TEXT NOT NULL,
    kind         TEXT NOT NULL,
    rel_path     TEXT NOT NULL,
    task_rel_dir TEXT NOT NULL DEFAULT '',
    title        TEXT NOT NULL DEFAULT '',
    content      TEXT NOT NULL,
    size_bytes   INTEGER NOT NULL DEFAULT 0,
    content_hash TEXT NOT NULL DEFAULT '',
    mtime_ns     INTEGER NOT NULL DEFAULT 0,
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
    duration_ms  REAL NOT NULL DEFAULT 0,
    ok           INTEGER NOT NULL DEFAULT 1,
    exit_code    INTEGER NOT NULL DEFAULT 0,
    error_type   TEXT NOT NULL DEFAULT '',
    error_code   TEXT NOT NULL DEFAULT '',
    host         TEXT NOT NULL DEFAULT '',
    cwd_rel      TEXT NOT NULL DEFAULT '',
    scope        TEXT NOT NULL DEFAULT '',
    repos_json   TEXT NOT NULL DEFAULT '[]',
    task_id      TEXT NOT NULL DEFAULT '',
    args_json    TEXT NOT NULL DEFAULT '[]',
    payload_json TEXT NOT NULL DEFAULT '{}',
    PRIMARY KEY (workspace_id, event_id)
);
CREATE INDEX IF NOT EXISTS idx_ws_events_ws_ts ON ws_events(workspace_id, ts DESC);

CREATE TABLE IF NOT EXISTS ws_file_state (
    workspace_id TEXT NOT NULL,
    file_kind    TEXT NOT NULL,
    rel_path     TEXT NOT NULL,
    size_bytes   INTEGER NOT NULL DEFAULT 0,
    mtime_ns     INTEGER NOT NULL DEFAULT 0,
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
