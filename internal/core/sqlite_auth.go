package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// initAuthSchema 初始化多用户账号、Web 会话与个人访问令牌（PAT）表。
func (r *SQLiteRepository) initAuthSchema() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS users (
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
		);`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_users_dingtalk_union ON users(dingtalk_union_id) WHERE dingtalk_union_id IS NOT NULL AND dingtalk_union_id != '';`,
		`CREATE TABLE IF NOT EXISTS user_sessions (
			id           TEXT PRIMARY KEY,
			user_id      TEXT NOT NULL,
			token_hash   TEXT UNIQUE NOT NULL,
			user_agent   TEXT NOT NULL DEFAULT '',
			expires_at   TEXT NOT NULL,
			created_at   TEXT NOT NULL,
			last_seen_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_user_sessions_user ON user_sessions(user_id);`,
		`CREATE TABLE IF NOT EXISTS user_tokens (
			id           TEXT PRIMARY KEY,
			user_id      TEXT NOT NULL,
			name         TEXT NOT NULL,
			prefix       TEXT NOT NULL,
			token_hash   TEXT UNIQUE NOT NULL,
			last_used_at TEXT NOT NULL DEFAULT '',
			expires_at   TEXT NOT NULL DEFAULT '',
			revoked_at   TEXT NOT NULL DEFAULT '',
			created_at   TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_user_tokens_user ON user_tokens(user_id);`,
		`CREATE TABLE IF NOT EXISTS user_invites (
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
		);`,
	}
	for _, stmt := range stmts {
		if _, err := r.db.ExecContext(context.Background(), stmt); err != nil {
			return fmt.Errorf("init auth sqlite schema: %w", err)
		}
	}
	return nil
}

// AuthStore 提供多用户身份、Web 会话与个人 PAT 的持久化管理（复用核心 SQLiteRepository）。
type AuthStore struct {
	repo *SQLiteRepository
}

// Auth 返回与当前 Store 共享 SQLite 连接的多用户认证存储（纯内存模式下返回 nil）。
func (s *Store) Auth() *AuthStore {
	if s == nil || s.repo == nil {
		return nil
	}
	sqlRepo, ok := s.repo.(*SQLiteRepository)
	if !ok {
		return nil
	}
	return &AuthStore{repo: sqlRepo}
}

func scanUserRow(scanner interface{ Scan(dest ...any) error }) (*User, error) {
	var u User
	var role string
	var unionID sql.NullString
	var disabled int
	var createdStr, updatedStr, lastLoginStr string
	if err := scanner.Scan(
		&u.ID,
		&u.Username,
		&u.DisplayName,
		&u.AvatarURL,
		&role,
		&u.PasswordHash,
		&unionID,
		&u.DingTalkOpenID,
		&disabled,
		&createdStr,
		&updatedStr,
		&lastLoginStr,
	); err != nil {
		return nil, err
	}
	u.Role = UserRole(role)
	if !u.Role.IsValid() {
		u.Role = UserRoleMember
	}
	if unionID.Valid {
		u.DingTalkUnionID = unionID.String
	}
	u.Disabled = disabled != 0
	u.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdStr)
	u.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedStr)
	if lastLoginStr != "" {
		if t, err := time.Parse(time.RFC3339Nano, lastLoginStr); err == nil {
			u.LastLoginAt = &t
		}
	}
	return &u, nil
}

const userSelectCols = `id, username, display_name, avatar_url, role, password_hash, dingtalk_union_id, dingtalk_open_id, disabled, created_at, updated_at, last_login_at`

