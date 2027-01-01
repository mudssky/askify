package workspace

import (
	"fmt"
	"testing"
	"time"
)

func TestComputeTelemetryReportExtractsFeedbackAndRespectsNoActiveSpecs(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

	events := []TelemetryEvent{
		{
			WorkspaceID:   "ws-a",
			WorkspaceName: "alpha",
			EventID:       "ev-fb-1",
			Timestamp:     "2026-12-25T08:00:00.000Z",
			Action:        "feedback",
			Subaction:     "add",
			DurationMs:    12.5,
			OK:            true,
			Host:          "claude",
			TaskID:        "12-25-demo",
			Payload: map[string]any{
				"category":   "cli",
				"severity":   "high",
				"summary":    "archive 提示缺少未勾选项行号",
				"cmd":        "archive",
				"suggestion": "聚合打印全部未勾选项行号",
			},
		},
		{
			WorkspaceID:   "ws-b",
			WorkspaceName: "beta",
			EventID:       "ev-fb-2",
			Timestamp:     "2026-12-25T10:30:00.000Z",
			Action:        "feedback",
			Subaction:     "add",
			DurationMs:    9.2,
			OK:            true,
			Host:          "codex",
			Payload: map[string]any{
				"category": "doc",
				"summary":  "finish 文档示例参数顺序容易看错",
			},
		},
		{
			// 失败的 feedback add 或缺少 summary 的记录不应进入 Feedbacks
			WorkspaceID: "ws-a",
			EventID:     "ev-fb-fail",
			Timestamp:   "2026-12-25T10:31:00.000Z",
			Action:      "feedback",
			Subaction:   "add",
			OK:          false,
			ErrorCode:   "invalid_args",
			Payload: map[string]any{
				"category": "bug",
				"severity": "high",
				"summary":  "不应被采集的失败记录",
			},
		},
		{
			WorkspaceID: "ws-a",
			EventID:     "ev-fb-empty",
			Timestamp:   "2026-12-25T10:32:00.000Z",
			Action:      "feedback",
			Subaction:   "add",
			OK:          true,
			Payload: map[string]any{
				"category": "idea",
				"summary":  "   ",
			},
		},
		{
			// v0.7.0 no_active_specs=true 时即使 zero_hit=true 也不应计入 ZeroHitCount
			WorkspaceID: "ws-a",
			EventID:     "ev-spec-no-active",
			Timestamp:   "2026-12-25T09:00:00.000Z",
			Action:      "spec",
			Subaction:   "match",
			OK:          true,
			Payload: map[string]any{
				"zero_hit":        true,
				"no_active_specs": true,
				"candidate_dirs":  []any{"apps/web"},
			},
		},
		{
			WorkspaceID: "ws-a",
			EventID:     "ev-spec-real-zero",
			Timestamp:   "2026-12-25T09:05:00.000Z",
			Action:      "spec",
			Subaction:   "match",
			OK:          true,
			Payload: map[string]any{
				"zero_hit":        true,
				"no_active_specs": false,
				"candidate_dirs":  []any{"internal/core"},
			},
		},
	}

	report := computeTelemetryReport(events, 30, now)
	if report.FeedbackCount != 2 {
		t.Fatalf("FeedbackCount = %d, want 2", report.FeedbackCount)
	}
	if len(report.Feedbacks) != 2 {
		t.Fatalf("len(Feedbacks) = %d, want 2", len(report.Feedbacks))
	}
	// 应按时间倒序排列：ev-fb-2 在前，ev-fb-1 在后
	if report.Feedbacks[0].EventID != "ev-fb-2" || report.Feedbacks[0].Severity != "medium" {
		t.Fatalf("unexpected first feedback: %+v", report.Feedbacks[0])
	}
	if report.Feedbacks[1].EventID != "ev-fb-1" ||
		report.Feedbacks[1].Category != "cli" ||
		report.Feedbacks[1].Severity != "high" ||
		report.Feedbacks[1].Cmd != "archive" ||
		report.Feedbacks[1].Suggestion != "聚合打印全部未勾选项行号" ||
		report.Feedbacks[1].TaskID != "12-25-demo" {
		t.Fatalf("unexpected second feedback: %+v", report.Feedbacks[1])
	}
	if report.ZeroHitCount != 1 {
		t.Fatalf("ZeroHitCount = %d, want 1 (no_active_specs must be excluded)", report.ZeroHitCount)
	}
	if len(report.ZeroHitDirs) != 1 || report.ZeroHitDirs[0].Name != "internal/core" {
		t.Fatalf("ZeroHitDirs = %+v, want [internal/core]", report.ZeroHitDirs)
	}

	// 验证关键词搜索能命中反馈正文与建议
	matched := filterTelemetryEvents(events, EventFilter{Days: 30, Query: "未勾选项行号"}, now)
	if len(matched) != 1 || matched[0].EventID != "ev-fb-1" {
		t.Fatalf("filterTelemetryEvents by feedback summary = %+v, want [ev-fb-1]", matched)
	}
	matchedAction := filterTelemetryEvents(events, EventFilter{Days: 30, Action: "feedback add"}, now)
	if len(matchedAction) != 4 {
		t.Fatalf("filterTelemetryEvents by action 'feedback add' = %d, want 4", len(matchedAction))
	}
}

