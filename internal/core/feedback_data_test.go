package core

import "testing"

func TestSubmitFeedbackDataRedactionAndPersistence(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	store, err := NewStore(StoreOptions{DataDir: dir})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}

	item, err := store.CreateItem(CreateItemRequest{
		Kind:  KindPrototype,
		Title: "动效实时调参台",
		Candidates: []Candidate{
			{ID: "c1", Label: "tuner.html", RefType: RefInline, Ref: "<html></html>"},
		},
	})
	if err != nil {
		t.Fatalf("CreateItem failed: %v", err)
	}

	inputData := map[string]any{
		"radius_px": 12.0,
		"blur_px":   8.0,
		"selected":  []any{"a", "b"},
		"api_key":   "placeholder",
		"nested": map[string]any{
			"dbPassword": "placeholder",
			"safeLabel":  "prod-read-replica",
			"emptyToken": "",
		},
	}

	updated, err := store.SubmitFeedback(item.ID, Feedback{
		Decision: StatusApproved,
		Comment:  "确认圆角 12px、模糊 8px",
		Data:     inputData,
	})
	if err != nil {
		t.Fatalf("SubmitFeedback failed: %v", err)
	}

	// 验证外部修改 inputData 不会污染内存态
	inputData["radius_px"] = 999.0
	if got := updated.Feedback.Data["radius_px"]; got != 12.0 {
		t.Fatalf("expected radius_px=12, got %v", got)
	}
	if got := updated.Feedback.Data["api_key"]; got != "***" {
		t.Fatalf("expected api_key redacted to ***, got %v", got)
	}
	nested, ok := updated.Feedback.Data["nested"].(map[string]any)
	if !ok {
		t.Fatalf("expected nested map, got %T", updated.Feedback.Data["nested"])
	}
	if nested["dbPassword"] != "***" || nested["safeLabel"] != "prod-read-replica" || nested["emptyToken"] != "" {
		t.Fatalf("unexpected nested redaction result: %+v", nested)
	}
	_ = store.Close()

	// 重载 SQLite 验证持久化完整保留脱敏后的 Feedback.Data
	reloaded, err := NewStore(StoreOptions{DataDir: dir})
	if err != nil {
		t.Fatalf("reload NewStore failed: %v", err)
	}
	defer func() { _ = reloaded.Close() }()

	gotItem, ok := reloaded.GetItem(item.ID)
	if !ok || gotItem.Feedback == nil || gotItem.Feedback.Data == nil {
		t.Fatalf("expected reloaded item with feedback.data, got %+v", gotItem)
	}
	if gotItem.Feedback.Data["api_key"] != "***" || gotItem.Feedback.Data["radius_px"] != 12.0 {
		t.Fatalf("reloaded feedback.data mismatch: %+v", gotItem.Feedback.Data)
	}
}
