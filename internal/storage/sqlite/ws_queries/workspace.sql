-- name: CountWorkspaces :one
SELECT COUNT(*)
FROM ws_workspaces;

-- name: GetWorkspaceByID :one
SELECT id, owner_user_id, name, description, rel_path, repo_key, kind, data_dir_name, source_host, source_mode, last_synced_at, created_at, updated_at
FROM ws_workspaces
WHERE id = ?;

-- name: GetWorkspaceRepoKey :one
SELECT repo_key
FROM ws_workspaces
WHERE id = ?;

-- name: FindWorkspaceIDByRepoKey :one
SELECT id
FROM ws_workspaces
WHERE repo_key = ?
ORDER BY last_synced_at DESC, id ASC
LIMIT 1;

-- name: ClaimLegacyBuiltinWorkspaces :exec
UPDATE ws_workspaces
SET owner_user_id = ?
WHERE kind = 'builtin' AND (owner_user_id = '' OR owner_user_id = 'default');

-- name: LoadFileStates :many
SELECT file_kind, rel_path, size_bytes, mtime_ns, content_hash
FROM ws_file_state
WHERE workspace_id = ?;

-- name: LoadFileHashes :many
SELECT file_kind, rel_path, content_hash
FROM ws_file_state
WHERE workspace_id = ?;

-- name: CountWorkspaceEvents :one
SELECT COUNT(*)
FROM ws_events
WHERE workspace_id = ?;

-- name: GetDocument :one
SELECT title, content, size_bytes
FROM ws_docs
WHERE workspace_id = ? AND kind = ? AND rel_path = ?;

-- name: GetTaskDoc :one
SELECT rel_path, title, content, size_bytes, updated_at
FROM ws_docs
WHERE workspace_id = ? AND kind = 'task' AND rel_path = ?;

-- name: ListTaskDocs :many
SELECT rel_path, title, content, size_bytes, updated_at
FROM ws_docs
WHERE workspace_id = ? AND kind = 'task' AND task_rel_dir = ?
ORDER BY CASE WHEN rel_path = task_rel_dir || '/prd.md' THEN 0 ELSE 1 END, rel_path ASC;

-- name: GetSequence :one
SELECT seq
FROM ws_sequences
WHERE prefix = ?;

-- name: InsertSequence :exec
INSERT INTO ws_sequences (prefix, seq)
VALUES (?, ?);

-- name: UpdateSequence :exec
UPDATE ws_sequences
SET seq = ?
WHERE prefix = ?;
