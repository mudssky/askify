package core

import (
	"testing"
)

func TestParseTaskRefStringAndMatching(t *testing.T) {
	t.Parallel()
	b := ParseTaskRefString("tsk-20261221-002", false)
	if b == nil || b.Kind != TaskRefKindBuiltin || b.TaskID != "tsk-20261221-002" {
		t.Fatalf("unexpected builtin ref: %+v", b)
	}

	ff := ParseTaskRefString("askify/12-21-demo", false)
	if ff == nil || ff.WorkspaceID != "askify" || ff.TaskID != "12-21-demo" || ff.Kind != TaskRefKindFernFlow {
		t.Fatalf("unexpected fernflow ref: %+v", ff)
	}

	gh := ParseTaskRefString("https://github.com/acme/demo/issues/42", true)
	if gh == nil || gh.Kind != TaskRefKindGitHub || gh.ExternalRef != "acme/demo#42" {
		t.Fatalf("unexpected github ref: %+v", gh)
	}

	gl := ParseTaskRefString("https://gitlab.example.com/team/app/-/issues/99", true)
	if gl == nil || gl.Kind != TaskRefKindGitLab || gl.ExternalRef != "team/app#99" {
		t.Fatalf("unexpected gitlab ref: %+v", gl)
	}

	// 跨源 ExternalRef 双向匹配
	localWithExt := &TaskRef{
		Kind:        TaskRefKindFernFlow,
		WorkspaceID: "demo",
		TaskID:      "12-21-foo",
		ExternalRef: "acme/demo#42",
	}
	if !TaskRefMatches(localWithExt, gh) {
		t.Fatalf("expected external_ref match between local task and github issue")
	}
	if TaskRefMatches(b, ff) {
		t.Fatalf("did not expect unrelated refs to match")
	}
}

func TestStoreTaskRefInheritanceLinksFinalAndRoadmapCascade(t *testing.T) {
	t.Parallel()
	st, err := NewStore(StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	taskRef := &TaskRef{
		Kind:        TaskRefKindBuiltin,
		WorkspaceID: "demo-atlas",
		TaskID:      "tsk-20261221-002",
		Title:       "混合检索打分器",
	}

	// 1. 创建绑定任务的 Ask，内含 1 份附件，应自动继承 task_ref
	askItem, err := st.CreateItem(CreateItemRequest{
		Kind:    KindAsk,
		Title:   "确认 RRF 权重方案",
		Project: "demo-atlas",
		TaskRef: taskRef,
		Ask: &AskSpec{
			Attachments: []MediaAsset{
				{Kind: "markdown", Label: "rrf-report.md", RefType: RefInline, Content: "# RRF"},
			},
			Options: []AskOption{{Key: "ok", Label: "通过"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	if askItem.TaskRef == nil || askItem.TaskRef.TaskID != taskRef.TaskID {
		t.Fatalf("ask item missing task_ref: %+v", askItem.TaskRef)
	}

	// 2. 独立推送 1 份产物并标为定稿（Final）
	sa, err := st.CreateArtifact(CreateArtifactRequest{
		Title:   "最终验收截图",
		Kind:    ArtifactKindImage,
		RefType: RefBlob,
		Ref:     "b-final-001",
		Project: "demo-atlas",
		TaskRef: taskRef,
	})
	if err != nil {
		t.Fatalf("CreateArtifact: %v", err)
	}
	isFinal := true
	updatedSA, err := st.UpdateArtifact(sa.ID, UpdateArtifactRequest{Final: &isFinal})
	if err != nil || !updatedSA.Final {
		t.Fatalf("UpdateArtifact final failed: sa=%+v err=%v", updatedSA, err)
	}

	// 3. 创建一条未绑定的 Ask，事后补绑到同一任务
	lateItem, err := st.CreateItem(CreateItemRequest{
		Kind:    KindAsk,
		Title:   "临时补充提问",
		Project: "demo-atlas",
		Ask:     &AskSpec{Options: []AskOption{{Key: "yes", Label: "好"}}},
	})
	if err != nil {
		t.Fatalf("CreateItem late: %v", err)
	}
	bound, err := st.UpdateItemTaskRef(lateItem.ID, taskRef)
	if err != nil || bound.TaskRef == nil || bound.TaskRef.TaskID != taskRef.TaskID {
		t.Fatalf("UpdateItemTaskRef failed: item=%+v err=%v", bound, err)
	}

	// 4. ListTaskLinks 应同时命中 2 条 Ask 与 2 份产物（1 独立定稿 + 1 Ask 继承附件）
	metaResolver := func(ref *TaskRef) (ArtifactTaskMeta, bool) {
		if ref != nil && ref.TaskID == "tsk-20261221-002" {
			return ArtifactTaskMeta{Roadmap: "v1-launch", Milestone: "m1-mvp"}, true
		}
		return ArtifactTaskMeta{}, false
	}
	links := st.ListTaskLinks(&TaskRef{TaskID: "tsk-20261221-002"}, nil, metaResolver)
	if len(links.Items) != 2 {
		t.Fatalf("expected 2 linked items, got %d", len(links.Items))
	}
	if len(links.Artifacts) != 2 {
		t.Fatalf("expected 2 linked artifacts, got %d", len(links.Artifacts))
	}
	if !links.Artifacts[0].Final {
		t.Fatalf("expected final artifact to sort ahead of non-final: %+v", links.Artifacts[0])
	}

	// 5. 按 Roadmap / Milestone 级联筛选产物
	cascaded := st.ListArtifacts(ArtifactFilter{
		Roadmaps:         []string{"v1-launch"},
		Milestones:       []string{"m1-mvp"},
		Dedup:            true,
		TaskMetaResolver: metaResolver,
	}, nil)
	if cascaded.Total != 2 {
		t.Fatalf("expected 2 cascaded artifacts for v1-launch/m1-mvp, got %d", cascaded.Total)
	}
	if len(cascaded.Facets.Roadmaps) != 1 || len(cascaded.Facets.Milestones) != 1 {
		t.Fatalf("unexpected roadmap/milestone facets: %+v", cascaded.Facets)
	}

	// 6. 解绑后不再命中
	if _, err := st.UpdateItemTaskRef(lateItem.ID, nil); err != nil {
		t.Fatalf("unbind UpdateItemTaskRef: %v", err)
	}
	afterUnbind := st.ListTaskLinks(&TaskRef{TaskID: "tsk-20261221-002"}, nil, metaResolver)
	if len(afterUnbind.Items) != 1 {
		t.Fatalf("expected 1 linked item after unbind, got %d", len(afterUnbind.Items))
	}
}