// HasAnyUsers 返回当前实例是否已有至少一个成员账号。
func (a *AuthStore) HasAnyUsers(ctx context.Context) (bool, error) {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	var n int
	if err := a.repo.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM users`).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// GetUserByID 按用户 ID 查询账号。
func (a *AuthStore) GetUserByID(ctx context.Context, id string) (*User, error) {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	return a.getUserByIDLocked(ctx, id)
}

func (a *AuthStore) getUserByIDLocked(ctx context.Context, id string) (*User, error) {
	row := a.repo.db.QueryRowContext(ctx, `SELECT `+userSelectCols+` FROM users WHERE id = ?`, strings.TrimSpace(id))
	u, err := scanUserRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return u, err
}

// GetUserByUsername 按规范化用户名查询账号。
func (a *AuthStore) GetUserByUsername(ctx context.Context, username string) (*User, error) {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	u := strings.ToLower(strings.TrimSpace(username))
	row := a.repo.db.QueryRowContext(ctx, `SELECT `+userSelectCols+` FROM users WHERE username = ?`, u)
	res, err := scanUserRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return res, err
}

// GetUserByDingTalkUnionID 按钉钉 unionId 查询账号。
func (a *AuthStore) GetUserByDingTalkUnionID(ctx context.Context, unionID string) (*User, error) {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	return a.getUserByDingTalkUnionIDLocked(ctx, unionID)
}

func (a *AuthStore) getUserByDingTalkUnionIDLocked(ctx context.Context, unionID string) (*User, error) {
	uid := strings.TrimSpace(unionID)
	if uid == "" {
		return nil, ErrNotFound
	}
	row := a.repo.db.QueryRowContext(ctx, `SELECT `+userSelectCols+` FROM users WHERE dingtalk_union_id = ?`, uid)
	res, err := scanUserRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return res, err
}

func (a *AuthStore) countActiveTokensByUserLocked(ctx context.Context) map[string]int {
	tokenCounts := map[string]int{}
	cRows, err := a.repo.db.QueryContext(ctx, `SELECT user_id, COUNT(1) FROM user_tokens WHERE revoked_at = '' GROUP BY user_id`)
	if err != nil {
		return tokenCounts
	}
	defer func() { _ = cRows.Close() }()
	for cRows.Next() {
		var uid string
		var cnt int
		if scanErr := cRows.Scan(&uid, &cnt); scanErr == nil {
			tokenCounts[uid] = cnt
		}
	}
	_ = cRows.Err()
	return tokenCounts
}

// ListUsers 返回全部成员脱敏摘要（按角色 admin 优先、创建时间升序排列）。
func (a *AuthStore) ListUsers(ctx context.Context) ([]UserSummary, error) {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()

	tokenCounts := a.countActiveTokensByUserLocked(ctx)

	rows, err := a.repo.db.QueryContext(ctx, `SELECT `+userSelectCols+` FROM users ORDER BY CASE WHEN role = 'admin' THEN 0 ELSE 1 END, created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]UserSummary, 0)
	for rows.Next() {
		u, scanErr := scanUserRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, u.Summary(tokenCounts[u.ID]))
	}
	return out, rows.Err()
}

// CreateUser 创建新成员账号（用户名唯一校验 + bcrypt 密码哈希）。
func (a *AuthStore) CreateUser(ctx context.Context, input CreateUserInput) (*User, error) {
	username, err := NormalizeUsername(input.Username)
	if err != nil {
		return nil, err
	}
	role := input.Role
	if role == "" {
		role = UserRoleMember
	}
	if !role.IsValid() {
		return nil, fmt.Errorf("%w: invalid role %q", ErrInvalidInput, role)
	}
	var passHash string
	if input.Password != "" {
		passHash, err = HashPassword(input.Password)
		if err != nil {
			return nil, err
		}
	} else if strings.TrimSpace(input.DingTalkUnionID) == "" {
		return nil, fmt.Errorf("%w: password is required for local user", ErrInvalidInput)
	}

	displayName := strings.TrimSpace(input.DisplayName)
	if displayName == "" {
		displayName = username
	}
	now := time.Now().UTC()
	u := &User{
		ID:              GenerateEntityID("usr_"),
		Username:        username,
		DisplayName:     displayName,
		AvatarURL:       strings.TrimSpace(input.AvatarURL),
		Role:            role,
		PasswordHash:    passHash,
		DingTalkUnionID: strings.TrimSpace(input.DingTalkUnionID),
		DingTalkOpenID:  strings.TrimSpace(input.DingTalkOpenID),
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	return a.insertUserLocked(ctx, u)
}

func (a *AuthStore) insertUserLocked(ctx context.Context, u *User) (*User, error) {
	var unionParam any
	if u.DingTalkUnionID != "" {
		unionParam = u.DingTalkUnionID
	}
	_, err := a.repo.db.ExecContext(ctx, `
		INSERT INTO users (
			id, username, display_name, avatar_url, role, password_hash,
			dingtalk_union_id, dingtalk_open_id, disabled, created_at, updated_at, last_login_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, '')`,
		u.ID, u.Username, u.DisplayName, u.AvatarURL, string(u.Role), u.PasswordHash,
		unionParam, u.DingTalkOpenID,
		u.CreatedAt.Format(time.RFC3339Nano), u.UpdatedAt.Format(time.RFC3339Nano),
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, fmt.Errorf("%w: username or dingtalk identity already exists", ErrConflict)
		}
		return nil, err
	}
	return u, nil
}