func TestComputeTelemetryReportCapsFeedbackListAtLimit(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	total := maxReportFeedbacks + 5
	events := make([]TelemetryEvent, 0, total)
	for i := range total {
		ts := now.Add(-time.Duration(total-i) * time.Minute).Format(time.RFC3339)
		events = append(events, TelemetryEvent{
			EventID:   fmt.Sprintf("ev-%03d", i),
			Timestamp: ts,
			Action:    "feedback",
			Subaction: "add",
			OK:        true,
			Payload: map[string]any{
				"category": "workflow",
				"severity": "low",
				"summary":  fmt.Sprintf("feedback #%d", i),
			},
		})
	}

	report := computeTelemetryReport(events, 7, now)
	if report.FeedbackCount != total {
		t.Fatalf("FeedbackCount = %d, want %d", report.FeedbackCount, total)
	}
	if len(report.Feedbacks) != maxReportFeedbacks {
		t.Fatalf("len(Feedbacks) = %d, want %d", len(report.Feedbacks), maxReportFeedbacks)
	}
	wantFirst := fmt.Sprintf("ev-%03d", total-1)
	if report.Feedbacks[0].EventID != wantFirst {
		t.Fatalf("latest feedback = %s, want %s", report.Feedbacks[0].EventID, wantFirst)
	}
}

func TestStorePersistsAndSurfacesTelemetryFeedbackInOverview(t *testing.T) {
	t.Parallel()
	st, err := NewStore(":memory:")
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	_, err = st.ApplySync(SyncPayload{
		Workspace: SyncWorkspaceMeta{
			ID:          "ws-homeboard",
			Name:        "homeboard",
			Kind:        FrameworkFernFlow,
			DataDirName: ".fernflow",
			SourceMode:  "local",
		},
		UpsertEvents: []TelemetryEvent{
			{
				EventID:    "fb-store-1",
				Timestamp:  "2026-12-25T11:00:00.000Z",
				Action:     "feedback",
				Subaction:  "add",
				DurationMs: 18.4,
				OK:         true,
				Host:       "claude",
				TaskID:     "12-25-homeboard-p1",
				Payload: map[string]any{
					"category":   "workflow",
					"severity":   "medium",
					"summary":    "多仓下希望反馈入口在 Askify 一眼可见",
					"cmd":        "update",
					"suggestion": "在调用统计页直接展示最新反馈列表",
				},
			},
		},
	}, now)
	if err != nil {
		t.Fatalf("ApplySync failed: %v", err)
	}

	ov, err := st.Overview(AllWorkspacesID, 30, now)
	if err != nil {
		t.Fatalf("Overview failed: %v", err)
	}
	if ov.Telemetry.FeedbackCount != 1 || len(ov.Telemetry.Feedbacks) != 1 {
		t.Fatalf("expected 1 feedback in aggregated overview, got count=%d items=%+v",
			ov.Telemetry.FeedbackCount, ov.Telemetry.Feedbacks)
	}
	fb := ov.Telemetry.Feedbacks[0]
	if fb.WorkspaceID != "ws-homeboard" || fb.WorkspaceName != "homeboard" ||
		fb.Summary != "多仓下希望反馈入口在 Askify 一眼可见" ||
		fb.Suggestion != "在调用统计页直接展示最新反馈列表" {
		t.Fatalf("unexpected persisted feedback item: %+v", fb)
	}

	listed, total, err := st.ListEvents(AllWorkspacesID, EventFilter{Days: 30, Query: "一眼可见"}, now)
	if err != nil {
		t.Fatalf("ListEvents failed: %v", err)
	}
	if total != 1 || len(listed) != 1 || listed[0].EventID != "fb-store-1" {
		t.Fatalf("ListEvents query by feedback summary = total=%d items=%+v", total, listed)
	}
}

