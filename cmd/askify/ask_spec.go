package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/mudssky/agent-bench/internal/blob"
	"github.com/mudssky/agent-bench/internal/core"
)

// askMediaInput 兼容 Agent 常用的多种媒体写法：
// 1. 纯字符串简写："./before.png" 或 "https://example.com/preview"；
// 2. 结构化对象：{ "kind"|"type": "image", "file"|"url"|"ref": "./a.png", "content": "...", "label": "..." }。
type askMediaInput struct {
	Kind    string            `json:"kind,omitempty"`
	Type    string            `json:"type,omitempty"`
	Label   string            `json:"label,omitempty"`
	File    string            `json:"file,omitempty"`
	URL     string            `json:"url,omitempty"`
	RefType core.RefType      `json:"ref_type,omitempty"`
	Ref     string            `json:"ref,omitempty"`
	AssetID string            `json:"asset_id,omitempty"`
	Content string            `json:"content,omitempty"`
	Mime    string            `json:"mime,omitempty"`
	Meta    map[string]string `json:"meta,omitempty"`
}

func (m *askMediaInput) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		s = strings.TrimSpace(s)
		if strings.HasPrefix(strings.ToLower(s), "http://") || strings.HasPrefix(strings.ToLower(s), "https://") {
			m.URL = s
		} else {
			m.File = s
		}
		return nil
	}
	type rawMedia askMediaInput
	var obj rawMedia
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return err
	}
	*m = askMediaInput(obj)
	return nil
}

func (m *askMediaInput) toMediaAsset(baseDir string) (*core.MediaAsset, error) {
	if m == nil {
		return nil, nil
	}
	kind := strings.TrimSpace(m.Kind)
	if kind == "" {
		kind = strings.TrimSpace(m.Type)
	}
	asset := &core.MediaAsset{
		Kind:    kind,
		Label:   strings.TrimSpace(m.Label),
		RefType: m.RefType,
		Ref:     strings.TrimSpace(m.Ref),
		AssetID: strings.TrimSpace(m.AssetID),
		Content: m.Content,
		Mime:    strings.TrimSpace(m.Mime),
		Meta:    m.Meta,
	}

	fileRef := strings.TrimSpace(m.File)
	urlRef := strings.TrimSpace(m.URL)

	switch {
	case fileRef != "":
		if strings.HasPrefix(strings.ToLower(fileRef), "http://") || strings.HasPrefix(strings.ToLower(fileRef), "https://") {
			asset.RefType = core.RefURL
			asset.Ref = fileRef
		} else {
			resolved, err := resolveAskLocalPath(fileRef, baseDir)
			if err != nil {
				return nil, err
			}
			asset.RefType = core.RefPath
			asset.Ref = resolved
			if asset.Label == "" {
				asset.Label = filepath.Base(resolved)
			}
		}
	case urlRef != "":
		asset.RefType = core.RefURL
		asset.Ref = urlRef
	case asset.Ref != "":
		if asset.RefType == "" {
			asset.RefType = core.InferRefType(asset.Ref)
		}
		if asset.RefType == core.RefPath {
			resolved, err := resolveAskLocalPath(asset.Ref, baseDir)
			if err != nil {
				return nil, err
			}
			asset.Ref = resolved
			if asset.Label == "" {
				asset.Label = filepath.Base(resolved)
			}
		}
	case asset.Content != "":
		asset.RefType = core.RefInline
	default:
		return nil, fmt.Errorf("media asset requires one of file, url, ref, or content")
	}

	if asset.Kind == "" && asset.RefType == core.RefPath {
		if info, err := os.Stat(asset.Ref); err == nil && info.IsDir() {
			asset.Kind = "html"
		}
	}
	// 优先用原始路径（含真实扩展名）推断媒体类型，避免中文自定义 label 盖住扩展名
	hint := asset.Ref
	if hint == "" {
		hint = asset.Label
	}
	asset.Kind = core.InferMediaKind(asset.Kind, asset.Mime, hint, asset.RefType)
	if asset.Kind == "file" && asset.Label != "" && asset.Label != hint {
		asset.Kind = core.InferMediaKind("", asset.Mime, asset.Label, asset.RefType)
	}
	return asset, nil
}