// UpdateUser 更新成员资料、角色、启用状态或重置密码。
// 安全护栏：禁止禁用或降权最后一名活跃管理员；禁用时立即清除其全部 Web 会话并吊销全部 PAT。
func (a *AuthStore) UpdateUser(ctx context.Context, id string, input UpdateUserInput) (*User, bool, error) {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()

	cur, err := a.getUserByIDLocked(ctx, id)
	if err != nil {
		return nil, false, err
	}

	nextRole := cur.Role
	if input.Role != nil {
		if !input.Role.IsValid() {
			return nil, false, fmt.Errorf("%w: invalid role %q", ErrInvalidInput, *input.Role)
		}
		nextRole = *input.Role
	}
	nextDisabled := cur.Disabled
	if input.Disabled != nil {
		nextDisabled = *input.Disabled
	}

	// 保护最后一名活跃管理员不被禁用或降权
	if cur.Role == UserRoleAdmin && !cur.Disabled && (nextRole != UserRoleAdmin || nextDisabled) {
		var activeAdmins int
		if qErr := a.repo.db.QueryRowContext(
			ctx,
			`SELECT COUNT(1) FROM users WHERE role = 'admin' AND disabled = 0`,
		).Scan(&activeAdmins); qErr != nil {
			return nil, false, qErr
		}
		if activeAdmins <= 1 {
			return nil, false, fmt.Errorf("%w: cannot disable or demote the last active admin", ErrForbidden)
		}
	}

	nextDisplay := cur.DisplayName
	if input.DisplayName != nil {
		if trimmed := strings.TrimSpace(*input.DisplayName); trimmed != "" {
			nextDisplay = trimmed
		}
	}
	nextHash := cur.PasswordHash
	if input.NewPassword != nil {
		hashed, hErr := HashPassword(*input.NewPassword)
		if hErr != nil {
			return nil, false, hErr
		}
		nextHash = hashed
	}

	now := time.Now().UTC()
	disabledInt := 0
	if nextDisabled {
		disabledInt = 1
	}
	if _, err := a.repo.db.ExecContext(ctx, `
		UPDATE users
		SET display_name = ?, role = ?, password_hash = ?, disabled = ?, updated_at = ?
		WHERE id = ?`,
		nextDisplay, string(nextRole), nextHash, disabledInt, now.Format(time.RFC3339Nano), cur.ID,
	); err != nil {
		return nil, false, err
	}

	revoked := false
	if nextDisabled && !cur.Disabled {
		_, _ = a.repo.db.ExecContext(ctx, `DELETE FROM user_sessions WHERE user_id = ?`, cur.ID)
		_, _ = a.repo.db.ExecContext(ctx, `UPDATE user_tokens SET revoked_at = ? WHERE user_id = ? AND revoked_at = ''`, now.Format(time.RFC3339Nano), cur.ID)
		revoked = true
	}

	updated, err := a.getUserByIDLocked(ctx, cur.ID)
	return updated, revoked, err
}

// AuthenticatePassword 校验用户名与密码；账号被禁用时返回 ErrForbidden。
func (a *AuthStore) AuthenticatePassword(ctx context.Context, username, password string) (*User, error) {
	u, err := a.GetUserByUsername(ctx, username)
	if err != nil {
		return nil, ErrUnauthorized
	}
	if u.Disabled {
		return nil, ErrForbidden
	}
	if !VerifyPassword(u.PasswordHash, password) {
		return nil, ErrUnauthorized
	}
	a.touchLastLogin(ctx, u.ID)
	return u, nil
}

