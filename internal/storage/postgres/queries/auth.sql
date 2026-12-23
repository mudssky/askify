-- name: CountUsers :one
SELECT COUNT(1)
FROM users;

-- name: CountActiveAdmins :one
SELECT COUNT(1)
FROM users
WHERE role = 'admin' AND disabled = FALSE;

-- name: CountUsersByUsername :one
SELECT COUNT(1)
FROM users
WHERE username = $1;

-- name: GetUserByID :one
SELECT id, username, display_name, avatar_url, role, password_hash, dingtalk_union_id, dingtalk_open_id, disabled, created_at, updated_at, last_login_at
FROM users
WHERE id = $1;

-- name: GetUserByUsername :one
SELECT id, username, display_name, avatar_url, role, password_hash, dingtalk_union_id, dingtalk_open_id, disabled, created_at, updated_at, last_login_at
FROM users
WHERE username = $1;

-- name: GetUserByDingTalkUnionID :one
SELECT id, username, display_name, avatar_url, role, password_hash, dingtalk_union_id, dingtalk_open_id, disabled, created_at, updated_at, last_login_at
FROM users
WHERE dingtalk_union_id = $1;

-- name: ListUsers :many
SELECT id, username, display_name, avatar_url, role, password_hash, dingtalk_union_id, dingtalk_open_id, disabled, created_at, updated_at, last_login_at
FROM users
ORDER BY CASE WHEN role = 'admin' THEN 0 ELSE 1 END, created_at ASC;

-- name: InsertUser :exec
INSERT INTO users (
    id, username, display_name, avatar_url, role, password_hash,
    dingtalk_union_id, dingtalk_open_id, disabled, created_at, updated_at, last_login_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, FALSE, $9, $10, NULL);

-- name: UpdateUser :exec
UPDATE users
SET display_name = $1, role = $2, password_hash = $3, disabled = $4, updated_at = $5
WHERE id = $6;

-- name: UpdateUserDingTalkLogin :exec
UPDATE users
SET display_name = $1, avatar_url = $2, dingtalk_open_id = $3, last_login_at = $4, updated_at = $5
WHERE id = $6;

-- name: UpdateUserLastLoginOnly :exec
UPDATE users
SET last_login_at = $1
WHERE id = $2;

-- name: TouchUserLastLogin :exec
UPDATE users
SET last_login_at = $1, updated_at = $2
WHERE id = $3;

-- name: BindUserDingTalk :exec
UPDATE users
SET dingtalk_union_id = $1, dingtalk_open_id = $2, updated_at = $3
WHERE id = $4;

-- name: CountActiveTokensByUser :many
SELECT user_id, COUNT(1) AS cnt
FROM user_tokens
WHERE revoked_at IS NULL
GROUP BY user_id;

-- name: InsertSession :exec
INSERT INTO user_sessions (id, user_id, token_hash, user_agent, expires_at, created_at, last_seen_at)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: GetSessionByTokenHash :one
SELECT user_id, expires_at
FROM user_sessions
WHERE token_hash = $1;

-- name: DeleteSessionByTokenHash :exec
DELETE FROM user_sessions
WHERE token_hash = $1;

-- name: DeleteSessionsByUserID :exec
DELETE FROM user_sessions
WHERE user_id = $1;

-- name: InsertPersonalToken :exec
INSERT INTO user_tokens (id, user_id, name, prefix, token_hash, last_used_at, expires_at, revoked_at, created_at)
VALUES ($1, $2, $3, $4, $5, NULL, $6, NULL, $7);

-- name: ListPersonalTokensByUser :many
SELECT id, user_id, name, prefix, last_used_at, expires_at, revoked_at, created_at
FROM user_tokens
WHERE user_id = $1
ORDER BY created_at DESC;

-- name: GetPersonalTokenByHash :one
SELECT id, user_id, expires_at, revoked_at
FROM user_tokens
WHERE token_hash = $1;

-- name: TouchPersonalTokenLastUsed :exec
UPDATE user_tokens
SET last_used_at = $1
WHERE id = $2;

-- name: RevokePersonalToken :execrows
UPDATE user_tokens
SET revoked_at = $1
WHERE id = $2 AND user_id = $3 AND revoked_at IS NULL;

-- name: RevokeAllPersonalTokensByUser :exec
UPDATE user_tokens
SET revoked_at = $1
WHERE user_id = $2 AND revoked_at IS NULL;

-- name: InsertInvite :exec
INSERT INTO user_invites (id, code, role, note, max_uses, used_count, created_by_user_id, expires_at, revoked_at, created_at)
VALUES ($1, $2, $3, $4, $5, 0, $6, $7, NULL, $8);

-- name: ListInvites :many
SELECT id, code, role, note, max_uses, used_count, created_by_user_id, expires_at, revoked_at, created_at
FROM user_invites
ORDER BY created_at DESC;

-- name: GetInviteByCode :one
SELECT id, code, role, note, max_uses, used_count, created_by_user_id, expires_at, revoked_at, created_at
FROM user_invites
WHERE code = $1;

-- name: RevokeInvite :execrows
UPDATE user_invites
SET revoked_at = $1
WHERE id = $2 AND revoked_at IS NULL;

-- name: IncrementInviteUsedCount :exec
UPDATE user_invites
SET used_count = used_count + 1
WHERE id = $1;