func resolveAskLocalPath(rawPath, baseDir string) (string, error) {
	p := strings.TrimSpace(rawPath)
	if p == "" {
		return "", errors.New("empty local file path")
	}
	if !filepath.IsAbs(p) && baseDir != "" {
		p = filepath.Join(baseDir, p)
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("resolve local path %q: %w", rawPath, err)
	}
	return abs, nil
}

type askCompareInput struct {
	Before *askMediaInput `json:"before,omitempty"`
	After  *askMediaInput `json:"after,omitempty"`
}

func (c *askCompareInput) toAskCompare(baseDir string) (*core.AskCompare, error) {
	if c == nil || (c.Before == nil && c.After == nil) {
		return nil, nil
	}
	var out core.AskCompare
	if c.Before != nil {
		m, err := c.Before.toMediaAsset(baseDir)
		if err != nil {
			return nil, fmt.Errorf("compare.before: %w", err)
		}
		if m.Label == "" {
			m.Label = "改前 Before"
		}
		out.Before = m
	}
	if c.After != nil {
		m, err := c.After.toMediaAsset(baseDir)
		if err != nil {
			return nil, fmt.Errorf("compare.after: %w", err)
		}
		if m.Label == "" {
			m.Label = "改后 After"
		}
		out.After = m
	}
	return &out, nil
}

type askOptionInput struct {
	Key         string          `json:"key"`
	Label       string          `json:"label"`
	Desc        string          `json:"desc,omitempty"`
	Recommended bool            `json:"recommended,omitempty"`
	Preview     *askMediaInput  `json:"preview,omitempty"`
	Previews    []askMediaInput `json:"previews,omitempty"`
}

func (o askOptionInput) toAskOption(idx int, baseDir string) (core.AskOption, error) {
	opt := core.AskOption{
		Key:         strings.TrimSpace(o.Key),
		Label:       strings.TrimSpace(o.Label),
		Desc:        strings.TrimSpace(o.Desc),
		Recommended: o.Recommended,
	}
	if opt.Key == "" {
		opt.Key = fmt.Sprintf("opt-%d", idx+1)
	}
	if opt.Label == "" {
		opt.Label = opt.Key
	}
	if o.Preview != nil {
		m, err := o.Preview.toMediaAsset(baseDir)
		if err != nil {
			return core.AskOption{}, fmt.Errorf("option[%d] (%s) preview: %w", idx, opt.Key, err)
		}
		opt.Preview = m
	}
	if len(o.Previews) > 0 {
		opt.Previews = make([]core.MediaAsset, 0, len(o.Previews))
		for pi := range o.Previews {
			m, err := o.Previews[pi].toMediaAsset(baseDir)
			if err != nil {
				return core.AskOption{}, fmt.Errorf("option[%d] (%s) previews[%d]: %w", idx, opt.Key, pi, err)
			}
			opt.Previews = append(opt.Previews, *m)
		}
	}
	return opt, nil
}

type askQuestionInput struct {
	ID            string           `json:"id,omitempty"`
	Header        string           `json:"header,omitempty"`
	Question      string           `json:"question"`
	Options       []askOptionInput `json:"options,omitempty"`
	MultiSelect   bool             `json:"multi_select,omitempty"`
	AllowFreeText *bool            `json:"allow_free_text,omitempty"`
	Compare       *askCompareInput `json:"compare,omitempty"`
	Attachments   []askMediaInput  `json:"attachments,omitempty"`
}

