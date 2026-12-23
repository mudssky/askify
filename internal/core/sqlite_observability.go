package core

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// SetShareMeta 写入或更新 share_meta 中的实例级元数据键值。
func (r *SQLiteRepository) SetShareMeta(key, value string) error {
	k := strings.TrimSpace(key)
	if k == "" {
		return fmt.Errorf("%w: meta key is empty", ErrInvalidInput)
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	_, err := r.db.ExecContext(
		context.Background(),
		`INSERT INTO share_meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		k, value,
	)
	if err != nil {
		return fmt.Errorf("upsert share_meta %s: %w", k, err)
	}
	return nil
}

// InsertTelemetryEvent 写入单条脱敏后的遥测事件到 SQLite。
func (r *SQLiteRepository) InsertTelemetryEvent(event *TelemetryEvent) error {
	if event == nil {
		return fmt.Errorf("%w: telemetry event is nil", ErrInvalidInput)
	}
	ev := SanitizeTelemetryEvent(*event, time.Now().UTC())
	r.mu.Lock()
	defer r.mu.Unlock()

	okInt := 0
	if ev.OK {
		okInt = 1
	}
	autoInt := 0
	if ev.AutoReleased {
		autoInt = 1
	}
	_, err := r.db.ExecContext(context.Background(), `
		INSERT INTO telemetry_events (
			id, created_at, entry, agent, command, ok, exit_code, error_code,
			duration_ms, human_wait_ms, auto_released, asset_kind,
			user_id, username, auth_source, token_id,
			device_id, device_name, device_fp_hash, host, os, arch, client_version, meta
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		ev.ID, formatSQLiteTime(ev.CreatedAt), ev.Entry, ev.Agent, ev.Command,
		okInt, ev.ExitCode, ev.ErrorCode,
		ev.DurationMS, ev.HumanWaitMS, autoInt, ev.AssetKind,
		ev.UserID, ev.Username, ev.AuthSource, ev.TokenID,
		ev.DeviceID, ev.DeviceName, ev.DeviceFPHash, ev.Host, ev.OS, ev.Arch, ev.ClientVersion,
		marshalMetaJSON(ev.Meta),
	)
	if err != nil {
		return fmt.Errorf("insert telemetry event: %w", err)
	}
	return nil
}

func buildSQLiteTelemetryWhere(q TelemetryQuery) (string, []any) {
	var conds []string
	var args []any

	if !q.From.IsZero() {
		conds = append(conds, "created_at >= ?")
		args = append(args, formatSQLiteTime(q.From))
	}
	if !q.To.IsZero() {
		conds = append(conds, "created_at <= ?")
		args = append(args, formatSQLiteTime(q.To))
	}
	if s := strings.TrimSpace(q.Entry); s != "" {
		conds = append(conds, "entry = ?")
		args = append(args, strings.ToLower(s))
	}
	if s := strings.TrimSpace(q.Agent); s != "" {
		conds = append(conds, "agent = ?")
		args = append(args, strings.ToLower(s))
	}
	if s := strings.TrimSpace(q.Command); s != "" {
		conds = append(conds, "command = ?")
		args = append(args, strings.ToLower(s))
	}
	if s := strings.TrimSpace(q.ErrorCode); s != "" {
		conds = append(conds, "error_code = ?")
		args = append(args, strings.ToLower(s))
	}
	if s := strings.TrimSpace(q.UserID); s != "" {
		conds = append(conds, "user_id = ?")
		args = append(args, s)
	}
	if s := strings.TrimSpace(q.DeviceID); s != "" {
		conds = append(conds, "device_id = ?")
		args = append(args, s)
	}
	if q.FailOnly {
		conds = append(conds, "ok = 0")
	}

	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// QueryTelemetryEvents 按条件分页检索遥测事件明细（最新在前）。
func (r *SQLiteRepository) QueryTelemetryEvents(q TelemetryQuery) (*TelemetryListResult, error) {
	page, pageSize, offset := q.NormalizePagination()
	whereSQL, args := buildSQLiteTelemetryWhere(q)

	r.mu.Lock()
	defer r.mu.Unlock()

	ctx := context.Background()
	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM telemetry_events"+whereSQL, args...).Scan(&total); err != nil {
		return nil, fmt.Errorf("count telemetry events: %w", err)
	}

	queryArgs := append(append([]any(nil), args...), pageSize, offset)
	//nolint:gosec // G202: whereSQL 仅拼接内部白名单列名与占位符，全部过滤值走参数绑定
	rows, err := r.db.QueryContext(ctx, `
		SELECT
			id, created_at, entry, agent, command, ok, exit_code, error_code,
			duration_ms, human_wait_ms, auto_released, asset_kind,
			user_id, username, auth_source, token_id,
			device_id, device_name, device_fp_hash, host, os, arch, client_version, meta
		FROM telemetry_events`+whereSQL+`
		ORDER BY created_at DESC, id DESC
		LIMIT ? OFFSET ?
	`, queryArgs...)
	if err != nil {
		return nil, fmt.Errorf("query telemetry events: %w", err)
	}
	defer rows.Close()

	events := make([]*TelemetryEvent, 0, pageSize)
	for rows.Next() {
		var (
			ev         TelemetryEvent
			createdRaw string
			okInt      int
			autoInt    int
			metaRaw    string
		)
		if err := rows.Scan(
			&ev.ID, &createdRaw, &ev.Entry, &ev.Agent, &ev.Command,
			&okInt, &ev.ExitCode, &ev.ErrorCode,
			&ev.DurationMS, &ev.HumanWaitMS, &autoInt, &ev.AssetKind,
			&ev.UserID, &ev.Username, &ev.AuthSource, &ev.TokenID,
			&ev.DeviceID, &ev.DeviceName, &ev.DeviceFPHash, &ev.Host, &ev.OS, &ev.Arch, &ev.ClientVersion,
			&metaRaw,
		); err != nil {
			return nil, fmt.Errorf("scan telemetry event: %w", err)
		}
		ev.CreatedAt = parseFlexibleTime(createdRaw)
		ev.OK = okInt != 0
		ev.AutoReleased = autoInt != 0
		ev.Meta = unmarshalMetaJSON([]byte(metaRaw))
		cp := ev
		events = append(events, &cp)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate telemetry events: %w", err)
	}

	return &TelemetryListResult{
		Events:   events,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	}, nil
}

// SummarizeTelemetry 在 SQLite 中流式扫描过滤后的索引列并构建统计摘要。
func (r *SQLiteRepository) SummarizeTelemetry(q TelemetryQuery) (*TelemetrySummary, error) {
	whereSQL, args := buildSQLiteTelemetryWhere(q)
	acc := newTelemetrySummaryAccumulator(q.From, q.To)

	r.mu.Lock()
	defer r.mu.Unlock()

	//nolint:gosec // G202: whereSQL 仅拼接内部白名单列名与占位符，全部过滤值走参数绑定
	rows, err := r.db.QueryContext(context.Background(), `
		SELECT
			created_at, entry, agent, command, ok, error_code,
			duration_ms, human_wait_ms, auto_released, asset_kind,
			user_id, username, device_id, device_name, host, os, arch
		FROM telemetry_events`+whereSQL+`
		ORDER BY created_at ASC
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("summarize telemetry events: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			row        telemetrySummaryRow
			createdRaw string
			okInt      int
			autoInt    int
		)
		if err := rows.Scan(
			&createdRaw, &row.Entry, &row.Agent, &row.Command, &okInt, &row.ErrorCode,
			&row.DurationMS, &row.HumanWaitMS, &autoInt, &row.AssetKind,
			&row.UserID, &row.Username, &row.DeviceID, &row.DeviceName, &row.Host, &row.OS, &row.Arch,
		); err != nil {
			return nil, fmt.Errorf("scan telemetry summary row: %w", err)
		}
		row.CreatedAt = parseFlexibleTime(createdRaw)
		row.OK = okInt != 0
		row.AutoReleased = autoInt != 0
		acc.Add(row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate telemetry summary rows: %w", err)
	}
	return acc.Build(), nil
}

// PruneTelemetryEventsBefore 删除早于截止时间的历史遥测记录。
func (r *SQLiteRepository) PruneTelemetryEventsBefore(cutoff time.Time) (int64, error) {
	if cutoff.IsZero() {
		return 0, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	res, err := r.db.ExecContext(
		context.Background(),
		`DELETE FROM telemetry_events WHERE created_at < ?`,
		formatSQLiteTime(cutoff),
	)
	if err != nil {
		return 0, fmt.Errorf("prune telemetry events: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// InsertAuditLog 追加写入单条不可篡改的审计日志到 SQLite。
func (r *SQLiteRepository) InsertAuditLog(entry *AuditLogEntry) error {
	if entry == nil {
		return fmt.Errorf("%w: audit log entry is nil", ErrInvalidInput)
	}
	e := SanitizeAuditLogEntry(*entry, time.Now().UTC())
	r.mu.Lock()
	defer r.mu.Unlock()

	_, err := r.db.ExecContext(context.Background(), `
		INSERT INTO audit_logs (
			id, created_at, category, action, result,
			actor_user_id, actor_username, actor_role, auth_source, token_id,
			device_id, device_name, device_fp_hash, client_ip_hash, user_agent,
			target_type, target_id, summary, meta
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		e.ID, formatSQLiteTime(e.CreatedAt), string(e.Category), e.Action, string(e.Result),
		e.ActorUserID, e.ActorUsername, e.ActorRole, e.AuthSource, e.TokenID,
		e.DeviceID, e.DeviceName, e.DeviceFPHash, e.ClientIPHash, e.UserAgent,
		e.TargetType, e.TargetID, e.Summary, marshalMetaJSON(e.Meta),
	)
	if err != nil {
		return fmt.Errorf("insert audit log: %w", err)
	}
	return nil
}

func buildSQLiteAuditWhere(q AuditQuery, includeCategory bool) (string, []any) {
	var conds []string
	var args []any

	if !q.From.IsZero() {
		conds = append(conds, "created_at >= ?")
		args = append(args, formatSQLiteTime(q.From))
	}
	if !q.To.IsZero() {
		conds = append(conds, "created_at <= ?")
		args = append(args, formatSQLiteTime(q.To))
	}
	if includeCategory {
		if s := strings.TrimSpace(q.Category); s != "" {
			conds = append(conds, "category = ?")
			args = append(args, strings.ToLower(s))
		}
	}
	if s := strings.TrimSpace(q.Action); s != "" {
		conds = append(conds, "action = ?")
		args = append(args, strings.ToLower(s))
	}
	if s := strings.TrimSpace(q.Result); s != "" {
		conds = append(conds, "result = ?")
		args = append(args, strings.ToLower(s))
	}
	if s := strings.TrimSpace(q.ActorUserID); s != "" {
		conds = append(conds, "actor_user_id = ?")
		args = append(args, s)
	}
	if s := strings.TrimSpace(q.ActorQuery); s != "" {
		like := "%" + strings.ToLower(s) + "%"
		conds = append(conds, "(LOWER(actor_username) LIKE ? OR LOWER(actor_user_id) LIKE ?)")
		args = append(args, like, like)
	}
	if s := strings.TrimSpace(q.TargetType); s != "" {
		conds = append(conds, "target_type = ?")
		args = append(args, strings.ToLower(s))
	}
	if s := strings.TrimSpace(q.Query); s != "" {
		like := "%" + strings.ToLower(s) + "%"
		conds = append(conds, `(LOWER(action) LIKE ? OR LOWER(summary) LIKE ? OR LOWER(target_id) LIKE ? OR LOWER(actor_username) LIKE ? OR LOWER(device_id) LIKE ? OR LOWER(device_fp_hash) LIKE ?)`)
		args = append(args, like, like, like, like, like, like)
	}

	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// QueryAuditLogs 按条件分页检索敏感操作审计日志（最新在前），同时返回分类计数。
func (r *SQLiteRepository) QueryAuditLogs(q AuditQuery) (*AuditListResult, error) {
	page, pageSize, offset := q.NormalizePagination()
	whereSQL, args := buildSQLiteAuditWhere(q, true)
	catWhereSQL, catArgs := buildSQLiteAuditWhere(q, false)

	r.mu.Lock()
	defer r.mu.Unlock()

	ctx := context.Background()
	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_logs"+whereSQL, args...).Scan(&total); err != nil {
		return nil, fmt.Errorf("count audit logs: %w", err)
	}

	catCounts := make(map[string]int)
	//nolint:gosec // G202: catWhereSQL 仅拼接内部白名单列名与占位符，全部过滤值走参数绑定
	catRows, err := r.db.QueryContext(ctx, "SELECT category, COUNT(*) FROM audit_logs"+catWhereSQL+" GROUP BY category", catArgs...)
	if err == nil {
		defer catRows.Close()
		for catRows.Next() {
			var cat string
			var cnt int
			if scanErr := catRows.Scan(&cat, &cnt); scanErr == nil && cat != "" {
				catCounts[cat] = cnt
			}
		}
		_ = catRows.Err()
	}

	queryArgs := append(append([]any(nil), args...), pageSize, offset)
	//nolint:gosec // G202: whereSQL 仅拼接内部白名单列名与占位符，全部过滤值走参数绑定
	rows, err := r.db.QueryContext(ctx, `
		SELECT
			id, created_at, category, action, result,
			actor_user_id, actor_username, actor_role, auth_source, token_id,
			device_id, device_name, device_fp_hash, client_ip_hash, user_agent,
			target_type, target_id, summary, meta
		FROM audit_logs`+whereSQL+`
		ORDER BY created_at DESC, id DESC
		LIMIT ? OFFSET ?
	`, queryArgs...)
	if err != nil {
		return nil, fmt.Errorf("query audit logs: %w", err)
	}
	defer rows.Close()

	entries := make([]*AuditLogEntry, 0, pageSize)
	for rows.Next() {
		var (
			e          AuditLogEntry
			createdRaw string
			catRaw     string
			resRaw     string
			metaRaw    string
		)
		if err := rows.Scan(
			&e.ID, &createdRaw, &catRaw, &e.Action, &resRaw,
			&e.ActorUserID, &e.ActorUsername, &e.ActorRole, &e.AuthSource, &e.TokenID,
			&e.DeviceID, &e.DeviceName, &e.DeviceFPHash, &e.ClientIPHash, &e.UserAgent,
			&e.TargetType, &e.TargetID, &e.Summary, &metaRaw,
		); err != nil {
			return nil, fmt.Errorf("scan audit log: %w", err)
		}
		e.CreatedAt = parseFlexibleTime(createdRaw)
		e.Category = AuditCategory(catRaw)
		e.Result = AuditResult(resRaw)
		e.Meta = unmarshalMetaJSON([]byte(metaRaw))
		cp := e
		entries = append(entries, &cp)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate audit logs: %w", err)
	}

	return &AuditListResult{
		Entries:        entries,
		Total:          total,
		Page:           page,
		PageSize:       pageSize,
		CategoryCounts: catCounts,
	}, nil
}
