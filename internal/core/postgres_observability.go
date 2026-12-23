//go:build !nopostgres

package core

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// SetShareMeta 写入或更新 share_meta 中的实例级元数据键值。
func (r *PostgresRepository) SetShareMeta(key, value string) error {
	k := strings.TrimSpace(key)
	if k == "" {
		return fmt.Errorf("%w: meta key is empty", ErrInvalidInput)
	}
	_, err := r.db.ExecContext(
		context.Background(),
		`INSERT INTO share_meta (key, value) VALUES ($1, $2) ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`,
		k, value,
	)
	if err != nil {
		return fmt.Errorf("upsert share_meta %s: %w", k, err)
	}
	return nil
}

// InsertTelemetryEvent 写入单条脱敏后的遥测事件到 PostgreSQL。
func (r *PostgresRepository) InsertTelemetryEvent(event *TelemetryEvent) error {
	if event == nil {
		return fmt.Errorf("%w: telemetry event is nil", ErrInvalidInput)
	}
	ev := SanitizeTelemetryEvent(*event, time.Now().UTC())
	_, err := r.db.ExecContext(context.Background(), `
		INSERT INTO telemetry_events (
			id, created_at, entry, agent, command, ok, exit_code, error_code,
			duration_ms, human_wait_ms, auto_released, asset_kind,
			user_id, username, auth_source, token_id,
			device_id, device_name, device_fp_hash, host, os, arch, client_version, meta
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8,
			$9, $10, $11, $12,
			$13, $14, $15, $16,
			$17, $18, $19, $20, $21, $22, $23, $24::jsonb
		)
	`,
		ev.ID, ev.CreatedAt.UTC(), ev.Entry, ev.Agent, ev.Command,
		ev.OK, ev.ExitCode, ev.ErrorCode,
		ev.DurationMS, ev.HumanWaitMS, ev.AutoReleased, ev.AssetKind,
		ev.UserID, ev.Username, ev.AuthSource, ev.TokenID,
		ev.DeviceID, ev.DeviceName, ev.DeviceFPHash, ev.Host, ev.OS, ev.Arch, ev.ClientVersion,
		marshalMetaJSON(ev.Meta),
	)
	if err != nil {
		return fmt.Errorf("insert telemetry event: %w", err)
	}
	return nil
}