// FindOrCreateDingTalkUser 根据钉钉资料查找或自动创建成员账号。
// 返回值 created=true 表示首次建号（用于判断是否触发历史单人数据认领）。
func (a *AuthStore) FindOrCreateDingTalkUser(ctx context.Context, profile DingTalkProfile, cfg DingTalkAuthConfig) (*User, bool, error) {
	unionID := strings.TrimSpace(profile.UnionID)
	if unionID == "" {
		return nil, false, fmt.Errorf("%w: dingtalk unionId is empty", ErrInvalidInput)
	}

	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()

	if existing, err := a.getUserByDingTalkUnionIDLocked(ctx, unionID); err == nil {
		if existing.Disabled {
			return nil, false, ErrForbidden
		}
		now := time.Now().UTC()
		display := existing.DisplayName
		if nick := strings.TrimSpace(profile.Nick); nick != "" && display == existing.Username {
			display = nick
		}
		avatar := existing.AvatarURL
		if av := strings.TrimSpace(profile.AvatarURL); av != "" {
			avatar = av
		}
		_, _ = a.repo.db.ExecContext(ctx, `
			UPDATE users SET display_name = ?, avatar_url = ?, dingtalk_open_id = ?, last_login_at = ?, updated_at = ?
			WHERE id = ?`,
			display, avatar, strings.TrimSpace(profile.OpenID),
			now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano), existing.ID,
		)
		u, gErr := a.getUserByIDLocked(ctx, existing.ID)
		return u, false, gErr
	}

	if !cfg.EffectiveAutoCreate() {
		return nil, false, ErrForbidden
	}

	var totalUsers int
	if err := a.repo.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM users`).Scan(&totalUsers); err != nil {
		return nil, false, err
	}
	role := UserRoleMember
	if totalUsers == 0 || matchesDingTalkAdmin(profile, cfg.AdminUnions) {
		role = UserRoleAdmin
	}

	baseUsername := DeriveUsernameFromDingTalk(profile)
	username := a.allocateUniqueUsernameLocked(ctx, baseUsername)
	display := strings.TrimSpace(profile.Nick)
	if display == "" {
		display = username
	}
	now := time.Now().UTC()
	u := &User{
		ID:              GenerateEntityID("usr_"),
		Username:        username,
		DisplayName:     display,
		AvatarURL:       strings.TrimSpace(profile.AvatarURL),
		Role:            role,
		DingTalkUnionID: unionID,
		DingTalkOpenID:  strings.TrimSpace(profile.OpenID),
		CreatedAt:       now,
		UpdatedAt:       now,
		LastLoginAt:     &now,
	}
	inserted, err := a.insertUserLocked(ctx, u)
	if err != nil {
		return nil, false, err
	}
	_, _ = a.repo.db.ExecContext(ctx, `UPDATE users SET last_login_at = ? WHERE id = ?`, now.Format(time.RFC3339Nano), inserted.ID)
	return inserted, true, nil
}

func matchesDingTalkAdmin(p DingTalkProfile, adminUnions []string) bool {
	for _, raw := range adminUnions {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if v == strings.TrimSpace(p.UnionID) ||
			(p.Mobile != "" && v == strings.TrimSpace(p.Mobile)) ||
			(p.Nick != "" && strings.EqualFold(v, strings.TrimSpace(p.Nick))) {
			return true
		}
	}
	return false
}

func (a *AuthStore) allocateUniqueUsernameLocked(ctx context.Context, base string) string {
	candidate := base
	for i := range 20 {
		var exists int
		err := a.repo.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM users WHERE username = ?`, candidate).Scan(&exists)
		if err == nil && exists == 0 {
			return candidate
		}
		candidate = fmt.Sprintf("%s_%d", base, i+2)
	}
	return GenerateEntityID("dt_")
}

func (a *AuthStore) touchLastLogin(ctx context.Context, userID string) {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, _ = a.repo.db.ExecContext(ctx, `UPDATE users SET last_login_at = ?, updated_at = ? WHERE id = ?`, now, now, userID)
}

