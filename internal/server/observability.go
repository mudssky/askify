package server

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mudssky/askify/internal/core"
)

const (
	HeaderDeviceID      = "X-Askify-Device-Id"
	HeaderDeviceName    = "X-Askify-Device-Name"
	HeaderDeviceFP      = "X-Askify-Device-Fp"
	HeaderHost          = "X-Askify-Host"
	HeaderOS            = "X-Askify-Os"
	HeaderArch          = "X-Askify-Arch"
	HeaderClientVersion = "X-Askify-Client-Version"
	HeaderAgent         = "X-Askify-Agent"

	obsScopeLocal  = "local"
	obsScopeGlobal = "global"
	obsScopeSelf   = "self"
	obsFieldScope  = "scope"
	obsEntryMCP    = "mcp"

	auditMetaName = "name"
	auditMetaKind = "kind"
	auditMetaMode = "mode"
)

type clientMetaContextKey struct{}

// RequestClientMeta 描述从 HTTP 请求头与网络来源提取的客户端设备与指纹脱敏上下文。
type RequestClientMeta struct {
	DeviceID      string
	DeviceName    string
	DeviceFPHash  string
	Host          string
	OS            string
	Arch          string
	ClientVersion string
	Agent         string
	ClientIPHash  string
	UserAgent     string
}

func withClientMeta(ctx context.Context, meta RequestClientMeta) context.Context {
	return context.WithValue(ctx, clientMetaContextKey{}, meta)
}

func clientMetaFromContext(ctx context.Context) RequestClientMeta {
	if ctx == nil {
		return RequestClientMeta{}
	}
	if v, ok := ctx.Value(clientMetaContextKey{}).(RequestClientMeta); ok {
		return v
	}
	return RequestClientMeta{}
}

func (s *Server) extractRequestClientMeta(r *http.Request) RequestClientMeta {
	if r == nil {
		return RequestClientMeta{}
	}
	rawFP := strings.TrimSpace(r.Header.Get(HeaderDeviceFP))
	rawIP := shareClientIP(r)
	var fpHash, ipHash string
	if s != nil && s.store != nil {
		fpHash = s.store.HashDeviceFP(rawFP)
		ipHash = s.store.HashClientIP(rawIP)
	}
	ua := strings.TrimSpace(r.UserAgent())
	uaSummary := core.SummarizeUserAgent(ua)
	if uaSummary == "" || uaSummary == "Unknown" {
		uaSummary = ua
	}
	return RequestClientMeta{
		DeviceID:      strings.TrimSpace(r.Header.Get(HeaderDeviceID)),
		DeviceName:    strings.TrimSpace(r.Header.Get(HeaderDeviceName)),
		DeviceFPHash:  fpHash,
		Host:          strings.TrimSpace(r.Header.Get(HeaderHost)),
		OS:            strings.TrimSpace(r.Header.Get(HeaderOS)),
		Arch:          strings.TrimSpace(r.Header.Get(HeaderArch)),
		ClientVersion: strings.TrimSpace(r.Header.Get(HeaderClientVersion)),
		Agent:         strings.TrimSpace(r.Header.Get(HeaderAgent)),
		ClientIPHash:  ipHash,
		UserAgent:     uaSummary,
	}
}

func (s *Server) recordAuditFromRequest(
	r *http.Request,
	category core.AuditCategory,
	action string,
	targetType, targetID, summary string,
	meta map[string]any,
) {
	if s == nil || s.store == nil {
		return
	}
	id, _ := identityFromRequest(r)
	cm := clientMetaFromContext(r.Context())
	if cm.ClientIPHash == "" && r != nil {
		cm = s.extractRequestClientMeta(r)
	}
	s.recordAuditWithActor(id, cm, category, action, core.AuditResultSuccess, targetType, targetID, summary, meta)
}

