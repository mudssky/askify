-- name: CountWorkspaces :one
SELECT COUNT(*)
FROM ws_workspaces;

-- name: GetWorkspaceByID :one
SELECT id, owner_user_id, name, description, rel_path, repo_key, kind, data_dir_name, source_host, source_mode, last_synced_at, created_at, updated_at
FROM ws_workspaces
WHERE id = $1;

-- name: GetWorkspaceRepoKey :one
SELECT repo_key
FROM ws_workspaces
WHERE id = $1;

-- name: FindWorkspaceIDByRepoKey :one
SELECT id
FROM ws_workspaces
WHERE repo_key = $1
ORDER BY last_synced_at DESC, id ASC
LIMIT 1;

-- name: ClaimLegacyBuiltinWorkspaces :exec
UPDATE ws_workspaces
SET owner_user_id = $1
WHERE kind = 'builtin' AND (owner_user_id = '' OR owner_user_id = 'default');

-- name: LoadFileStates :many
SELECT file_kind, rel_path, size_bytes, mtime_ns, content_hash
FROM ws_file_state
WHERE workspace_id = $1;

-- name: LoadFileHashes :many
SELECT file_kind, rel_path, content_hash
FROM ws_file_state
WHERE workspace_id = $1;

-- name: CountWorkspaceEvents :one
SELECT COUNT(*)
FROM ws_events
WHERE workspace_id = $1;

-- name: GetDocument :one
SELECT title, content, size_bytes
FROM ws_docs
WHERE workspace_id = $1 AND kind = $2 AND rel_path = $3;

-- name: GetTaskDoc :one
SELECT rel_path, title, content, size_bytes, updated_at
FROM ws_docs
WHERE workspace_id = $1 AND kind = 'task' AND rel_path = $2;

-- name: ListTaskDocs :many
SELECT rel_path, title, content, size_bytes, updated_at
FROM ws_docs
WHERE workspace_id = $1 AND kind = 'task' AND task_rel_dir = $2
ORDER BY CASE WHEN rel_path = task_rel_dir || '/prd.md' THEN 0 ELSE 1 END, rel_path ASC;

-- name: NextSequence :one
INSERT INTO ws_sequences (prefix, seq)
VALUES ($1, 1)
ON CONFLICT(prefix) DO UPDATE SET
    seq = ws_sequences.seq + 1
RETURNING seq;