// CreateSession 创建 Web 会话并返回明文 Cookie 值（仅本次返回，数据库只存哈希）。
func (a *AuthStore) CreateSession(ctx context.Context, userID, userAgent string, ttl time.Duration) (string, *UserSession, error) {
	raw, err := GenerateOpaqueToken("askify_ses_")
	if err != nil {
		return "", nil, err
	}
	now := time.Now().UTC()
	sess := &UserSession{
		ID:         GenerateEntityID("ses_"),
		UserID:     userID,
		TokenHash:  HashSecretToken(raw),
		UserAgent:  strings.TrimSpace(userAgent),
		ExpiresAt:  now.Add(ttl),
		CreatedAt:  now,
		LastSeenAt: now,
	}
	if len(sess.UserAgent) > 256 {
		sess.UserAgent = sess.UserAgent[:256]
	}

	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	_, err = a.repo.db.ExecContext(ctx, `
		INSERT INTO user_sessions (id, user_id, token_hash, user_agent, expires_at, created_at, last_seen_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		sess.ID, sess.UserID, sess.TokenHash, sess.UserAgent,
		sess.ExpiresAt.Format(time.RFC3339Nano),
		sess.CreatedAt.Format(time.RFC3339Nano),
		sess.LastSeenAt.Format(time.RFC3339Nano),
	)
	if err != nil {
		return "", nil, err
	}
	return raw, sess, nil
}

// ValidateSession 校验 Web Session Cookie 并返回对应活跃用户。
func (a *AuthStore) ValidateSession(ctx context.Context, rawToken string) (*User, error) {
	if strings.TrimSpace(rawToken) == "" {
		return nil, ErrUnauthorized
	}
	hash := HashSecretToken(rawToken)
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()

	var userID, expStr string
	err := a.repo.db.QueryRowContext(ctx, `SELECT user_id, expires_at FROM user_sessions WHERE token_hash = ?`, hash).Scan(&userID, &expStr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	exp, err := time.Parse(time.RFC3339Nano, expStr)
	if err != nil || time.Now().UTC().After(exp) {
		_, _ = a.repo.db.ExecContext(ctx, `DELETE FROM user_sessions WHERE token_hash = ?`, hash)
		return nil, ErrUnauthorized
	}
	u, err := a.getUserByIDLocked(ctx, userID)
	if err != nil || u.Disabled {
		return nil, ErrUnauthorized
	}
	return u, nil
}

// DeleteSession 注销单条 Web 会话。
func (a *AuthStore) DeleteSession(ctx context.Context, rawToken string) error {
	if strings.TrimSpace(rawToken) == "" {
		return nil
	}
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	_, err := a.repo.db.ExecContext(ctx, `DELETE FROM user_sessions WHERE token_hash = ?`, HashSecretToken(rawToken))
	return err
}

// RevokeUserAccess 强制下线指定成员：清空其全部 Web 会话并吊销全部 PAT。
func (a *AuthStore) RevokeUserAccess(ctx context.Context, userID string) error {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := a.repo.db.ExecContext(ctx, `DELETE FROM user_sessions WHERE user_id = ?`, userID); err != nil {
		return err
	}
	_, err := a.repo.db.ExecContext(ctx, `UPDATE user_tokens SET revoked_at = ? WHERE user_id = ? AND revoked_at = ''`, now, userID)
	return err
}

// CreatePersonalToken 为成员签发新的个人访问令牌（明文仅本次返回）。
func (a *AuthStore) CreatePersonalToken(ctx context.Context, userID, name string, expiresAt *time.Time) (*CreatedPersonalAccessToken, error) {
	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" {
		trimmedName = "CLI / Desktop"
	}
	if len(trimmedName) > 80 {
		trimmedName = trimmedName[:80]
	}
	plain, err := GenerateOpaqueToken(PersonalTokenPrefix)
	if err != nil {
		return nil, err
	}
	prefix := plain
	if len(prefix) > len(PersonalTokenPrefix)+6 {
		prefix = plain[:len(PersonalTokenPrefix)+6]
	}
	now := time.Now().UTC()
	expStr := ""
	if expiresAt != nil {
		expStr = expiresAt.UTC().Format(time.RFC3339Nano)
	}
	tok := PersonalAccessToken{
		ID:        GenerateEntityID("pat_"),
		UserID:    userID,
		Name:      trimmedName,
		Prefix:    prefix,
		TokenHash: HashSecretToken(plain),
		ExpiresAt: expiresAt,
		CreatedAt: now,
	}

	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	_, err = a.repo.db.ExecContext(ctx, `
		INSERT INTO user_tokens (id, user_id, name, prefix, token_hash, last_used_at, expires_at, revoked_at, created_at)
		VALUES (?, ?, ?, ?, ?, '', ?, '', ?)`,
		tok.ID, tok.UserID, tok.Name, tok.Prefix, tok.TokenHash, expStr, now.Format(time.RFC3339Nano),
	)
	if err != nil {
		return nil, err
	}
	return &CreatedPersonalAccessToken{Token: tok, Plaintext: plain}, nil
}

// ListPersonalTokens 列出指定成员的全部 PAT 元数据（不含明文与哈希）。
func (a *AuthStore) ListPersonalTokens(ctx context.Context, userID string) ([]PersonalAccessToken, error) {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	rows, err := a.repo.db.QueryContext(ctx, `
		SELECT id, user_id, name, prefix, last_used_at, expires_at, revoked_at, created_at
		FROM user_tokens
		WHERE user_id = ?
		ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]PersonalAccessToken, 0)
	for rows.Next() {
		var tok PersonalAccessToken
		var lastUsedStr, expStr, revStr, createdStr string
		if scanErr := rows.Scan(&tok.ID, &tok.UserID, &tok.Name, &tok.Prefix, &lastUsedStr, &expStr, &revStr, &createdStr); scanErr != nil {
			return nil, scanErr
		}
		tok.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdStr)
		if lastUsedStr != "" {
			if t, pErr := time.Parse(time.RFC3339Nano, lastUsedStr); pErr == nil {
				tok.LastUsedAt = &t
			}
		}
		if expStr != "" {
			if t, pErr := time.Parse(time.RFC3339Nano, expStr); pErr == nil {
				tok.ExpiresAt = &t
			}
		}
		if revStr != "" {
			if t, pErr := time.Parse(time.RFC3339Nano, revStr); pErr == nil {
				tok.RevokedAt = &t
			}
		}
		out = append(out, tok)
	}
	return out, rows.Err()
}

