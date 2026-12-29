package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/mudssky/askify/internal/adapters/workspace"
	"github.com/mudssky/askify/internal/core"
)

const (
	shareStatusActive    = "active"
	shareStatusLocked    = "locked"
	shareFilterAll       = "all"
	shareWorkspaceErrMsg = "workspace registry unavailable"
)

// publicDecisionRecap 脱敏后的历史 Ask 结案结论，仅在 mode=view 且允许展示结论时返回。
type publicDecisionRecap struct {
	Status      core.ItemStatus                `json:"status"`
	Winner      string                         `json:"winner,omitempty"`
	WinnerLabel string                         `json:"winner_label,omitempty"`
	Comment     string                         `json:"comment,omitempty"`
	Answers     map[string]core.QuestionAnswer `json:"answers,omitempty"`
	DecidedAt   *time.Time                     `json:"decided_at,omitempty"`
}

// publicShareArtifact 公开只读页专用的脱敏产物对象（物理剥离 host/project/本地路径等敏感元数据）。
type publicShareArtifact struct {
	ID          string           `json:"id"`
	Title       string           `json:"title"`
	Description string           `json:"description,omitempty"`
	Kind        string           `json:"kind"`
	Filename    string           `json:"filename,omitempty"`
	Mime        string           `json:"mime,omitempty"`
	Size        int64            `json:"size,omitempty"`
	Tags        []string         `json:"tags,omitempty"`
	CreatedAt   time.Time        `json:"created_at"`
	Media       publicMediaAsset `json:"media"`
}

// publicShareCompareBundle 多方案并排/卷帘对比快照公开载荷。
type publicShareCompareBundle struct {
	Title string                `json:"title"`
	Items []publicShareArtifact `json:"items"`
}

