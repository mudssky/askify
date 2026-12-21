package core

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

const (
	// AskOnTimeoutWait 表示仅展示倒计时参考或不自动放行，始终等待人工回复。
	AskOnTimeoutWait = "wait"
	// AskOnTimeoutAutoRecommended 表示超时无人交互时自动按推荐项（无推荐则回退首项）放行。
	AskOnTimeoutAutoRecommended = "auto_recommended"
	// AskOnTimeoutAutoFirst 表示超时无人交互时自动按首项放行。
	AskOnTimeoutAutoFirst = "auto_first"
)

// MediaAsset 描述统一可扩展的异构媒体块（图片、HTML 原型、Markdown、代码、视频、音频、3D 模型或文件），
// 供整卡附件、题级对比/附件与选项级预览共同复用，避免为每种格式硬编码零散字段。
type MediaAsset struct {
	Kind    string            `json:"kind,omitempty"` // image | html | markdown | code | video | audio | model | url | file
	Label   string            `json:"label,omitempty"`
	RefType RefType           `json:"ref_type,omitempty"`
	Ref     string            `json:"ref,omitempty"`
	AssetID string            `json:"asset_id,omitempty"`
	Content string            `json:"content,omitempty"`
	Mime    string            `json:"mime,omitempty"`
	Meta    map[string]string `json:"meta,omitempty"`
}

// Clone 返回 MediaAsset 的深拷贝。
func (m *MediaAsset) Clone() *MediaAsset {
	if m == nil {
		return nil
	}
	cp := *m
	if m.Meta != nil {
		cp.Meta = make(map[string]string, len(m.Meta))
		for k, v := range m.Meta {
			cp.Meta[k] = v
		}
	}
	return &cp
}

func cloneMediaSlice(in []MediaAsset) []MediaAsset {
	if len(in) == 0 {
		return nil
	}
	out := make([]MediaAsset, len(in))
	for i := range in {
		out[i] = *in[i].Clone()
	}
	return out
}

// AskCompare 表示改前 / 改后双图或双资产对照块。
type AskCompare struct {
	Before *MediaAsset `json:"before,omitempty"`
	After  *MediaAsset `json:"after,omitempty"`
}

// Clone 返回 AskCompare 的深拷贝。
func (c *AskCompare) Clone() *AskCompare {
	if c == nil {
		return nil
	}
	return &AskCompare{
		Before: c.Before.Clone(),
		After:  c.After.Clone(),
	}
}

// AskQuestion 表示结构化连问中的单道题目。
type AskQuestion struct {
	ID            string       `json:"id"`
	Header        string       `json:"header,omitempty"`
	Question      string       `json:"question"`
	Options       []AskOption  `json:"options,omitempty"`
	MultiSelect   bool         `json:"multi_select,omitempty"`
	AllowFreeText bool         `json:"allow_free_text,omitempty"`
	Compare       *AskCompare  `json:"compare,omitempty"`
	Attachments   []MediaAsset `json:"attachments,omitempty"`
}

// Clone 返回 AskOption 的深拷贝。
func (o AskOption) Clone() AskOption {
	cp := o
	cp.Preview = o.Preview.Clone()
	cp.Previews = cloneMediaSlice(o.Previews)
	return cp
}

// EffectivePreviews 统一合并 Preview 单对象与 Previews 数组，兼容简写与多附件预览。
func (o AskOption) EffectivePreviews() []MediaAsset {
	if len(o.Previews) > 0 {
		return o.Previews
	}
	if o.Preview != nil {
		return []MediaAsset{*o.Preview}
	}
	return nil
}

// Clone 返回 AskQuestion 的深拷贝。
func (q AskQuestion) Clone() AskQuestion {
	cp := q
	if len(q.Options) > 0 {
		cp.Options = make([]AskOption, len(q.Options))
		for i, o := range q.Options {
			cp.Options[i] = o.Clone()
		}
	}
	cp.Compare = q.Compare.Clone()
	cp.Attachments = cloneMediaSlice(q.Attachments)
	return cp
}

