package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	sqlitegen "github.com/mudssky/askify/internal/storage/sqlite/generated"
)

// AuthStore 提供基于 SQLite + sqlc 的多用户身份、Web 会话、个人 PAT 与邀请码持久化管理。
type AuthStore struct {
	repo *SQLiteRepository
}

func sqliteUserToDomain(row sqlitegen.User) *User {
	role := UserRole(row.Role)
	if !role.IsValid() {
		role = UserRoleMember
	}
	u := &User{
		ID:              row.ID,
		Username:        row.Username,
		DisplayName:     row.DisplayName,
		AvatarURL:       row.AvatarUrl,
		Role:            role,
		PasswordHash:    row.PasswordHash,
		DingTalkUnionID: row.DingtalkUnionID.String,
		DingTalkOpenID:  row.DingtalkOpenID,
		Disabled:        row.Disabled != 0,
	}
	u.CreatedAt, _ = time.Parse(time.RFC3339Nano, row.CreatedAt)
	u.UpdatedAt, _ = time.Parse(time.RFC3339Nano, row.UpdatedAt)
	if row.LastLoginAt != "" {
		if t, err := time.Parse(time.RFC3339Nano, row.LastLoginAt); err == nil {
			u.LastLoginAt = &t
		}
	}
	return u
}

func sqliteInviteToDomain(row sqlitegen.UserInvite) *UserInvite {
	inv := &UserInvite{
		ID:              row.ID,
		Code:            row.Code,
		Role:            UserRole(row.Role),
		Note:            row.Note,
		MaxUses:         int(row.MaxUses),
		UsedCount:       int(row.UsedCount),
		CreatedByUserID: row.CreatedByUserID,
	}
	inv.CreatedAt, _ = time.Parse(time.RFC3339Nano, row.CreatedAt)
	if row.ExpiresAt != "" {
		if t, err := time.Parse(time.RFC3339Nano, row.ExpiresAt); err == nil {
			inv.ExpiresAt = &t
		}
	}
	if row.RevokedAt != "" {
		if t, err := time.Parse(time.RFC3339Nano, row.RevokedAt); err == nil {
			inv.RevokedAt = &t
		}
	}
	return inv
}

