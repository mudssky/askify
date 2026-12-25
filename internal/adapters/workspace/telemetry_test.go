package workspace

import (
	"fmt"
	"testing"
	"time"
)

func TestComputeTelemetryReportExtractsFeedbackAndRespectsNoActiveSpecs(t *testing.T) {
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
