-- +goose Up
-- Askify SQLite 核心主库与多用户认证表基线迁移（幂等 IF NOT EXISTS，支持历史旧库零丢数据接管）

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
    payload     TEXT NOT NULL,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_items_status_created ON items(status, created_at);
CREATE INDEX IF NOT EXISTS idx_items_project ON items(project);
CREATE INDEX IF NOT EXISTS idx_items_host ON items(host);

CREATE VIRTUAL TABLE IF NOT EXISTS items_fts USING fts5(
    id UNINDEXED,
    search_text,
    tokenize = 'unicode61'
);

CREATE TABLE IF NOT EXISTS user_preferences (
    user_id    TEXT PRIMARY KEY,
    payload    TEXT NOT NULL,
    version    INTEGER NOT NULL DEFAULT 1,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS standalone_artifacts (
    id         TEXT PRIMARY KEY,
    kind       TEXT NOT NULL,
    project    TEXT NOT NULL DEFAULT '',
    pinned     INTEGER NOT NULL DEFAULT 0,
    payload    TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_standalone_artifacts_created ON standalone_artifacts(created_at);
CREATE INDEX IF NOT EXISTS idx_standalone_artifacts_project ON standalone_artifacts(project);

CREATE TABLE IF NOT EXISTS artifact_folders (
    path       TEXT PRIMARY KEY,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS notices (
    id           TEXT PRIMARY KEY,
    level        TEXT NOT NULL DEFAULT 'info',
    project      TEXT NOT NULL DEFAULT '',
    source       TEXT NOT NULL DEFAULT '',
    group_key    TEXT NOT NULL DEFAULT '',
    read         INTEGER NOT NULL DEFAULT 0,
    deferred     INTEGER NOT NULL DEFAULT 0,
    payload      TEXT NOT NULL,
    created_at   TEXT NOT NULL,
    last_seen_at TEXT NOT NULL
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
    payload     TEXT NOT NULL,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_share_links_target ON share_links(target_kind, target_id);

CREATE TABLE IF NOT EXISTS share_votes (
    id             TEXT PRIMARY KEY,
    share_id       TEXT NOT NULL,
    item_id        TEXT NOT NULL,
    voter_key_hash TEXT NOT NULL,
    device_fp_hash TEXT NOT NULL DEFAULT '',
    role           TEXT NOT NULL DEFAULT 'voter',
    payload        TEXT NOT NULL,
    created_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_share_votes_item ON share_votes(item_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_share_votes_share ON share_votes(share_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS voter_device_aliases (
    device_fp_hash TEXT PRIMARY KEY,
    payload        TEXT NOT NULL,
    updated_at     TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS share_visits (
    id              TEXT PRIMARY KEY,
    share_id        TEXT NOT NULL,
    visitor_fp_hash TEXT NOT NULL,
    ua_summary      TEXT NOT NULL DEFAULT '',
    device_class    TEXT NOT NULL DEFAULT 'desktop',
    visited_at      TEXT NOT NULL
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
    disabled          INTEGER NOT NULL DEFAULT 0,
    created_at        TEXT NOT NULL,
    updated_at        TEXT NOT NULL,
    last_login_at     TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_dingtalk_union
    ON users(dingtalk_union_id)
    WHERE dingtalk_union_id IS NOT NULL AND dingtalk_union_id != '';

CREATE TABLE IF NOT EXISTS user_sessions (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL,
    token_hash   TEXT UNIQUE NOT NULL,
    user_agent   TEXT NOT NULL DEFAULT '',
    expires_at   TEXT NOT NULL,
    created_at   TEXT NOT NULL,
    last_seen_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_user_sessions_user ON user_sessions(user_id);

CREATE TABLE IF NOT EXISTS user_tokens (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL,
    name         TEXT NOT NULL,
    prefix       TEXT NOT NULL,
    token_hash   TEXT UNIQUE NOT NULL,
    last_used_at TEXT NOT NULL DEFAULT '',
    expires_at   TEXT NOT NULL DEFAULT '',
    revoked_at   TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL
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
    expires_at         TEXT NOT NULL DEFAULT '',
    revoked_at         TEXT NOT NULL DEFAULT '',
    created_at         TEXT NOT NULL
);

-- +goose Down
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
DROP TABLE IF EXISTS items_fts;
DROP TABLE IF EXISTS items;
