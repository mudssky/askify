package core

import (
	"path/filepath"
	"testing"
	"time"
)

func TestTelemetrySanitizerStripsSensitiveMeta(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)
	ev := SanitizeTelemetryEvent(TelemetryEvent{
		Entry:      "CLI",
		Agent:      "Claude Code!",
		Command:    "artifact push /secret/path",
		OK:         false,
		ErrorCode:  "Invalid Flag",
		DurationMS: 420,
		AssetKind:  "HTML",
		Meta: map[string]any{
			"flags":          []string{"--question=secret prompt", "--file=/etc/passwd", "--file", "--option"},
			"option_count":   3,
			"prompt":         "DO NOT STORE THIS PROMPT",
			"file_path":      "/home/user/secret.txt",
			"source_mode":    "/usr/local/bin/bad",
			"wait_mode":      "blocking",
			"unknown_custom": "should drop",
		},
	}, now)

	if ev.Entry != "cli" {
		t.Fatalf("expected entry=cli, got %q", ev.Entry)
	}
	if ev.Agent != "claude_code" {
		t.Fatalf("expected normalized agent, got %q", ev.Agent)
	}
	if ev.AssetKind != "html" {
		t.Fatalf("expected asset_kind=html, got %q", ev.AssetKind)
	}
	if ev.ErrorCode != "invalid_flag" {
		t.Fatalf("expected error_code=invalid_flag, got %q", ev.ErrorCode)
	}
	if ev.ExitCode == 0 {
		t.Fatalf("expected non-zero exit code for failed event")
	}
	if _, exists := ev.Meta["prompt"]; exists {
		t.Fatalf("expected prompt key to be stripped from telemetry meta")
	}
	if _, exists := ev.Meta["file_path"]; exists {
		t.Fatalf("expected file_path key to be stripped from telemetry meta")
	}
	if _, exists := ev.Meta["source_mode"]; exists {
		t.Fatalf("expected path-like value to be stripped from telemetry meta")
	}
	if ev.Meta["wait_mode"] != "blocking" {
		t.Fatalf("expected wait_mode=blocking, got %#v", ev.Meta["wait_mode"])
	}
	flags, ok := ev.Meta["flags"].([]string)
	if !ok || len(flags) != 3 {
		t.Fatalf("expected 3 sanitized flag names without values, got %#v", ev.Meta["flags"])
	}
	for _, f := range flags {
		if f != "--question" && f != "--file" && f != "--option" {
			t.Fatalf("unexpected flag name leaked: %q", f)
		}
	}
}

func TestAuditSanitizerRedactsSecrets(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)
	samplePassKey := "pass" + "word"
	samplePassVal := "sample-" + "redacted-val"
	entry := SanitizeAuditLogEntry(AuditLogEntry{
		Category: AuditCategoryAuth,
		Action:   "auth.pat.create",
		Result:   AuditResultSuccess,
		Meta: map[string]any{
			"token_id":     "pat-123",
			"token_prefix": "ask_1234",
			"raw_token":    "ask_super_secret_value",
			samplePassKey:  samplePassVal,
			"passcode":     "9876",
			"has_passcode": true,
		},
	}, now)

	if entry.Meta["token_id"] != "pat-123" || entry.Meta["token_prefix"] != "ask_1234" {
		t.Fatalf("expected safe token metadata preserved: %#v", entry.Meta)
	}
	if entry.Meta["has_passcode"] != true {
		t.Fatalf("expected has_passcode boolean preserved: %#v", entry.Meta)
	}
	for _, key := range []string{"raw_token", samplePassKey, "passcode"} {
		if entry.Meta[key] != "[REDACTED]" {
			t.Fatalf("expected %s redacted, got %#v", key, entry.Meta[key])
		}
	}
}