func (s *Server) recordAuditWithActor(
	id RequestIdentity,
	cm RequestClientMeta,
	category core.AuditCategory,
	action string,
	result core.AuditResult,
	targetType, targetID, summary string,
	meta map[string]any,
) {
	if s == nil || s.store == nil {
		return
	}
	authSource := id.AuthSource
	if authSource == "" && !s.isMultiUser() {
		authSource = "single"
	}
	_ = s.store.RecordAudit(core.AuditLogEntry{
		Category:      category,
		Action:        action,
		Result:        result,
		ActorUserID:   id.UserID,
		ActorUsername: id.Username,
		ActorRole:     string(id.Role),
		AuthSource:    authSource,
		TokenID:       id.TokenID,
		DeviceID:      cm.DeviceID,
		DeviceName:    cm.DeviceName,
		DeviceFPHash:  cm.DeviceFPHash,
		ClientIPHash:  cm.ClientIPHash,
		UserAgent:     cm.UserAgent,
		TargetType:    targetType,
		TargetID:      targetID,
		Summary:       summary,
		Meta:          meta,
	})
}

func (s *Server) observabilityScope(r *http.Request) (scope string, lockedUserID string, canManage bool) {
	if !s.isMultiUser() {
		return obsScopeLocal, "", true
	}
	id, ok := identityFromRequest(r)
	if ok && id.Role == core.UserRoleAdmin {
		return obsScopeGlobal, "", true
	}
	return obsScopeSelf, id.UserID, false
}

// parseObservabilityTimeRange 统一解析 from / to / days 查询参数：
// - 支持 RFC3339 时间戳或 YYYY-MM-DD 日期；
// - 未传 from/to 时按 days（默认 7，支持 1/7/30/90 等，范围 1..365）向前回溯。
func parseObservabilityTimeRange(r *http.Request, now time.Time) (time.Time, time.Time, error) {
	q := r.URL.Query()
	rawFrom := strings.TrimSpace(q.Get("from"))
	rawTo := strings.TrimSpace(q.Get("to"))

	parseBound := func(raw string, endOfDay bool) (time.Time, error) {
		if raw == "" {
			return time.Time{}, nil
		}
		if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
			return t.UTC(), nil
		}
		if t, err := time.Parse(time.RFC3339, raw); err == nil {
			return t.UTC(), nil
		}
		if d, err := time.Parse("2006-01-02", raw); err == nil {
			if endOfDay {
				return time.Date(d.Year(), d.Month(), d.Day(), 23, 59, 59, 999999999, time.UTC), nil
			}
			return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC), nil
		}
		return time.Time{}, fmt.Errorf("invalid time format %q (expected RFC3339 or YYYY-MM-DD)", raw)
	}

	from, err := parseBound(rawFrom, false)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	to, err := parseBound(rawTo, true)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}

	switch {
	case from.IsZero() && to.IsZero():
		days := 7
		if rawDays := strings.TrimSpace(q.Get("days")); rawDays != "" {
			if n, parseErr := strconv.Atoi(rawDays); parseErr == nil && n >= 1 {
				days = n
			}
		}
		days = min(days, 365)
		to = now.UTC()
		from = to.Add(-time.Duration(days) * 24 * time.Hour)
	case to.IsZero():
		to = now.UTC()
	case from.IsZero():
		from = to.Add(-7 * 24 * time.Hour)
	}

	if to.Before(from) {
		return time.Time{}, time.Time{}, errors.New("time range invalid: to must be after from")
	}
	return from, to, nil
}

func (s *Server) buildTelemetryQueryFromRequest(r *http.Request) (core.TelemetryQuery, string, error) {
	from, to, err := parseObservabilityTimeRange(r, time.Now().UTC())
	if err != nil {
		return core.TelemetryQuery{}, "", err
	}
	qParams := r.URL.Query()
	scope, lockedUserID, _ := s.observabilityScope(r)

	userID := strings.TrimSpace(qParams.Get("user_id"))
	if lockedUserID != "" {
		userID = lockedUserID
	}
	page, _ := strconv.Atoi(strings.TrimSpace(qParams.Get("page")))
	pageSize, _ := strconv.Atoi(strings.TrimSpace(qParams.Get("page_size")))
	failOnly := strings.EqualFold(strings.TrimSpace(qParams.Get("fail_only")), "true") ||
		strings.TrimSpace(qParams.Get("fail_only")) == "1"

	return core.TelemetryQuery{
		From:      from,
		To:        to,
		Entry:     strings.TrimSpace(qParams.Get("entry")),
		Agent:     strings.TrimSpace(qParams.Get("agent")),
		Command:   strings.TrimSpace(qParams.Get("command")),
		ErrorCode: strings.TrimSpace(qParams.Get("error_code")),
		UserID:    userID,
		DeviceID:  strings.TrimSpace(qParams.Get("device_id")),
		FailOnly:  failOnly,
		Page:      page,
		PageSize:  pageSize,
	}, scope, nil
}