// Clone 返回 AskSpec 的深拷贝。
func (a *AskSpec) Clone() *AskSpec {
	if a == nil {
		return nil
	}
	cp := *a
	if len(a.Options) > 0 {
		cp.Options = make([]AskOption, len(a.Options))
		for i, o := range a.Options {
			cp.Options[i] = o.Clone()
		}
	}
	if len(a.Questions) > 0 {
		cp.Questions = make([]AskQuestion, len(a.Questions))
		for i, q := range a.Questions {
			cp.Questions[i] = q.Clone()
		}
	}
	cp.Attachments = cloneMediaSlice(a.Attachments)
	cp.Compare = a.Compare.Clone()
	if a.AutoDecideAt != nil {
		t := *a.AutoDecideAt
		cp.AutoDecideAt = &t
	}
	return &cp
}

func cloneQuestionAnswers(in map[string]QuestionAnswer) map[string]QuestionAnswer {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]QuestionAnswer, len(in))
	for k, v := range in {
		cp := QuestionAnswer{
			Note:        v.Note,
			Attachments: cloneMediaSlice(v.Attachments),
		}
		if len(v.Selected) > 0 {
			cp.Selected = append([]string(nil), v.Selected...)
		}
		out[k] = cp
	}
	return out
}

// Clone 返回 AskDraft 的深拷贝。
func (d *AskDraft) Clone() *AskDraft {
	if d == nil {
		return nil
	}
	return &AskDraft{
		Answers:      cloneQuestionAnswers(d.Answers),
		CurrentIndex: d.CurrentIndex,
		Comment:      d.Comment,
		UpdatedAt:    d.UpdatedAt,
	}
}

// IsValidAskOnTimeout 校验超时策略枚举是否合法。
func IsValidAskOnTimeout(v string) bool {
	switch strings.TrimSpace(v) {
	case "", AskOnTimeoutWait, AskOnTimeoutAutoRecommended, AskOnTimeoutAutoFirst:
		return true
	default:
		return false
	}
}

// EffectiveQuestions 将旧单题 AskSpec 与新多题连问统一归一化为题目切片，
// 供自动路由、超时兜底、全文索引与前端渲染共用同一份语义。
func (a *AskSpec) EffectiveQuestions(fallbackTitle string) []AskQuestion {
	if a == nil {
		return nil
	}
	if len(a.Questions) > 0 {
		return a.Questions
	}
	qText := strings.TrimSpace(fallbackTitle)
	if qText == "" {
		qText = "请确认"
	}
	return []AskQuestion{
		{
			ID:            "q1",
			Header:        "确认",
			Question:      qText,
			Options:       a.Options,
			MultiSelect:   a.MultiSelect,
			AllowFreeText: a.AllowFreeText,
			Compare:       a.Compare,
			Attachments:   a.Attachments,
		},
	}
}

// InferMediaKind 根据显式 kind、MIME 或文件名扩展名推断异构媒体类型。
func InferMediaKind(explicitKind, mime, refOrName string, refType RefType) string {
	k := strings.ToLower(strings.TrimSpace(explicitKind))
	switch k {
	case "image", "html", "markdown", "code", "pdf", "table", "office", "video", "audio", "model", "url", "file":
		return k
	case "md":
		return "markdown"
	case "img":
		return "image"
	case "3d", "glb", "gltf":
		return "model"
	case "csv", "tsv", "excel", "xlsx", "xls", "spreadsheet":
		return "table"
	case "word", "docx", "doc", "ppt", "pptx", "slides", "document":
		return "office"
	}
	m := strings.ToLower(strings.TrimSpace(mime))
	switch {
	case strings.HasPrefix(m, "image/"):
		return "image"
	case strings.HasPrefix(m, "video/"):
		return "video"
	case strings.HasPrefix(m, "audio/"):
		return "audio"
	case strings.Contains(m, "text/html"):
		return "html"
	case strings.Contains(m, "markdown"):
		return "markdown"
	case strings.Contains(m, "application/pdf"):
		return "pdf"
	case strings.Contains(m, "text/csv") || strings.Contains(m, "text/tab-separated-values") ||
		strings.Contains(m, "spreadsheetml") || strings.Contains(m, "ms-excel"):
		return "table"
	case strings.Contains(m, "wordprocessingml") || strings.Contains(m, "msword") ||
		strings.Contains(m, "presentationml") || strings.Contains(m, "ms-powerpoint"):
		return "office"
	case strings.HasPrefix(m, "model/"):
		return "model"
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(refOrName)))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".avif", ".bmp":
		return "image"
	case ".html", ".htm":
		return "html"
	case ".md", ".markdown", ".mdx":
		return "markdown"
	case ".pdf":
		return "pdf"
	case ".csv", ".tsv", ".xlsx", ".xls":
		return "table"
	case ".docx", ".doc", ".pptx", ".ppt":
		return "office"
	case ".mp4", ".webm", ".mov", ".m4v", ".ogv":
		return "video"
	case ".mp3", ".wav", ".ogg", ".m4a", ".flac", ".aac":
		return "audio"
	case ".glb", ".gltf", ".obj", ".stl", ".usdz":
		return "model"
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".py", ".rs", ".json", ".yaml", ".yml", ".toml", ".css", ".sql", ".sh", ".diff", ".patch":
		return "code"
	}
	if refType == RefURL {
		return "url"
	}
	if refType == RefInline {
		return "markdown"
	}
	return "file"
}