func TestComputeTelemetryReportFoldsFeedbackResolveAndPrioritizesOpen(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

	// 故意按乱序（倒序）放入事件，验证 foldFeedbackResolutions 按时间升序折叠
	events := []TelemetryEvent{
		// 对 fb-reopen 先 resolved 再重开为 open（更新时间戳在后）
		{
			EventID:   "ev-res-reopen-2",
			Timestamp: "2026-12-26T11:00:00.000Z",
			Action:    "feedback",
			Subaction: "resolve",
			OK:        true,
			Payload: map[string]any{
				"target_event_id": "fb-reopen",
				"status":          "open",
			},
		},
		{
			EventID:   "ev-res-reopen-1",
			Timestamp: "2026-12-26T09:00:00.000Z",
			Action:    "feedback",
			Subaction: "resolve",
			OK:        true,
			Payload: map[string]any{
				"target_event_id": "fb-reopen",
				"status":          "resolved",
				"note":            "误关，稍后重开",
			},
		},
		// 对最新的 fb-newest 标记为 resolved
		{
			EventID:   "ev-res-newest",
			Timestamp: "2026-12-26T10:30:00.000Z",
			Action:    "feedback",
			Subaction: "resolve",
			OK:        true,
			Payload: map[string]any{
				"target_event_id": "fb-newest",
				"status":          "resolved",
				"note":            "已在 v0.7.1 修复 trellis_guard",
			},
		},
		// 对 fb-wontfix 标记为 wontfix
		{
			EventID:   "ev-res-wontfix",
			Timestamp: "2026-12-26T10:00:00.000Z",
			Action:    "feedback",
			Subaction: "resolve",
			OK:        true,
			Payload: map[string]any{
				"target_event_id": "fb-wontfix",
				"status":          "wontfix",
				"note":            "按设计保持原样",
			},
		},
		// 失败的 resolve 事件必须被忽略
		{
			EventID:   "ev-res-failed",
			Timestamp: "2026-12-26T11:30:00.000Z",
			Action:    "feedback",
			Subaction: "resolve",
			OK:        false,
			Payload: map[string]any{
				"target_event_id": "fb-oldest-open",
				"status":          "resolved",
				"note":            "不应生效",
			},
		},
		// 三条 feedback add
		{
			EventID:   "fb-newest",
			Timestamp: "2026-12-26T08:00:00.000Z",
			Action:    "feedback",
			Subaction: "add",
			OK:        true,
			Payload:   map[string]any{"category": "cli", "severity": "high", "summary": "最新但已解决"},
		},
		{
			EventID:   "fb-wontfix",
			Timestamp: "2026-12-26T07:00:00.000Z",
			Action:    "feedback",
			Subaction: "add",
			OK:        true,
			Payload:   map[string]any{"category": "idea", "severity": "low", "summary": "已忽略建议"},
		},
		{
			EventID:   "fb-reopen",
			Timestamp: "2026-12-26T06:00:00.000Z",
			Action:    "feedback",
			Subaction: "add",
			OK:        true,
			Payload:   map[string]any{"category": "bug", "severity": "medium", "summary": "重开后的待处理"},
		},
		{
			EventID:   "fb-oldest-open",
			Timestamp: "2026-12-25T05:00:00.000Z",
			Action:    "feedback",
			Subaction: "add",
			OK:        true,
			Payload:   map[string]any{"category": "doc", "severity": "low", "summary": "最早但未处理"},
		},
	}

	report := computeTelemetryReport(events, 30, now)
	if report.FeedbackCount != 4 || report.FeedbackOpenCount != 2 {
		t.Fatalf("counts = (total=%d, open=%d), want (4, 2)", report.FeedbackCount, report.FeedbackOpenCount)
	}
	wantOrder := []string{"fb-reopen", "fb-oldest-open", "fb-newest", "fb-wontfix"}
	for i, wantID := range wantOrder {
		if report.Feedbacks[i].EventID != wantID {
			t.Fatalf("Feedbacks[%d].EventID = %q, want %q (all=%+v)", i, report.Feedbacks[i].EventID, wantID, report.Feedbacks)
		}
	}
	// 重开项应清空 ResolvedAt 与 ResolutionNote
	if report.Feedbacks[0].Status != FeedbackStatusOpen || report.Feedbacks[0].ResolvedAt != "" || report.Feedbacks[0].ResolutionNote != "" {
		t.Fatalf("reopened feedback not reset: %+v", report.Feedbacks[0])
	}
	if report.Feedbacks[1].Status != FeedbackStatusOpen {
		t.Fatalf("oldest open feedback status = %q, want open", report.Feedbacks[1].Status)
	}
	if report.Feedbacks[2].Status != FeedbackStatusResolved ||
		report.Feedbacks[2].ResolvedAt != "2026-12-26T10:30:00.000Z" ||
		report.Feedbacks[2].ResolutionNote != "已在 v0.7.1 修复 trellis_guard" {
		t.Fatalf("resolved feedback mismatch: %+v", report.Feedbacks[2])
	}
	if report.Feedbacks[3].Status != FeedbackStatusWontfix || report.Feedbacks[3].ResolutionNote != "按设计保持原样" {
		t.Fatalf("wontfix feedback mismatch: %+v", report.Feedbacks[3])
	}

	// 验证关键词检索可命中 resolve 备注
	matched := filterTelemetryEvents(events, EventFilter{Days: 30, Query: "修复 trellis_guard"}, now)
	if len(matched) != 1 || matched[0].EventID != "ev-res-newest" {
		t.Fatalf("filterTelemetryEvents by resolve note = %+v, want [ev-res-newest]", matched)
	}

	// 验证超过 50 条已处理反馈时，最早的未处理反馈不会被截断挤出前 50 条
	many := make([]TelemetryEvent, 0, (maxReportFeedbacks+5)*2+1)
	many = append(many, TelemetryEvent{
		EventID:   "fb-old-still-open",
		Timestamp: now.Add(-48 * time.Hour).Format(time.RFC3339),
		Action:    "feedback",
		Subaction: "add",
		OK:        true,
		Payload:   map[string]any{"category": "bug", "severity": "high", "summary": "老的未处理反馈"},
	})
	for i := range maxReportFeedbacks + 5 {
		fid := fmt.Sprintf("fb-done-%03d", i)
		addTS := now.Add(-time.Duration(maxReportFeedbacks+5-i) * time.Minute).Format(time.RFC3339)
		resTS := now.Add(-time.Duration(maxReportFeedbacks+5-i)*time.Minute + 10*time.Second).Format(time.RFC3339)
		many = append(many,
			TelemetryEvent{
				EventID:   fid,
				Timestamp: addTS,
				Action:    "feedback",
				Subaction: "add",
				OK:        true,
				Payload:   map[string]any{"category": "cli", "severity": "low", "summary": "已处理项"},
			},
			TelemetryEvent{
				EventID:   "res-" + fid,
				Timestamp: resTS,
				Action:    "feedback",
				Subaction: "resolve",
				OK:        true,
				Payload:   map[string]any{"target_event_id": fid, "status": "resolved"},
			},
		)
	}
	capped := computeTelemetryReport(many, 7, now)
	if capped.FeedbackOpenCount != 1 || len(capped.Feedbacks) != maxReportFeedbacks {
		t.Fatalf("capped counts = (open=%d, len=%d), want (1, %d)", capped.FeedbackOpenCount, len(capped.Feedbacks), maxReportFeedbacks)
	}
	if capped.Feedbacks[0].EventID != "fb-old-still-open" {
		t.Fatalf("expected old open feedback at index 0, got %s", capped.Feedbacks[0].EventID)
	}
}
