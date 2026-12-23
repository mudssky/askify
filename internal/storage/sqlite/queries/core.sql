-- name: ListItemPayloads :many
SELECT payload
FROM items
ORDER BY created_at ASC, id ASC;

-- name: UpsertItem :exec
INSERT INTO items (
    id, kind, status, priority, project, host, source, title, search_text, payload, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
    kind        = excluded.kind,
    status      = excluded.status,
    priority    = excluded.priority,
    project     = excluded.project,
    host        = excluded.host,
    source      = excluded.source,
    title       = excluded.title,
    search_text = excluded.search_text,
    payload     = excluded.payload,
    updated_at  = excluded.updated_at;

-- name: GetUserPreferences :one
SELECT payload, version, updated_at
FROM user_preferences
WHERE user_id = ?;

-- name: GetUserPreferencesPayloadVersion :one
SELECT payload, version
FROM user_preferences
WHERE user_id = ?;

-- name: UpsertUserPreferences :exec
INSERT INTO user_preferences (user_id, payload, version, updated_at)
VALUES (?, ?, ?, ?)
ON CONFLICT(user_id) DO UPDATE SET
    payload    = excluded.payload,
    version    = excluded.version,
    updated_at = excluded.updated_at;

-- name: ListArtifactPayloads :many
SELECT payload
FROM standalone_artifacts
ORDER BY created_at ASC, id ASC;

-- name: UpsertArtifact :exec
INSERT INTO standalone_artifacts (id, kind, project, pinned, payload, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
    kind       = excluded.kind,
    project    = excluded.project,
    pinned     = excluded.pinned,
    payload    = excluded.payload,
    updated_at = excluded.updated_at;

-- name: DeleteArtifact :execrows
DELETE FROM standalone_artifacts
WHERE id = ?;

-- name: ListArtifactFolders :many
SELECT path, created_at, updated_at
FROM artifact_folders
ORDER BY path ASC;

-- name: UpsertArtifactFolder :exec
INSERT INTO artifact_folders (path, created_at, updated_at)
VALUES (?, ?, ?)
ON CONFLICT(path) DO UPDATE SET
    updated_at = excluded.updated_at;

-- name: DeleteArtifactFolder :exec
DELETE FROM artifact_folders
WHERE path = ?;

-- name: ListNoticePayloads :many
SELECT payload
FROM notices
ORDER BY last_seen_at ASC, id ASC;

-- name: UpsertNotice :exec
INSERT INTO notices (id, level, project, source, group_key, read, deferred, payload, created_at, last_seen_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
    level        = excluded.level,
    project      = excluded.project,
    source       = excluded.source,
    group_key    = excluded.group_key,
    read         = excluded.read,
    deferred     = excluded.deferred,
    payload      = excluded.payload,
    last_seen_at = excluded.last_seen_at;

-- name: DeleteNotice :execrows
DELETE FROM notices
WHERE id = ?;

-- name: DeleteAllNotices :execrows
DELETE FROM notices;

-- name: DeleteReadNotices :execrows
DELETE FROM notices
WHERE read = 1;

-- name: GetShareMeta :one
SELECT value
FROM share_meta
WHERE key = ?;

-- name: InsertShareMeta :exec
INSERT INTO share_meta (key, value)
VALUES (?, ?)
ON CONFLICT(key) DO NOTHING;

-- name: ListShareLinkPayloads :many
SELECT payload
FROM share_links
ORDER BY created_at ASC, id ASC;

-- name: UpsertShareLink :exec
INSERT INTO share_links (id, short_code, target_kind, target_id, payload, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
    short_code  = excluded.short_code,
    target_kind = excluded.target_kind,
    target_id   = excluded.target_id,
    payload     = excluded.payload,
    updated_at  = excluded.updated_at;

-- name: ListShareVotePayloads :many
SELECT payload
FROM share_votes
ORDER BY created_at ASC, id ASC;

-- name: UpsertShareVote :exec
INSERT INTO share_votes (id, share_id, item_id, voter_key_hash, device_fp_hash, role, payload, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
    device_fp_hash = excluded.device_fp_hash,
    role           = excluded.role,
    payload        = excluded.payload,
    updated_at     = excluded.updated_at;

-- name: ListDeviceAliasPayloads :many
SELECT payload
FROM voter_device_aliases
ORDER BY updated_at DESC;

-- name: UpsertDeviceAlias :exec
INSERT INTO voter_device_aliases (device_fp_hash, payload, updated_at)
VALUES (?, ?, ?)
ON CONFLICT(device_fp_hash) DO UPDATE SET
    payload    = excluded.payload,
    updated_at = excluded.updated_at;

-- name: DeleteDeviceAlias :execrows
DELETE FROM voter_device_aliases
WHERE device_fp_hash = ?;

-- name: ListShareVisits :many
SELECT id, share_id, visitor_fp_hash, ua_summary, device_class, visited_at
FROM share_visits
ORDER BY visited_at ASC, id ASC;

-- name: InsertShareVisit :exec
INSERT INTO share_visits (id, share_id, visitor_fp_hash, ua_summary, device_class, visited_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO NOTHING;
