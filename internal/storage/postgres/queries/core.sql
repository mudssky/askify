-- name: ListItemPayloads :many
SELECT payload
FROM items
ORDER BY created_at ASC, id ASC;

-- name: UpsertItem :exec
INSERT INTO items (
    id, kind, status, priority, project, host, source, title, search_text, payload, created_at, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
ON CONFLICT(id) DO UPDATE SET
    kind        = EXCLUDED.kind,
    status      = EXCLUDED.status,
    priority    = EXCLUDED.priority,
    project     = EXCLUDED.project,
    host        = EXCLUDED.host,
    source      = EXCLUDED.source,
    title       = EXCLUDED.title,
    search_text = EXCLUDED.search_text,
    payload     = EXCLUDED.payload,
    updated_at  = EXCLUDED.updated_at;

-- name: SearchItemIDsByTSQuery :many
SELECT id
FROM items
WHERE search_tsv @@ to_tsquery('simple', $1);

-- name: GetUserPreferences :one
SELECT payload, version, updated_at
FROM user_preferences
WHERE user_id = $1;

-- name: GetUserPreferencesPayloadVersion :one
SELECT payload, version
FROM user_preferences
WHERE user_id = $1
FOR UPDATE;

-- name: UpsertUserPreferences :exec
INSERT INTO user_preferences (user_id, payload, version, updated_at)
VALUES ($1, $2, $3, $4)
ON CONFLICT(user_id) DO UPDATE SET
    payload    = EXCLUDED.payload,
    version    = EXCLUDED.version,
    updated_at = EXCLUDED.updated_at;

-- name: ListArtifactPayloads :many
SELECT payload
FROM standalone_artifacts
ORDER BY created_at ASC, id ASC;

-- name: UpsertArtifact :exec
INSERT INTO standalone_artifacts (id, kind, project, pinned, payload, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT(id) DO UPDATE SET
    kind       = EXCLUDED.kind,
    project    = EXCLUDED.project,
    pinned     = EXCLUDED.pinned,
    payload    = EXCLUDED.payload,
    updated_at = EXCLUDED.updated_at;

-- name: DeleteArtifact :execrows
DELETE FROM standalone_artifacts
WHERE id = $1;

-- name: ListArtifactFolders :many
SELECT path, created_at, updated_at
FROM artifact_folders
ORDER BY path ASC;

-- name: UpsertArtifactFolder :exec
INSERT INTO artifact_folders (path, created_at, updated_at)
VALUES ($1, $2, $3)
ON CONFLICT(path) DO UPDATE SET
    updated_at = EXCLUDED.updated_at;

-- name: DeleteArtifactFolder :exec
DELETE FROM artifact_folders
WHERE path = $1;

-- name: ListNoticePayloads :many
SELECT payload
FROM notices
ORDER BY last_seen_at ASC, id ASC;

-- name: UpsertNotice :exec
INSERT INTO notices (id, level, project, source, group_key, read, deferred, payload, created_at, last_seen_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT(id) DO UPDATE SET
    level        = EXCLUDED.level,
    project      = EXCLUDED.project,
    source       = EXCLUDED.source,
    group_key    = EXCLUDED.group_key,
    read         = EXCLUDED.read,
    deferred     = EXCLUDED.deferred,
    payload      = EXCLUDED.payload,
    last_seen_at = EXCLUDED.last_seen_at;

-- name: DeleteNotice :execrows
DELETE FROM notices
WHERE id = $1;

-- name: DeleteAllNotices :execrows
DELETE FROM notices;

-- name: DeleteReadNotices :execrows
DELETE FROM notices
WHERE read = TRUE;

-- name: GetShareMeta :one
SELECT value
FROM share_meta
WHERE key = $1;

-- name: InsertShareMeta :exec
INSERT INTO share_meta (key, value)
VALUES ($1, $2)
ON CONFLICT(key) DO NOTHING;

-- name: ListShareLinkPayloads :many
SELECT payload
FROM share_links
ORDER BY created_at ASC, id ASC;

-- name: UpsertShareLink :exec
INSERT INTO share_links (id, short_code, target_kind, target_id, payload, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT(id) DO UPDATE SET
    short_code  = EXCLUDED.short_code,
    target_kind = EXCLUDED.target_kind,
    target_id   = EXCLUDED.target_id,
    payload     = EXCLUDED.payload,
    updated_at  = EXCLUDED.updated_at;

-- name: ListShareVotePayloads :many
SELECT payload
FROM share_votes
ORDER BY created_at ASC, id ASC;

-- name: UpsertShareVote :exec
INSERT INTO share_votes (id, share_id, item_id, voter_key_hash, device_fp_hash, role, payload, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT(id) DO UPDATE SET
    device_fp_hash = EXCLUDED.device_fp_hash,
    role           = EXCLUDED.role,
    payload        = EXCLUDED.payload,
    updated_at     = EXCLUDED.updated_at;

-- name: ListDeviceAliasPayloads :many
SELECT payload
FROM voter_device_aliases
ORDER BY updated_at DESC;

-- name: UpsertDeviceAlias :exec
INSERT INTO voter_device_aliases (device_fp_hash, payload, updated_at)
VALUES ($1, $2, $3)
ON CONFLICT(device_fp_hash) DO UPDATE SET
    payload    = EXCLUDED.payload,
    updated_at = EXCLUDED.updated_at;

-- name: DeleteDeviceAlias :execrows
DELETE FROM voter_device_aliases
WHERE device_fp_hash = $1;

-- name: ListShareVisits :many
SELECT id, share_id, visitor_fp_hash, ua_summary, device_class, visited_at
FROM share_visits
ORDER BY visited_at ASC, id ASC;

-- name: InsertShareVisit :exec
INSERT INTO share_visits (id, share_id, visitor_fp_hash, ua_summary, device_class, visited_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT(id) DO NOTHING;