// HasAnyUsers 返回当前实例是否已有至少一个成员账号。
func (a *AuthStore) HasAnyUsers(ctx context.Context) (bool, error) {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	n, err := a.repo.q.CountUsers(ctx)
	if err != nil {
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
	row, err := a.repo.q.GetUserByID(ctx, strings.TrimSpace(id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return sqliteUserToDomain(row), nil
}

// GetUserByUsername 按规范化用户名查询账号。
func (a *AuthStore) GetUserByUsername(ctx context.Context, username string) (*User, error) {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	row, err := a.repo.q.GetUserByUsername(ctx, strings.ToLower(strings.TrimSpace(username)))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return sqliteUserToDomain(row), nil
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
	row, err := a.repo.q.GetUserByDingTalkUnionID(ctx, sql.NullString{String: uid, Valid: true})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return sqliteUserToDomain(row), nil
}

// ListUsers 返回全部成员脱敏摘要（按角色 admin 优先、创建时间升序排列）。
func (a *AuthStore) ListUsers(ctx context.Context) ([]UserSummary, error) {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()

	tokenCounts := map[string]int{}
	if counts, err := a.repo.q.CountActiveTokensByUser(ctx); err == nil {
		for _, c := range counts {
			tokenCounts[c.UserID] = int(c.Cnt)
		}
	}

	rows, err := a.repo.q.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]UserSummary, 0, len(rows))
	for _, row := range rows {
		u := sqliteUserToDomain(row)
		out = append(out, u.Summary(tokenCounts[u.ID]))
	}
	return out, nil
}

// CreateUser 创建新成员账号（用户名唯一校验 + Argon2id 密码哈希）。
func (a *AuthStore) CreateUser(ctx context.Context, input CreateUserInput) (*User, error) {
	u, err := buildNewUser(input)
	if err != nil {
		return nil, err
	}
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	return a.insertUserLocked(ctx, u)
}

func buildNewUser(input CreateUserInput) (*User, error) {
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
	return &User{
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
	}, nil
}

func (a *AuthStore) insertUserLocked(ctx context.Context, u *User) (*User, error) {
	unionParam := sql.NullString{}
	if u.DingTalkUnionID != "" {
		unionParam = sql.NullString{String: u.DingTalkUnionID, Valid: true}
	}
	err := a.repo.q.InsertUser(ctx, sqlitegen.InsertUserParams{
		ID:              u.ID,
		Username:        u.Username,
		DisplayName:     u.DisplayName,
		AvatarUrl:       u.AvatarURL,
		Role:            string(u.Role),
		PasswordHash:    u.PasswordHash,
		DingtalkUnionID: unionParam,
		DingtalkOpenID:  u.DingTalkOpenID,
		CreatedAt:       u.CreatedAt.Format(time.RFC3339Nano),
		UpdatedAt:       u.UpdatedAt.Format(time.RFC3339Nano),
	})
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

	nextDisplay, nextRole, nextDisabled, nextHash, err := resolveUserUpdateFields(cur, input)
	if err != nil {
		return nil, false, err
	}

	if cur.Role == UserRoleAdmin && !cur.Disabled && (nextRole != UserRoleAdmin || nextDisabled) {
		activeAdmins, qErr := a.repo.q.CountActiveAdmins(ctx)
		if qErr != nil {
			return nil, false, qErr
		}
		if activeAdmins <= 1 {
			return nil, false, fmt.Errorf("%w: cannot disable or demote the last active admin", ErrForbidden)
		}
	}

	now := time.Now().UTC()
	var disabledInt int64
	if nextDisabled {
		disabledInt = 1
	}
	if err := a.repo.q.UpdateUser(ctx, sqlitegen.UpdateUserParams{
		DisplayName:  nextDisplay,
		Role:         string(nextRole),
		PasswordHash: nextHash,
		Disabled:     disabledInt,
		UpdatedAt:    now.Format(time.RFC3339Nano),
		ID:           cur.ID,
	}); err != nil {
		return nil, false, err
	}
	if input.AvatarURL != nil {
		if _, err := a.repo.db.ExecContext(
			ctx,
			`UPDATE users SET avatar_url = ?, updated_at = ? WHERE id = ?`,
			strings.TrimSpace(*input.AvatarURL),
			now.Format(time.RFC3339Nano),
			cur.ID,
		); err != nil {
			return nil, false, err
		}
	}

	revoked := false
	if nextDisabled && !cur.Disabled {
		_ = a.repo.q.DeleteSessionsByUserID(ctx, cur.ID)
		_ = a.repo.q.RevokeAllPersonalTokensByUser(ctx, sqlitegen.RevokeAllPersonalTokensByUserParams{
			RevokedAt: now.Format(time.RFC3339Nano),
			UserID:    cur.ID,
		})
		revoked = true
	}

	updated, err := a.getUserByIDLocked(ctx, cur.ID)
	return updated, revoked, err
}

func resolveUserUpdateFields(cur *User, input UpdateUserInput) (string, UserRole, bool, string, error) {
	nextRole := cur.Role
	if input.Role != nil {
		if !input.Role.IsValid() {
			return "", "", false, "", fmt.Errorf("%w: invalid role %q", ErrInvalidInput, *input.Role)
		}
		nextRole = *input.Role
	}
	nextDisabled := cur.Disabled
	if input.Disabled != nil {
		nextDisabled = *input.Disabled
	}
	nextDisplay := cur.DisplayName
	if input.DisplayName != nil {
		if trimmed := strings.TrimSpace(*input.DisplayName); trimmed != "" {
			nextDisplay = trimmed
		}
	}
	nextHash := cur.PasswordHash
	if input.NewPassword != nil {
		hashed, err := HashPassword(*input.NewPassword)
		if err != nil {
			return "", "", false, "", err
		}
		nextHash = hashed
	}
	return nextDisplay, nextRole, nextDisabled, nextHash, nil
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
		if av := strings.TrimSpace(profile.AvatarURL); av != "" &&
			!strings.HasPrefix(avatar, "/api/users/") &&
			!strings.HasPrefix(avatar, "preset:") {
			avatar = av
		}
		nowStr := now.Format(time.RFC3339Nano)
		_ = a.repo.q.UpdateUserDingTalkLogin(ctx, sqlitegen.UpdateUserDingTalkLoginParams{
			DisplayName:    display,
			AvatarUrl:      avatar,
			DingtalkOpenID: strings.TrimSpace(profile.OpenID),
			LastLoginAt:    nowStr,
			UpdatedAt:      nowStr,
			ID:             existing.ID,
		})
		u, gErr := a.getUserByIDLocked(ctx, existing.ID)
		return u, false, gErr
	}

	if !cfg.EffectiveAutoCreate() {
		return nil, false, ErrForbidden
	}

	totalUsers, err := a.repo.q.CountUsers(ctx)
	if err != nil {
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
	_ = a.repo.q.UpdateUserLastLoginOnly(ctx, sqlitegen.UpdateUserLastLoginOnlyParams{
		LastLoginAt: now.Format(time.RFC3339Nano),
		ID:          inserted.ID,
	})
	return inserted, true, nil
}

// BindDingTalkIdentity 将钉钉身份绑定到指定已有账号，校验未被他人占用且不静默覆盖已有不同绑定。
func (a *AuthStore) BindDingTalkIdentity(ctx context.Context, userID string, profile DingTalkProfile) (*User, error) {
	uid := strings.TrimSpace(userID)
	unionID := strings.TrimSpace(profile.UnionID)
	if uid == "" || unionID == "" {
		return nil, fmt.Errorf("%w: user id and dingtalk unionId are required", ErrInvalidInput)
	}

	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()

	cur, err := a.getUserByIDLocked(ctx, uid)
	if err != nil {
		return nil, err
	}
	if cur.Disabled {
		return nil, ErrForbidden
	}
	if existing, err := a.getUserByDingTalkUnionIDLocked(ctx, unionID); err == nil && existing.ID != cur.ID {
		return nil, fmt.Errorf("%w: dingtalk account is already bound to another user", ErrConflict)
	}
	if cur.DingTalkUnionID != "" && cur.DingTalkUnionID != unionID {
		return nil, fmt.Errorf("%w: user already bound to another dingtalk account", ErrConflict)
	}

	now := time.Now().UTC()
	if err := a.repo.q.BindUserDingTalk(ctx, sqlitegen.BindUserDingTalkParams{
		DingtalkUnionID: sql.NullString{String: unionID, Valid: true},
		DingtalkOpenID:  strings.TrimSpace(profile.OpenID),
		UpdatedAt:       now.Format(time.RFC3339Nano),
		ID:              cur.ID,
	}); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, fmt.Errorf("%w: dingtalk account is already bound to another user", ErrConflict)
		}
		return nil, err
	}
	return a.getUserByIDLocked(ctx, cur.ID)
}

