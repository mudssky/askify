package core

import (
	"testing"
)

func TestImageAnnotationsNormalizeAndPersist(t *testing.T) {
	t.Parallel()
	raw := []ImageAnnotation{
		{
			ID:       "a1",
			AssetRef: "img-a.png",
			Rect:     AnnotationRect{X: -0.2, Y: 0.1, W: 0.5, H: 0.4},
			Comment:  "  按钮偏淡  ",
		},
		{
			ID:       "a2",
			AssetRef: "img-b.png",
			Rect:     AnnotationRect{X: 0.8, Y: 0.8, W: 0.5, H: 0.5},
			PixelRect: &AnnotationPixelRect{
				X: 768, Y: 448, W: 192, H: 112, ImageWidth: 960, ImageHeight: 560,
			},
			Comment: "边距收紧",
		},
		{
			ID:       "a3",
			AssetRef: "img-a.png",
			Rect:     AnnotationRect{X: 0.2, Y: 0.2, W: 0.3, H: 0.2},
			Comment:  "二号标注",
		},
	}

	norm := NormalizeImageAnnotations(raw)
	if len(norm) != 3 {
		t.Fatalf("expected 3 normalized annotations, got %d", len(norm))
	}
	// 每张图独立从 1 开始编号
	if norm[0].Index != 1 || norm[1].Index != 1 || norm[2].Index != 2 {
		t.Fatalf("unexpected per-asset indices: %d, %d, %d", norm[0].Index, norm[1].Index, norm[2].Index)
	}
	if norm[0].Rect.X != 0 || norm[1].Rect.W != 0.2 || norm[0].Comment != "按钮偏淡" {
		t.Fatalf("unexpected clamping/trimming: %+v %+v", norm[0], norm[1])
	}

	// 验证落盘与多题聚合
	st, err := NewStore(StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	item, err := st.CreateItem(CreateItemRequest{
		Kind:  KindAsk,
		Title: "截图验收",
		Ask:   &AskSpec{Options: []AskOption{{Key: "tweak", Label: "打回微调"}}},
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}

	decided, err := st.SubmitFeedback(item.ID, Feedback{
		Decision: StatusAnswered,
		Answers: map[string]QuestionAnswer{
			"q1": {
				Selected:    []string{"tweak"},
				Annotations: raw,
			},
		},
	})
	if err != nil {
		t.Fatalf("SubmitFeedback: %v", err)
	}
	if decided.Feedback == nil || len(decided.Feedback.Annotations) != 3 {
		t.Fatalf("expected 3 aggregated feedback annotations, got %+v", decided.Feedback)
	}
}
