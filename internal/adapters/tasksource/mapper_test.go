package tasksource

import (
	"testing"

	"github.com/mudssky/agent-bench/internal/core"
)

func TestResolveStatusAndPriorityDefaults(t *testing.T) {
	empty := core.TaskBoardMappingConfig{}

	if st, arch := ResolveStatus("closed", []string{"doing"}, empty); st != "completed" || !arch {
		t.Fatalf("closed issue should map to completed+archived, got status=%q archived=%v", st, arch)
	}
	if st, arch := ResolveStatus("opened", []string{"bug", "status::In Progress"}, empty); st != "in_progress" || arch {
		t.Fatalf("scoped label should map to in_progress, got status=%q archived=%v", st, arch)
	}
	// 冲突优先级：blocked 优先于 in_progress
	if st, arch := ResolveStatus("opened", []string{"doing", "workflow::blocked"}, empty); st != "blocked" || arch {
		t.Fatalf("blocked should take precedence over in_progress, got status=%q archived=%v", st, arch)
	}
	if st, arch := ResolveStatus("opened", []string{"feature"}, empty); st != "planning" || arch {
		t.Fatalf("unmatched opened issue should default to planning, got status=%q archived=%v", st, arch)
	}

	if p := ResolvePriority([]string{"priority::P1", "bug"}, empty); p != "P1" {
		t.Fatalf("expected P1, got %q", p)
	}
	if p := ResolvePriority([]string{"low", "Critical"}, empty); p != "P0" {
		t.Fatalf("expected P0 precedence over P3, got %q", p)
	}
	if p := ResolvePriority([]string{"docs"}, empty); p != "" {
		t.Fatalf("expected empty priority for unmatched labels, got %q", p)
	}
}

func TestResolveStatusAndPriorityCustomOverride(t *testing.T) {
	custom := core.TaskBoardMappingConfig{
		StatusLabels: core.TaskStatusLabelMap{
			InProgress: []string{"sprint-active", "coding"},
			Blocked:    []string{"qa-hold"},
		},
		PriorityLabels: core.TaskPriorityLabelMap{
			P0: []string{"fire"},
		},
	}

	// 自定义覆盖的列只认用户配置的标签，不再误命中旧默认标签
	if st, _ := ResolveStatus("opened", []string{"doing"}, custom); st != "planning" {
		t.Fatalf("overridden in_progress column should not match old default 'doing', got %q", st)
	}
	if st, _ := ResolveStatus("opened", []string{"Coding"}, custom); st != "in_progress" {
		t.Fatalf("custom in_progress label should match case-insensitively, got %q", st)
	}
	if st, _ := ResolveStatus("opened", []string{"qa-hold", "coding"}, custom); st != "blocked" {
		t.Fatalf("custom blocked label should win conflict, got %q", st)
	}
	// 未覆盖的列仍沿用默认规则
	if st, _ := ResolveStatus("opened", []string{"Done"}, custom); st != "completed" {
		t.Fatalf("non-overridden completed column should keep default mapping, got %q", st)
	}
	if p := ResolvePriority([]string{"FIRE"}, custom); p != "P0" {
		t.Fatalf("custom P0 label should match, got %q", p)
	}
	if p := ResolvePriority([]string{"urgent"}, custom); p != "" {
		t.Fatalf("overridden P0 should not match old default 'urgent', got %q", p)
	}
}

func TestSanitizeExternalURL(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"https://gitlab.example.com/group/app/-/issues/42", "https://gitlab.example.com/group/app/-/issues/42"},
		{"http://localhost:8080/org/repo/issues/7", "http://localhost:8080/org/repo/issues/7"},
		{"javascript:alert(1)", ""},
		{"data:text/html,<script>alert(1)</script>", ""},
		{"file:///etc/passwd", ""},
		{"not-a-url", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := SanitizeExternalURL(tc.in); got != tc.want {
			t.Fatalf("SanitizeExternalURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