func (s *Server) buildAuditQueryFromRequest(r *http.Request) (core.AuditQuery, string, error) {
	from, to, err := parseObservabilityTimeRange(r, time.Now().UTC())
	if err != nil {
		return core.AuditQuery{}, "", err
	}
	qParams := r.URL.Query()
	scope, lockedUserID, _ := s.observabilityScope(r)

	actorUserID := strings.TrimSpace(qParams.Get("actor_user_id"))
	actorQuery := strings.TrimSpace(qParams.Get("actor"))
	if lockedUserID != "" {
		actorUserID = lockedUserID
		actorQuery = ""
	}
	page, _ := strconv.Atoi(strings.TrimSpace(qParams.Get("page")))
	pageSize, _ := strconv.Atoi(strings.TrimSpace(qParams.Get("page_size")))

	return core.AuditQuery{
		From:        from,
		To:          to,
		Category:    strings.TrimSpace(qParams.Get("category")),
		Action:      strings.TrimSpace(qParams.Get("action")),
		Result:      strings.TrimSpace(qParams.Get("result")),
		ActorUserID: actorUserID,
		ActorQuery:  actorQuery,
		TargetType:  strings.TrimSpace(qParams.Get("target_type")),
		Query:       strings.TrimSpace(qParams.Get("q")),
		Page:        page,
		PageSize:    pageSize,
	}, scope, nil
}

func (s *Server) handleIngestTelemetryEvent(w http.ResponseWriter, r *http.Request) {
	cfg := s.store.GetTelemetryConfig()
	if !cfg.Enabled || cfg.EnvDisabled {
		writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "ignored": true})
		return
	}

	var ev core.TelemetryEvent
	if err := decodeJSONBody(r, &ev); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid telemetry payload: "+err.Error())
		return
	}

	// 强制以服务端鉴权后的身份与脱敏客户端上下文覆盖，杜绝客户端伪造他人 user_id
	id, _ := identityFromRequest(r)
	cm := clientMetaFromContext(r.Context())
	ev.UserID = id.UserID
	ev.Username = id.Username
	ev.AuthSource = id.AuthSource
	ev.TokenID = id.TokenID
	if ev.DeviceID == "" {
		ev.DeviceID = cm.DeviceID
	}
	if ev.DeviceName == "" {
		ev.DeviceName = cm.DeviceName
	}
	if cm.DeviceFPHash != "" {
		ev.DeviceFPHash = cm.DeviceFPHash
	}
	if ev.Host == "" {
		ev.Host = cm.Host
	}
	if ev.OS == "" {
		ev.OS = cm.OS
	}
	if ev.Arch == "" {
		ev.Arch = cm.Arch
	}
	if ev.ClientVersion == "" {
		ev.ClientVersion = cm.ClientVersion
	}
	if ev.Agent == "" && cm.Agent != "" {
		ev.Agent = cm.Agent
	}

	s.store.RecordTelemetryAsync(ev)
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

func (s *Server) handleGetTelemetrySummary(w http.ResponseWriter, r *http.Request) {
	q, scope, err := s.buildTelemetryQueryFromRequest(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	summary, err := s.store.SummarizeTelemetry(q)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, _, canManage := s.observabilityScope(r)
	writeJSON(w, http.StatusOK, map[string]any{
		obsFieldScope: scope,
		"can_manage":  canManage,
		"config":      s.store.GetTelemetryConfig(),
		"summary":     summary,
	})
}

func (s *Server) handleListTelemetryEvents(w http.ResponseWriter, r *http.Request) {
	q, scope, err := s.buildTelemetryQueryFromRequest(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.store.QueryTelemetryEvents(q)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		obsFieldScope: scope,
		"events":      res.Events,
		"total":       res.Total,
		"page":        res.Page,
		"page_size":   res.PageSize,
	})
}