// normalizeAskSpec 规范化并校验 AskSpec（兼容单题、连问、异构媒体、对比图与异步超时设置）。
func normalizeAskSpec(in *AskSpec, itemTitle string, requireHuman bool, now time.Time) (*AskSpec, error) {
	if in == nil {
		return &AskSpec{AllowFreeText: true}, nil
	}
	cp := in.Clone()
	cp.OnTimeout = strings.TrimSpace(cp.OnTimeout)
	if !IsValidAskOnTimeout(cp.OnTimeout) {
		return nil, fmt.Errorf("%w: invalid ask on_timeout %q", ErrInvalidInput, cp.OnTimeout)
	}
	if cp.TimeoutSeconds < 0 {
		return nil, fmt.Errorf("%w: ask timeout_seconds must be >= 0", ErrInvalidInput)
	}
	if cp.TimeoutSeconds > 24*3600 {
		return nil, fmt.Errorf("%w: ask timeout_seconds exceeds 24h limit", ErrInvalidInput)
	}

	assetCounter := 0
	usedAssetIDs := make(map[string]bool)
	normMedia := func(m *MediaAsset, fallbackLabel string) error {
		if m == nil {
			return nil
		}
		m.Label = strings.TrimSpace(m.Label)
		m.Ref = strings.TrimSpace(m.Ref)
		m.Mime = strings.TrimSpace(m.Mime)
		if m.RefType == "" {
			if m.Ref != "" {
				m.RefType = InferRefType(m.Ref)
			} else if m.Content != "" {
				m.RefType = RefInline
			}
		}
		if m.RefType != "" && !m.RefType.IsValid() {
			return fmt.Errorf("%w: invalid media ref_type %q", ErrInvalidInput, m.RefType)
		}
		switch m.RefType {
		case RefURL:
			if err := ValidateURLRef(m.Ref); err != nil {
				return err
			}
		case RefPath:
			if m.Ref == "" {
				return fmt.Errorf("%w: media path ref is empty", ErrInvalidInput)
			}
			m.AssetID = strings.TrimSpace(m.AssetID)
			if m.AssetID == "" || usedAssetIDs[m.AssetID] {
				for {
					assetCounter++
					candID := fmt.Sprintf("ask-asset-%d", assetCounter)
					if !usedAssetIDs[candID] {
						m.AssetID = candID
						break
					}
				}
			}
			usedAssetIDs[m.AssetID] = true
		case RefBlob:
			if m.Ref == "" {
				return fmt.Errorf("%w: media blob ref is empty", ErrInvalidInput)
			}
			if m.AssetID == "" {
				m.AssetID = m.Ref
			}
		case RefInline:
			if m.Content == "" && m.Ref != "" {
				m.Content = m.Ref
			}
			if m.Content == "" {
				return fmt.Errorf("%w: inline media content is empty", ErrInvalidInput)
			}
		default:
			return fmt.Errorf("%w: media asset requires ref or content", ErrInvalidInput)
		}
		// 若显式 kind 为空或宽泛的 "file"，优先用 MIME 和路径/名称后缀进一步精确推断，
		// 避免给图片/Markdown 配上无后缀中文 label 时退化成普通 file。
		kindIn := m.Kind
		if strings.EqualFold(strings.TrimSpace(kindIn), "file") {
			kindIn = ""
		}
		refHint := m.Ref
		if m.RefType == RefBlob || refHint == "" {
			refHint = m.Label
		}
		m.Kind = InferMediaKind(kindIn, m.Mime, refHint, m.RefType)
		if m.Kind == "file" && m.Label != "" && m.Label != refHint {
			m.Kind = InferMediaKind("", m.Mime, m.Label, m.RefType)
		}
		if m.Label == "" {
			if fallbackLabel != "" {
				m.Label = fallbackLabel
			} else if m.RefType == RefPath {
				m.Label = filepath.Base(m.Ref)
			} else {
				m.Label = m.Kind
			}
		}
		return nil
	}

	normOption := func(opt *AskOption, idx int) error {
		opt.Key = strings.TrimSpace(opt.Key)
		opt.Label = strings.TrimSpace(opt.Label)
		opt.Desc = strings.TrimSpace(opt.Desc)
		if opt.Key == "" {
			opt.Key = fmt.Sprintf("opt-%d", idx+1)
		}
		if opt.Label == "" {
			opt.Label = opt.Key
		}
		if opt.Preview != nil {
			if err := normMedia(opt.Preview, opt.Label); err != nil {
				return err
			}
		}
		for pi := range opt.Previews {
			if err := normMedia(&opt.Previews[pi], opt.Label); err != nil {
				return err
			}
		}
		// 若只填了 Preview 单对象，保持 Preview 原样；若同时填了 Previews，以 Previews 为主
		if len(opt.Previews) > 0 && opt.Preview != nil {
			opt.Preview = nil
		}
		return nil
	}

	// 规范化整卡级媒体与对比块
	if cp.Compare != nil {
		if cp.Compare.Before == nil && cp.Compare.After == nil {
			cp.Compare = nil
		} else {
			if err := normMedia(cp.Compare.Before, "改前 Before"); err != nil {
				return nil, err
			}
			if err := normMedia(cp.Compare.After, "改后 After"); err != nil {
				return nil, err
			}
		}
	}
	for i := range cp.Attachments {
		if err := normMedia(&cp.Attachments[i], fmt.Sprintf("附件 %d", i+1)); err != nil {
			return nil, err
		}
	}

	// 若提供了多题连问
	if len(cp.Questions) > 0 {
		seenQIDs := make(map[string]bool, len(cp.Questions))
		for qi := range cp.Questions {
			q := &cp.Questions[qi]
			q.ID = strings.TrimSpace(q.ID)
			if q.ID == "" || seenQIDs[q.ID] {
				q.ID = fmt.Sprintf("q%d", qi+1)
			}
			seenQIDs[q.ID] = true
			q.Header = strings.TrimSpace(q.Header)
			q.Question = strings.TrimSpace(q.Question)
			if q.Question == "" {
				if q.Header != "" {
					q.Question = q.Header
				} else {
					q.Question = itemTitle
				}
			}
			if q.Header == "" {
				q.Header = fmt.Sprintf("问题 %d", qi+1)
			}
			if q.Compare != nil {
				if q.Compare.Before == nil && q.Compare.After == nil {
					q.Compare = nil
				} else {
					if err := normMedia(q.Compare.Before, "改前 Before"); err != nil {
						return nil, err
					}
					if err := normMedia(q.Compare.After, "改后 After"); err != nil {
						return nil, err
					}
				}
			}
			for ai := range q.Attachments {
				if err := normMedia(&q.Attachments[ai], fmt.Sprintf("附件 %d", ai+1)); err != nil {
					return nil, err
				}
			}
			for oi := range q.Options {
				if err := normOption(&q.Options[oi], oi); err != nil {
					return nil, err
				}
			}
			// 题级携带对比或附件且未显式提供选项时，自动生成默认二元验收选项
			if len(q.Options) == 0 && (q.Compare != nil || len(q.Attachments) > 0) {
				q.Options = defaultAcceptanceOptions()
			}
			if len(q.Options) == 0 {
				q.AllowFreeText = true
			}
		}
		// 单题连问同步镜像到顶层 Options，保证旧版客户端/弹窗零感知兼容
		if len(cp.Questions) == 1 && len(cp.Options) == 0 {
			cp.Options = make([]AskOption, len(cp.Questions[0].Options))
			for i, o := range cp.Questions[0].Options {
				cp.Options[i] = o.Clone()
			}
			cp.MultiSelect = cp.Questions[0].MultiSelect
			cp.AllowFreeText = cp.Questions[0].AllowFreeText
		}
	} else {
		for oi := range cp.Options {
			if err := normOption(&cp.Options[oi], oi); err != nil {
				return nil, err
			}
		}
		// 整卡携带 Compare 或 Attachments 且未显式提供选项时，自动生成默认二元验收选项，
		// 实现「一次 askify ask 即可完成改前/改后或异构产物验收」。
		if len(cp.Options) == 0 && (cp.Compare != nil || len(cp.Attachments) > 0) {
			cp.Options = defaultAcceptanceOptions()
			cp.AllowFreeText = true
		}
		if len(cp.Options) == 0 {
			cp.AllowFreeText = true
		}
	}

	// 计算服务端异步超时自动放行时间点（--require-human 硬性禁止超时自动放行）
	cp.AutoDecideAt = nil
	cp.TimeoutPaused = false
	if !requireHuman && cp.TimeoutSeconds > 0 {
		if cp.OnTimeout == "" {
			cp.OnTimeout = AskOnTimeoutAutoRecommended
		}
		if cp.OnTimeout == AskOnTimeoutAutoRecommended || cp.OnTimeout == AskOnTimeoutAutoFirst {
			at := now.UTC().Add(time.Duration(cp.TimeoutSeconds) * time.Second)
			cp.AutoDecideAt = &at
		}
	}

	return cp, nil
}

