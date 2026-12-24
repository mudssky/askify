//go:build !nopostgres

package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	pggen "github.com/mudssky/askify/internal/storage/postgres/generated"
)

// PostgresAuthStore 基于 PostgreSQL + sqlc 实现多用户账号、会话、PAT 与邀请码仓储。
type PostgresAuthStore struct {
	repo *PostgresRepository
}

func pgUserToDomain(row pggen.User) *User {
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
		Disabled:        row.Disabled,
		CreatedAt:       row.CreatedAt.UTC(),
		UpdatedAt:       row.UpdatedAt.UTC(),
	}
	if row.LastLoginAt.Valid {
		t := row.LastLoginAt.Time.UTC()
		u.LastLoginAt = &t
	}
	return u
}

func pgInviteToDomain(row pggen.UserInvite) *UserInvite {
	inv := &UserInvite{
		ID:              row.ID,
		Code:            row.Code,
		Role:            UserRole(row.Role),
		Note:            row.Note,
		MaxUses:         int(row.MaxUses),
		UsedCount:       int(row.UsedCount),
		CreatedByUserID: row.CreatedByUserID,
		CreatedAt:       row.CreatedAt.UTC(),
	}
	if row.ExpiresAt.Valid {
		t := row.ExpiresAt.Time.UTC()
		inv.ExpiresAt = &t
	}
	if row.RevokedAt.Valid {
		t := row.RevokedAt.Time.UTC()
		inv.RevokedAt = &t
	}
	return inv
}

func isPGUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "duplicate key")
}

