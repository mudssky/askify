package core

import (
	"net/url"
	"strings"
)

const (
	TaskRefKindBuiltin  = "builtin"
	TaskRefKindFernFlow = "fernflow"
	TaskRefKindGitHub   = "github"
	TaskRefKindGitLab   = "gitlab"
	TaskRefKindGitea    = "gitea"
	TaskRefKindCustom   = "custom"
)

// TaskRef 表示 Item（Ask / Push）与 Artifact 绑定的统一任务/Issue 引用。
// 内置任务（builtin）、本地 FernFlow/Trellis 任务与外部 GitHub/GitLab/Gitea Issue 共用同一结构。
type TaskRef struct {
	Kind        string `json:"kind,omitempty"`         // builtin | fernflow | github | gitlab | gitea | custom
	WorkspaceID string `json:"workspace_id,omitempty"` // 所属工作区 ID
	TaskID      string `json:"task_id,omitempty"`      // 如 tsk-20261221-001 或 FernFlow 目录名
	ExternalRef string `json:"external_ref,omitempty"` // 如 owner/repo#42
	URL         string `json:"url,omitempty"`          // 外部 Issue/MR 直链
	Title       string `json:"title,omitempty"`        // 标题快照（离线或归档时兜底展示）
}

// ArtifactTaskMeta 表示按 TaskRef 反查工作区任务后得到的级联元信息（供产物中心按路线图/里程碑筛选）。
type ArtifactTaskMeta struct {
	Roadmap   string
	Milestone string
}

// ArtifactTaskMetaResolver 允许服务端将 TaskRef 映射为所属 Roadmap 与 Milestone。
type ArtifactTaskMetaResolver func(ref *TaskRef) (ArtifactTaskMeta, bool)

// TaskLinksResult 聚合指定任务/Issue 名下全部关联的 Ask/Push 条目与产物条目。
type TaskLinksResult struct {
	TaskRef   *TaskRef        `json:"task_ref"`
	Items     []*Item         `json:"items"`
	Artifacts []ArtifactEntry `json:"artifacts"`
}

// Clone 返回 TaskRef 的深拷贝。
func (r *TaskRef) Clone() *TaskRef {
	if r == nil {
		return nil
	}
	cp := *r
	return &cp
}

// IsEmpty 判断 TaskRef 是否未携带任何有效定位信息。
func (r *TaskRef) IsEmpty() bool {
	if r == nil {
		return true
	}
	return strings.TrimSpace(r.TaskID) == "" &&
		strings.TrimSpace(r.ExternalRef) == "" &&
		strings.TrimSpace(r.URL) == ""
}

// NormalizeTaskRef 规范化 TaskRef 字段；若全为空则返回 nil。
func NormalizeTaskRef(ref *TaskRef) *TaskRef {
	if ref == nil {
		return nil
	}
	out := &TaskRef{
		Kind:        normalizeTaskRefKind(ref.Kind),
		WorkspaceID: strings.TrimSpace(ref.WorkspaceID),
		TaskID:      strings.TrimSpace(ref.TaskID),
		ExternalRef: strings.TrimSpace(ref.ExternalRef),
		URL:         strings.TrimSpace(ref.URL),
		Title:       strings.TrimSpace(ref.Title),
	}
	if out.IsEmpty() {
		return nil
	}
	if out.Kind == "" {
		out.Kind = inferTaskRefKind(out)
	}
	return out
}

func normalizeTaskRefKind(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case TaskRefKindBuiltin:
		return TaskRefKindBuiltin
	case TaskRefKindFernFlow, "trellis", "hybrid", "local":
		return TaskRefKindFernFlow
	case TaskRefKindGitHub:
		return TaskRefKindGitHub
	case TaskRefKindGitLab:
		return TaskRefKindGitLab
	case TaskRefKindGitea:
		return TaskRefKindGitea
	case TaskRefKindCustom:
		return TaskRefKindCustom
	default:
		return ""
	}
}

func inferTaskRefKind(ref *TaskRef) string {
	if strings.HasPrefix(strings.ToLower(ref.TaskID), "tsk-") {
		return TaskRefKindBuiltin
	}
	lowerURL := strings.ToLower(ref.URL)
	switch {
	case strings.Contains(lowerURL, "github.com"):
		return TaskRefKindGitHub
	case strings.Contains(lowerURL, "/-/issues/"), strings.Contains(lowerURL, "/-/merge_requests/"), strings.Contains(lowerURL, "gitlab"):
		return TaskRefKindGitLab
	case strings.Contains(lowerURL, "/issues/"), strings.Contains(lowerURL, "/pulls/"):
		return TaskRefKindGitea
	case ref.ExternalRef != "":
		return TaskRefKindGitHub
	case ref.TaskID != "":
		return TaskRefKindFernFlow
	default:
		return TaskRefKindCustom
	}
}