func (s *Server) handleGetTelemetryConfig(w http.ResponseWriter, r *http.Request) {
	scope, _, canManage := s.observabilityScope(r)
	writeJSON(w, http.StatusOK, map[string]any{
		obsFieldScope: scope,
		"can_manage":  canManage,
		"config":      s.store.GetTelemetryConfig(),
	})
}

func (s *Server) handleUpdateTelemetryConfig(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var req struct {
		Enabled       *bool `json:"enabled"`
		RetentionDays *int  `json:"retention_days"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	cur := s.store.GetTelemetryConfig()
	nextEnabled := cur.Enabled
	if req.Enabled != nil {
		nextEnabled = *req.Enabled
	}
	nextDays := cur.RetentionDays
	if req.RetentionDays != nil {
		nextDays = *req.RetentionDays
	}
	updated, err := s.store.UpdateTelemetryConfig(nextEnabled, nextDays)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAuditFromRequest(
		r,
		core.AuditCategorySecurity,
		"security.telemetry.update",
		"instance_config",
		"telemetry",
		fmt.Sprintf("telemetry enabled=%v retention_days=%d", updated.Enabled, updated.RetentionDays),
		map[string]any{
			"enabled":        updated.Enabled,
			"retention_days": updated.RetentionDays,
			"env_disabled":   updated.EnvDisabled,
		},
	)
	scope, _, canManage := s.observabilityScope(r)
	writeJSON(w, http.StatusOK, map[string]any{
		obsFieldScope: scope,
		"can_manage":  canManage,
		"config":      updated,
	})
}

func (s *Server) handleListAuditLogs(w http.ResponseWriter, r *http.Request) {
	q, scope, err := s.buildAuditQueryFromRequest(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.store.QueryAuditLogs(q)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, _, canManage := s.observabilityScope(r)
	writeJSON(w, http.StatusOK, map[string]any{
		obsFieldScope:     scope,
		"can_manage":      canManage,
		"entries":         res.Entries,
		"total":           res.Total,
		"page":            res.Page,
		"page_size":       res.PageSize,
		"category_counts": res.CategoryCounts,
	})
}

func (s *Server) handleExportAuditLogs(w http.ResponseWriter, r *http.Request) {
	q, _, err := s.buildAuditQueryFromRequest(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "jsonl"
	}
	if format != "jsonl" && format != "csv" {
		writeJSONError(w, http.StatusBadRequest, "format must be jsonl or csv")
		return
	}

	const (
		batchSize = 500
		maxExport = 5000
	)
	all := make([]*core.AuditLogEntry, 0, 256)
	for page := 1; len(all) < maxExport; page++ {
		q.Page = page
		q.PageSize = batchSize
		res, qErr := s.store.QueryAuditLogs(q)
		if qErr != nil {
			writeJSONError(w, http.StatusInternalServerError, qErr.Error())
			return
		}
		all = append(all, res.Entries...)
		if len(res.Entries) < batchSize || len(all) >= res.Total {
			break
		}
	}
	if len(all) > maxExport {
		all = all[:maxExport]
	}

	dateTag := time.Now().UTC().Format("20060102-150405")
	if format == "csv" {
		writeAuditCSV(w, all, dateTag)
		return
	}
	writeAuditJSONL(w, all, dateTag)
}

func writeAuditCSV(w http.ResponseWriter, entries []*core.AuditLogEntry, dateTag string) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="askify-audit-logs-%s.csv"`, dateTag))
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{
		"id", "created_at", "category", "action", "result",
		"actor_user_id", "actor_username", "actor_role", "auth_source", "token_id",
		"device_id", "device_name", "device_fp_hash", "client_ip_hash", "user_agent",
		"target_type", "target_id", "summary", "meta",
	})
	for _, e := range entries {
		metaStr := "{}"
		if len(e.Meta) > 0 {
			if metaRaw, mErr := json.Marshal(e.Meta); mErr == nil && len(metaRaw) > 0 {
				metaStr = string(metaRaw)
			}
		}
		_ = cw.Write([]string{
			e.ID, e.CreatedAt.UTC().Format(time.RFC3339Nano), string(e.Category), e.Action, string(e.Result),
			e.ActorUserID, e.ActorUsername, e.ActorRole, e.AuthSource, e.TokenID,
			e.DeviceID, e.DeviceName, e.DeviceFPHash, e.ClientIPHash, e.UserAgent,
			e.TargetType, e.TargetID, e.Summary, metaStr,
		})
	}
	cw.Flush()
}