func buildPGTelemetryWhere(q TelemetryQuery) (string, []any) {
	var conds []string
	var args []any
	next := func(val any) string {
		args = append(args, val)
		return fmt.Sprintf("$%d", len(args))
	}

	if !q.From.IsZero() {
		conds = append(conds, "created_at >= "+next(q.From.UTC()))
	}
	if !q.To.IsZero() {
		conds = append(conds, "created_at <= "+next(q.To.UTC()))
	}
	if s := strings.TrimSpace(q.Entry); s != "" {
		conds = append(conds, "entry = "+next(strings.ToLower(s)))
	}
	if s := strings.TrimSpace(q.Agent); s != "" {
		conds = append(conds, "agent = "+next(strings.ToLower(s)))
	}
	if s := strings.TrimSpace(q.Command); s != "" {
		conds = append(conds, "command = "+next(strings.ToLower(s)))
	}
	if s := strings.TrimSpace(q.ErrorCode); s != "" {
		conds = append(conds, "error_code = "+next(strings.ToLower(s)))
	}
	if s := strings.TrimSpace(q.UserID); s != "" {
		conds = append(conds, "user_id = "+next(s))
	}
	if s := strings.TrimSpace(q.DeviceID); s != "" {
		conds = append(conds, "device_id = "+next(s))
	}
	if q.FailOnly {
		conds = append(conds, "ok = FALSE")
	}

	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// QueryTelemetryEvents 按条件分页检索 PostgreSQL 遥测事件明细（最新在前）。
func (r *PostgresRepository) QueryTelemetryEvents(q TelemetryQuery) (*TelemetryListResult, error) {
	page, pageSize, offset := q.NormalizePagination()
	whereSQL, args := buildPGTelemetryWhere(q)
	ctx := context.Background()

	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM telemetry_events"+whereSQL, args...).Scan(&total); err != nil {
		return nil, fmt.Errorf("count telemetry events: %w", err)
	}

	queryArgs := append(append([]any(nil), args...), pageSize, offset)
	limitPlaceholder := fmt.Sprintf("$%d", len(args)+1)
	offsetPlaceholder := fmt.Sprintf("$%d", len(args)+2)
	//nolint:gosec // G202: whereSQL 与 limit/offset 占位符均由内部白名单构造，全部过滤值走参数绑定
	rows, err := r.db.QueryContext(ctx, `
		SELECT
			id, created_at, entry, agent, command, ok, exit_code, error_code,
			duration_ms, human_wait_ms, auto_released, asset_kind,
			user_id, username, auth_source, token_id,
			device_id, device_name, device_fp_hash, host, os, arch, client_version, meta
		FROM telemetry_events`+whereSQL+`
		ORDER BY created_at DESC, id DESC
		LIMIT `+limitPlaceholder+` OFFSET `+offsetPlaceholder,
		queryArgs...,
	)
	if err != nil {
		return nil, fmt.Errorf("query telemetry events: %w", err)
	}
	defer rows.Close()

	events := make([]*TelemetryEvent, 0, pageSize)
	for rows.Next() {
		var (
			ev      TelemetryEvent
			metaRaw []byte
		)
		if err := rows.Scan(
			&ev.ID, &ev.CreatedAt, &ev.Entry, &ev.Agent, &ev.Command,
			&ev.OK, &ev.ExitCode, &ev.ErrorCode,
			&ev.DurationMS, &ev.HumanWaitMS, &ev.AutoReleased, &ev.AssetKind,
			&ev.UserID, &ev.Username, &ev.AuthSource, &ev.TokenID,
			&ev.DeviceID, &ev.DeviceName, &ev.DeviceFPHash, &ev.Host, &ev.OS, &ev.Arch, &ev.ClientVersion,
			&metaRaw,
		); err != nil {
			return nil, fmt.Errorf("scan telemetry event: %w", err)
		}
		ev.CreatedAt = ev.CreatedAt.UTC()
		ev.Meta = unmarshalMetaJSON(metaRaw)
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

// SummarizeTelemetry 在 PostgreSQL 中流式扫描过滤后的索引列并构建统计摘要。
func (r *PostgresRepository) SummarizeTelemetry(q TelemetryQuery) (*TelemetrySummary, error) {
	whereSQL, args := buildPGTelemetryWhere(q)
	acc := newTelemetrySummaryAccumulator(q.From, q.To)

	//nolint:gosec // G202: whereSQL 仅由内部白名单列名与占位符构造，全部过滤值走参数绑定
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
		var row telemetrySummaryRow
		if err := rows.Scan(
			&row.CreatedAt, &row.Entry, &row.Agent, &row.Command, &row.OK, &row.ErrorCode,
			&row.DurationMS, &row.HumanWaitMS, &row.AutoReleased, &row.AssetKind,
			&row.UserID, &row.Username, &row.DeviceID, &row.DeviceName, &row.Host, &row.OS, &row.Arch,
		); err != nil {
			return nil, fmt.Errorf("scan telemetry summary row: %w", err)
		}
		row.CreatedAt = row.CreatedAt.UTC()
		acc.Add(row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate telemetry summary rows: %w", err)
	}
	return acc.Build(), nil
}

// PruneTelemetryEventsBefore 删除早于截止时间的历史遥测记录。
func (r *PostgresRepository) PruneTelemetryEventsBefore(cutoff time.Time) (int64, error) {
	if cutoff.IsZero() {
		return 0, nil
	}
	res, err := r.db.ExecContext(
		context.Background(),
		`DELETE FROM telemetry_events WHERE created_at < $1`,
		cutoff.UTC(),
	)
	if err != nil {
		return 0, fmt.Errorf("prune telemetry events: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// InsertAuditLog 追加写入单条不可篡改的审计日志到 PostgreSQL。
func (r *PostgresRepository) InsertAuditLog(entry *AuditLogEntry) error {
	if entry == nil {
		return fmt.Errorf("%w: audit log entry is nil", ErrInvalidInput)
	}
	e := SanitizeAuditLogEntry(*entry, time.Now().UTC())
	_, err := r.db.ExecContext(context.Background(), `
		INSERT INTO audit_logs (
			id, created_at, category, action, result,
			actor_user_id, actor_username, actor_role, auth_source, token_id,
			device_id, device_name, device_fp_hash, client_ip_hash, user_agent,
			target_type, target_id, summary, meta
		) VALUES (
			$1, $2, $3, $4, $5,
			$6, $7, $8, $9, $10,
			$11, $12, $13, $14, $15,
			$16, $17, $18, $19::jsonb
		)
	`,
		e.ID, e.CreatedAt.UTC(), string(e.Category), e.Action, string(e.Result),
		e.ActorUserID, e.ActorUsername, e.ActorRole, e.AuthSource, e.TokenID,
		e.DeviceID, e.DeviceName, e.DeviceFPHash, e.ClientIPHash, e.UserAgent,
		e.TargetType, e.TargetID, e.Summary, marshalMetaJSON(e.Meta),
	)
	if err != nil {
		return fmt.Errorf("insert audit log: %w", err)
	}
	return nil
}

func buildPGAuditWhere(q AuditQuery, includeCategory bool) (string, []any) {
	var conds []string
	var args []any
	next := func(val any) string {
		args = append(args, val)
		return fmt.Sprintf("$%d", len(args))
	}

	if !q.From.IsZero() {
		conds = append(conds, "created_at >= "+next(q.From.UTC()))
	}
	if !q.To.IsZero() {
		conds = append(conds, "created_at <= "+next(q.To.UTC()))
	}
	if includeCategory {
		if s := strings.TrimSpace(q.Category); s != "" {
			conds = append(conds, "category = "+next(strings.ToLower(s)))
		}
	}
	if s := strings.TrimSpace(q.Action); s != "" {
		conds = append(conds, "action = "+next(strings.ToLower(s)))
	}
	if s := strings.TrimSpace(q.Result); s != "" {
		conds = append(conds, "result = "+next(strings.ToLower(s)))
	}
	if s := strings.TrimSpace(q.ActorUserID); s != "" {
		conds = append(conds, "actor_user_id = "+next(s))
	}
	if s := strings.TrimSpace(q.ActorQuery); s != "" {
		p := next("%" + strings.ToLower(s) + "%")
		conds = append(conds, fmt.Sprintf("(LOWER(actor_username) LIKE %s OR LOWER(actor_user_id) LIKE %s)", p, p))
	}
	if s := strings.TrimSpace(q.TargetType); s != "" {
		conds = append(conds, "target_type = "+next(strings.ToLower(s)))
	}
	if s := strings.TrimSpace(q.Query); s != "" {
		p := next("%" + strings.ToLower(s) + "%")
		conds = append(conds, fmt.Sprintf(
			`(LOWER(action) LIKE %s OR LOWER(summary) LIKE %s OR LOWER(target_id) LIKE %s OR LOWER(actor_username) LIKE %s OR LOWER(device_id) LIKE %s OR LOWER(device_fp_hash) LIKE %s)`,
			p, p, p, p, p, p,
		))
	}

	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// QueryAuditLogs 按条件分页检索 PostgreSQL 审计日志（最新在前），同时返回分类计数。
func (r *PostgresRepository) QueryAuditLogs(q AuditQuery) (*AuditListResult, error) {
	page, pageSize, offset := q.NormalizePagination()
	whereSQL, args := buildPGAuditWhere(q, true)
	catWhereSQL, catArgs := buildPGAuditWhere(q, false)
	ctx := context.Background()

	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_logs"+whereSQL, args...).Scan(&total); err != nil {
		return nil, fmt.Errorf("count audit logs: %w", err)
	}

	catCounts := make(map[string]int)
	//nolint:gosec // G202: catWhereSQL 仅由内部白名单列名与占位符构造，全部过滤值走参数绑定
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
	limitPlaceholder := fmt.Sprintf("$%d", len(args)+1)
	offsetPlaceholder := fmt.Sprintf("$%d", len(args)+2)
	//nolint:gosec // G202: whereSQL 与 limit/offset 占位符均由内部白名单构造，全部过滤值走参数绑定
	rows, err := r.db.QueryContext(ctx, `
		SELECT
			id, created_at, category, action, result,
			actor_user_id, actor_username, actor_role, auth_source, token_id,
			device_id, device_name, device_fp_hash, client_ip_hash, user_agent,
			target_type, target_id, summary, meta
		FROM audit_logs`+whereSQL+`
		ORDER BY created_at DESC, id DESC
		LIMIT `+limitPlaceholder+` OFFSET `+offsetPlaceholder,
		queryArgs...,
	)
	if err != nil {
		return nil, fmt.Errorf("query audit logs: %w", err)
	}
	defer rows.Close()

	entries := make([]*AuditLogEntry, 0, pageSize)
	for rows.Next() {
		var (
			e       AuditLogEntry
			catRaw  string
			resRaw  string
			metaRaw []byte
		)
		if err := rows.Scan(
			&e.ID, &e.CreatedAt, &catRaw, &e.Action, &resRaw,
			&e.ActorUserID, &e.ActorUsername, &e.ActorRole, &e.AuthSource, &e.TokenID,
			&e.DeviceID, &e.DeviceName, &e.DeviceFPHash, &e.ClientIPHash, &e.UserAgent,
			&e.TargetType, &e.TargetID, &e.Summary, &metaRaw,
		); err != nil {
			return nil, fmt.Errorf("scan audit log: %w", err)
		}
		e.CreatedAt = e.CreatedAt.UTC()
		e.Category = AuditCategory(catRaw)
		e.Result = AuditResult(resRaw)
		e.Meta = unmarshalMetaJSON(metaRaw)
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