// HasAnyUsers 返回当前实例是否已有至少一个成员账号。
func (a *PostgresAuthStore) HasAnyUsers(ctx context.Context) (bool, error) {
	n, err := a.repo.q.CountUsers(ctx)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// GetUserByID 按用户 ID 查询账号。
func (a *PostgresAuthStore) GetUserByID(ctx context.Context, id string) (*User, error) {
	row, err := a.repo.q.GetUserByID(ctx, strings.TrimSpace(id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return pgUserToDomain(row), nil
}

// GetUserByUsername 按规范化用户名查询账号。
func (a *PostgresAuthStore) GetUserByUsername(ctx context.Context, username string) (*User, error) {
	row, err := a.repo.q.GetUserByUsername(ctx, strings.ToLower(strings.TrimSpace(username)))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return pgUserToDomain(row), nil
}

// GetUserByDingTalkUnionID 按钉钉 unionId 查询账号。
func (a *PostgresAuthStore) GetUserByDingTalkUnionID(ctx context.Context, unionID string) (*User, error) {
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
	return pgUserToDomain(row), nil
}

// ListUsers 返回全部成员脱敏摘要（按角色 admin 优先、创建时间升序排列）。
func (a *PostgresAuthStore) ListUsers(ctx context.Context) ([]UserSummary, error) {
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
		u := pgUserToDomain(row)
		out = append(out, u.Summary(tokenCounts[u.ID]))
	}
	return out, nil
}

// CreateUser 创建新成员账号（用户名唯一校验 + Argon2id 密码哈希）。
func (a *PostgresAuthStore) CreateUser(ctx context.Context, input CreateUserInput) (*User, error) {
	u, err := buildNewUser(input)
	if err != nil {
		return nil, err
	}
	return a.insertUser(ctx, a.repo.q, u)
}

func (a *PostgresAuthStore) insertUser(ctx context.Context, q *pggen.Queries, u *User) (*User, error) {
	unionParam := sql.NullString{}
	if u.DingTalkUnionID != "" {
		unionParam = sql.NullString{String: u.DingTalkUnionID, Valid: true}
	}
	err := q.InsertUser(ctx, pggen.InsertUserParams{
		ID:              u.ID,
		Username:        u.Username,
		DisplayName:     u.DisplayName,
		AvatarUrl:       u.AvatarURL,
		Role:            string(u.Role),
		PasswordHash:    u.PasswordHash,
		DingtalkUnionID: unionParam,
		DingtalkOpenID:  u.DingTalkOpenID,
		CreatedAt:       u.CreatedAt.UTC(),
		UpdatedAt:       u.UpdatedAt.UTC(),
	})
	if err != nil {
		if isPGUniqueViolation(err) {
			return nil, fmt.Errorf("%w: username or dingtalk identity already exists", ErrConflict)
		}
		return nil, err
	}
	return u, nil
}

// UpdateUser 更新成员资料、角色、启用状态或重置密码（在事务内守护最后一名活跃管理员并立即吊销禁用账号会话/PAT）。
func (a *PostgresAuthStore) UpdateUser(ctx context.Context, id string, input UpdateUserInput) (*User, bool, error) {
	tx, err := a.repo.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := a.repo.q.WithTx(tx)
	row, err := qtx.GetUserByID(ctx, strings.TrimSpace(id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, ErrNotFound
	}
	if err != nil {
		return nil, false, err
	}
	cur := pgUserToDomain(row)

	nextDisplay, nextRole, nextDisabled, nextHash, err := resolveUserUpdateFields(cur, input)
	if err != nil {
		return nil, false, err
	}

	if cur.Role == UserRoleAdmin && !cur.Disabled && (nextRole != UserRoleAdmin || nextDisabled) {
		activeAdmins, qErr := qtx.CountActiveAdmins(ctx)
		if qErr != nil {
			return nil, false, qErr
		}
		if activeAdmins <= 1 {
			return nil, false, fmt.Errorf("%w: cannot disable or demote the last active admin", ErrForbidden)
		}
	}

	now := time.Now().UTC()
	if err := qtx.UpdateUser(ctx, pggen.UpdateUserParams{
		DisplayName:  nextDisplay,
		Role:         string(nextRole),
		PasswordHash: nextHash,
		Disabled:     nextDisabled,
		UpdatedAt:    now,
		ID:           cur.ID,
	}); err != nil {
		return nil, false, err
	}
	if input.AvatarURL != nil {
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE users SET avatar_url = $1, updated_at = $2 WHERE id = $3`,
			strings.TrimSpace(*input.AvatarURL),
			now,
			cur.ID,
		); err != nil {
			return nil, false, err
		}
	}

	revoked := false
	if nextDisabled && !cur.Disabled {
		if err := qtx.DeleteSessionsByUserID(ctx, cur.ID); err != nil {
			return nil, false, err
		}
		if err := qtx.RevokeAllPersonalTokensByUser(ctx, pggen.RevokeAllPersonalTokensByUserParams{
			RevokedAt: sql.NullTime{Time: now, Valid: true},
			UserID:    cur.ID,
		}); err != nil {
			return nil, false, err
		}
		revoked = true
	}

	updatedRow, err := qtx.GetUserByID(ctx, cur.ID)
	if err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	return pgUserToDomain(updatedRow), revoked, nil
}

// AuthenticatePassword 校验用户名与密码；账号被禁用时返回 ErrForbidden。
func (a *PostgresAuthStore) AuthenticatePassword(ctx context.Context, username, password string) (*User, error) {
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
	now := time.Now().UTC()
	_ = a.repo.q.TouchUserLastLogin(ctx, pggen.TouchUserLastLoginParams{
		LastLoginAt: sql.NullTime{Time: now, Valid: true},
		UpdatedAt:   now,
		ID:          u.ID,
	})
	return u, nil
}

// FindOrCreateDingTalkUser 根据钉钉资料查找或自动创建成员账号。
func (a *PostgresAuthStore) FindOrCreateDingTalkUser(ctx context.Context, profile DingTalkProfile, cfg DingTalkAuthConfig) (*User, bool, error) {
	unionID := strings.TrimSpace(profile.UnionID)
	if unionID == "" {
		return nil, false, fmt.Errorf("%w: dingtalk unionId is empty", ErrInvalidInput)
	}

	if existing, err := a.GetUserByDingTalkUnionID(ctx, unionID); err == nil {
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
		_ = a.repo.q.UpdateUserDingTalkLogin(ctx, pggen.UpdateUserDingTalkLoginParams{
			DisplayName:    display,
			AvatarUrl:      avatar,
			DingtalkOpenID: strings.TrimSpace(profile.OpenID),
			LastLoginAt:    sql.NullTime{Time: now, Valid: true},
			UpdatedAt:      now,
			ID:             existing.ID,
		})
		u, gErr := a.GetUserByID(ctx, existing.ID)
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
	username := a.allocateUniqueUsername(ctx, baseUsername)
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
	inserted, err := a.insertUser(ctx, a.repo.q, u)
	if err != nil {
		return nil, false, err
	}
	_ = a.repo.q.UpdateUserLastLoginOnly(ctx, pggen.UpdateUserLastLoginOnlyParams{
		LastLoginAt: sql.NullTime{Time: now, Valid: true},
		ID:          inserted.ID,
	})
	return inserted, true, nil
}

// BindDingTalkIdentity 将钉钉身份绑定到指定已有账号，在事务内校验唯一性与状态。
func (a *PostgresAuthStore) BindDingTalkIdentity(ctx context.Context, userID string, profile DingTalkProfile) (*User, error) {
	uid := strings.TrimSpace(userID)
	unionID := strings.TrimSpace(profile.UnionID)
	if uid == "" || unionID == "" {
		return nil, fmt.Errorf("%w: user id and dingtalk unionId are required", ErrInvalidInput)
	}

	tx, err := a.repo.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	qtx := a.repo.q.WithTx(tx)

	row, err := qtx.GetUserByID(ctx, uid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	cur := pgUserToDomain(row)
	if cur.Disabled {
		return nil, ErrForbidden
	}
	if existingRow, qErr := qtx.GetUserByDingTalkUnionID(ctx, sql.NullString{String: unionID, Valid: true}); qErr == nil {
		if existingRow.ID != cur.ID {
			return nil, fmt.Errorf("%w: dingtalk account is already bound to another user", ErrConflict)
		}
	} else if !errors.Is(qErr, sql.ErrNoRows) {
		return nil, qErr
	}
	if cur.DingTalkUnionID != "" && cur.DingTalkUnionID != unionID {
		return nil, fmt.Errorf("%w: user already bound to another dingtalk account", ErrConflict)
	}

	now := time.Now().UTC()
	if err := qtx.BindUserDingTalk(ctx, pggen.BindUserDingTalkParams{
		DingtalkUnionID: sql.NullString{String: unionID, Valid: true},
		DingtalkOpenID:  strings.TrimSpace(profile.OpenID),
		UpdatedAt:       now,
		ID:              cur.ID,
	}); err != nil {
		if isPGUniqueViolation(err) {
			return nil, fmt.Errorf("%w: dingtalk account is already bound to another user", ErrConflict)
		}
		return nil, err
	}
	updatedRow, err := qtx.GetUserByID(ctx, cur.ID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return pgUserToDomain(updatedRow), nil
}

// UnbindDingTalkIdentity 解绑指定账号的钉钉身份；要求账号已设置本地密码以防锁死。
func (a *PostgresAuthStore) UnbindDingTalkIdentity(ctx context.Context, userID string) (*User, error) {
	uid := strings.TrimSpace(userID)
	if uid == "" {
		return nil, fmt.Errorf("%w: user id is required", ErrInvalidInput)
	}

	tx, err := a.repo.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	qtx := a.repo.q.WithTx(tx)

	row, err := qtx.GetUserByID(ctx, uid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	cur := pgUserToDomain(row)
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
	if err := qtx.BindUserDingTalk(ctx, pggen.BindUserDingTalkParams{
		DingtalkUnionID: sql.NullString{Valid: false},
		DingtalkOpenID:  "",
		UpdatedAt:       now,
		ID:              cur.ID,
	}); err != nil {
		return nil, err
	}
	updatedRow, err := qtx.GetUserByID(ctx, cur.ID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return pgUserToDomain(updatedRow), nil
}

func (a *PostgresAuthStore) allocateUniqueUsername(ctx context.Context, base string) string {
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

// CreateSession 创建 Web 会话并返回明文 Cookie 值。
func (a *PostgresAuthStore) CreateSession(ctx context.Context, userID, userAgent string, ttl time.Duration) (string, *UserSession, error) {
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

	if err := a.repo.q.InsertSession(ctx, pggen.InsertSessionParams{
		ID:         sess.ID,
		UserID:     sess.UserID,
		TokenHash:  sess.TokenHash,
		UserAgent:  sess.UserAgent,
		ExpiresAt:  sess.ExpiresAt,
		CreatedAt:  sess.CreatedAt,
		LastSeenAt: sess.LastSeenAt,
	}); err != nil {
		return "", nil, err
	}
	return raw, sess, nil
}

// ValidateSession 校验 Web Session Cookie 并返回对应活跃用户。
func (a *PostgresAuthStore) ValidateSession(ctx context.Context, rawToken string) (*User, error) {
	if strings.TrimSpace(rawToken) == "" {
		return nil, ErrUnauthorized
	}
	hash := HashSecretToken(rawToken)
	row, err := a.repo.q.GetSessionByTokenHash(ctx, hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	if time.Now().UTC().After(row.ExpiresAt.UTC()) {
		_ = a.repo.q.DeleteSessionByTokenHash(ctx, hash)
		return nil, ErrUnauthorized
	}
	u, err := a.GetUserByID(ctx, row.UserID)
	if err != nil || u.Disabled {
		return nil, ErrUnauthorized
	}
	return u, nil
}

// DeleteSession 注销单条 Web 会话。
func (a *PostgresAuthStore) DeleteSession(ctx context.Context, rawToken string) error {
	if strings.TrimSpace(rawToken) == "" {
		return nil
	}
	return a.repo.q.DeleteSessionByTokenHash(ctx, HashSecretToken(rawToken))
}

// ListUserSessions 列出指定成员当前活跃（未过期）的 Web 登录会话。
func (a *PostgresAuthStore) ListUserSessions(ctx context.Context, userID, currentRawToken string) ([]UserSession, error) {
	currentHash := ""
	if strings.TrimSpace(currentRawToken) != "" {
		currentHash = HashSecretToken(currentRawToken)
	}
	rows, err := a.repo.db.QueryContext(
		ctx,
		`SELECT id, user_id, token_hash, user_agent, expires_at, created_at, last_seen_at
		 FROM user_sessions WHERE user_id = $1 AND expires_at > $2 ORDER BY created_at DESC`,
		strings.TrimSpace(userID),
		time.Now().UTC(),
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]UserSession, 0)
	for rows.Next() {
		var sess UserSession
		if scanErr := rows.Scan(
			&sess.ID, &sess.UserID, &sess.TokenHash, &sess.UserAgent,
			&sess.ExpiresAt, &sess.CreatedAt, &sess.LastSeenAt,
		); scanErr != nil {
			return nil, scanErr
		}
		sess.Current = currentHash != "" && sess.TokenHash == currentHash
		sess.TokenHash = ""
		out = append(out, sess)
	}
	return out, rows.Err()
}

// RevokeUserSession 注销属于指定成员的单条 Web 会话。
func (a *PostgresAuthStore) RevokeUserSession(ctx context.Context, userID, sessionID string) error {
	res, err := a.repo.db.ExecContext(
		ctx,
		`DELETE FROM user_sessions WHERE id = $1 AND user_id = $2`,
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
func (a *PostgresAuthStore) RevokeUserAccess(ctx context.Context, userID string) error {
	if err := a.repo.q.DeleteSessionsByUserID(ctx, userID); err != nil {
		return err
	}
	return a.repo.q.RevokeAllPersonalTokensByUser(ctx, pggen.RevokeAllPersonalTokensByUserParams{
		RevokedAt: sql.NullTime{Time: time.Now().UTC(), Valid: true},
		UserID:    userID,
	})
}

// CreatePersonalToken 为成员签发新的个人访问令牌（明文仅本次返回）。
func (a *PostgresAuthStore) CreatePersonalToken(ctx context.Context, userID, name string, expiresAt *time.Time) (*CreatedPersonalAccessToken, error) {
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
	var expParam sql.NullTime
	if expiresAt != nil {
		expParam = sql.NullTime{Time: expiresAt.UTC(), Valid: true}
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

	if err := a.repo.q.InsertPersonalToken(ctx, pggen.InsertPersonalTokenParams{
		ID:        tok.ID,
		UserID:    tok.UserID,
		Name:      tok.Name,
		Prefix:    tok.Prefix,
		TokenHash: tok.TokenHash,
		ExpiresAt: expParam,
		CreatedAt: now,
	}); err != nil {
		return nil, err
	}
	return &CreatedPersonalAccessToken{Token: tok, Plaintext: plain}, nil
}

// ListPersonalTokens 列出指定成员的全部 PAT 元数据。
func (a *PostgresAuthStore) ListPersonalTokens(ctx context.Context, userID string) ([]PersonalAccessToken, error) {
	rows, err := a.repo.q.ListPersonalTokensByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]PersonalAccessToken, 0, len(rows))
	for _, row := range rows {
		tok := PersonalAccessToken{
			ID:        row.ID,
			UserID:    row.UserID,
			Name:      row.Name,
			Prefix:    row.Prefix,
			CreatedAt: row.CreatedAt.UTC(),
		}
		if row.LastUsedAt.Valid {
			t := row.LastUsedAt.Time.UTC()
			tok.LastUsedAt = &t
		}
		if row.ExpiresAt.Valid {
			t := row.ExpiresAt.Time.UTC()
			tok.ExpiresAt = &t
		}
		if row.RevokedAt.Valid {
			t := row.RevokedAt.Time.UTC()
			tok.RevokedAt = &t
		}
		out = append(out, tok)
	}
	return out, nil
}

// ValidatePersonalToken 校验个人 PAT 并返回对应活跃用户。
func (a *PostgresAuthStore) ValidatePersonalToken(ctx context.Context, rawToken string) (*User, error) {
	if !strings.HasPrefix(rawToken, PersonalTokenPrefix) {
		return nil, ErrUnauthorized
	}
	row, err := a.repo.q.GetPersonalTokenByHash(ctx, HashSecretToken(rawToken))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	if row.RevokedAt.Valid {
		return nil, ErrUnauthorized
	}
	if row.ExpiresAt.Valid && time.Now().UTC().After(row.ExpiresAt.Time.UTC()) {
		return nil, ErrUnauthorized
	}
	u, err := a.GetUserByID(ctx, row.UserID)
	if err != nil || u.Disabled {
		return nil, ErrUnauthorized
	}
	_ = a.repo.q.TouchPersonalTokenLastUsed(ctx, pggen.TouchPersonalTokenLastUsedParams{
		LastUsedAt: sql.NullTime{Time: time.Now().UTC(), Valid: true},
		ID:         row.ID,
	})
	return u, nil
}

// RevokePersonalToken 吊销指定成员的某条个人 PAT。
func (a *PostgresAuthStore) RevokePersonalToken(ctx context.Context, userID, tokenID string) error {
	affected, err := a.repo.q.RevokePersonalToken(ctx, pggen.RevokePersonalTokenParams{
		RevokedAt: sql.NullTime{Time: time.Now().UTC(), Valid: true},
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

// CreateInvite 创建管理员邀请码。
func (a *PostgresAuthStore) CreateInvite(ctx context.Context, createdByUserID string, role UserRole, note string, maxUses int, ttl time.Duration) (*UserInvite, error) {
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
	var expParam sql.NullTime
	if ttl > 0 {
		t := now.Add(ttl)
		exp = &t
		expParam = sql.NullTime{Time: t, Valid: true}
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

	if err := a.repo.q.InsertInvite(ctx, pggen.InsertInviteParams{
		ID:              inv.ID,
		Code:            inv.Code,
		Role:            string(inv.Role),
		Note:            inv.Note,
		MaxUses:         int32(inv.MaxUses),
		CreatedByUserID: inv.CreatedByUserID,
		ExpiresAt:       expParam,
		CreatedAt:       now,
	}); err != nil {
		return nil, err
	}
	return inv, nil
}

// ListInvites 返回全部邀请码（按创建时间倒序）。
func (a *PostgresAuthStore) ListInvites(ctx context.Context) ([]UserInvite, error) {
	rows, err := a.repo.q.ListInvites(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]UserInvite, 0, len(rows))
	for _, row := range rows {
		out = append(out, *pgInviteToDomain(row))
	}
	return out, nil
}

// GetInviteByCode 按邀请码查询记录。
func (a *PostgresAuthStore) GetInviteByCode(ctx context.Context, code string) (*UserInvite, error) {
	row, err := a.repo.q.GetInviteByCode(ctx, strings.TrimSpace(code))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return pgInviteToDomain(row), nil
}

// RevokeInvite 吊销指定邀请码。
func (a *PostgresAuthStore) RevokeInvite(ctx context.Context, inviteID string) error {
	n, err := a.repo.q.RevokeInvite(ctx, pggen.RevokeInviteParams{
		RevokedAt: sql.NullTime{Time: time.Now().UTC(), Valid: true},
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

// RegisterWithInvite 在事务中校验并消费邀请码，注册新成员账号。
func (a *PostgresAuthStore) RegisterWithInvite(ctx context.Context, code, username, displayName, password string) (*User, error) {
	normUser, err := NormalizeUsername(username)
	if err != nil {
		return nil, err
	}
	passHash, err := HashPassword(password)
	if err != nil {
		return nil, err
	}

	tx, err := a.repo.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := a.repo.q.WithTx(tx)
	now := time.Now().UTC()
	invRow, err := qtx.GetInviteByCode(ctx, strings.TrimSpace(code))
	if err != nil {
		return nil, fmt.Errorf("%w: invite code is invalid or expired", ErrForbidden)
	}
	inv := pgInviteToDomain(invRow)
	if !inv.IsUsable(now) {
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
	inserted, err := a.insertUser(ctx, qtx, u)
	if err != nil {
		return nil, err
	}
	if err := qtx.IncrementInviteUsedCount(ctx, inv.ID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return inserted, nil
}

// ImportUsers 批量导入或同步成员名单。
func (a *PostgresAuthStore) ImportUsers(ctx context.Context, records []ImportUserRecord, updateExisting bool) (ImportUsersResult, []string) {
	return runImportUsers(ctx, a, a.bindDingTalk, records, updateExisting)
}

func (a *PostgresAuthStore) bindDingTalk(ctx context.Context, userID, unionID, openID string) {
	_ = a.repo.q.BindUserDingTalk(ctx, pggen.BindUserDingTalkParams{
		DingtalkUnionID: sql.NullString{String: unionID, Valid: true},
		DingtalkOpenID:  openID,
		UpdatedAt:       time.Now().UTC(),
		ID:              userID,
	})
}