// UnbindDingTalkIdentity 解绑指定账号的钉钉身份；要求账号已设置本地密码以防锁死。
func (a *AuthStore) UnbindDingTalkIdentity(ctx context.Context, userID string) (*User, error) {
	uid := strings.TrimSpace(userID)
	if uid == "" {
		return nil, fmt.Errorf("%w: user id is required", ErrInvalidInput)
	}

	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()

	cur, err := a.getUserByIDLocked(ctx, uid)
	if err != nil {
		return nil, err
	}
	if cur.Disabled {
		return nil, ErrForbidden
	}
	if strings.TrimSpace(cur.DingTalkUnionID) == "" {
		return cur, nil
	}
	if strings.TrimSpace(cur.PasswordHash) == "" {
		return nil, fmt.Errorf("%w: set a local password before unbinding dingtalk", ErrForbidden)
	}

	now := time.Now().UTC()
	if err := a.repo.q.BindUserDingTalk(ctx, sqlitegen.BindUserDingTalkParams{
		DingtalkUnionID: sql.NullString{Valid: false},
		DingtalkOpenID:  "",
		UpdatedAt:       now.Format(time.RFC3339Nano),
		ID:              cur.ID,
	}); err != nil {
		return nil, err
	}
	return a.getUserByIDLocked(ctx, cur.ID)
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
		exists, err := a.repo.q.CountUsersByUsername(ctx, candidate)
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
	_ = a.repo.q.TouchUserLastLogin(ctx, sqlitegen.TouchUserLastLoginParams{
		LastLoginAt: now,
		UpdatedAt:   now,
		ID:          userID,
	})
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
	if err := a.repo.q.InsertSession(ctx, sqlitegen.InsertSessionParams{
		ID:         sess.ID,
		UserID:     sess.UserID,
		TokenHash:  sess.TokenHash,
		UserAgent:  sess.UserAgent,
		ExpiresAt:  sess.ExpiresAt.Format(time.RFC3339Nano),
		CreatedAt:  sess.CreatedAt.Format(time.RFC3339Nano),
		LastSeenAt: sess.LastSeenAt.Format(time.RFC3339Nano),
	}); err != nil {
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

	row, err := a.repo.q.GetSessionByTokenHash(ctx, hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	exp, err := time.Parse(time.RFC3339Nano, row.ExpiresAt)
	if err != nil || time.Now().UTC().After(exp) {
		_ = a.repo.q.DeleteSessionByTokenHash(ctx, hash)
		return nil, ErrUnauthorized
	}
	u, err := a.getUserByIDLocked(ctx, row.UserID)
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
	return a.repo.q.DeleteSessionByTokenHash(ctx, HashSecretToken(rawToken))
}

// ListUserSessions 列出指定成员当前活跃（未过期）的 Web 登录会话。
func (a *AuthStore) ListUserSessions(ctx context.Context, userID, currentRawToken string) ([]UserSession, error) {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()

	currentHash := ""
	if strings.TrimSpace(currentRawToken) != "" {
		currentHash = HashSecretToken(currentRawToken)
	}
	rows, err := a.repo.db.QueryContext(
		ctx,
		`SELECT id, user_id, token_hash, user_agent, expires_at, created_at, last_seen_at
		 FROM user_sessions WHERE user_id = ? ORDER BY created_at DESC`,
		strings.TrimSpace(userID),
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	now := time.Now().UTC()
	out := make([]UserSession, 0)
	for rows.Next() {
		var (
			sess      UserSession
			expRaw    string
			createRaw string
			seenRaw   string
		)
		if scanErr := rows.Scan(
			&sess.ID, &sess.UserID, &sess.TokenHash, &sess.UserAgent,
			&expRaw, &createRaw, &seenRaw,
		); scanErr != nil {
			return nil, scanErr
		}
		exp, parseErr := time.Parse(time.RFC3339Nano, expRaw)
		if parseErr != nil || now.After(exp) {
			continue
		}
		sess.ExpiresAt = exp
		sess.CreatedAt, _ = time.Parse(time.RFC3339Nano, createRaw)
		sess.LastSeenAt, _ = time.Parse(time.RFC3339Nano, seenRaw)
		sess.Current = currentHash != "" && sess.TokenHash == currentHash
		sess.TokenHash = ""
		out = append(out, sess)
	}
	return out, rows.Err()
}

// RevokeUserSession 注销属于指定成员的单条 Web 会话。
func (a *AuthStore) RevokeUserSession(ctx context.Context, userID, sessionID string) error {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()

	res, err := a.repo.db.ExecContext(
		ctx,
		`DELETE FROM user_sessions WHERE id = ? AND user_id = ?`,
		strings.TrimSpace(sessionID),
		strings.TrimSpace(userID),
	)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// RevokeUserAccess 强制下线指定成员：清空其全部 Web 会话并吊销全部 PAT。
func (a *AuthStore) RevokeUserAccess(ctx context.Context, userID string) error {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	if err := a.repo.q.DeleteSessionsByUserID(ctx, userID); err != nil {
		return err
	}
	return a.repo.q.RevokeAllPersonalTokensByUser(ctx, sqlitegen.RevokeAllPersonalTokensByUserParams{
		RevokedAt: time.Now().UTC().Format(time.RFC3339Nano),
		UserID:    userID,
	})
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
	if err := a.repo.q.InsertPersonalToken(ctx, sqlitegen.InsertPersonalTokenParams{
		ID:        tok.ID,
		UserID:    tok.UserID,
		Name:      tok.Name,
		Prefix:    tok.Prefix,
		TokenHash: tok.TokenHash,
		ExpiresAt: expStr,
		CreatedAt: now.Format(time.RFC3339Nano),
	}); err != nil {
		return nil, err
	}
	return &CreatedPersonalAccessToken{Token: tok, Plaintext: plain}, nil
}

// ListPersonalTokens 列出指定成员的全部 PAT 元数据（不含明文与哈希）。
func (a *AuthStore) ListPersonalTokens(ctx context.Context, userID string) ([]PersonalAccessToken, error) {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	rows, err := a.repo.q.ListPersonalTokensByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]PersonalAccessToken, 0, len(rows))
	for _, row := range rows {
		tok := PersonalAccessToken{
			ID:     row.ID,
			UserID: row.UserID,
			Name:   row.Name,
			Prefix: row.Prefix,
		}
		tok.CreatedAt, _ = time.Parse(time.RFC3339Nano, row.CreatedAt)
		if row.LastUsedAt != "" {
			if t, pErr := time.Parse(time.RFC3339Nano, row.LastUsedAt); pErr == nil {
				tok.LastUsedAt = &t
			}
		}
		if row.ExpiresAt != "" {
			if t, pErr := time.Parse(time.RFC3339Nano, row.ExpiresAt); pErr == nil {
				tok.ExpiresAt = &t
			}
		}
		if row.RevokedAt != "" {
			if t, pErr := time.Parse(time.RFC3339Nano, row.RevokedAt); pErr == nil {
				tok.RevokedAt = &t
			}
		}
		out = append(out, tok)
	}
	return out, nil
}

// ValidatePersonalToken 校验个人 PAT 并返回对应活跃用户。
func (a *AuthStore) ValidatePersonalToken(ctx context.Context, rawToken string) (*User, error) {
	if !strings.HasPrefix(rawToken, PersonalTokenPrefix) {
		return nil, ErrUnauthorized
	}
	hash := HashSecretToken(rawToken)
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()

	row, err := a.repo.q.GetPersonalTokenByHash(ctx, hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	if row.RevokedAt != "" {
		return nil, ErrUnauthorized
	}
	if row.ExpiresAt != "" {
		if exp, pErr := time.Parse(time.RFC3339Nano, row.ExpiresAt); pErr == nil && time.Now().UTC().After(exp) {
			return nil, ErrUnauthorized
		}
	}
	u, err := a.getUserByIDLocked(ctx, row.UserID)
	if err != nil || u.Disabled {
		return nil, ErrUnauthorized
	}
	_ = a.repo.q.TouchPersonalTokenLastUsed(ctx, sqlitegen.TouchPersonalTokenLastUsedParams{
		LastUsedAt: time.Now().UTC().Format(time.RFC3339Nano),
		ID:         row.ID,
	})
	return u, nil
}

// RevokePersonalToken 吊销指定成员的某条个人 PAT。
func (a *AuthStore) RevokePersonalToken(ctx context.Context, userID, tokenID string) error {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	affected, err := a.repo.q.RevokePersonalToken(ctx, sqlitegen.RevokePersonalTokenParams{
		RevokedAt: time.Now().UTC().Format(time.RFC3339Nano),
		ID:        strings.TrimSpace(tokenID),
		UserID:    userID,
	})
	if err != nil {
		return err
	}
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
	if err := a.repo.q.InsertInvite(ctx, sqlitegen.InsertInviteParams{
		ID:              inv.ID,
		Code:            inv.Code,
		Role:            string(inv.Role),
		Note:            inv.Note,
		MaxUses:         int64(inv.MaxUses),
		CreatedByUserID: inv.CreatedByUserID,
		ExpiresAt:       expStr,
		CreatedAt:       now.Format(time.RFC3339Nano),
	}); err != nil {
		return nil, err
	}
	return inv, nil
}

// ListInvites 返回全部邀请码（按创建时间倒序）。
func (a *AuthStore) ListInvites(ctx context.Context) ([]UserInvite, error) {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	rows, err := a.repo.q.ListInvites(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]UserInvite, 0, len(rows))
	for _, row := range rows {
		out = append(out, *sqliteInviteToDomain(row))
	}
	return out, nil
}

// GetInviteByCode 按邀请码查询记录。
func (a *AuthStore) GetInviteByCode(ctx context.Context, code string) (*UserInvite, error) {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	return a.getInviteByCodeLocked(ctx, code)
}

func (a *AuthStore) getInviteByCodeLocked(ctx context.Context, code string) (*UserInvite, error) {
	row, err := a.repo.q.GetInviteByCode(ctx, strings.TrimSpace(code))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return sqliteInviteToDomain(row), nil
}

// RevokeInvite 吊销指定邀请码。
func (a *AuthStore) RevokeInvite(ctx context.Context, inviteID string) error {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	n, err := a.repo.q.RevokeInvite(ctx, sqlitegen.RevokeInviteParams{
		RevokedAt: time.Now().UTC().Format(time.RFC3339Nano),
		ID:        strings.TrimSpace(inviteID),
	})
	if err != nil {
		return err
	}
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
	_ = a.repo.q.IncrementInviteUsedCount(ctx, inv.ID)
	return inserted, nil
}

// ImportUsers 批量导入或同步成员名单（按 username 或 dingtalk_union_id 幂等匹配：已存在则按需更新资料/钉钉绑定，不存在则新建）。
func (a *AuthStore) ImportUsers(ctx context.Context, records []ImportUserRecord, updateExisting bool) (ImportUsersResult, []string) {
	return runImportUsers(ctx, a, a.bindDingTalk, records, updateExisting)
}

func (a *AuthStore) bindDingTalk(ctx context.Context, userID, unionID, openID string) {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	_ = a.repo.q.BindUserDingTalk(ctx, sqlitegen.BindUserDingTalkParams{
		DingtalkUnionID: sql.NullString{String: unionID, Valid: true},
		DingtalkOpenID:  openID,
		UpdatedAt:       time.Now().UTC().Format(time.RFC3339Nano),
		ID:              userID,
	})
}

func runImportUsers(
	ctx context.Context,
	auth AuthRepository,
	bindFn func(ctx context.Context, userID, unionID, openID string),
	records []ImportUserRecord,
	updateExisting bool,
) (ImportUsersResult, []string) {
	var res ImportUsersResult
	var disabledUserIDs []string

	for i, rec := range records {
		u, disabled, status, err := importSingleUser(ctx, auth, bindFn, rec, updateExisting)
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

func importSingleUser(
	ctx context.Context,
	auth AuthRepository,
	bindFn func(ctx context.Context, userID, unionID, openID string),
	rec ImportUserRecord,
	updateExisting bool,
) (*User, bool, string, error) {
	normUser, err := NormalizeUsername(rec.Username)
	if err != nil {
		return nil, false, "", err
	}
	existing, findErr := auth.GetUserByUsername(ctx, normUser)
	if findErr != nil && strings.TrimSpace(rec.DingTalkUnionID) != "" {
		existing, findErr = auth.GetUserByDingTalkUnionID(ctx, rec.DingTalkUnionID)
	}

	if findErr == nil && existing != nil {
		if !updateExisting {
			return existing, false, "skipped", nil
		}
		return updateImportedUser(ctx, auth, bindFn, existing, rec)
	}

	role := rec.Role
	if role == "" {
		role = UserRoleMember
	}
	created, err := auth.CreateUser(ctx, CreateUserInput{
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

func updateImportedUser(
	ctx context.Context,
	auth AuthRepository,
	bindFn func(ctx context.Context, userID, unionID, openID string),
	existing *User,
	rec ImportUserRecord,
) (*User, bool, string, error) {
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
	updated, revoked, err := auth.UpdateUser(ctx, existing.ID, upd)
	if err != nil {
		return nil, false, "", err
	}
	if uid := strings.TrimSpace(rec.DingTalkUnionID); uid != "" && existing.DingTalkUnionID == "" && bindFn != nil {
		bindFn(ctx, existing.ID, uid, strings.TrimSpace(rec.DingTalkOpenID))
	}
	return updated, revoked, "updated", nil
}