// publicTaskDoc 脱敏后的任务文档（仅保留相对文档名、标题与内容，不含宿主绝对路径）。
type publicTaskDoc struct {
	Path      string `json:"path"`
	Title     string `json:"title"`
	Content   string `json:"content"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

// publicTaskAskNode 任务决策流中的单个 Ask 节点（支持只读复盘或任务内投票）。
type publicTaskAskNode struct {
	Item    publicShareItem        `json:"item"`
	Summary *core.ShareVoteSummary `json:"summary,omitempty"`
	MyVote  *core.ShareVote        `json:"my_vote,omitempty"`
}

// publicShareTask 脱敏后的任务与整章决策流公开载荷（严格屏蔽外部私有 Issue 源）。
type publicShareTask struct {
	ID          string                `json:"id"`
	Title       string                `json:"title"`
	Status      string                `json:"status"`
	Priority    string                `json:"priority,omitempty"`
	Description string                `json:"description,omitempty"`
	Roadmap     string                `json:"roadmap,omitempty"`
	Milestone   string                `json:"milestone,omitempty"`
	Labels      []string              `json:"labels,omitempty"`
	Docs        []publicTaskDoc       `json:"docs,omitempty"`
	Artifacts   []publicShareArtifact `json:"artifacts,omitempty"`
	Asks        []publicTaskAskNode   `json:"asks,omitempty"`
}

// isExternalPrivateTaskSource 判断任务是否来源于严禁公开分享的外部私有 Issue 跟踪器。
func isExternalPrivateTaskSource(sourceKind string) bool {
	switch strings.ToLower(strings.TrimSpace(sourceKind)) {
	case core.TaskRefKindGitHub, core.TaskRefKindGitLab, core.TaskRefKindGitea:
		return true
	default:
		return false
	}
}

func (s *Server) shareWorkspaceVisible(ownerID, workspaceID string) bool {
	if ownerID == "" {
		return true
	}
	for _, ws := range s.workspaces.List() {
		if ws.ID == workspaceID {
			return ws.Kind != workspace.FrameworkBuiltin || core.OwnerMatches(ws.OwnerUserID, ownerID)
		}
	}
	return false
}

func (s *Server) validateTaskShareRequest(ownerID, taskID string) (int, string) {
	if s.workspaces == nil {
		return http.StatusNotFound, shareWorkspaceErrMsg
	}
	detail, err := s.workspaces.GetTaskByID(strings.TrimSpace(taskID))
	if err != nil || detail == nil || detail.Task == nil || !s.shareWorkspaceVisible(ownerID, detail.Task.WorkspaceID) {
		return http.StatusNotFound, "task not found"
	}
	if isExternalPrivateTaskSource(detail.Task.SourceKind) {
		return http.StatusForbidden, "external private task sources cannot be shared publicly"
	}
	return 0, ""
}

func (s *Server) resolveShareTargetTitle(ctx context.Context, link *core.ShareLink) string {
	if link == nil {
		return ""
	}
	if title := strings.TrimSpace(link.Title); title != "" {
		return title
	}
	switch link.TargetKind {
	case core.ShareTargetAsk:
		if it, ok := s.store.GetItemForUser(link.OwnerUserID, link.TargetID); ok && it != nil {
			return it.Title
		}
	case core.ShareTargetArtifact:
		if entry, ok := s.store.GetArtifactForUser(link.OwnerUserID, link.TargetID, true, s.artifactBlobResolver(ctx)); ok {
			return entry.Title
		}
	case core.ShareTargetCompare:
		titles := make([]string, 0, len(link.CompareArtifactIDs))
		for _, cid := range link.CompareArtifactIDs {
			if entry, ok := s.store.GetArtifactForUser(link.OwnerUserID, cid, true, nil); ok && strings.TrimSpace(entry.Title) != "" {
				titles = append(titles, strings.TrimSpace(entry.Title))
			}
			if len(titles) >= 3 {
				break
			}
		}
		if len(titles) > 0 {
			return strings.Join(titles, " vs ")
		}
		return "Compare Snapshot"
	case core.ShareTargetTask:
		if s.workspaces != nil {
			if detail, err := s.workspaces.GetTaskByID(link.TargetID); err == nil && detail != nil && detail.Task != nil && s.shareWorkspaceVisible(link.OwnerUserID, detail.Task.WorkspaceID) {
				return detail.Task.Title
			}
		}
	}
	return link.TargetID
}

func shareLinkStatusCode(link *core.ShareLink, now time.Time) string {
	if link == nil {
		return "not_found"
	}
	if reason := link.InactiveReason(now); reason != "" {
		return reason
	}
	return shareStatusActive
}

func (s *Server) decorateShareLink(ctx context.Context, r *http.Request, link *core.ShareLink, passcode string, now time.Time) shareLinkWithURL {
	baseURL := s.buildShareBaseURL(r, link.ShortCode)
	return shareLinkWithURL{
		ShareLink:   link,
		ShareURL:    baseURL,
		DirectURL:   buildShareDirectURL(baseURL, passcode),
		Passcode:    passcode,
		TargetTitle: s.resolveShareTargetTitle(ctx, link),
		Status:      shareLinkStatusCode(link, now),
		Analytics:   s.store.GetShareLinkAnalytics(link.ID),
	}
}

func (s *Server) handleRenewShareLink(w http.ResponseWriter, r *http.Request) {
	shareID := strings.TrimSpace(r.PathValue("id"))
	if _, ok := s.requireOwnedShareLink(w, r, shareID); !ok {
		return
	}
	var req core.RenewShareLinkRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeJSONBody(r, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	link, err := s.store.RenewShareLink(shareID, req)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.decorateShareLink(r.Context(), r, link, "", time.Now().UTC()))
}

func (s *Server) handleBatchRevokeShareLinks(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	// 先校验整批，不能在遇到无权操作的链接前已经撤销了部分记录。
	if s.isMultiUser() {
		for _, id := range body.IDs {
			if _, ok := s.requireOwnedShareLink(w, r, strings.TrimSpace(id)); !ok {
				return
			}
		}
	}
	revoked, err := s.store.BatchRevokeShareLinks(body.IDs)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"revoked_count": len(revoked),
		"revoked_ids":   revoked,
	})
}

func (s *Server) handleGetShareAnalytics(w http.ResponseWriter, r *http.Request) {
	shareID := strings.TrimSpace(r.PathValue("id"))
	link, ok := s.requireOwnedShareLink(w, r, shareID)
	if !ok {
		return
	}
	now := time.Now().UTC()
	writeJSON(w, http.StatusOK, map[string]any{
		"share":     s.decorateShareLink(r.Context(), r, link, "", now),
		"analytics": s.store.GetShareLinkAnalytics(shareID),
		"visits":    s.store.ListShareVisits(shareID, 50),
	})
}

func ensureShareVisitorCookie(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(shareVoterCookieName); err == nil && strings.TrimSpace(c.Value) != "" {
		return strings.TrimSpace(c.Value)
	}
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	seed := hex.EncodeToString(buf)
	//nolint:gosec // G124: Secure dynamically mirrors TLS/X-Forwarded-Proto to keep LAN HTTP functional
	http.SetCookie(w, &http.Cookie{
		Name:     shareVoterCookieName,
		Value:    seed,
		Path:     "/api/share/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"),
		MaxAge:   90 * 24 * 3600,
	})
	return seed
}

func buildPublicDecisionRecap(it *core.Item) *publicDecisionRecap {
	if it == nil || it.Feedback == nil {
		return nil
	}
	fb := it.Feedback
	winnerLabel := ""
	if fb.Winner != "" {
		for _, c := range it.Candidates {
			if c.ID == fb.Winner {
				winnerLabel = c.Label
				break
			}
		}
	}
	var decidedAt *time.Time
	if !fb.DecidedAt.IsZero() {
		ts := fb.DecidedAt
		decidedAt = &ts
	}
	return &publicDecisionRecap{
		Status:      it.Status,
		Winner:      fb.Winner,
		WinnerLabel: winnerLabel,
		Comment:     fb.Comment,
		Answers:     fb.Answers,
		DecidedAt:   decidedAt,
	}
}

func artifactPublicAssetKey(entry core.ArtifactEntry) string {
	switch entry.RefType {
	case core.RefBlob:
		if strings.TrimSpace(entry.BlobID) != "" {
			return strings.TrimSpace(entry.BlobID)
		}
		if strings.TrimSpace(entry.Ref) != "" {
			return strings.TrimSpace(entry.Ref)
		}
	case core.RefPath:
		if strings.TrimSpace(entry.AssetID) != "" {
			return strings.TrimSpace(entry.AssetID)
		}
		if strings.TrimSpace(entry.ID) != "" {
			return strings.TrimSpace(entry.ID)
		}
	case core.RefURL, core.RefInline:
		return strings.TrimSpace(entry.ID)
	}
	return strings.TrimSpace(entry.ID)
}

func toPublicShareArtifact(shortCode string, entry core.ArtifactEntry) publicShareArtifact {
	assetKey := artifactPublicAssetKey(entry)
	media := publicMediaAsset{
		AssetID: assetKey,
		Kind:    entry.Kind,
		Label:   entry.Title,
		Mime:    entry.Mime,
		URL:     shareProxyMediaURL(shortCode, entry.RefType, assetKey, entry.Ref),
	}
	if entry.RefType == core.RefInline {
		media.Content = entry.Content
	}
	return publicShareArtifact{
		ID:          entry.ID,
		Title:       entry.Title,
		Description: entry.Description,
		Kind:        entry.Kind,
		Filename:    entry.Filename,
		Mime:        entry.Mime,
		Size:        entry.Size,
		Tags:        append([]string(nil), entry.Tags...),
		CreatedAt:   entry.CreatedAt,
		Media:       media,
	}
}

func (s *Server) populatePublicShareBody(r *http.Request, link *core.ShareLink, reason string, payload *publicSharePayload) {
	ctx := r.Context()
	switch link.TargetKind {
	case core.ShareTargetAsk:
		s.populatePublicAskPayload(r, link, reason, payload)
	case core.ShareTargetArtifact:
		if entry, ok := s.store.GetArtifactForUser(link.OwnerUserID, link.TargetID, true, s.artifactBlobResolver(ctx)); ok && entry != nil {
			art := toPublicShareArtifact(link.ShortCode, *entry)
			payload.Artifact = &art
		}
	case core.ShareTargetCompare:
		items := make([]publicShareArtifact, 0, len(link.CompareArtifactIDs))
		for _, cid := range link.CompareArtifactIDs {
			if entry, ok := s.store.GetArtifactForUser(link.OwnerUserID, cid, true, s.artifactBlobResolver(ctx)); ok && entry != nil {
				items = append(items, toPublicShareArtifact(link.ShortCode, *entry))
			}
		}
		payload.Compare = &publicShareCompareBundle{
			Title: s.resolveShareTargetTitle(ctx, link),
			Items: items,
		}
	case core.ShareTargetTask:
		payload.Task = s.buildPublicShareTask(r, link, reason)
	}
}

func (s *Server) populatePublicAskPayload(r *http.Request, link *core.ShareLink, reason string, payload *publicSharePayload) {
	it, found := s.store.GetItemForUser(link.OwnerUserID, link.TargetID)
	if !found || it == nil {
		return
	}
	pubItem := buildPublicShareItem(link.ShortCode, it)
	if link.Mode == core.ShareModeView && link.IncludeDecision {
		pubItem.Decision = buildPublicDecisionRecap(it)
	}
	payload.Item = pubItem
	if myVote := s.findGuestExistingVote(r, link, it.ID); myVote != nil {
		payload.MyVote = myVote
	}
	sum := s.store.GetItemShareSummary(it.ID)
	showSummary := link.ShowResultsBeforeVote || payload.MyVote != nil || reason == shareStatusLocked ||
		(link.Mode == core.ShareModeView && (sum.TotalVotes > 0 || sum.LatestSignoff != nil))
	if showSummary {
		payload.Summary = sanitizePublicSummary(sum)
	}
}

func (s *Server) buildPublicShareTask(r *http.Request, link *core.ShareLink, reason string) *publicShareTask {
	if s.workspaces == nil {
		return nil
	}
	detail, err := s.workspaces.GetTaskByID(link.TargetID)
	if err != nil || detail == nil || detail.Task == nil || !s.shareWorkspaceVisible(link.OwnerUserID, detail.Task.WorkspaceID) || isExternalPrivateTaskSource(detail.Task.SourceKind) {
		return nil
	}
	node := detail.Task
	out := &publicShareTask{
		ID:          node.ID,
		Title:       node.Title,
		Status:      node.Status,
		Priority:    node.Priority,
		Description: node.Description,
		Roadmap:     node.Roadmap,
		Milestone:   node.Milestone,
		Labels:      append([]string(nil), node.Labels...),
	}
	out.Docs = buildPublicTaskDocs(detail.Docs)

	taskRef := &core.TaskRef{
		WorkspaceID: node.WorkspaceID,
		TaskID:      node.ID,
	}
	links := s.store.GetTaskLinksForUser(link.OwnerUserID, taskRef, s.artifactBlobResolver(r.Context()), s.artifactTaskMetaResolver())
	for _, entry := range links.Artifacts {
		out.Artifacts = append(out.Artifacts, toPublicShareArtifact(link.ShortCode, entry))
	}
	for _, it := range links.Items {
		pubItem := buildPublicShareItem(link.ShortCode, it)
		if link.IncludeDecision || link.Mode == core.ShareModeView {
			pubItem.Decision = buildPublicDecisionRecap(it)
		}
		nodeItem := publicTaskAskNode{Item: *pubItem}
		if myVote := s.findGuestExistingVote(r, link, it.ID); myVote != nil {
			nodeItem.MyVote = myVote
		}
		sum := s.store.GetItemShareSummary(it.ID)
		if link.Mode == core.ShareModeView || link.ShowResultsBeforeVote || nodeItem.MyVote != nil || reason == shareStatusLocked {
			if sum.TotalVotes > 0 || sum.LatestSignoff != nil || link.Mode != core.ShareModeView {
				nodeItem.Summary = sanitizePublicSummary(sum)
			}
		}
		out.Asks = append(out.Asks, nodeItem)
	}
	return out
}

func buildPublicTaskDocs(docs []workspace.BuiltinTaskDoc) []publicTaskDoc {
	if len(docs) == 0 {
		return nil
	}
	out := make([]publicTaskDoc, 0, len(docs))
	for _, d := range docs {
		out = append(out, publicTaskDoc{
			Path:      d.Path,
			Title:     d.Title,
			Content:   d.Content,
			UpdatedAt: d.UpdatedAt,
		})
	}
	return out
}

func findSharedArtifactAsset(entry core.ArtifactEntry, assetID string) (core.RefType, string, bool) {
	if assetID == "" {
		return "", "", false
	}
	key := artifactPublicAssetKey(entry)
	if entry.RefType == core.RefBlob {
		blobRef := strings.TrimSpace(entry.BlobID)
		if blobRef == "" {
			blobRef = strings.TrimSpace(entry.Ref)
		}
		if blobRef != "" && (assetID == key || assetID == blobRef || assetID == entry.ID) {
			return core.RefBlob, blobRef, true
		}
	}
	if entry.RefType == core.RefPath && strings.TrimSpace(entry.Ref) != "" {
		if assetID == key || assetID == entry.AssetID || assetID == entry.ID {
			return core.RefPath, entry.Ref, true
		}
	}
	return "", "", false
}

// resolveSharedAsset 按当前分享链接的目标域严格校验媒体资产归属，彻底杜绝跨条目/跨产物枚举。
func (s *Server) resolveSharedAsset(ctx context.Context, link *core.ShareLink, assetID string) (core.RefType, string, bool) {
	switch link.TargetKind {
	case core.ShareTargetAsk:
		return s.resolveSharedAskAsset(link, assetID)
	case core.ShareTargetArtifact:
		return s.resolveSharedArtifactByID(ctx, link.OwnerUserID, link.TargetID, assetID)
	case core.ShareTargetCompare:
		return s.resolveSharedCompareAsset(ctx, link, assetID)
	case core.ShareTargetTask:
		return s.resolveSharedTaskAsset(ctx, link, assetID)
	default:
		return "", "", false
	}
}

func (s *Server) resolveSharedAskAsset(link *core.ShareLink, assetID string) (core.RefType, string, bool) {
	it, found := s.store.GetItemForUser(link.OwnerUserID, link.TargetID)
	if !found || it == nil {
		return "", "", false
	}
	return findSharedItemAsset(it, assetID)
}

func (s *Server) resolveSharedArtifactByID(ctx context.Context, ownerID, targetID, assetID string) (core.RefType, string, bool) {
	entry, found := s.store.GetArtifactForUser(ownerID, targetID, true, s.artifactBlobResolver(ctx))
	if !found || entry == nil {
		return "", "", false
	}
	return findSharedArtifactAsset(*entry, assetID)
}

func (s *Server) resolveSharedCompareAsset(ctx context.Context, link *core.ShareLink, assetID string) (core.RefType, string, bool) {
	for _, cid := range link.CompareArtifactIDs {
		if rt, rv, ok := s.resolveSharedArtifactByID(ctx, link.OwnerUserID, cid, assetID); ok {
			return rt, rv, true
		}
	}
	return "", "", false
}

func (s *Server) resolveSharedTaskAsset(ctx context.Context, link *core.ShareLink, assetID string) (core.RefType, string, bool) {
	if s.workspaces == nil {
		return "", "", false
	}
	detail, err := s.workspaces.GetTaskByID(link.TargetID)
	if err != nil || detail == nil || detail.Task == nil || !s.shareWorkspaceVisible(link.OwnerUserID, detail.Task.WorkspaceID) || isExternalPrivateTaskSource(detail.Task.SourceKind) {
		return "", "", false
	}
	links := s.store.GetTaskLinksForUser(link.OwnerUserID,
		&core.TaskRef{WorkspaceID: detail.Task.WorkspaceID, TaskID: detail.Task.ID},
		s.artifactBlobResolver(ctx),
		s.artifactTaskMetaResolver(),
	)
	for _, entry := range links.Artifacts {
		if rt, rv, ok := findSharedArtifactAsset(entry, assetID); ok {
			return rt, rv, true
		}
	}
	for _, it := range links.Items {
		if rt, rv, ok := findSharedItemAsset(it, assetID); ok {
			return rt, rv, true
		}
	}
	return "", "", false
}
