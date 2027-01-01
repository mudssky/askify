package core

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestNormalizeArtifactFolderPath(t *testing.T) {
	t.Parallel()
	validCases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"/", ""},
		{"  /prototypes//homepage/ ", "prototypes/homepage"},
		{`specs\v0.5\arch`, "specs/v0.5/arch"},
		{"中文目录/设计稿", "中文目录/设计稿"},
	}
	for _, tc := range validCases {
		got, err := NormalizeArtifactFolderPath(tc.in)
		if err != nil {
			t.Fatalf("NormalizeArtifactFolderPath(%q) unexpected err: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("NormalizeArtifactFolderPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	invalidCases := []string{
		"../secret",
		"a/../b",
		"./a",
		"__unfiled__",
		"a/__reserved__/b",
		"a\x00b",
		"1/2/3/4/5/6/7/8/9/10/11",
	}
	for _, raw := range invalidCases {
		if _, err := NormalizeArtifactFolderPath(raw); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("NormalizeArtifactFolderPath(%q) err = %v, want ErrInvalidInput", raw, err)
		}
	}
}

func TestStoreArtifactFoldersLifecycleAndFiltering(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	store, err := NewStore(StoreOptions{DataDir: tmp})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer func() { _ = store.Close() }()

	// 1. 创建空目录（包含多级父目录自动补齐）
	if _, err := store.CreateArtifactFolder("archive/2026"); err != nil {
		t.Fatalf("CreateArtifactFolder: %v", err)
	}

	// 2. 创建带目录和未归类的独立产物，以及一条审阅条目
	a1, err := store.CreateArtifact(CreateArtifactRequest{
		Title:      "Homepage v1",
		Kind:       ArtifactKindHTML,
		RefType:    RefInline,
		Content:    "<h1>v1</h1>",
		FolderPath: "prototypes/homepage",
		Project:    "askify",
	})
	if err != nil {
		t.Fatalf("CreateArtifact a1: %v", err)
	}
	a2, err := store.CreateArtifact(CreateArtifactRequest{
		Title:      "Prototypes root doc",
		Kind:       ArtifactKindMarkdown,
		RefType:    RefInline,
		Content:    "# root",
		FolderPath: "prototypes",
		Project:    "askify",
	})
	if err != nil {
		t.Fatalf("CreateArtifact a2: %v", err)
	}
	_, err = store.CreateArtifact(CreateArtifactRequest{
		Title:   "Unfiled note",
		Kind:    ArtifactKindMarkdown,
		RefType: RefInline,
		Content: "# unfiled",
	})
	if err != nil {
		t.Fatalf("CreateArtifact unfiled: %v", err)
	}
	if _, err := store.CreateItem(CreateItemRequest{
		Kind:    KindVisual,
		Title:   "Review shot",
		Project: "orca",
		Candidates: []Candidate{
			{ID: "c1", Label: "shot.png", RefType: RefURL, Ref: "https://example.com/shot.png"},
		},
	}); err != nil {
		t.Fatalf("CreateItem review: %v", err)
	}

	// 3. 验证递归查询与精确当前层查询
	rec := store.ListArtifacts(ArtifactFilter{FolderPath: "prototypes", Dedup: true}, nil)
	if rec.Total != 2 {
		t.Fatalf("recursive prototypes total = %d, want 2", rec.Total)
	}
	exact := store.ListArtifacts(ArtifactFilter{FolderPath: "prototypes", FolderExact: true, Dedup: true}, nil)
	if exact.Total != 1 || exact.Artifacts[0].ID != a2.ID {
		t.Fatalf("exact prototypes = %+v, want only %s", exact.Artifacts, a2.ID)
	}

	// 4. 验证未归类查询与空目录 facets + 审阅按项目归集 facets
	unfiled := store.ListArtifacts(ArtifactFilter{FolderPath: ArtifactFolderUnfiled, Dedup: true}, nil)
	if unfiled.Total != 1 || unfiled.Facets.UnfiledCount != 1 {
		t.Fatalf("unfiled total=%d facet=%d, want 1/1", unfiled.Total, unfiled.Facets.UnfiledCount)
	}
	folderMap := map[string]int{}
	for _, f := range unfiled.Facets.Folders {
		folderMap[f.Name] = f.Count
	}
	if folderMap["archive"] != 0 || folderMap["archive/2026"] != 0 {
		t.Fatalf("expected empty folders in facets, got %+v", folderMap)
	}
	if folderMap["prototypes"] != 2 || folderMap["prototypes/homepage"] != 1 {
		t.Fatalf("unexpected prototypes folder counts: %+v", folderMap)
	}
	if len(unfiled.Facets.ReviewProjects) != 1 || unfiled.Facets.ReviewProjects[0].Name != "orca" || unfiled.Facets.ReviewProjects[0].Count != 1 {
		t.Fatalf("unexpected review projects facets: %+v", unfiled.Facets.ReviewProjects)
	}

	// 5. 级联重命名目录：prototypes -> designs
	movedFolders, movedArts, err := store.RenameArtifactFolder("prototypes", "designs")
	if err != nil {
		t.Fatalf("RenameArtifactFolder: %v", err)
	}
	if movedFolders != 2 || movedArts != 2 {
		t.Fatalf("movedFolders=%d movedArts=%d, want 2/2", movedFolders, movedArts)
	}
	gotA1, ok := store.GetStandaloneArtifact(a1.ID)
	if !ok || gotA1.FolderPath != "designs/homepage" {
		t.Fatalf("expected a1 moved to designs/homepage, got %+v", gotA1)
	}

	// 禁止移入自身子目录
	if _, _, err := store.RenameArtifactFolder("designs", "designs/sub"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for descendant rename, got %v", err)
	}

	// 6. 删除目录仅删目录，产物安全移回未归类
	removed, movedBack, err := store.DeleteArtifactFolder("designs")
	if err != nil {
		t.Fatalf("DeleteArtifactFolder: %v", err)
	}
	if removed != 2 || movedBack != 2 {
		t.Fatalf("removed=%d movedBack=%d, want 2/2", removed, movedBack)
	}
	gotA1After, ok := store.GetStandaloneArtifact(a1.ID)
	if !ok || gotA1After.FolderPath != "" {
		t.Fatalf("expected a1 safe in unfiled after folder delete, got %+v", gotA1After)
	}

	// 7. 重启 Store 验证 SQLite 持久化保留空目录与产物移动结果
	if err := store.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	reloaded, err := NewStore(StoreOptions{DataDir: filepath.Clean(tmp)})
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer func() { _ = reloaded.Close() }()

	folders := reloaded.ListArtifactFolders()
	if len(folders) != 2 || folders[0].Path != "archive" || folders[1].Path != "archive/2026" {
		t.Fatalf("reloaded folders = %+v, want [archive, archive/2026]", folders)
	}
}
