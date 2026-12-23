-- name: CountUsers :one
SELECT COUNT(1)
FROM users;

-- name: CountActiveAdmins :one
SELECT COUNT(1)
FROM users
WHERE role = 'admin' AND disabled = 0;

-- name: CountUsersByUsername :one
SELECT COUNT(1)
FROM users
WHERE username = ?;

-- name: GetUserByID :one
SELECT id, username, display_name, avatar_url, role, password_hash, dingtalk_union_id, dingtalk_open_id, disabled, created_at, updated_at, last_login_at
FROM users
WHERE id = ?;

-- name: GetUserByUsername :one
SELECT id, username, display_name, avatar_url, role, password_hash, dingtalk_union_id, dingtalk_open_id, disabled, created_at, updated_at, last_login_at
FROM users
WHERE username = ?;

-- name: GetUserByDingTalkUnionID :one
SELECT id, username, display_name, avatar_url, role, password_hash, dingtalk_union_id, dingtalk_open_id, disabled, created_at, updated_at, last_login_at
FROM users
WHERE dingtalk_union_id = ?;

-- name: ListUsers :many
SELECT id, username, display_name, avatar_url, role, password_hash, dingtalk_union_id, dingtalk_open_id, disabled, created_at, updated_at, last_login_at
FROM users
ORDER BY CASE WHEN role = 'admin' THEN 0 ELSE 1 END, created_at ASC;

-- name: InsertUser :exec
INSERT INTO users (
    id, username, display_name, avatar_url, role, password_hash,
    dingtalk_union_id, dingtalk_open_id, disabled, created_at, updated_at, last_login_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, '');

-- name: UpdateUser :exec
UPDATE users
SET display_name = ?, role = ?, password_hash = ?, disabled = ?, updated_at = ?
WHERE id = ?;

-- name: UpdateUserDingTalkLogin :exec
UPDATE users
SET display_name = ?, avatar_url = ?, dingtalk_open_id = ?, last_login_at = ?, updated_at = ?
WHERE id = ?;

-- name: UpdateUserLastLoginOnly :exec
UPDATE users
SET last_login_at = ?
WHERE id = ?;

-- name: TouchUserLastLogin :exec
UPDATE users
SET last_login_at = ?, updated_at = ?
WHERE id = ?;

-- name: BindUserDingTalk :exec
UPDATE users
SET dingtalk_union_id = ?, dingtalk_open_id = ?, updated_at = ?
WHERE id = ?;

-- name: CountActiveTokensByUser :many
SELECT user_id, COUNT(1) AS cnt
FROM user_tokens
WHERE revoked_at = ''
GROUP BY user_id;

-- name: InsertSession :exec
INSERT INTO user_sessions (id, user_id, token_hash, user_agent, expires_at, created_at, last_seen_at)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: GetSessionByTokenHash :one
SELECT user_id, expires_at
FROM user_sessions
WHERE token_hash = ?;

-- name: DeleteSessionByTokenHash :exec
DELETE FROM user_sessions
WHERE token_hash = ?;

-- name: DeleteSessionsByUserID :exec
DELETE FROM user_sessions
WHERE user_id = ?;

-- name: InsertPersonalToken :exec
INSERT INTO user_tokens (id, user_id, name, prefix, token_hash, last_used_at, expires_at, revoked_at, created_at)
VALUES (?, ?, ?, ?, ?, '', ?, '', ?);

-- name: ListPersonalTokensByUser :many
SELECT id, user_id, name, prefix, last_used_at, expires_at, revoked_at, created_at
FROM user_tokens
WHERE user_id = ?
ORDER BY created_at DESC;

-- name: GetPersonalTokenByHash :one
SELECT id, user_id, expires_at, revoked_at
FROM user_tokens
WHERE token_hash = ?;

-- name: TouchPersonalTokenLastUsed :exec
UPDATE user_tokens
SET last_used_at = ?
WHERE id = ?;

-- name: RevokePersonalToken :execrows
UPDATE user_tokens
SET revoked_at = ?
WHERE id = ? AND user_id = ? AND revoked_at = '';

-- name: RevokeAllPersonalTokensByUser :exec
UPDATE user_tokens
SET revoked_at = ?
WHERE user_id = ? AND revoked_at = '';

-- name: InsertInvite :exec
INSERT INTO user_invites (id, code, role, note, max_uses, used_count, created_by_user_id, expires_at, revoked_at, created_at)
VALUES (?, ?, ?, ?, ?, 0, ?, ?, '', ?);

-- name: ListInvites :many
SELECT id, code, role, note, max_uses, used_count, created_by_user_id, expires_at, revoked_at, created_at
FROM user_invites
ORDER BY created_at DESC;

-- name: GetInviteByCode :one
SELECT id, code, role, note, max_uses, used_count, created_by_user_id, expires_at, revoked_at, created_at
FROM user_invites
WHERE code = ?;

-- name: RevokeInvite :execrows
UPDATE user_invites
SET revoked_at = ?
WHERE id = ? AND revoked_at = '';

-- name: IncrementInviteUsedCount :exec
UPDATE user_invites
SET used_count = used_count + 1
WHERE id = ?;
