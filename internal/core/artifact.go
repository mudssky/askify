package core

import (
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	ArtifactKindImage    = "image"
	ArtifactKindHTML     = "html"
	ArtifactKindMarkdown = "markdown"
	ArtifactKindCode     = "code"
	ArtifactKindPDF      = "pdf"
	ArtifactKindTable    = "table"
	ArtifactKindOffice   = "office"
	ArtifactKindVideo    = "video"
	ArtifactKindAudio    = "audio"
	ArtifactKindModel    = "model"
	ArtifactKindURL      = "url"
	ArtifactKindFile     = "file"
)

const (
	ArtifactSourceStandalone = "standalone"
	ArtifactSourceReview     = "review"
	ArtifactSourceNote       = "note"
)

const (
	ArtifactAdoptionAdopted    = "adopted"
	ArtifactAdoptionRejected   = "rejected"
	ArtifactAdoptionPending    = "pending"
	ArtifactAdoptionStandalone = "standalone"
)

// ArtifactFolderUnfiled 是按目录筛选“未归类独立产物”的保留查询值。
const ArtifactFolderUnfiled = "__unfiled__"

// ArtifactFolder 表示持久化在 SQLite 中的逻辑虚拟目录（允许空目录留存）。
type ArtifactFolder struct {
	OwnerUserID string    `json:"owner_user_id,omitempty"`
	Path        string    `json:"path"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// NormalizeArtifactFolderPath 规范化并校验虚拟目录路径（允许空字符串表示未归类）。
func NormalizeArtifactFolderPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if trimmed == "" || trimmed == "/" {
		return "", nil
	}
	parts := strings.Split(trimmed, "/")
	clean := make([]string, 0, len(parts))
	for _, seg := range parts {
		s := strings.TrimSpace(seg)
		if s == "" {
			continue
		}
		if s == "." || s == ".." {
			return "", fmt.Errorf("%w: folder path cannot contain relative segment %q", ErrInvalidInput, s)
		}
		if strings.HasPrefix(s, "__") && strings.HasSuffix(s, "__") {
			return "", fmt.Errorf("%w: folder segment %q is reserved", ErrInvalidInput, s)
		}
		for _, r := range s {
			if r < 0x20 || r == 0x7f {
				return "", fmt.Errorf("%w: folder path contains control character", ErrInvalidInput)
			}
		}
		clean = append(clean, s)
	}
	if len(clean) == 0 {
		return "", nil
	}
	if len(clean) > 10 {
		return "", fmt.Errorf("%w: folder path depth exceeds limit (10)", ErrInvalidInput)
	}
	joined := strings.Join(clean, "/")
	if len(joined) > 240 {
		return "", fmt.Errorf("%w: folder path exceeds 240 bytes", ErrInvalidInput)
	}
	return joined, nil
}

// ArtifactFolderAncestors 返回规范目录路径从顶层到自身的各级路径（含自身）。
func ArtifactFolderAncestors(cleanPath string) []string {
	if cleanPath == "" {
		return nil
	}
	parts := strings.Split(cleanPath, "/")
	out := make([]string, 0, len(parts))
	for i := 1; i <= len(parts); i++ {
		out = append(out, strings.Join(parts[:i], "/"))
	}
	return out
}

// StandaloneArtifact 表示由 Agent 或用户非阻塞直推到产物中心的独立产物（不进入待审队列）。
type StandaloneArtifact struct {
	ID          string            `json:"id"`
	OwnerUserID string            `json:"owner_user_id,omitempty"`
	Title       string            `json:"title"`
	Description string            `json:"description,omitempty"`
	Kind        string            `json:"kind"` // image | html | markdown | code | video | audio | model | url | file
	RefType     RefType           `json:"ref_type"`
	Ref         string            `json:"ref,omitempty"`
	Content     string            `json:"content,omitempty"`
	Filename    string            `json:"filename,omitempty"`
	Mime        string            `json:"mime,omitempty"`
	Size        int64             `json:"size,omitempty"`
	Project     string            `json:"project,omitempty"`
	FolderPath  string            `json:"folder_path,omitempty"`
	Host        string            `json:"host,omitempty"`
	Source      string            `json:"source,omitempty"`
	Tags        []string          `json:"tags,omitempty"`
	Pinned      bool              `json:"pinned,omitempty"`
	Final       bool              `json:"final,omitempty"`
	Revision    int               `json:"revision,omitempty"`
	TaskRef     *TaskRef          `json:"task_ref,omitempty"`
	Meta        map[string]string `json:"meta,omitempty"`
	CreatedAt   time.Time         `json:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at"`
}

// Clone 返回 StandaloneArtifact 的深拷贝。
func (a *StandaloneArtifact) Clone() *StandaloneArtifact {
	if a == nil {
		return nil
	}
	cp := *a
	if a.Tags != nil {
		cp.Tags = append([]string(nil), a.Tags...)
	}
	if a.TaskRef != nil {
		cp.TaskRef = a.TaskRef.Clone()
	}
	if a.Meta != nil {
		cp.Meta = make(map[string]string, len(a.Meta))
		for k, v := range a.Meta {
			cp.Meta[k] = v
		}
	}
	return &cp
}

// CreateArtifactRequest 创建独立产物时的输入契约。
type CreateArtifactRequest struct {
	OwnerUserID string            `json:"-"`
	Title       string            `json:"title"`
	Description string            `json:"description,omitempty"`
	Kind        string            `json:"kind,omitempty"`
	RefType     RefType           `json:"ref_type"`
	Ref         string            `json:"ref,omitempty"`
	Content     string            `json:"content,omitempty"`
	Filename    string            `json:"filename,omitempty"`
	Mime        string            `json:"mime,omitempty"`
	Size        int64             `json:"size,omitempty"`
	Project     string            `json:"project,omitempty"`
	FolderPath  string            `json:"folder_path,omitempty"`
	Host        string            `json:"host,omitempty"`
	Source      string            `json:"source,omitempty"`
	Tags        []string          `json:"tags,omitempty"`
	Pinned      bool              `json:"pinned,omitempty"`
	Final       bool              `json:"final,omitempty"`
	Snapshot    bool              `json:"snapshot,omitempty"`
	TaskRef     *TaskRef          `json:"task_ref,omitempty"`
	Meta        map[string]string `json:"meta,omitempty"`
}

// UpdateArtifactRequest 更新独立产物标题、说明、标签、置顶、定稿、所属虚拟目录或任务绑定状态。
type UpdateArtifactRequest struct {
	Title        *string   `json:"title,omitempty"`
	Description  *string   `json:"description,omitempty"`
	Tags         *[]string `json:"tags,omitempty"`
	Pinned       *bool     `json:"pinned,omitempty"`
	Final        *bool     `json:"final,omitempty"`
	Project      *string   `json:"project,omitempty"`
	FolderPath   *string   `json:"folder_path,omitempty"`
	TaskRef      *TaskRef  `json:"task_ref,omitempty"`
	ClearTaskRef bool      `json:"clear_task_ref,omitempty"`
}