func (q askQuestionInput) toAskQuestion(idx int, baseDir string) (core.AskQuestion, error) {
	allowFree := true
	if q.AllowFreeText != nil {
		allowFree = *q.AllowFreeText
	}
	out := core.AskQuestion{
		ID:            strings.TrimSpace(q.ID),
		Header:        strings.TrimSpace(q.Header),
		Question:      strings.TrimSpace(q.Question),
		MultiSelect:   q.MultiSelect,
		AllowFreeText: allowFree,
	}
	if out.ID == "" {
		out.ID = fmt.Sprintf("q%d", idx+1)
	}
	if q.Compare != nil {
		cmp, err := q.Compare.toAskCompare(baseDir)
		if err != nil {
			return core.AskQuestion{}, fmt.Errorf("questions[%d] (%s): %w", idx, out.ID, err)
		}
		out.Compare = cmp
	}
	if len(q.Attachments) > 0 {
		out.Attachments = make([]core.MediaAsset, 0, len(q.Attachments))
		for ai := range q.Attachments {
			m, err := q.Attachments[ai].toMediaAsset(baseDir)
			if err != nil {
				return core.AskQuestion{}, fmt.Errorf("questions[%d] (%s) attachments[%d]: %w", idx, out.ID, ai, err)
			}
			out.Attachments = append(out.Attachments, *m)
		}
	}
	if len(q.Options) > 0 {
		out.Options = make([]core.AskOption, 0, len(q.Options))
		for oi, rawOpt := range q.Options {
			opt, err := rawOpt.toAskOption(oi, baseDir)
			if err != nil {
				return core.AskQuestion{}, fmt.Errorf("questions[%d] (%s) %w", idx, out.ID, err)
			}
			out.Options = append(out.Options, opt)
		}
	}
	return out, nil
}

// askJSONInput 是 `abench ask --json` 与 MCP `agent_bench_ask` 同构的输入载荷。
type askJSONInput struct {
	Title              string             `json:"title,omitempty"`
	Question           string             `json:"question,omitempty"`
	Summary            string             `json:"summary,omitempty"`
	Project            string             `json:"project,omitempty"`
	Source             string             `json:"source,omitempty"`
	Priority           string             `json:"priority,omitempty"`
	Batch              string             `json:"batch,omitempty"`
	SessionKey         string             `json:"session_key,omitempty"`
	RequireHuman       bool               `json:"require_human,omitempty"`
	Wait               *bool              `json:"wait,omitempty"`
	MultiSelect        bool               `json:"multi_select,omitempty"`
	AllowFreeText      *bool              `json:"allow_free_text,omitempty"`
	TimeoutSeconds     int                `json:"timeout_seconds,omitempty"`
	AutoTimeoutSeconds int                `json:"auto_timeout_seconds,omitempty"`
	OnTimeout          string             `json:"on_timeout,omitempty"`
	Options            []askOptionInput   `json:"options,omitempty"`
	Questions          []askQuestionInput `json:"questions,omitempty"`
	Compare            *askCompareInput   `json:"compare,omitempty"`
	Attachments        []askMediaInput    `json:"attachments,omitempty"`
}

func readAskJSONInput(specPath string, stdin io.Reader) (*askJSONInput, string, error) {
	var raw []byte
	var err error
	baseDir := ""

	if strings.TrimSpace(specPath) == "-" {
		raw, err = io.ReadAll(io.LimitReader(stdin, 2*1024*1024))
		if err != nil {
			return nil, "", fmt.Errorf("read ask JSON from stdin: %w", err)
		}
		baseDir, _ = os.Getwd()
	} else {
		abs, absErr := filepath.Abs(specPath)
		if absErr != nil {
			return nil, "", fmt.Errorf("resolve ask JSON path %q: %w", specPath, absErr)
		}
		raw, err = os.ReadFile(abs)
		if err != nil {
			return nil, "", fmt.Errorf("read ask JSON file %q: %w", specPath, err)
		}
		baseDir = filepath.Dir(abs)
	}

	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, "", errors.New("ask JSON input is empty (hint: pipe JSON via `abench ask --json - <<'EOF' ... EOF`)")
	}

	var parsed askJSONInput
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, "", fmt.Errorf("invalid ask JSON syntax: %w (hint: check quotes/commas or run `abench guide ask`)", err)
	}
	return &parsed, baseDir, nil
}