// ValidatePersonalToken 校验个人 PAT 并返回对应活跃用户。
func (a *AuthStore) ValidatePersonalToken(ctx context.Context, rawToken string) (*User, error) {
	if !strings.HasPrefix(rawToken, PersonalTokenPrefix) {
		return nil, ErrUnauthorized
	}
	hash := HashSecretToken(rawToken)
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()

	var tokID, userID, expStr, revStr string
	err := a.repo.db.QueryRowContext(ctx, `
		SELECT id, user_id, expires_at, revoked_at
		FROM user_tokens WHERE token_hash = ?`, hash).Scan(&tokID, &userID, &expStr, &revStr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	if revStr != "" {
		return nil, ErrUnauthorized
	}
	if expStr != "" {
		if exp, pErr := time.Parse(time.RFC3339Nano, expStr); pErr == nil && time.Now().UTC().After(exp) {
			return nil, ErrUnauthorized
		}
	}
	u, err := a.getUserByIDLocked(ctx, userID)
	if err != nil || u.Disabled {
		return nil, ErrUnauthorized
	}
	nowStr := time.Now().UTC().Format(time.RFC3339Nano)
	_, _ = a.repo.db.ExecContext(ctx, `UPDATE user_tokens SET last_used_at = ? WHERE id = ?`, nowStr, tokID)
	return u, nil
}

// RevokePersonalToken 吊销指定成员的某条个人 PAT。
func (a *AuthStore) RevokePersonalToken(ctx context.Context, userID, tokenID string) error {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	nowStr := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := a.repo.db.ExecContext(ctx, `
		UPDATE user_tokens SET revoked_at = ?
		WHERE id = ? AND user_id = ? AND revoked_at = ''`, nowStr, strings.TrimSpace(tokenID), userID)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// CreateInvite 创建管理员邀请码（默认 7 天有效、单次或多次使用）。
func (a *AuthStore) CreateInvite(ctx context.Context, createdByUserID string, role UserRole, note string, maxUses int, ttl time.Duration) (*UserInvite, error) {
	if role == "" {
		role = UserRoleMember
	}
	if !role.IsValid() {
		return nil, fmt.Errorf("%w: invalid role %q", ErrInvalidInput, role)
	}
	if maxUses < 0 {
		maxUses = 1
	}
	code, err := GenerateOpaqueToken("inv_")
	if err != nil {
		return nil, err
	}
	if len(code) > 24 {
		code = code[:24]
	}
	now := time.Now().UTC()
	var exp *time.Time
	expStr := ""
	if ttl > 0 {
		t := now.Add(ttl)
		exp = &t
		expStr = t.Format(time.RFC3339Nano)
	}
	inv := &UserInvite{
		ID:              GenerateEntityID("inv_"),
		Code:            code,
		Role:            role,
		Note:            strings.TrimSpace(note),
		MaxUses:         maxUses,
		UsedCount:       0,
		CreatedByUserID: strings.TrimSpace(createdByUserID),
		ExpiresAt:       exp,
		CreatedAt:       now,
	}

	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	_, err = a.repo.db.ExecContext(ctx, `
		INSERT INTO user_invites (id, code, role, note, max_uses, used_count, created_by_user_id, expires_at, revoked_at, created_at)
		VALUES (?, ?, ?, ?, ?, 0, ?, ?, '', ?)`,
		inv.ID, inv.Code, string(inv.Role), inv.Note, inv.MaxUses,
		inv.CreatedByUserID, expStr, now.Format(time.RFC3339Nano),
	)
	if err != nil {
		return nil, err
	}
	return inv, nil
}

// ListInvites 返回全部邀请码（按创建时间倒序）。
func (a *AuthStore) ListInvites(ctx context.Context) ([]UserInvite, error) {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	rows, err := a.repo.db.QueryContext(ctx, `
		SELECT id, code, role, note, max_uses, used_count, created_by_user_id, expires_at, revoked_at, created_at
		FROM user_invites ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]UserInvite, 0)
	for rows.Next() {
		inv, scanErr := scanInviteRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, *inv)
	}
	return out, rows.Err()
}

func scanInviteRow(scanner interface{ Scan(dest ...any) error }) (*UserInvite, error) {
	var inv UserInvite
	var role, expStr, revStr, createdStr string
	if err := scanner.Scan(&inv.ID, &inv.Code, &role, &inv.Note, &inv.MaxUses, &inv.UsedCount, &inv.CreatedByUserID, &expStr, &revStr, &createdStr); err != nil {
		return nil, err
	}
	inv.Role = UserRole(role)
	inv.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdStr)
	if expStr != "" {
		if t, err := time.Parse(time.RFC3339Nano, expStr); err == nil {
			inv.ExpiresAt = &t
		}
	}
	if revStr != "" {
		if t, err := time.Parse(time.RFC3339Nano, revStr); err == nil {
			inv.RevokedAt = &t
		}
	}
	return &inv, nil
}

// GetInviteByCode 按邀请码查询记录。
func (a *AuthStore) GetInviteByCode(ctx context.Context, code string) (*UserInvite, error) {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	return a.getInviteByCodeLocked(ctx, code)
}

func (a *AuthStore) getInviteByCodeLocked(ctx context.Context, code string) (*UserInvite, error) {
	row := a.repo.db.QueryRowContext(ctx, `
		SELECT id, code, role, note, max_uses, used_count, created_by_user_id, expires_at, revoked_at, created_at
		FROM user_invites WHERE code = ?`, strings.TrimSpace(code))
	inv, err := scanInviteRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return inv, err
}

// RevokeInvite 吊销指定邀请码。
func (a *AuthStore) RevokeInvite(ctx context.Context, inviteID string) error {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	nowStr := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := a.repo.db.ExecContext(ctx, `UPDATE user_invites SET revoked_at = ? WHERE id = ? AND revoked_at = ''`, nowStr, strings.TrimSpace(inviteID))
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// RegisterWithInvite 校验并消费邀请码，注册新成员账号。
func (a *AuthStore) RegisterWithInvite(ctx context.Context, code, username, displayName, password string) (*User, error) {
	normUser, err := NormalizeUsername(username)
	if err != nil {
		return nil, err
	}
	passHash, err := HashPassword(password)
	if err != nil {
		return nil, err
	}

	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()

	now := time.Now().UTC()
	inv, err := a.getInviteByCodeLocked(ctx, code)
	if err != nil || !inv.IsUsable(now) {
		return nil, fmt.Errorf("%w: invite code is invalid or expired", ErrForbidden)
	}
	display := strings.TrimSpace(displayName)
	if display == "" {
		display = normUser
	}
	u := &User{
		ID:           GenerateEntityID("usr_"),
		Username:     normUser,
		DisplayName:  display,
		Role:         inv.Role,
		PasswordHash: passHash,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	inserted, err := a.insertUserLocked(ctx, u)
	if err != nil {
		return nil, err
	}
	_, _ = a.repo.db.ExecContext(ctx, `UPDATE user_invites SET used_count = used_count + 1 WHERE id = ?`, inv.ID)
	return inserted, nil
}

// ImportUsers 批量导入或同步成员名单（按 username 或 dingtalk_union_id 幂等匹配：已存在则按需更新资料/钉钉绑定，不存在则新建）。
func (a *AuthStore) ImportUsers(ctx context.Context, records []ImportUserRecord, updateExisting bool) (ImportUsersResult, []string) {
	var res ImportUsersResult
	var disabledUserIDs []string

	for i, rec := range records {
		u, disabled, status, err := a.importSingleUser(ctx, rec, updateExisting)
		if err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("#%d (%s): %v", i+1, strings.TrimSpace(rec.Username), err))
			continue
		}
		switch status {
		case "created":
			res.Created++
		case "updated":
			res.Updated++
			if disabled && u != nil {
				disabledUserIDs = append(disabledUserIDs, u.ID)
			}
		default:
			res.Skipped++
		}
	}
	return res, disabledUserIDs
}

func (a *AuthStore) importSingleUser(ctx context.Context, rec ImportUserRecord, updateExisting bool) (*User, bool, string, error) {
	normUser, err := NormalizeUsername(rec.Username)
	if err != nil {
		return nil, false, "", err
	}
	existing, findErr := a.GetUserByUsername(ctx, normUser)
	if findErr != nil && strings.TrimSpace(rec.DingTalkUnionID) != "" {
		existing, findErr = a.GetUserByDingTalkUnionID(ctx, rec.DingTalkUnionID)
	}

	if findErr == nil && existing != nil {
		if !updateExisting {
			return existing, false, "skipped", nil
		}
		return a.updateImportedUser(ctx, existing, rec)
	}

	role := rec.Role
	if role == "" {
		role = UserRoleMember
	}
	created, err := a.CreateUser(ctx, CreateUserInput{
		Username:        normUser,
		DisplayName:     rec.DisplayName,
		Password:        rec.Password,
		Role:            role,
		AvatarURL:       rec.AvatarURL,
		DingTalkUnionID: rec.DingTalkUnionID,
		DingTalkOpenID:  rec.DingTalkOpenID,
	})
	if err != nil {
		return nil, false, "", err
	}
	return created, false, "created", nil
}

func (a *AuthStore) updateImportedUser(ctx context.Context, existing *User, rec ImportUserRecord) (*User, bool, string, error) {
	upd := UpdateUserInput{}
	if d := strings.TrimSpace(rec.DisplayName); d != "" {
		upd.DisplayName = &d
	}
	if rec.Role != "" && rec.Role.IsValid() {
		r := rec.Role
		upd.Role = &r
	}
	if rec.Disabled != nil {
		b := *rec.Disabled
		upd.Disabled = &b
	}
	if rec.Password != "" {
		p := rec.Password
		upd.NewPassword = &p
	}
	updated, revoked, err := a.UpdateUser(ctx, existing.ID, upd)
	if err != nil {
		return nil, false, "", err
	}
	if uid := strings.TrimSpace(rec.DingTalkUnionID); uid != "" && existing.DingTalkUnionID == "" {
		a.repo.mu.Lock()
		_, _ = a.repo.db.ExecContext(ctx,
			`UPDATE users SET dingtalk_union_id = ?, dingtalk_open_id = ?, updated_at = ? WHERE id = ?`,
			uid, strings.TrimSpace(rec.DingTalkOpenID),
			time.Now().UTC().Format(time.RFC3339Nano), existing.ID,
		)
		a.repo.mu.Unlock()
	}
	return updated, revoked, "updated", nil
}