// ReplaceArtifactContentRequest 定义原地重推替换独立产物内容的请求参数（保留 ID、目录、任务关联与所有既有分享链接）。
type ReplaceArtifactContentRequest struct {
	RefType     RefType `json:"ref_type,omitempty"`
	Ref         string  `json:"ref,omitempty"`
	Content     string  `json:"content,omitempty"`
	Filename    string  `json:"filename,omitempty"`
	Mime        string  `json:"mime,omitempty"`
	Size        int64   `json:"size,omitempty"`
	Kind        string  `json:"kind,omitempty"`
	Title       string  `json:"title,omitempty"`
	Description string  `json:"description,omitempty"`
	Snapshot    bool    `json:"snapshot,omitempty"`
}

// ArtifactReference 描述一条产物被某次独立直推或审阅/提问条目引用的溯源记录。
type ArtifactReference struct {
	OccurrenceID string     `json:"occurrence_id"`
	SourceGroup  string     `json:"source_group"` // standalone | review | note
	SourceRole   string     `json:"source_role"`  // standalone | push_candidate | ask_attachment | ask_compare_before | ask_compare_after | ask_question_attachment | ask_option_preview | note_attachment
	StandaloneID string     `json:"standalone_id,omitempty"`
	ItemID       string     `json:"item_id,omitempty"`
	ItemTitle    string     `json:"item_title,omitempty"`
	ItemKind     ItemKind   `json:"item_kind,omitempty"`
	ItemStatus   ItemStatus `json:"item_status,omitempty"`
	QuestionID   string     `json:"question_id,omitempty"`
	OptionKey    string     `json:"option_key,omitempty"`
	Decision     ItemStatus `json:"decision,omitempty"`
	Adopted      string     `json:"adopted"` // adopted | rejected | pending | standalone
	Project      string     `json:"project,omitempty"`
	Host         string     `json:"host,omitempty"`
	TaskRef      *TaskRef   `json:"task_ref,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

// ArtifactEntry 是面向前端与 CLI 的统一产物聚合条目。
type ArtifactEntry struct {
	ID             string              `json:"id"`
	DedupKey       string              `json:"dedup_key"`
	StandaloneID   string              `json:"standalone_id,omitempty"`
	Kind           string              `json:"kind"`
	Title          string              `json:"title"`
	Description    string              `json:"description,omitempty"`
	RefType        RefType             `json:"ref_type"`
	Ref            string              `json:"ref,omitempty"`
	AssetID        string              `json:"asset_id,omitempty"`
	BlobID         string              `json:"blob_id,omitempty"`
	Content        string              `json:"content,omitempty"`
	Filename       string              `json:"filename,omitempty"`
	Mime           string              `json:"mime,omitempty"`
	Size           int64               `json:"size,omitempty"`
	PreviewURL     string              `json:"preview_url,omitempty"`
	Project        string              `json:"project,omitempty"`
	FolderPath     string              `json:"folder_path,omitempty"`
	Host           string              `json:"host,omitempty"`
	Source         string              `json:"source,omitempty"`
	SourceGroup    string              `json:"source_group"`
	SourceRole     string              `json:"source_role"`
	Adopted        string              `json:"adopted"`
	Tags           []string            `json:"tags,omitempty"`
	Pinned         bool                `json:"pinned,omitempty"`
	Final          bool                `json:"final,omitempty"`
	Revision       int                 `json:"revision,omitempty"`
	TaskRef        *TaskRef            `json:"task_ref,omitempty"`
	Roadmap        string              `json:"roadmap,omitempty"`
	Milestone      string              `json:"milestone,omitempty"`
	PrimaryItemID  string              `json:"primary_item_id,omitempty"`
	PrimaryItem    string              `json:"primary_item_title,omitempty"`
	QuestionID     string              `json:"question_id,omitempty"`
	OptionKey      string              `json:"option_key,omitempty"`
	ReferenceCount int                 `json:"reference_count"`
	References     []ArtifactReference `json:"references"`
	CreatedAt      time.Time           `json:"created_at"`
	UpdatedAt      time.Time           `json:"updated_at"`
}

// ArtifactFilter 定义统一产物管理中心的多维筛选与排序参数。
type ArtifactFilter struct {
	OwnerUserID      string
	Kinds            []string
	SourceGroups     []string
	Projects         []string
	Tags             []string
	Adopted          []string
	Roadmaps         []string
	Milestones       []string
	FolderPath       string
	FolderExact      bool
	KnownFolders     []string
	TaskRef          *TaskRef
	Query            string
	Since            *time.Time
	Until            *time.Time
	PinnedOnly       bool
	FinalOnly        bool
	Dedup            bool
	Sort             string // newest | oldest | size_desc | refs_desc
	Limit            int
	Offset           int
	TaskMetaResolver ArtifactTaskMetaResolver
}

// ArtifactFacetCount 描述单个筛选维度的聚合计数。
type ArtifactFacetCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// ArtifactFacets 为顶栏分类 Chip、筛选器与左侧虚拟目录树提供精准聚合计数。
type ArtifactFacets struct {
	TotalAll       int                  `json:"total_all"`
	TotalBytes     int64                `json:"total_bytes"`
	ByKind         map[string]int       `json:"by_kind"`
	BySourceGroup  map[string]int       `json:"by_source_group"`
	ByAdopted      map[string]int       `json:"by_adopted"`
	Projects       []ArtifactFacetCount `json:"projects"`
	Tags           []ArtifactFacetCount `json:"tags"`
	Roadmaps       []ArtifactFacetCount `json:"roadmaps"`
	Milestones     []ArtifactFacetCount `json:"milestones"`
	Folders        []ArtifactFacetCount `json:"folders"`
	UnfiledCount   int                  `json:"unfiled_count"`
	ReviewProjects []ArtifactFacetCount `json:"review_projects"`
}

// ArtifactListResult 是 GET /api/artifacts 的统一返回结构。
type ArtifactListResult struct {
	Artifacts []ArtifactEntry `json:"artifacts"`
	Total     int             `json:"total"`
	Dedup     bool            `json:"dedup"`
	Facets    ArtifactFacets  `json:"facets"`
}

// ArtifactBlobMeta 描述由外部 BlobStore 补全的文件元信息。
type ArtifactBlobMeta struct {
	Filename  string
	Mime      string
	Size      int64
	IsArchive bool
}

// ArtifactBlobResolver 允许 HTTP 层按 blob_id 轻量补全文件大小、MIME 与原始文件名。实现须支持并发调用。
type ArtifactBlobResolver func(blobID string) (ArtifactBlobMeta, bool)

// artifactOccurrence 是双源统一投影前的原子出现记录。
type artifactOccurrence struct {
	ID           string
	StandaloneID string
	Kind         string
	Title        string
	Description  string
	RefType      RefType
	Ref          string
	AssetID      string
	BlobID       string
	Content      string
	Filename     string
	Mime         string
	Size         int64
	PreviewURL   string
	Project      string
	FolderPath   string
	Host         string
	Source       string
	SourceGroup  string
	SourceRole   string
	ItemID       string
	ItemTitle    string
	ItemKind     ItemKind
	ItemStatus   ItemStatus
	QuestionID   string
	OptionKey    string
	Decision     ItemStatus
	Adopted      string
	Tags         []string
	Pinned       bool
	Final        bool
	Revision     int
	TaskRef      *TaskRef
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// IsValidArtifactKind 校验产物类型枚举是否合法。
func IsValidArtifactKind(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case ArtifactKindImage,
		ArtifactKindHTML,
		ArtifactKindMarkdown,
		ArtifactKindCode,
		ArtifactKindPDF,
		ArtifactKindTable,
		ArtifactKindOffice,
		ArtifactKindVideo,
		ArtifactKindAudio,
		ArtifactKindModel,
		ArtifactKindURL,
		ArtifactKindFile:
		return true
	default:
		return false
	}
}

// NormalizeArtifactKind 综合显式 kind、文件名后缀、MIME 与归档形态规范化产物分类。
func NormalizeArtifactKind(kind, filename, mime string, refType RefType, isArchive bool) string {
	k := strings.ToLower(strings.TrimSpace(kind))
	switch k {
	case "prototype", "webpage", "archive":
		return ArtifactKindHTML
	case "md":
		return ArtifactKindMarkdown
	case "img", "photo", "screenshot":
		return ArtifactKindImage
	case "3d", "glb", "gltf":
		return ArtifactKindModel
	case "csv", "tsv", "excel", "xlsx", "xls", "spreadsheet":
		return ArtifactKindTable
	case "word", "docx", "doc", "ppt", "pptx", "slides", "document":
		return ArtifactKindOffice
	}
	if isArchive {
		return ArtifactKindHTML
	}
	if IsValidArtifactKind(k) && k != ArtifactKindFile && k != ArtifactKindURL {
		return k
	}

	m := strings.ToLower(strings.TrimSpace(mime))
	if idx := strings.Index(m, ";"); idx >= 0 {
		m = strings.TrimSpace(m[:idx])
	}
	switch {
	case strings.HasPrefix(m, "image/"):
		return ArtifactKindImage
	case m == "text/html" || m == "application/xhtml+xml":
		return ArtifactKindHTML
	case m == "text/markdown" || m == "text/x-markdown":
		return ArtifactKindMarkdown
	case m == "application/pdf":
		return ArtifactKindPDF
	case m == "text/csv" || m == "text/tab-separated-values" ||
		m == "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" ||
		m == "application/vnd.ms-excel":
		return ArtifactKindTable
	case m == "application/vnd.openxmlformats-officedocument.wordprocessingml.document" ||
		m == "application/msword" ||
		m == "application/vnd.openxmlformats-officedocument.presentationml.presentation" ||
		m == "application/vnd.ms-powerpoint":
		return ArtifactKindOffice
	case strings.HasPrefix(m, "video/"):
		return ArtifactKindVideo
	case strings.HasPrefix(m, "audio/"):
		return ArtifactKindAudio
	case strings.HasPrefix(m, "model/"):
		return ArtifactKindModel
	}

	ext := strings.ToLower(path.Ext(strings.TrimSpace(filename)))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp", ".ico", ".avif":
		return ArtifactKindImage
	case ".html", ".htm":
		return ArtifactKindHTML
	case ".md", ".markdown", ".mdx":
		return ArtifactKindMarkdown
	case ".pdf":
		return ArtifactKindPDF
	case ".csv", ".tsv", ".xlsx", ".xls":
		return ArtifactKindTable
	case ".docx", ".doc", ".pptx", ".ppt":
		return ArtifactKindOffice
	case ".mp4", ".webm", ".mov", ".mkv", ".ogv":
		return ArtifactKindVideo
	case ".mp3", ".wav", ".ogg", ".flac", ".m4a", ".aac":
		return ArtifactKindAudio
	case ".glb", ".gltf", ".obj", ".stl", ".usdz", ".fbx":
		return ArtifactKindModel
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".py", ".rs", ".java", ".kt", ".c", ".cc", ".cpp", ".h", ".hpp", ".cs", ".rb", ".php", ".sh", ".bash", ".zsh", ".sql", ".yaml", ".yml", ".toml", ".json", ".css", ".scss", ".less", ".xml", ".dockerfile", ".diff", ".patch":
		return ArtifactKindCode
	}

	if k == ArtifactKindURL || refType == RefURL {
		return ArtifactKindURL
	}
	if strings.HasPrefix(m, "text/") || m == "application/json" || m == "application/xml" || m == "application/javascript" {
		return ArtifactKindCode
	}
	return ArtifactKindFile
}

// NormalizeArtifactTags 去重、清洗并保留顺序地规范化产物标签。
func NormalizeArtifactTags(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		for _, part := range strings.Split(item, ",") {
			tag := strings.TrimSpace(part)
			if tag == "" {
				continue
			}
			key := strings.ToLower(tag)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, tag)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func resolveArtifactPreviewURL(itemID string, refType RefType, ref, assetID string) string {
	switch refType {
	case RefBlob:
		if id := strings.TrimSpace(ref); id != "" {
			if strings.HasPrefix(id, "d-") && !strings.Contains(id, "/") {
				return "/api/blobs/" + id + "/"
			}
			return "/api/blobs/" + id
		}
	case RefPath:
		if itemID != "" && strings.TrimSpace(assetID) != "" {
			return "/api/assets/" + itemID + "/" + strings.TrimSpace(assetID)
		}
	case RefURL:
		return strings.TrimSpace(ref)
	}
	return ""
}

func itemDefaultAdoption(item *Item) string {
	if item == nil {
		return ArtifactAdoptionPending
	}
	switch item.Status {
	case StatusApproved, StatusAnswered, StatusTimeoutAuto:
		return ArtifactAdoptionAdopted
	case StatusChangesRequested, StatusDismissed:
		return ArtifactAdoptionRejected
	default:
		return ArtifactAdoptionPending
	}
}

func candidateAdoption(item *Item, cand Candidate) string {
	if item == nil {
		return ArtifactAdoptionPending
	}
	if item.Status == StatusPending || item.Status == StatusDiscuss {
		return ArtifactAdoptionPending
	}
	if item.Status == StatusChangesRequested || item.Status == StatusDismissed {
		return ArtifactAdoptionRejected
	}
	if item.Feedback != nil && item.Feedback.Winner != "" {
		if item.Feedback.Winner == cand.ID {
			return ArtifactAdoptionAdopted
		}
		return ArtifactAdoptionRejected
	}
	if len(item.Candidates) == 1 && (item.Status == StatusApproved || item.Status == StatusAnswered || item.Status == StatusTimeoutAuto) {
		return ArtifactAdoptionAdopted
	}
	return itemDefaultAdoption(item)
}

func optionPreviewAdoption(item *Item, questionID, optionKey string) string {
	if item == nil {
		return ArtifactAdoptionPending
	}
	if item.Status == StatusPending || item.Status == StatusDiscuss {
		return ArtifactAdoptionPending
	}
	if item.Status == StatusChangesRequested || item.Status == StatusDismissed {
		return ArtifactAdoptionRejected
	}
	if item.Feedback != nil && item.Feedback.Answers != nil {
		qID := questionID
		if qID == "" {
			qID = "q1"
		}
		if ans, ok := item.Feedback.Answers[qID]; ok && len(ans.Selected) > 0 {
			if slices.Contains(ans.Selected, optionKey) {
				return ArtifactAdoptionAdopted
			}
			return ArtifactAdoptionRejected
		}
	}
	return itemDefaultAdoption(item)
}

func mediaFilenameHint(m MediaAsset) string {
	if m.Meta != nil {
		if fn := strings.TrimSpace(m.Meta["filename"]); fn != "" {
			return fn
		}
	}
	if m.RefType == RefPath || m.RefType == RefURL {
		if base := path.Base(strings.TrimSpace(m.Ref)); base != "" && base != "." && base != "/" {
			return base
		}
	}
	if strings.Contains(m.Label, ".") && !strings.ContainsAny(m.Label, " /\\") {
		return strings.TrimSpace(m.Label)
	}
	return ""
}

func extractItemOccurrences(item *Item) []artifactOccurrence {
	if item == nil {
		return nil
	}
	var out []artifactOccurrence
	decision := ItemStatus("")
	if item.Feedback != nil {
		decision = item.Feedback.Decision
	}
	baseUpdated := item.UpdatedAt
	if baseUpdated.IsZero() {
		baseUpdated = item.CreatedAt
	}

	appendMedia := func(slot, sourceGroup, sourceRole, questionID, optionKey, adopted string, m MediaAsset, fallbackLabel string, createdAt time.Time) {
		if m.RefType == "" && strings.TrimSpace(m.Ref) == "" && strings.TrimSpace(m.Content) == "" {
			return
		}
		refType := m.RefType
		if refType == "" {
			if strings.TrimSpace(m.Content) != "" {
				refType = RefInline
			} else if strings.HasPrefix(strings.ToLower(strings.TrimSpace(m.Ref)), "http://") || strings.HasPrefix(strings.ToLower(strings.TrimSpace(m.Ref)), "https://") {
				refType = RefURL
			} else {
				refType = RefBlob
			}
		}
		filename := mediaFilenameHint(m)
		label := strings.TrimSpace(m.Label)
		if label == "" {
			label = filename
		}
		if label == "" {
			label = fallbackLabel
		}
		if label == "" {
			label = item.Title
		}
		blobID := ""
		if refType == RefBlob {
			blobID = strings.TrimSpace(m.Ref)
		}
		kind := NormalizeArtifactKind(m.Kind, filename, m.Mime, refType, strings.HasPrefix(blobID, "d-"))
		ts := createdAt
		if ts.IsZero() {
			ts = item.CreatedAt
		}
		out = append(out, artifactOccurrence{
			ID:          fmt.Sprintf("occ:%s:%s:%s", item.ID, sourceRole, slot),
			Kind:        kind,
			Title:       label,
			Description: item.Summary,
			RefType:     refType,
			Ref:         strings.TrimSpace(m.Ref),
			AssetID:     strings.TrimSpace(m.AssetID),
			BlobID:      blobID,
			Content:     m.Content,
			Filename:    filename,
			Mime:        strings.TrimSpace(m.Mime),
			PreviewURL:  resolveArtifactPreviewURL(item.ID, refType, m.Ref, m.AssetID),
			Project:     item.Project,
			Host:        item.Host,
			Source:      item.Source,
			SourceGroup: sourceGroup,
			SourceRole:  sourceRole,
			ItemID:      item.ID,
			ItemTitle:   item.Title,
			ItemKind:    item.Kind,
			ItemStatus:  item.Status,
			QuestionID:  questionID,
			OptionKey:   optionKey,
			Decision:    decision,
			Adopted:     adopted,
			TaskRef:     item.TaskRef.Clone(),
			CreatedAt:   ts,
			UpdatedAt:   baseUpdated,
		})
	}

	// 1. Push 候选产物
	for idx, c := range item.Candidates {
		if c.RefType == "" && strings.TrimSpace(c.Ref) == "" {
			continue
		}
		blobID := ""
		if c.RefType == RefBlob {
			blobID = strings.TrimSpace(c.Ref)
		}
		filename := ""
		if c.RefType == RefPath || c.RefType == RefURL {
			if base := path.Base(strings.TrimSpace(c.Ref)); base != "" && base != "." && base != "/" {
				filename = base
			}
		}
		rawKind := ""
		switch item.Kind {
		case KindPrototype:
			rawKind = ArtifactKindHTML
		case KindMarkdown:
			rawKind = ArtifactKindMarkdown
		case KindVisual:
			rawKind = ArtifactKindImage
		}
		kind := NormalizeArtifactKind(rawKind, filename, "", c.RefType, strings.HasPrefix(blobID, "d-"))
		label := strings.TrimSpace(c.Label)
		if label == "" {
			label = filename
		}
		if label == "" {
			label = fmt.Sprintf("%s #%d", item.Title, idx+1)
		}
		content := ""
		if c.RefType == RefInline {
			content = c.Ref
		}
		out = append(out, artifactOccurrence{
			ID:          fmt.Sprintf("occ:%s:push_candidate:%s", item.ID, c.ID),
			Kind:        kind,
			Title:       label,
			Description: strings.TrimSpace(c.Note),
			RefType:     c.RefType,
			Ref:         strings.TrimSpace(c.Ref),
			AssetID:     strings.TrimSpace(c.AssetID),
			BlobID:      blobID,
			Content:     content,
			Filename:    filename,
			PreviewURL:  resolveArtifactPreviewURL(item.ID, c.RefType, c.Ref, c.AssetID),
			Project:     item.Project,
			Host:        item.Host,
			Source:      item.Source,
			SourceGroup: ArtifactSourceReview,
			SourceRole:  "push_candidate",
			ItemID:      item.ID,
			ItemTitle:   item.Title,
			ItemKind:    item.Kind,
			ItemStatus:  item.Status,
			Decision:    decision,
			Adopted:     candidateAdoption(item, c),
			TaskRef:     item.TaskRef.Clone(),
			CreatedAt:   item.CreatedAt,
			UpdatedAt:   baseUpdated,
		})
	}

	// 2. Ask 整卡附件、改前/改后对比、多题附件与选项预览
	if item.Ask != nil {
		itemAdopt := itemDefaultAdoption(item)
		for idx, att := range item.Ask.Attachments {
			appendMedia(fmt.Sprintf("a%d", idx), ArtifactSourceReview, "ask_attachment", "", "", itemAdopt, att, item.Title, item.CreatedAt)
		}
		if item.Ask.Compare != nil {
			if item.Ask.Compare.Before != nil {
				appendMedia("before", ArtifactSourceReview, "ask_compare_before", "", "", itemAdopt, *item.Ask.Compare.Before, item.Title+"（改前）", item.CreatedAt)
			}
			if item.Ask.Compare.After != nil {
				appendMedia("after", ArtifactSourceReview, "ask_compare_after", "", "", itemAdopt, *item.Ask.Compare.After, item.Title+"（改后）", item.CreatedAt)
			}
		}
		if len(item.Ask.Questions) == 0 {
			for oIdx, opt := range item.Ask.Options {
				previews := opt.EffectivePreviews()
				adopt := optionPreviewAdoption(item, "", opt.Key)
				for pIdx, p := range previews {
					fallback := strings.TrimSpace(opt.Label)
					if fallback == "" {
						fallback = opt.Key
					}
					appendMedia(fmt.Sprintf("o%d-p%d", oIdx, pIdx), ArtifactSourceReview, "ask_option_preview", "", opt.Key, adopt, p, fallback, item.CreatedAt)
				}
			}
		}
		for qIdx, q := range item.Ask.Questions {
			for aIdx, att := range q.Attachments {
				appendMedia(fmt.Sprintf("q%d-a%d", qIdx, aIdx), ArtifactSourceReview, "ask_question_attachment", q.ID, "", itemAdopt, att, q.Question, item.CreatedAt)
			}
			if q.Compare != nil {
				if q.Compare.Before != nil {
					appendMedia(fmt.Sprintf("q%d-before", qIdx), ArtifactSourceReview, "ask_compare_before", q.ID, "", itemAdopt, *q.Compare.Before, q.Question+"（改前）", item.CreatedAt)
				}
				if q.Compare.After != nil {
					appendMedia(fmt.Sprintf("q%d-after", qIdx), ArtifactSourceReview, "ask_compare_after", q.ID, "", itemAdopt, *q.Compare.After, q.Question+"（改后）", item.CreatedAt)
				}
			}
			for oIdx, opt := range q.Options {
				previews := opt.EffectivePreviews()
				adopt := optionPreviewAdoption(item, q.ID, opt.Key)
				for pIdx, p := range previews {
					fallback := strings.TrimSpace(opt.Label)
					if fallback == "" {
						fallback = opt.Key
					}
					appendMedia(fmt.Sprintf("q%d-o%d-p%d", qIdx, oIdx, pIdx), ArtifactSourceReview, "ask_option_preview", q.ID, opt.Key, adopt, p, fallback, item.CreatedAt)
				}
			}
		}
	}

	// 3. 人工 Note 附图与附件（若 Answers 已携带同一附件则不重复投影顶层镜像）
	if item.Feedback != nil {
		fbTime := item.Feedback.DecidedAt
		if fbTime.IsZero() {
			fbTime = baseUpdated
		}
		itemAdopt := itemDefaultAdoption(item)
		seenNoteKeys := make(map[string]struct{})
		if len(item.Feedback.Answers) > 0 {
			qids := make([]string, 0, len(item.Feedback.Answers))
			for qid := range item.Feedback.Answers {
				qids = append(qids, qid)
			}
			sort.Strings(qids)
			for _, qid := range qids {
				ans := item.Feedback.Answers[qid]
				for idx, att := range ans.Attachments {
					key := string(att.RefType) + ":" + strings.TrimSpace(att.Ref)
					if strings.TrimSpace(att.Ref) != "" {
						seenNoteKeys[key] = struct{}{}
					}
					appendMedia(fmt.Sprintf("ans-%s-%d", qid, idx), ArtifactSourceNote, "note_attachment", qid, "", itemAdopt, att, item.Title+" · 批注附件", fbTime)
				}
			}
		}
		for idx, att := range item.Feedback.Attachments {
			key := string(att.RefType) + ":" + strings.TrimSpace(att.Ref)
			if strings.TrimSpace(att.Ref) != "" {
				if _, dup := seenNoteKeys[key]; dup {
					continue
				}
			}
			appendMedia(fmt.Sprintf("fb-%d", idx), ArtifactSourceNote, "note_attachment", "", "", itemAdopt, att, item.Title+" · 批注附件", fbTime)
		}
	}

	return out
}

func adoptionPriority(a string) int {
	switch a {
	case ArtifactAdoptionAdopted:
		return 4
	case ArtifactAdoptionPending:
		return 3
	case ArtifactAdoptionRejected:
		return 2
	case ArtifactAdoptionStandalone:
		return 1
	default:
		return 0
	}
}

func sourceGroupPriority(g string) int {
	switch g {
	case ArtifactSourceStandalone:
		return 3
	case ArtifactSourceReview:
		return 2
	case ArtifactSourceNote:
		return 1
	default:
		return 0
	}
}

// 分类、全文检索和大小统计依赖元信息，不能简单地推迟到分页后再补全。
// 仅为缺失字段解析一次基础 Blob；同一目录的入口与子路径共享一次查询。
func enrichArtifactBlobs(occs []artifactOccurrence, resolve ArtifactBlobResolver) {
	byID := make(map[string][]int)
	for i := range occs {
		o := &occs[i]
		if o.BlobID == "" || (o.Filename != "" && o.Mime != "" && o.Size > 0) {
			continue
		}
		base, _, _ := strings.Cut(o.BlobID, "/")
		byID[base] = append(byID[base], i)
	}
	if len(byID) == 0 {
		return
	}
	// 每个分组只由一个 worker 写，等待所有补全后再排序、聚合。
	jobs := make(chan string)
	var wg sync.WaitGroup
	for range min(8, len(byID)) {
		wg.Go(func() {
			for id := range jobs {
				meta, ok := resolve(id)
				if !ok {
					continue
				}
				for _, idx := range byID[id] {
					occs[idx].fillBlobMeta(meta)
				}
			}
		})
	}
	for id := range byID {
		jobs <- id
	}
	close(jobs)
	wg.Wait()
}

func (o *artifactOccurrence) fillBlobMeta(meta ArtifactBlobMeta) {
	if o.Filename == "" {
		o.Filename = meta.Filename
	}
	if o.Mime == "" {
		o.Mime = meta.Mime
	}
	if o.Size == 0 && meta.Size > 0 {
		o.Size = meta.Size
	}
	o.Kind = NormalizeArtifactKind(o.Kind, o.Filename, o.Mime, o.RefType, meta.IsArchive || strings.HasPrefix(o.BlobID, "d-"))
}

func buildAllArtifactEntries(
	standalone []*StandaloneArtifact,
	items []*Item,
	dedup bool,
	resolver ArtifactBlobResolver,
) []ArtifactEntry {
	var occs []artifactOccurrence

	for _, sa := range standalone {
		if sa == nil || sa.ID == "" {
			continue
		}
		blobID := ""
		if sa.RefType == RefBlob {
			blobID = strings.TrimSpace(sa.Ref)
		}
		updated := sa.UpdatedAt
		if updated.IsZero() {
			updated = sa.CreatedAt
		}
		previewURL := resolveArtifactPreviewURL("", sa.RefType, sa.Ref, "")
		if sa.RefType == RefPath && strings.TrimSpace(sa.Ref) != "" {
			previewURL = "/api/artifacts/" + sa.ID + "/raw"
		}
		occs = append(occs, artifactOccurrence{
			ID:           sa.ID,
			StandaloneID: sa.ID,
			Kind:         NormalizeArtifactKind(sa.Kind, sa.Filename, sa.Mime, sa.RefType, strings.HasPrefix(blobID, "d-")),
			Title:        sa.Title,
			Description:  sa.Description,
			RefType:      sa.RefType,
			Ref:          strings.TrimSpace(sa.Ref),
			BlobID:       blobID,
			Content:      sa.Content,
			Filename:     sa.Filename,
			Mime:         sa.Mime,
			Size:         sa.Size,
			PreviewURL:   previewURL,
			Project:      sa.Project,
			FolderPath:   sa.FolderPath,
			Host:         sa.Host,
			Source:       sa.Source,
			SourceGroup:  ArtifactSourceStandalone,
			SourceRole:   "standalone",
			Adopted:      ArtifactAdoptionStandalone,
			Tags:         append([]string(nil), sa.Tags...),
			Pinned:       sa.Pinned,
			Final:        sa.Final,
			Revision:     max(1, sa.Revision),
			TaskRef:      sa.TaskRef.Clone(),
			CreatedAt:    sa.CreatedAt,
			UpdatedAt:    updated,
		})
	}

	for _, it := range items {
		occs = append(occs, extractItemOccurrences(it)...)
	}

	if resolver != nil {
		enrichArtifactBlobs(occs, resolver)
	}

	// 稳定按时间降序排序，便于聚合时优先采用最新元数据
	sort.SliceStable(occs, func(i, j int) bool {
		if !occs[i].CreatedAt.Equal(occs[j].CreatedAt) {
			return occs[i].CreatedAt.After(occs[j].CreatedAt)
		}
		return occs[i].ID > occs[j].ID
	})

	if !dedup {
		entries := make([]ArtifactEntry, 0, len(occs))
		for _, o := range occs {
			ref := occurrenceToReference(o)
			entries = append(entries, ArtifactEntry{
				ID:             o.ID,
				DedupKey:       o.ID,
				StandaloneID:   o.StandaloneID,
				Kind:           o.Kind,
				Title:          o.Title,
				Description:    o.Description,
				RefType:        o.RefType,
				Ref:            o.Ref,
				AssetID:        o.AssetID,
				BlobID:         o.BlobID,
				Content:        o.Content,
				Filename:       o.Filename,
				Mime:           o.Mime,
				Size:           o.Size,
				PreviewURL:     o.PreviewURL,
				Project:        o.Project,
				FolderPath:     o.FolderPath,
				Host:           o.Host,
				Source:         o.Source,
				SourceGroup:    o.SourceGroup,
				SourceRole:     o.SourceRole,
				Adopted:        o.Adopted,
				Tags:           NormalizeArtifactTags(o.Tags),
				Pinned:         o.Pinned,
				Final:          o.Final,
				Revision:       o.Revision,
				TaskRef:        o.TaskRef.Clone(),
				PrimaryItemID:  o.ItemID,
				PrimaryItem:    o.ItemTitle,
				QuestionID:     o.QuestionID,
				OptionKey:      o.OptionKey,
				ReferenceCount: 1,
				References:     []ArtifactReference{ref},
				CreatedAt:      o.CreatedAt,
				UpdatedAt:      o.UpdatedAt,
			})
		}
		return entries
	}

	// 默认按 blob_id 去重聚合；非 blob（如 url / inline / path）各自独立保留
	grouped := make(map[string]*ArtifactEntry, len(occs))
	var order []string

	for _, o := range occs {
		key := o.ID
		if o.BlobID != "" {
			key = "blob:" + o.BlobID
		}
		ref := occurrenceToReference(o)
		existing, exists := grouped[key]
		if !exists {
			entryID := o.ID
			if o.StandaloneID != "" {
				entryID = o.StandaloneID
			} else if o.BlobID != "" {
				entryID = o.BlobID
			}
			entry := &ArtifactEntry{
				ID:             entryID,
				DedupKey:       key,
				StandaloneID:   o.StandaloneID,
				Kind:           o.Kind,
				Title:          o.Title,
				Description:    o.Description,
				RefType:        o.RefType,
				Ref:            o.Ref,
				AssetID:        o.AssetID,
				BlobID:         o.BlobID,
				Content:        o.Content,
				Filename:       o.Filename,
				Mime:           o.Mime,
				Size:           o.Size,
				PreviewURL:     o.PreviewURL,
				Project:        o.Project,
				FolderPath:     o.FolderPath,
				Host:           o.Host,
				Source:         o.Source,
				SourceGroup:    o.SourceGroup,
				SourceRole:     o.SourceRole,
				Adopted:        o.Adopted,
				Tags:           NormalizeArtifactTags(o.Tags),
				Pinned:         o.Pinned,
				Final:          o.Final,
				Revision:       o.Revision,
				TaskRef:        o.TaskRef.Clone(),
				PrimaryItemID:  o.ItemID,
				PrimaryItem:    o.ItemTitle,
				QuestionID:     o.QuestionID,
				OptionKey:      o.OptionKey,
				ReferenceCount: 1,
				References:     []ArtifactReference{ref},
				CreatedAt:      o.CreatedAt,
				UpdatedAt:      o.UpdatedAt,
			}
			grouped[key] = entry
			order = append(order, key)
			continue
		}

		existing.References = append(existing.References, ref)
		existing.ReferenceCount = len(existing.References)
		if o.Pinned {
			existing.Pinned = true
		}
		if o.Final {
			existing.Final = true
		}
		if existing.TaskRef == nil && o.TaskRef != nil {
			existing.TaskRef = o.TaskRef.Clone()
		}
		if len(o.Tags) > 0 {
			existing.Tags = NormalizeArtifactTags(append(existing.Tags, o.Tags...))
		}
		if o.StandaloneID != "" && existing.StandaloneID == "" {
			existing.StandaloneID = o.StandaloneID
			existing.ID = o.StandaloneID
			if strings.TrimSpace(o.Title) != "" {
				existing.Title = o.Title
			}
			if strings.TrimSpace(o.Description) != "" {
				existing.Description = o.Description
			}
			if existing.FolderPath == "" && o.FolderPath != "" {
				existing.FolderPath = o.FolderPath
			}
		}
		if existing.FolderPath == "" && o.FolderPath != "" {
			existing.FolderPath = o.FolderPath
		}
		if existing.Project == "" && o.Project != "" {
			existing.Project = o.Project
		}
		if existing.Filename == "" && o.Filename != "" {
			existing.Filename = o.Filename
		}
		if existing.Mime == "" && o.Mime != "" {
			existing.Mime = o.Mime
		}
		if existing.Size == 0 && o.Size > 0 {
			existing.Size = o.Size
		}
		if existing.PrimaryItemID == "" && o.ItemID != "" {
			existing.PrimaryItemID = o.ItemID
			existing.PrimaryItem = o.ItemTitle
			existing.QuestionID = o.QuestionID
			existing.OptionKey = o.OptionKey
		}
		if adoptionPriority(o.Adopted) > adoptionPriority(existing.Adopted) {
			existing.Adopted = o.Adopted
		}
		if sourceGroupPriority(o.SourceGroup) > sourceGroupPriority(existing.SourceGroup) {
			existing.SourceGroup = o.SourceGroup
			existing.SourceRole = o.SourceRole
		}
		if o.CreatedAt.After(existing.CreatedAt) {
			existing.CreatedAt = o.CreatedAt
		}
		if o.UpdatedAt.After(existing.UpdatedAt) {
			existing.UpdatedAt = o.UpdatedAt
		}
	}

	entries := make([]ArtifactEntry, 0, len(order))
	for _, k := range order {
		entries = append(entries, *grouped[k])
	}
	return entries
}

func occurrenceToReference(o artifactOccurrence) ArtifactReference {
	return ArtifactReference{
		OccurrenceID: o.ID,
		SourceGroup:  o.SourceGroup,
		SourceRole:   o.SourceRole,
		StandaloneID: o.StandaloneID,
		ItemID:       o.ItemID,
		ItemTitle:    o.ItemTitle,
		ItemKind:     o.ItemKind,
		ItemStatus:   o.ItemStatus,
		QuestionID:   o.QuestionID,
		OptionKey:    o.OptionKey,
		Decision:     o.Decision,
		Adopted:      o.Adopted,
		Project:      o.Project,
		Host:         o.Host,
		TaskRef:      o.TaskRef.Clone(),
		CreatedAt:    o.CreatedAt,
	}
}

func toLowerSet(vals []string) map[string]struct{} {
	if len(vals) == 0 {
		return nil
	}
	set := make(map[string]struct{}, len(vals))
	for _, v := range vals {
		t := strings.ToLower(strings.TrimSpace(v))
		if t != "" {
			set[t] = struct{}{}
		}
	}
	if len(set) == 0 {
		return nil
	}
	return set
}

func artifactMatchesSearch(e ArtifactEntry, tokens []string) bool {
	if len(tokens) == 0 {
		return true
	}
	var b strings.Builder
	add := func(s string) {
		if s != "" {
			b.WriteString(strings.ToLower(s))
			b.WriteByte('\n')
		}
	}
	add(e.ID)
	add(e.StandaloneID)
	add(e.BlobID)
	add(e.Title)
	add(e.Description)
	add(e.Filename)
	add(e.Mime)
	add(e.Kind)
	add(e.Project)
	add(e.FolderPath)
	add(e.Host)
	add(e.PrimaryItemID)
	add(e.PrimaryItem)
	add(e.Roadmap)
	add(e.Milestone)
	appendTaskRefSearchTokens(add, e.TaskRef)
	for _, t := range e.Tags {
		add(t)
	}
	for _, ref := range e.References {
		add(ref.ItemID)
		add(ref.ItemTitle)
		add(ref.SourceRole)
		add(ref.Project)
		appendTaskRefSearchTokens(add, ref.TaskRef)
	}
	haystack := b.String()
	for _, tok := range tokens {
		if !strings.Contains(haystack, tok) {
			return false
		}
	}
	return true
}

func artifactMatchesTime(e ArtifactEntry, since, until *time.Time) bool {
	if since != nil && e.CreatedAt.Before(*since) {
		return false
	}
	if until != nil && e.CreatedAt.After(*until) {
		return false
	}
	return true
}

func artifactMatchesSourceGroups(e ArtifactEntry, groups map[string]struct{}) bool {
	if len(groups) == 0 {
		return true
	}
	if _, ok := groups[strings.ToLower(e.SourceGroup)]; ok {
		return true
	}
	for _, ref := range e.References {
		if _, ok := groups[strings.ToLower(ref.SourceGroup)]; ok {
			return true
		}
	}
	return false
}

func artifactMatchesProjects(e ArtifactEntry, projects map[string]struct{}) bool {
	if len(projects) == 0 {
		return true
	}
	if _, ok := projects[strings.ToLower(e.Project)]; ok {
		return true
	}
	for _, ref := range e.References {
		if _, ok := projects[strings.ToLower(ref.Project)]; ok {
			return true
		}
	}
	return false
}

func artifactMatchesTags(e ArtifactEntry, tags map[string]struct{}) bool {
	if len(tags) == 0 {
		return true
	}
	for _, t := range e.Tags {
		if _, ok := tags[strings.ToLower(t)]; ok {
			return true
		}
	}
	return false
}

func artifactMatchesAdopted(e ArtifactEntry, adopted map[string]struct{}) bool {
	if len(adopted) == 0 {
		return true
	}
	if _, ok := adopted[strings.ToLower(e.Adopted)]; ok {
		return true
	}
	return false
}

func artifactMatchesTaskRef(e ArtifactEntry, query *TaskRef) bool {
	if query == nil || query.IsEmpty() {
		return true
	}
	if TaskRefMatches(e.TaskRef, query) {
		return true
	}
	for _, ref := range e.References {
		if TaskRefMatches(ref.TaskRef, query) {
			return true
		}
	}
	return false
}

func resolveEntryTaskMeta(e *ArtifactEntry, resolver ArtifactTaskMetaResolver) {
	if resolver == nil || e == nil {
		return
	}
	if e.TaskRef != nil {
		if meta, ok := resolver(e.TaskRef); ok {
			e.Roadmap = strings.TrimSpace(meta.Roadmap)
			e.Milestone = strings.TrimSpace(meta.Milestone)
			return
		}
	}
	for _, ref := range e.References {
		if ref.TaskRef == nil {
			continue
		}
		if meta, ok := resolver(ref.TaskRef); ok {
			e.Roadmap = strings.TrimSpace(meta.Roadmap)
			e.Milestone = strings.TrimSpace(meta.Milestone)
			return
		}
	}
}

func artifactHasStandalone(e ArtifactEntry) bool {
	if e.StandaloneID != "" || strings.EqualFold(e.SourceGroup, ArtifactSourceStandalone) {
		return true
	}
	for _, ref := range e.References {
		if ref.StandaloneID != "" || strings.EqualFold(ref.SourceGroup, ArtifactSourceStandalone) {
			return true
		}
	}
	return false
}

func artifactHasReview(e ArtifactEntry) bool {
	if strings.EqualFold(e.SourceGroup, ArtifactSourceReview) || strings.EqualFold(e.SourceGroup, ArtifactSourceNote) {
		return true
	}
	for _, ref := range e.References {
		if strings.EqualFold(ref.SourceGroup, ArtifactSourceReview) || strings.EqualFold(ref.SourceGroup, ArtifactSourceNote) {
			return true
		}
	}
	return false
}

func artifactMatchesFolder(e ArtifactEntry, targetFolder string, exact bool) bool {
	if targetFolder == "" {
		return true
	}
	if !artifactHasStandalone(e) {
		return false
	}
	if targetFolder == ArtifactFolderUnfiled {
		return strings.TrimSpace(e.FolderPath) == ""
	}
	fp := strings.TrimSpace(e.FolderPath)
	if fp == "" {
		return false
	}
	if exact {
		return fp == targetFolder
	}
	return fp == targetFolder || strings.HasPrefix(fp, targetFolder+"/")
}

func sortFolderFacetCounts(m map[string]int) []ArtifactFacetCount {
	if len(m) == 0 {
		return []ArtifactFacetCount{}
	}
	out := make([]ArtifactFacetCount, 0, len(m))
	for name, count := range m {
		out = append(out, ArtifactFacetCount{Name: name, Count: count})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name
	})
	return out
}

// BuildArtifactList 聚合独立产物与审阅/提问投影产物，执行多维筛选、统计 facets 并分页返回。
func BuildArtifactList(
	standalone []*StandaloneArtifact,
	items []*Item,
	filter ArtifactFilter,
	resolver ArtifactBlobResolver,
) ArtifactListResult {
	all := buildAllArtifactEntries(standalone, items, filter.Dedup, resolver)
	if filter.TaskMetaResolver != nil {
		for i := range all {
			resolveEntryTaskMeta(&all[i], filter.TaskMetaResolver)
		}
	}

	kindSet := toLowerSet(filter.Kinds)
	sourceSet := toLowerSet(filter.SourceGroups)
	projectSet := toLowerSet(filter.Projects)
	tagSet := toLowerSet(filter.Tags)
	adoptedSet := toLowerSet(filter.Adopted)
	roadmapSet := toLowerSet(filter.Roadmaps)
	milestoneSet := toLowerSet(filter.Milestones)
	queryTokens := strings.Fields(strings.ToLower(strings.TrimSpace(filter.Query)))

	targetFolder := strings.TrimSpace(filter.FolderPath)
	if targetFolder != "" && targetFolder != ArtifactFolderUnfiled {
		if norm, err := NormalizeArtifactFolderPath(targetFolder); err == nil {
			targetFolder = norm
		}
	}

	facets := ArtifactFacets{
		ByKind:        map[string]int{},
		BySourceGroup: map[string]int{},
		ByAdopted:     map[string]int{},
	}
	projectCounts := map[string]int{}
	tagCounts := map[string]int{}
	roadmapCounts := map[string]int{}
	milestoneCounts := map[string]int{}
	folderCounts := map[string]int{}
	reviewProjectCounts := map[string]int{}

	// 预先注册所有持久化虚拟目录及其祖先，确保空目录在左侧目录树中稳定呈现
	for _, rawF := range filter.KnownFolders {
		norm, err := NormalizeArtifactFolderPath(rawF)
		if err != nil || norm == "" {
			continue
		}
		for _, anc := range ArtifactFolderAncestors(norm) {
			if _, exists := folderCounts[anc]; !exists {
				folderCounts[anc] = 0
			}
		}
	}

	var matched []ArtifactEntry
	for _, e := range all {
		// 先为左树累计全局目录分布与审阅按项目归集分布（不受当前目录/来源过滤影响）
		if artifactHasStandalone(e) {
			fp := strings.TrimSpace(e.FolderPath)
			if fp == "" {
				facets.UnfiledCount++
			} else {
				for _, anc := range ArtifactFolderAncestors(fp) {
					folderCounts[anc]++
				}
			}
		}
		if artifactHasReview(e) {
			proj := strings.TrimSpace(e.Project)
			if proj == "" {
				for _, ref := range e.References {
					if (strings.EqualFold(ref.SourceGroup, ArtifactSourceReview) || strings.EqualFold(ref.SourceGroup, ArtifactSourceNote)) && strings.TrimSpace(ref.Project) != "" {
						proj = strings.TrimSpace(ref.Project)
						break
					}
				}
			}
			reviewProjectCounts[proj]++
		}

		if filter.PinnedOnly && !e.Pinned {
			continue
		}
		if filter.FinalOnly && !e.Final {
			continue
		}
		if !artifactMatchesTaskRef(e, filter.TaskRef) {
			continue
		}
		if !artifactMatchesTime(e, filter.Since, filter.Until) {
			continue
		}
		if !artifactMatchesSearch(e, queryTokens) {
			continue
		}

		okKind := len(kindSet) == 0
		if !okKind {
			_, okKind = kindSet[strings.ToLower(e.Kind)]
		}
		okSource := artifactMatchesSourceGroups(e, sourceSet)
		okProject := artifactMatchesProjects(e, projectSet)
		okTag := artifactMatchesTags(e, tagSet)
		okAdopted := artifactMatchesAdopted(e, adoptedSet)
		okFolder := artifactMatchesFolder(e, targetFolder, filter.FolderExact)
		okRoadmap := len(roadmapSet) == 0
		if !okRoadmap {
			_, okRoadmap = roadmapSet[strings.ToLower(e.Roadmap)]
		}
		okMilestone := len(milestoneSet) == 0
		if !okMilestone {
			_, okMilestone = milestoneSet[strings.ToLower(e.Milestone)]
		}

		// 计算交叉 facets：每个维度排除自身筛选，让顶栏 Chip 和下拉计数器始终自然响应其他筛选器
		if okSource && okProject && okTag && okAdopted && okFolder && okRoadmap && okMilestone {
			facets.TotalAll++
			facets.TotalBytes += e.Size
			facets.ByKind[e.Kind]++
		}
		if okKind && okProject && okTag && okAdopted && okFolder && okRoadmap && okMilestone {
			facets.BySourceGroup[e.SourceGroup]++
		}
		if okKind && okSource && okProject && okTag && okFolder && okRoadmap && okMilestone {
			facets.ByAdopted[e.Adopted]++
		}
		if okKind && okSource && okTag && okAdopted && okFolder && okRoadmap && okMilestone && strings.TrimSpace(e.Project) != "" {
			projectCounts[e.Project]++
		}
		if okKind && okSource && okProject && okAdopted && okFolder && okRoadmap && okMilestone {
			for _, t := range e.Tags {
				tagCounts[t]++
			}
		}
		if okKind && okSource && okProject && okTag && okAdopted && okFolder && okMilestone && e.Roadmap != "" {
			roadmapCounts[e.Roadmap]++
		}
		if okKind && okSource && okProject && okTag && okAdopted && okFolder && okRoadmap && e.Milestone != "" {
			milestoneCounts[e.Milestone]++
		}

		if okKind && okSource && okProject && okTag && okAdopted && okFolder && okRoadmap && okMilestone {
			matched = append(matched, e)
		}
	}

	// 排序：默认置顶/定稿优先，其次按 sort 字段排序
	sortMode := strings.ToLower(strings.TrimSpace(filter.Sort))
	sort.SliceStable(matched, func(i, j int) bool {
		if matched[i].Pinned != matched[j].Pinned {
			return matched[i].Pinned
		}
		if matched[i].Final != matched[j].Final {
			return matched[i].Final
		}
		switch sortMode {
		case "oldest":
			if !matched[i].CreatedAt.Equal(matched[j].CreatedAt) {
				return matched[i].CreatedAt.Before(matched[j].CreatedAt)
			}
		case "size_desc":
			if matched[i].Size != matched[j].Size {
				return matched[i].Size > matched[j].Size
			}
		case "refs_desc":
			if matched[i].ReferenceCount != matched[j].ReferenceCount {
				return matched[i].ReferenceCount > matched[j].ReferenceCount
			}
		default: // newest
			if !matched[i].CreatedAt.Equal(matched[j].CreatedAt) {
				return matched[i].CreatedAt.After(matched[j].CreatedAt)
			}
		}
		return matched[i].ID > matched[j].ID
	})

	facets.Projects = sortFacetCounts(projectCounts)
	facets.Tags = sortFacetCounts(tagCounts)
	facets.Roadmaps = sortFacetCounts(roadmapCounts)
	facets.Milestones = sortFacetCounts(milestoneCounts)
	facets.Folders = sortFolderFacetCounts(folderCounts)
	facets.ReviewProjects = sortFacetCounts(reviewProjectCounts)

	total := len(matched)
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 200
	}
	if limit > 500 {
		limit = 500
	}
	if offset >= total {
		matched = []ArtifactEntry{}
	} else {
		end := offset + limit
		if end > total {
			end = total
		}
		matched = matched[offset:end]
	}

	return ArtifactListResult{
		Artifacts: matched,
		Total:     total,
		Dedup:     filter.Dedup,
		Facets:    facets,
	}
}

func sortFacetCounts(m map[string]int) []ArtifactFacetCount {
	if len(m) == 0 {
		return []ArtifactFacetCount{}
	}
	out := make([]ArtifactFacetCount, 0, len(m))
	for name, count := range m {
		out = append(out, ArtifactFacetCount{Name: name, Count: count})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// FindArtifact 按 ID、standalone_id、occurrence_id 或 blob_id 精准查找产物条目。
func FindArtifact(
	standalone []*StandaloneArtifact,
	items []*Item,
	id string,
	dedup bool,
	resolver ArtifactBlobResolver,
) (*ArtifactEntry, bool) {
	target := strings.TrimSpace(id)
	if target == "" {
		return nil, false
	}
	all := buildAllArtifactEntries(standalone, items, dedup, resolver)
	for i := range all {
		e := &all[i]
		if e.ID == target || e.StandaloneID == target || e.BlobID == target {
			cp := *e
			return &cp, true
		}
		for _, ref := range e.References {
			if ref.OccurrenceID == target || ref.StandaloneID == target {
				cp := *e
				return &cp, true
			}
		}
	}
	return nil, false
}