// collectAskLocalMediaRefs 收集 AskSpec 内所有指向本机路径的 MediaAsset 指针，
// 便于统一走 Blob/S3 自动上传或 --serve-assets 临时 Range 代理。
func collectAskLocalMediaRefs(spec *core.AskSpec) []*core.MediaAsset {
	if spec == nil {
		return nil
	}
	var refs []*core.MediaAsset
	addMedia := func(m *core.MediaAsset) {
		if m != nil && m.RefType == core.RefPath && strings.TrimSpace(m.Ref) != "" {
			refs = append(refs, m)
		}
	}
	addSlice := func(list []core.MediaAsset) {
		for i := range list {
			addMedia(&list[i])
		}
	}
	addOptions := func(opts []core.AskOption) {
		for i := range opts {
			addMedia(opts[i].Preview)
			addSlice(opts[i].Previews)
		}
	}
	if spec.Compare != nil {
		addMedia(spec.Compare.Before)
		addMedia(spec.Compare.After)
	}
	addSlice(spec.Attachments)
	addOptions(spec.Options)
	for qi := range spec.Questions {
		q := &spec.Questions[qi]
		if q.Compare != nil {
			addMedia(q.Compare.Before)
			addMedia(q.Compare.After)
		}
		addSlice(q.Attachments)
		addOptions(q.Options)
	}
	return refs
}

// prepareAskLocalAssets 为 AskSpec 中的所有本机文件资产执行上传或临时 Range 代理。
func prepareAskLocalAssets(
	ctx context.Context,
	client *apiClient,
	spec *core.AskSpec,
	serveAssets bool,
	serveHost string,
	localRef bool,
	forceUpload bool,
	stderr io.Writer,
) (*ephemeralAssetServer, bool, error) {
	refs := collectAskLocalMediaRefs(spec)
	if len(refs) == 0 {
		return nil, false, nil
	}

	if serveAssets {
		paths := make([]string, len(refs))
		for i, m := range refs {
			paths[i] = m.Ref
		}
		advHost := detectAdvertiseHost(serveHost, client.baseURL)
		assetSrv, urls, err := startEphemeralAssetServer(advHost, paths)
		if err != nil {
			return nil, false, fmt.Errorf("start ephemeral asset server: %w", err)
		}
		for i, m := range refs {
			if m.Label == "" {
				m.Label = filepath.Base(m.Ref)
			}
			m.RefType = core.RefURL
			m.Ref = urls[i]
			m.AssetID = ""
		}
		fmt.Fprintf(stderr, "serving %d ephemeral asset(s) at %s (auto-stops after answer)\n", len(paths), assetSrv.baseURL)
		return assetSrv, true, nil
	}

	if localRef {
		return nil, false, nil
	}

	// 默认模式：自动上传到中心服务端 / S3 预签名直传，并按同路径去重避免重复上传。
	uploadedByPath := make(map[string]*blob.Meta, len(refs))
	for _, m := range refs {
		localPath := m.Ref
		meta, ok := uploadedByPath[localPath]
		if !ok {
			var err error
			meta, err = client.uploadLocalPath(ctx, localPath, forceUpload)
			if err != nil {
				return nil, false, fmt.Errorf("upload ask media %q (%s): %w", m.Label, localPath, err)
			}
			uploadedByPath[localPath] = meta
		}
		if m.Label == "" {
			m.Label = filepath.Base(localPath)
		}
		if m.Mime == "" && meta.ContentType != "" {
			m.Mime = meta.ContentType
		}
		if meta.Kind == blob.KindArchive && (m.Kind == "" || m.Kind == "file") {
			m.Kind = "html"
		} else if (m.Kind == "" || m.Kind == "file") && m.Mime != "" {
			m.Kind = core.InferMediaKind("", m.Mime, filepath.Base(localPath), core.RefBlob)
		}
		m.RefType = core.RefBlob
		m.Ref = meta.ID
		m.AssetID = meta.ID
	}
	return nil, false, nil
}