// ParseTaskRefString 将 CLI / 环境变量中的 --task 或 --issue 紧凑写法解析为结构化 TaskRef。
// 支持：
//   - tsk-20261221-001                 -> builtin 任务 ID
//   - my-ws/12-21-foo                  -> workspace_id + task_id
//   - 12-21-foo                        -> fernflow 任务 ID
//   - https://github.com/o/r/issues/42 -> github issue URL + external_ref
//   - https://gl.example/g/p/-/issues/9 -> gitlab issue URL + external_ref
//   - owner/repo#42                    -> external_ref
//   - custom:abc                       -> custom task_id
func ParseTaskRefString(raw string, isIssue bool) *TaskRef {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	if strings.HasPrefix(strings.ToLower(s), "custom:") {
		id := strings.TrimSpace(s[len("custom:"):])
		return NormalizeTaskRef(&TaskRef{Kind: TaskRefKindCustom, TaskID: id})
	}
	if strings.HasPrefix(strings.ToLower(s), "http://") || strings.HasPrefix(strings.ToLower(s), "https://") {
		return parseIssueURLTaskRef(s)
	}
	if isIssue || strings.Contains(s, "#") {
		return NormalizeTaskRef(&TaskRef{
			ExternalRef: s,
		})
	}
	if strings.HasPrefix(strings.ToLower(s), "tsk-") {
		return NormalizeTaskRef(&TaskRef{
			Kind:   TaskRefKindBuiltin,
			TaskID: s,
		})
	}
	if idx := strings.Index(s, "/"); idx > 0 && idx < len(s)-1 {
		return NormalizeTaskRef(&TaskRef{
			WorkspaceID: strings.TrimSpace(s[:idx]),
			TaskID:      strings.TrimSpace(s[idx+1:]),
		})
	}
	return NormalizeTaskRef(&TaskRef{
		TaskID: s,
	})
}

func parseIssueURLTaskRef(rawURL string) *TaskRef {
	u, err := url.Parse(rawURL)
	if err != nil {
		return NormalizeTaskRef(&TaskRef{URL: rawURL})
	}
	ref := &TaskRef{URL: rawURL}
	host := strings.ToLower(u.Hostname())
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")

	// GitLab: /<group>/<proj>/-/issues/<num>
	for i := 0; i+2 < len(segs); i++ {
		if segs[i] == "-" && (segs[i+1] == "issues" || segs[i+1] == "merge_requests") {
			ref.Kind = TaskRefKindGitLab
			ref.ExternalRef = strings.Join(segs[:i], "/") + "#" + segs[i+2]
			return NormalizeTaskRef(ref)
		}
	}
	// GitHub / Gitea: /<owner>/<repo>/issues/<num>
	for i := 0; i+1 < len(segs); i++ {
		if segs[i] == "issues" || segs[i] == "pull" || segs[i] == "pulls" {
			if strings.Contains(host, "github.com") {
				ref.Kind = TaskRefKindGitHub
			} else {
				ref.Kind = TaskRefKindGitea
			}
			if i >= 2 {
				ref.ExternalRef = strings.Join(segs[:i], "/") + "#" + segs[i+1]
			}
			return NormalizeTaskRef(ref)
		}
	}
	return NormalizeTaskRef(ref)
}

// TaskRefMatches 判断两条 TaskRef 是否指向同一任务或外部 Issue（支持双向外部引用命中）。
func TaskRefMatches(target, query *TaskRef) bool {
	if target == nil || query == nil || target.IsEmpty() || query.IsEmpty() {
		return false
	}
	if matchTaskID(target, query) {
		return true
	}
	if target.ExternalRef != "" && query.ExternalRef != "" &&
		strings.EqualFold(strings.TrimSpace(target.ExternalRef), strings.TrimSpace(query.ExternalRef)) {
		return true
	}
	if target.URL != "" && query.URL != "" &&
		strings.EqualFold(strings.TrimRight(strings.TrimSpace(target.URL), "/"), strings.TrimRight(strings.TrimSpace(query.URL), "/")) {
		return true
	}
	return false
}

func matchTaskID(target, query *TaskRef) bool {
	tID := strings.TrimSpace(target.TaskID)
	qID := strings.TrimSpace(query.TaskID)
	if tID == "" || qID == "" || !strings.EqualFold(tID, qID) {
		return false
	}
	tWS := strings.TrimSpace(target.WorkspaceID)
	qWS := strings.TrimSpace(query.WorkspaceID)
	if tWS != "" && qWS != "" && !strings.EqualFold(tWS, qWS) {
		return false
	}
	return true
}

func appendTaskRefSearchTokens(add func(string), ref *TaskRef) {
	if ref == nil {
		return
	}
	add(ref.Kind)
	add(ref.WorkspaceID)
	add(ref.TaskID)
	add(ref.ExternalRef)
	add(ref.Title)
}