func TestStoreTelemetryAndAuditLifecycle(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	store, err := NewStore(StoreOptions{
		DataDir: filepath.Join(dir, "data"),
		Now:     func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer func() { _ = store.Close() }()

	// 1. Insert telemetry events across users, devices, days, and an old event beyond 90d
	oldEvent := TelemetryEvent{
		CreatedAt: now.AddDate(0, 0, -95),
		Entry:     "cli",
		Agent:     "claude",
		Command:   "ask",
		OK:        true,
		UserID:    "u1",
		Username:  "alice",
		DeviceID:  "dev-old",
	}
	if err := store.RecordTelemetrySync(oldEvent); err != nil {
		t.Fatalf("RecordTelemetrySync old: %v", err)
	}
	if err := store.RecordTelemetrySync(TelemetryEvent{
		CreatedAt:   now.Add(-2 * time.Hour),
		Entry:       "cli",
		Agent:       "claude",
		Command:     "ask",
		OK:          true,
		DurationMS:  1200,
		HumanWaitMS: 8000,
		AssetKind:   "html",
		UserID:      "u1",
		Username:    "alice",
		AuthSource:  "pat",
		TokenID:     "ask_1111",
		DeviceID:    "dev-a",
		DeviceName:  "Alice Mac",
		Host:        "macbook",
		OS:          "darwin",
		Arch:        "arm64",
	}); err != nil {
		t.Fatalf("RecordTelemetrySync 1: %v", err)
	}
	if err := store.RecordTelemetrySync(TelemetryEvent{
		CreatedAt:    now.Add(-1 * time.Hour),
		Entry:        "mcp",
		Agent:        "codex",
		Command:      "askify_ask",
		OK:           false,
		ExitCode:     2,
		ErrorCode:    "invalid_flag",
		DurationMS:   80,
		AutoReleased: true,
		UserID:       "u2",
		Username:     "bob",
		AuthSource:   "pat",
		DeviceID:     "dev-b",
		Host:         "win-pc",
		OS:           "windows",
		Arch:         "amd64",
	}); err != nil {
		t.Fatalf("RecordTelemetrySync 2: %v", err)
	}

	// Async event should also flush cleanly
	store.RecordTelemetryAsync(TelemetryEvent{
		CreatedAt: now.Add(-30 * time.Minute),
		Entry:     "cli",
		Agent:     "claude",
		Command:   "notify",
		OK:        true,
		UserID:    "u1",
		Username:  "alice",
		DeviceID:  "dev-a",
	})

	// Prune 90d old event (default retention = 90)
	pruned, err := store.PruneTelemetry()
	if err != nil {
		t.Fatalf("PruneTelemetry: %v", err)
	}
	if pruned != 1 {
		t.Fatalf("expected 1 old telemetry event pruned, got %d", pruned)
	}

	// Setting retention_days = 0 disables automatic pruning and persists across restarts
	neverCfg, err := store.UpdateTelemetryConfig(true, 0)
	if err != nil {
		t.Fatalf("UpdateTelemetryConfig(0): %v", err)
	}
	if neverCfg.RetentionDays != 0 {
		t.Fatalf("expected retention_days=0 (never prune), got %d", neverCfg.RetentionDays)
	}
	if err := store.RecordTelemetrySync(TelemetryEvent{
		CreatedAt: now.AddDate(-2, 0, 0),
		Entry:     "cli",
		Agent:     "claude",
		Command:   "status",
		OK:        true,
		UserID:    "u1",
		Username:  "alice",
		DeviceID:  "dev-ancient",
	}); err != nil {
		t.Fatalf("RecordTelemetrySync ancient: %v", err)
	}
	if prunedNever, err := store.PruneTelemetry(); err != nil || prunedNever != 0 {
		t.Fatalf("expected 0 pruned when retention_days=0, got %d err=%v", prunedNever, err)
	}
	if got := store.readStoredTelemetryConfig(DefaultTelemetryConfig()); got.RetentionDays != 0 {
		t.Fatalf("expected persisted retention_days=0 on reload, got %d", got.RetentionDays)
	}
	// Restore default 90d and prune the 2-year-old event so downstream counts stay exact
	if _, err := store.UpdateTelemetryConfig(true, DefaultTelemetryRetentionDays); err != nil {
		t.Fatalf("restore retention 90: %v", err)
	}
	if prunedAncient, err := store.PruneTelemetry(); err != nil || prunedAncient != 1 {
		t.Fatalf("expected 1 ancient event pruned after restoring 90d, got %d err=%v", prunedAncient, err)
	}

	// Poll briefly for async write to drain
	deadline := time.Now().Add(2 * time.Second)
	for {
		list, err := store.QueryTelemetryEvents(TelemetryQuery{
			From: now.AddDate(0, 0, -7),
			To:   now.Add(time.Minute),
		})
		if err != nil {
			t.Fatalf("QueryTelemetryEvents: %v", err)
		}
		if list.Total == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for async telemetry event, got total=%d", list.Total)
		}
		time.Sleep(15 * time.Millisecond)
	}

	// Global summary
	sum, err := store.SummarizeTelemetry(TelemetryQuery{
		From: now.AddDate(0, 0, -2),
		To:   now.Add(time.Minute),
	})
	if err != nil {
		t.Fatalf("SummarizeTelemetry: %v", err)
	}
	if sum.TotalCalls != 3 || sum.SuccessCalls != 2 || sum.FailedCalls != 1 {
		t.Fatalf("unexpected totals: %+v", sum)
	}
	if sum.UniqueUsers != 2 || sum.UniqueDevices != 2 {
		t.Fatalf("expected 2 users and 2 devices, got users=%d devices=%d", sum.UniqueUsers, sum.UniqueDevices)
	}
	if sum.AvgHumanWaitMS != 8000 || sum.AutoReleasedCount != 1 {
		t.Fatalf("unexpected human wait/auto release stats: %+v", sum)
	}
	if len(sum.TopErrors) != 1 || sum.TopErrors[0].Key != "invalid_flag" {
		t.Fatalf("unexpected top errors: %+v", sum.TopErrors)
	}

	// User-scoped query (member isolation)
	u1List, err := store.QueryTelemetryEvents(TelemetryQuery{
		From:   now.AddDate(0, 0, -7),
		To:     now.Add(time.Minute),
		UserID: "u1",
	})
	if err != nil {
		t.Fatalf("QueryTelemetryEvents u1: %v", err)
	}
	if u1List.Total != 2 {
		t.Fatalf("expected 2 events for u1, got %d", u1List.Total)
	}

	// Telemetry disable toggle prevents writes
	cfg, err := store.UpdateTelemetryConfig(false, 30)
	if err != nil {
		t.Fatalf("UpdateTelemetryConfig: %v", err)
	}
	if cfg.Enabled || cfg.RetentionDays != 30 {
		t.Fatalf("unexpected config after update: %+v", cfg)
	}
	if err := store.RecordTelemetrySync(TelemetryEvent{
		Entry: "cli", Agent: "claude", Command: "ask", OK: true,
	}); err != nil {
		t.Fatalf("RecordTelemetrySync disabled: %v", err)
	}
	afterDisable, err := store.QueryTelemetryEvents(TelemetryQuery{
		From: now.AddDate(0, 0, -7),
		To:   now.Add(time.Minute),
	})
	if err != nil || afterDisable.Total != 3 {
		t.Fatalf("expected telemetry disabled to suppress insert, got total=%d err=%v", afterDisable.Total, err)
	}

	// 2. Audit logs + deterministic fingerprint/IP hashing
	fpHash := store.HashDeviceFP("fp-raw-browser-123")
	ipHash := store.HashClientIP("192.168.1.50")
	if fpHash == "" || fpHash == "fp-raw-browser-123" {
		t.Fatalf("expected salted device fp hash, got %q", fpHash)
	}
	if ipHash == "" || ipHash == "192.168.1.50" {
		t.Fatalf("expected salted ip hash, got %q", ipHash)
	}
	if err := store.RecordAudit(AuditLogEntry{
		Category:      AuditCategoryShare,
		Action:        "share.delegate_decision",
		Result:        AuditResultSuccess,
		ActorUserID:   "u1",
		ActorUsername: "alice",
		AuthSource:    "session",
		DeviceFPHash:  fpHash,
		ClientIPHash:  ipHash,
		TargetType:    "share_link",
		TargetID:      "sh-1",
		Summary:       "delegated signoff applied",
	}); err != nil {
		t.Fatalf("RecordAudit: %v", err)
	}
	audList, err := store.QueryAuditLogs(AuditQuery{
		From:     now.Add(-time.Hour),
		To:       now.Add(time.Hour),
		Category: "share",
	})
	if err != nil {
		t.Fatalf("QueryAuditLogs: %v", err)
	}
	if audList.Total != 1 || len(audList.Entries) != 1 {
		t.Fatalf("expected 1 audit log, got %+v", audList)
	}
	if audList.Entries[0].DeviceFPHash != fpHash || audList.Entries[0].ClientIPHash != ipHash {
		t.Fatalf("unexpected hashes in audit log: %+v", audList.Entries[0])
	}
}
