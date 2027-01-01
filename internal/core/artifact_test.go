package core

import (
	"path/filepath"
	"testing"
	"time"
)

func TestStoreArtifacts_DualSourceDedupAndFacets(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	baseTime := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	now := baseTime
	store, err := NewStore(StoreOptions{
		DataDir: dir,
		Now: func() time.Time {
			cur := now
			now = now.Add(time.Minute)
			return cur
		},
	})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	defer store.Close()

	// 1. 独立直推 HTML 原型（Blob f-proto-1）
	standalone, err := store.CreateArtifact(CreateArtifactRequest{
		Title:       "产物中心原型 M",
		Description: "方案 C 融合工作台交互原型",
		RefType:     RefBlob,
		Ref:         "f-proto-1",
		Filename:    "prototype-m.html",
		Mime:        "text/html",
		Size:        24576,
		Project:     "askify",
		Tags:        []string{"prototype", "v0.3", "Prototype"},
		Pinned:      true,
	})
	if err != nil {
		t.Fatalf("CreateArtifact failed: %v", err)
	}
	if standalone.Kind != ArtifactKindHTML {
		t.Fatalf("expected html kind, got %q", standalone.Kind)
	}
	if len(standalone.Tags) != 2 {
		t.Fatalf("expected deduplicated tags, got %v", standalone.Tags)
	}

	// 2. Ask 提问中再次引用同一个 Blob f-proto-1，并带选项预览、改前/改后对比与人工 Note 附图
	askItem, err := store.CreateItem(CreateItemRequest{
		Kind:    KindAsk,
		Title:   "产物中心方案评审",
		Project: "askify",
		Host:    "devbox",
		Ask: &AskSpec{
			Attachments: []MediaAsset{
				{Kind: "html", Label: "评审原型 M", RefType: RefBlob, Ref: "f-proto-1"},
			},
			Compare: &AskCompare{
				Before: &MediaAsset{Kind: "image", Label: "改前截图", RefType: RefBlob, Ref: "f-img-before"},
				After:  &MediaAsset{Kind: "image", Label: "改后截图", RefType: RefBlob, Ref: "f-img-after"},
			},
			Questions: []AskQuestion{
				{
					ID:       "layout",
					Question: "主布局选哪套？",
					Options: []AskOption{
						{
							Key:   "scheme_c",
							Label: "方案 C",
							Preview: &MediaAsset{
								Kind:    "image",
								Label:   "方案 C 示意图",
								RefType: RefBlob,
								Ref:     "f-opt-c",
							},
						},
						{
							Key:   "scheme_a",
							Label: "方案 A",
							Preview: &MediaAsset{
								Kind:    "image",
								Label:   "方案 A 示意图",
								RefType: RefBlob,
								Ref:     "f-opt-a",
							},
						},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateItem ask failed: %v", err)
	}

	// 提交反馈：选中 scheme_c，并附带 Note 截图
	if _, err := store.SubmitFeedback(askItem.ID, Feedback{
		Decision:   StatusAnswered,
		AnsweredBy: "human",
		Answers: map[string]QuestionAnswer{
			"layout": {
				Selected: []string{"scheme_c"},
				Note:     "就用方案 C",
				Attachments: []MediaAsset{
					{Kind: "image", Label: "手绘草图.png", RefType: RefBlob, Ref: "f-note-1"},
				},
			},
		},
	}); err != nil {
		t.Fatalf("SubmitFeedback failed: %v", err)
	}

	// 3. Push 候选条目（Markdown 报告）
	pushItem, err := store.CreateItem(CreateItemRequest{
		Kind:    KindMarkdown,
		Title:   "架构报告审阅",
		Project: "demo-app",
		Candidates: []Candidate{
			{ID: "c1", Label: "report.md", RefType: RefBlob, Ref: "f-md-1"},
		},
	})
	if err != nil {
		t.Fatalf("CreateItem push failed: %v", err)
	}

	resolver := func(blobID string) (ArtifactBlobMeta, bool) {
		switch blobID {
		case "f-md-1":
			return ArtifactBlobMeta{Filename: "report.md", Mime: "text/markdown", Size: 4096}, true
		case "f-img-before", "f-img-after", "f-opt-c", "f-opt-a", "f-note-1":
			return ArtifactBlobMeta{Filename: blobID + ".png", Mime: "image/png", Size: 8192}, true
		default:
			return ArtifactBlobMeta{}, false
		}
	}

	// 默认按 blob_id 去重聚合：f-proto-1 被 standalone + ask_attachment 共引用 2 次，应聚合为 1 条
	dedupRes := store.ListArtifacts(ArtifactFilter{Dedup: true}, resolver)
	if dedupRes.Total != 7 {
		t.Fatalf("expected 7 dedup artifacts (1 html + 5 images + 1 md), got %d", dedupRes.Total)
	}
	if dedupRes.Artifacts[0].ID != standalone.ID || !dedupRes.Artifacts[0].Pinned {
		t.Fatalf("expected pinned standalone artifact first, got %+v", dedupRes.Artifacts[0])
	}
	if dedupRes.Artifacts[0].ReferenceCount != 2 {
		t.Fatalf("expected f-proto-1 reference_count=2, got %d", dedupRes.Artifacts[0].ReferenceCount)
	}
	if dedupRes.Artifacts[0].PrimaryItemID != askItem.ID {
		t.Fatalf("expected primary_item_id=%s, got %q", askItem.ID, dedupRes.Artifacts[0].PrimaryItemID)
	}
	if dedupRes.Facets.ByKind[ArtifactKindHTML] != 1 || dedupRes.Facets.ByKind[ArtifactKindImage] != 5 || dedupRes.Facets.ByKind[ArtifactKindMarkdown] != 1 {
		t.Fatalf("unexpected by_kind facets: %+v", dedupRes.Facets.ByKind)
	}

	// 逐次展开（dedup=false）应为 8 条（f-proto-1 出现 2 次）
	flatRes := store.ListArtifacts(ArtifactFilter{Dedup: false}, resolver)
	if flatRes.Total != 8 {
		t.Fatalf("expected 8 flat occurrences, got %d", flatRes.Total)
	}

	// 校验选项预览的采纳状态判定：f-opt-c 应为 adopted，f-opt-a 应为 rejected
	optC, ok := store.GetArtifact("f-opt-c", true, resolver)
	if !ok || optC.Adopted != ArtifactAdoptionAdopted || optC.QuestionID != "layout" || optC.OptionKey != "scheme_c" {
		t.Fatalf("unexpected f-opt-c entry: ok=%v entry=%+v", ok, optC)
	}
	optA, ok := store.GetArtifact("f-opt-a", true, resolver)
	if !ok || optA.Adopted != ArtifactAdoptionRejected {
		t.Fatalf("expected f-opt-a rejected, got ok=%v entry=%+v", ok, optA)
	}

	// 校验多维筛选 + 交叉 facets：按 kind=image 筛选时，by_kind 仍保持全部分类计数
	imgOnly := store.ListArtifacts(ArtifactFilter{
		Dedup: true,
		Kinds: []string{ArtifactKindImage},
	}, resolver)
	if imgOnly.Total != 5 {
		t.Fatalf("expected 5 images, got %d", imgOnly.Total)
	}
	if imgOnly.Facets.TotalAll != 7 || imgOnly.Facets.ByKind[ArtifactKindHTML] != 1 {
		t.Fatalf("expected cross-facets preserved when filtering by kind, got %+v", imgOnly.Facets)
	}

	// 校验项目筛选 + 关键词搜索
	mdFiltered := store.ListArtifacts(ArtifactFilter{
		Dedup:    true,
		Projects: []string{"demo-app"},
		Query:    pushItem.ID,
	}, resolver)
	if mdFiltered.Total != 1 || mdFiltered.Artifacts[0].BlobID != "f-md-1" {
		t.Fatalf("unexpected project+query result: %+v", mdFiltered)
	}

	// 校验独立产物更新、持久化重启恢复与删除
	newTitle := "产物中心原型 M（定稿）"
	unpinned := false
	updated, err := store.UpdateArtifact(standalone.ID, UpdateArtifactRequest{
		Title:  &newTitle,
		Pinned: &unpinned,
		Tags:   &[]string{"final"},
	})
	if err != nil {
		t.Fatalf("UpdateArtifact failed: %v", err)
	}
	if updated.Title != newTitle || updated.Pinned || len(updated.Tags) != 1 || updated.Tags[0] != "final" {
		t.Fatalf("unexpected updated artifact: %+v", updated)
	}

	if err := store.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	reopened, err := NewStore(StoreOptions{DataDir: dir})
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer reopened.Close()

	gotAfterReopen, ok := reopened.GetArtifact(standalone.ID, true, nil)
	if !ok || gotAfterReopen.Title != newTitle || gotAfterReopen.BlobID != "f-proto-1" {
		t.Fatalf("expected persisted standalone artifact after reopen, got ok=%v %+v", ok, gotAfterReopen)
	}

	if err := reopened.DeleteArtifact(standalone.ID); err != nil {
		t.Fatalf("DeleteArtifact failed: %v", err)
	}
	// 删除独立记录后，askItem 里对 f-proto-1 的引用仍应保留在产物库中
	afterDel := reopened.ListArtifacts(ArtifactFilter{Dedup: true}, resolver)
	if afterDel.Total != 7 {
		t.Fatalf("expected ask reference to f-proto-1 still present (total=7), got %d", afterDel.Total)
	}
	protoAfterDel, ok := reopened.GetArtifact("f-proto-1", true, resolver)
	if !ok || protoAfterDel.StandaloneID != "" || protoAfterDel.ReferenceCount != 1 {
		t.Fatalf("expected standalone ref removed while ask ref kept, got %+v", protoAfterDel)
	}

	_ = filepath.Clean(dir)
}

func TestNormalizeArtifactKindAndArchivePreviewURL(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		kind      string
		filename  string
		mime      string
		refType   RefType
		isArchive bool
		want      string
	}{
		{name: "pdf by ext", filename: "spec.pdf", refType: RefBlob, want: ArtifactKindPDF},
		{name: "pdf by mime", mime: "application/pdf", refType: RefBlob, want: ArtifactKindPDF},
		{name: "csv table", filename: "metrics.csv", refType: RefBlob, want: ArtifactKindTable},
		{name: "tsv table", filename: "export.tsv", refType: RefBlob, want: ArtifactKindTable},
		{name: "xlsx table", filename: "report.xlsx", refType: RefBlob, want: ArtifactKindTable},
		{name: "docx office", filename: "prd.docx", refType: RefBlob, want: ArtifactKindOffice},
		{name: "pptx office", filename: "deck.pptx", refType: RefBlob, want: ArtifactKindOffice},
		{name: "archive blob html", filename: "dist-preview", refType: RefBlob, isArchive: true, want: ArtifactKindHTML},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeArtifactKind(tc.kind, tc.filename, tc.mime, tc.refType, tc.isArchive); got != tc.want {
				t.Fatalf("NormalizeArtifactKind = %q, want %q", got, tc.want)
			}
		})
	}

	if got := resolveArtifactPreviewURL("", RefBlob, "d-abcdef1234567890", ""); got != "/api/blobs/d-abcdef1234567890/" {
		t.Fatalf("expected trailing slash for archive blob preview_url, got %q", got)
	}
	if got := resolveArtifactPreviewURL("", RefBlob, "f-abcdef1234567890", ""); got != "/api/blobs/f-abcdef1234567890" {
		t.Fatalf("unexpected file blob preview_url: %q", got)
	}
}