func writeAuditJSONL(w http.ResponseWriter, entries []*core.AuditLogEntry, dateTag string) {
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="askify-audit-logs-%s.jsonl"`, dateTag))
	enc := json.NewEncoder(w)
	for _, e := range entries {
		if err := enc.Encode(e); err != nil {
			return
		}
	}
}

type mcpKindItem struct {
	Kind string `json:"kind"`
}

func extractMCPArgMeta(toolName string, rawArgs json.RawMessage) (map[string]any, string) {
	meta := map[string]any{
		"tool_group": string(mcpToolGroupOf(toolName)),
	}
	if len(rawArgs) == 0 {
		return meta, ""
	}
	var argShape struct {
		Options     []json.RawMessage `json:"options"`
		Questions   []json.RawMessage `json:"questions"`
		Attachments []mcpKindItem     `json:"attachments"`
		Files       []mcpKindItem     `json:"files"`
		Kind        string            `json:"kind"`
		Batch       string            `json:"batch"`
	}
	if json.Unmarshal(rawArgs, &argShape) != nil {
		return meta, ""
	}
	if len(argShape.Options) > 0 {
		meta["option_count"] = len(argShape.Options)
	}
	if len(argShape.Questions) > 0 {
		meta["question_count"] = len(argShape.Questions)
		meta["multi_step"] = len(argShape.Questions) > 1
	}
	if fileCnt := len(argShape.Attachments) + len(argShape.Files); fileCnt > 0 {
		meta["file_count"] = fileCnt
	}
	if strings.TrimSpace(argShape.Batch) != "" {
		meta["batch"] = true
	}
	return meta, summarizeMCPAssetKind(argShape.Kind, argShape.Attachments, argShape.Files)
}

func extractMCPResultMetrics(
	toolName string,
	res any,
	isErr bool,
	durationMS int64,
) (errorCode string, autoReleased bool, humanWaitMS int64) {
	switch m := res.(type) {
	case map[string]any:
		if isErr {
			if errStr, _ := m["error"].(string); errStr != "" {
				return classifyTelemetryError(errStr), false, 0
			}
			return "tool_error", false, 0
		}
		autoReleased = isMCPResultAutoReleased(m)
		if isHumanDecidedMCPResult(toolName, m) {
			humanWaitMS = durationMS
		}
		return "", autoReleased, humanWaitMS
	case map[string]string:
		if isErr {
			return classifyTelemetryError(m["error"]), false, 0
		}
	default:
		if isErr {
			return "tool_error", false, 0
		}
	}
	return "", false, 0
}

func isMCPResultAutoReleased(m map[string]any) bool {
	if ar, _ := m["auto_released"].(bool); ar {
		return true
	}
	if dec, _ := m["decision"].(string); strings.EqualFold(dec, "auto") {
		return true
	}
	status, _ := m["status"].(string)
	return status == string(core.StatusTimeoutAuto)
}

func isHumanDecidedMCPResult(toolName string, m map[string]any) bool {
	if toolName != "askify_ask" && toolName != "askify_wait" {
		return false
	}
	status, _ := m["status"].(string)
	switch core.ItemStatus(status) {
	case core.StatusAnswered, core.StatusApproved, core.StatusChangesRequested, core.StatusDismissed:
		return true
	default:
		return false
	}
}

func (s *Server) recordMCPTelemetry(
	ctx context.Context,
	toolName string,
	rawArgs json.RawMessage,
	res any,
	isErr bool,
	durationMS int64,
) {
	if s == nil || s.store == nil {
		return
	}
	id, _ := identityFromContext(ctx)
	cm := clientMetaFromContext(ctx)

	agent := cm.Agent
	if agent == "" {
		agent = inferAgentFromUserAgent(cm.UserAgent)
	}
	if agent == "" {
		agent = obsEntryMCP
	}

	meta, assetKind := extractMCPArgMeta(toolName, rawArgs)
	errorCode, autoReleased, humanWaitMS := extractMCPResultMetrics(toolName, res, isErr, durationMS)

	exitCode := 0
	if isErr {
		exitCode = 1
	}

	s.store.RecordTelemetryAsync(core.TelemetryEvent{
		Entry:         obsEntryMCP,
		Agent:         agent,
		Command:       toolName,
		OK:            !isErr,
		ExitCode:      exitCode,
		ErrorCode:     errorCode,
		DurationMS:    durationMS,
		HumanWaitMS:   humanWaitMS,
		AutoReleased:  autoReleased,
		AssetKind:     assetKind,
		UserID:        id.UserID,
		Username:      id.Username,
		AuthSource:    id.AuthSource,
		TokenID:       id.TokenID,
		DeviceID:      cm.DeviceID,
		DeviceName:    cm.DeviceName,
		DeviceFPHash:  cm.DeviceFPHash,
		Host:          cm.Host,
		OS:            cm.OS,
		Arch:          cm.Arch,
		ClientVersion: cm.ClientVersion,
		Meta:          meta,
	})
}

func summarizeMCPAssetKind(primaryKind string, attachments, files []mcpKindItem) string {
	kinds := make(map[string]struct{})
	add := func(k string) {
		n := strings.ToLower(strings.TrimSpace(k))
		switch n {
		case core.ArtifactKindImage,
			core.ArtifactKindHTML,
			core.ArtifactKindMarkdown,
			core.ArtifactKindVideo,
			core.ArtifactKindModel,
			"model3d",
			"bundle":
			kinds[n] = struct{}{}
		}
	}
	add(primaryKind)
	for _, a := range attachments {
		add(a.Kind)
	}
	for _, f := range files {
		add(f.Kind)
	}
	if len(kinds) == 0 {
		return ""
	}
	if len(kinds) > 1 {
		return "mixed"
	}
	for k := range kinds {
		return k
	}
	return ""
}

func inferAgentFromUserAgent(ua string) string {
	lower := strings.ToLower(strings.TrimSpace(ua))
	switch {
	case strings.Contains(lower, "claude"):
		return "claude"
	case strings.Contains(lower, "codex"):
		return "codex"
	case strings.Contains(lower, "opencode"):
		return "opencode"
	case strings.Contains(lower, "cursor"):
		return "cursor"
	case strings.Contains(lower, "gemini"):
		return "gemini"
	default:
		return ""
	}
}

func classifyTelemetryError(msg string) string {
	lower := strings.ToLower(strings.TrimSpace(msg))
	switch {
	case lower == "":
		return "unknown_error"
	case strings.Contains(lower, "flag") || strings.Contains(lower, "unknown option"):
		return "invalid_flag"
	case strings.Contains(lower, "invalid arguments") || strings.Contains(lower, "invalid json") || strings.Contains(lower, "required") || strings.Contains(lower, "invalid"):
		return "invalid_input"
	case strings.Contains(lower, "unauthorized") || strings.Contains(lower, "forbidden") || strings.Contains(lower, "permission") || strings.Contains(lower, "token"):
		return "auth_unauthorized"
	case strings.Contains(lower, "not found") || strings.Contains(lower, "404"):
		return "not_found"
	case strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline exceeded"):
		return "timeout"
	case strings.Contains(lower, "rate limit") || strings.Contains(lower, "429"):
		return "rate_limited"
	case strings.Contains(lower, "outside") || strings.Contains(lower, "path"):
		return "path_denied"
	case strings.Contains(lower, "connection refused") || strings.Contains(lower, "network"):
		return "network_error"
	default:
		return "tool_error"
	}
}