func defaultAcceptanceOptions() []AskOption {
	return []AskOption{
		{
			Key:         "approved",
			Label:       "验收通过（推荐）",
			Desc:        "视觉效果与产物内容符合预期，继续下一步",
			Recommended: true,
		},
		{
			Key:   "changes_requested",
			Label: "打回修改",
			Desc:  "附带备注指出需要微调的细节，Agent 立即返工",
		},
	}
}

// BuildTimeoutAutoFeedback 按既定策略（auto_recommended 或 auto_first）为待审 Ask 构造超时自动放行回执。
func BuildTimeoutAutoFeedback(item *Item, now time.Time) *Feedback {
	if item == nil || item.Ask == nil {
		return nil
	}
	policy := item.Ask.OnTimeout
	if policy == "" {
		policy = AskOnTimeoutAutoRecommended
	}
	questions := item.Ask.EffectiveQuestions(item.Title)
	answers := make(map[string]QuestionAnswer, len(questions))
	var firstSelected []string

	for i, q := range questions {
		var picked []string
		// 若用户已有草稿选中项，优先尊重草稿；否则按推荐项或首项兜底
		if item.Draft != nil {
			if existing, ok := item.Draft.Answers[q.ID]; ok && len(existing.Selected) > 0 {
				picked = append([]string(nil), existing.Selected...)
			}
		}
		if len(picked) == 0 && len(q.Options) > 0 {
			if policy == AskOnTimeoutAutoRecommended {
				for _, opt := range q.Options {
					if opt.Recommended {
						picked = append(picked, opt.Key)
						if !q.MultiSelect {
							break
						}
					}
				}
			}
			if len(picked) == 0 {
				picked = []string{q.Options[0].Key}
			}
		}
		note := ""
		if item.Draft != nil {
			if existing, ok := item.Draft.Answers[q.ID]; ok {
				note = strings.TrimSpace(existing.Note)
			}
		}
		answers[q.ID] = QuestionAnswer{
			Selected: picked,
			Note:     note,
		}
		if i == 0 {
			firstSelected = picked
		}
	}

	return &Feedback{
		Decision:        StatusTimeoutAuto,
		AnsweredBy:      "timeout",
		SelectedOptions: firstSelected,
		Answers:         answers,
		Comment:         "无人响应超时，服务端已按默认推荐策略自动放行",
		DecidedAt:       now.UTC(),
	}
}
