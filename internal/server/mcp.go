package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mudssky/askify/internal/adapters/workspace"
	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/core"
)

// mcpToolGroup 标识 Askify MCP 工具所属的功能分组（与设置页及 ?groups=... 对齐）。
type mcpToolGroup string

const (
	mcpErrorKey                    = "error"
	mcpGroupCore      mcpToolGroup = "core"
	mcpGroupArtifacts mcpToolGroup = "artifacts"
	mcpGroupTasks     mcpToolGroup = "tasks"
)

func mcpToolGroupOf(name string) mcpToolGroup {
	switch name {
	case "askify_push_artifact", "askify_list_artifacts":
		return mcpGroupArtifacts
	case "askify_task_links",
		"askify_workspace_create",
		"askify_roadmap_create",
		"askify_milestone_create",
		"askify_task_create",
		"askify_task_update",
		"askify_task_get",
		"askify_task_list",
		"askify_task_doc_set":
		return mcpGroupTasks
	default:
		return mcpGroupCore
	}
}

func mcpToolGroupMask(cfg core.MCPToolGroupsConfig) uint8 {
	var mask uint8
	if cfg.Core {
		mask |= 1 << 0
	}
	if cfg.Artifacts {
		mask |= 1 << 1
	}
	if cfg.Tasks {
		mask |= 1 << 2
	}
	return mask
}

func mcpGroupEnabled(cfg core.MCPToolGroupsConfig, g mcpToolGroup) bool {
	switch g {
	case mcpGroupArtifacts:
		return cfg.Artifacts
	case mcpGroupTasks:
		return cfg.Tasks
	default:
		return cfg.Core
	}
}

// initMCP 基于官方 github.com/modelcontextprotocol/go-sdk 初始化无状态 JSON 响应的 Streamable HTTP MCP 处理器。
func (s *Server) initMCP() {
	s.mcpServers = make(map[uint8]*mcp.Server)
	s.mcpHandler = mcp.NewStreamableHTTPHandler(
		s.resolveMCPServer,
		&mcp.StreamableHTTPOptions{
			Stateless:                  true,
			JSONResponse:               true,
			DisableLocalhostProtection: true,
		},
	)
}

func (s *Server) resolveMCPGroups(r *http.Request) core.MCPToolGroupsConfig {
	if r != nil {
		if override, ok := core.ParseMCPToolGroupsQuery(r.URL.Query().Get("groups")); ok && override != nil {
			return *override
		}
	}
	if s.store != nil {
		return s.store.GetMode().EffectiveMCPToolGroups()
	}
	return *core.DefaultMCPToolGroupsConfig()
}

func (s *Server) resolveMCPServer(r *http.Request) *mcp.Server {
	groups := s.resolveMCPGroups(r)
	mask := mcpToolGroupMask(groups)

	s.mcpServersMu.Lock()
	defer s.mcpServersMu.Unlock()
	if srv, ok := s.mcpServers[mask]; ok {
		return srv
	}
	srv := s.buildMCPServer(groups)
	s.mcpServers[mask] = srv
	return srv
}

func (s *Server) buildMCPServer(groups core.MCPToolGroupsConfig) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{
		Name:    core.MCPServerName,
		Version: s.version,
	}, nil)

	for _, def := range mcpToolDefinitions() {
		name, _ := def["name"].(string)
		if name == "" || !mcpGroupEnabled(groups, mcpToolGroupOf(name)) {
			continue
		}
		desc, _ := def["description"].(string)
		rawSchema, err := json.Marshal(def["inputSchema"])
		if err != nil {
			continue
		}
		toolName := name
		srv.AddTool(&mcp.Tool{
			Name:        toolName,
			Description: desc,
			InputSchema: json.RawMessage(rawSchema),
		}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var rawArgs json.RawMessage
			if req != nil && req.Params != nil {
				rawArgs = req.Params.Arguments
			}
			startedAt := time.Now()
			res, isErr := s.executeMCPTool(ctx, toolName, rawArgs)
			s.recordMCPTelemetry(ctx, toolName, rawArgs, res, isErr, time.Since(startedAt).Milliseconds())
			payloadBytes, marshalErr := json.MarshalIndent(res, "", "  ")
			if marshalErr != nil {
				payloadBytes = []byte(fmt.Sprintf(`{"error":%q}`, marshalErr.Error()))
				isErr = true
			}
			return &mcp.CallToolResult{
				Content: []mcp.Content{
					&mcp.TextContent{Text: string(payloadBytes)},
				},
				StructuredContent: res,
				IsError:           isErr,
			}, nil
		})
	}
	return srv
}

// handleMCPGet 兼容 Streamable HTTP 规范：携带 text/event-stream 时复用 SSE 事件流，否则返回 405。
func (s *Server) handleMCPGet(w http.ResponseWriter, r *http.Request) {
	if strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
		s.handleEvents(w, r)
		return
	}
	w.Header().Set("Allow", "POST, GET")
	writeJSONError(w, http.StatusMethodNotAllowed, "use POST /mcp for JSON-RPC requests or GET with Accept: text/event-stream")
}

// handleMCPPost 直接交由官方 MCP Go SDK 的 StreamableHTTPHandler 处理标准 Streamable HTTP 请求。
func (s *Server) handleMCPPost(w http.ResponseWriter, r *http.Request) {
	s.mcpHandler.ServeHTTP(w, r)
}

func (s *Server) executeMCPTool(ctx context.Context, name string, rawArgs json.RawMessage) (any, bool) {
	if s.isMultiUser() && s.ownerScopeFromContext(ctx) == "" {
		return map[string]string{mcpErrorKey: "missing user identity"}, true
	}
	if len(rawArgs) == 0 {
		rawArgs = []byte("{}")
	}

	switch name {
	case "askify_ask":
		var args struct {
			Title              string             `json:"title"`
			Question           string             `json:"question"`
			Summary            string             `json:"summary"`
			Options            []core.AskOption   `json:"options"`
			Questions          []core.AskQuestion `json:"questions"`
			Attachments        []core.MediaAsset  `json:"attachments"`
			Compare            *core.AskCompare   `json:"compare"`
			MultiSelect        bool               `json:"multi_select"`
			AllowFreeText      *bool              `json:"allow_free_text"`
			Project            string             `json:"project"`
			TaskRef            *core.TaskRef      `json:"task_ref"`
			Task               string             `json:"task"`
			Issue              string             `json:"issue"`
			SessionKey         string             `json:"session_key"`
			Batch              string             `json:"batch"`
			Priority           string             `json:"priority"`
			RequireHuman       bool               `json:"require_human"`
			Wait               *bool              `json:"wait"`
			TimeoutSeconds     int                `json:"timeout_seconds"`
			AutoTimeoutSeconds int                `json:"auto_timeout_seconds"`
			OnTimeout          string             `json:"on_timeout"`
			WaitTimeoutSeconds int                `json:"wait_timeout_seconds"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return map[string]string{"error": "invalid arguments: " + err.Error()}, true
		}
		allowFreeText := true
		if args.AllowFreeText != nil {
			allowFreeText = *args.AllowFreeText
		}
		shouldWait := true
		if args.Wait != nil {
			shouldWait = *args.Wait
		}
		title := strings.TrimSpace(args.Title)
		if title == "" {
			title = strings.TrimSpace(args.Question)
		}
		if title == "" && len(args.Questions) > 0 {
			title = strings.TrimSpace(args.Questions[0].Question)
			if title == "" {
				title = strings.TrimSpace(args.Questions[0].Header)
			}
		}

		// 若显式传入 auto_timeout_seconds 或 on_timeout，则将超时作为服务端异步自动放行计时；
		// wait 超时保持向后兼容，且确保不早于自动放行触发。
		autoTimeoutSec := args.AutoTimeoutSeconds
		waitTimeoutSec := args.WaitTimeoutSeconds
		if autoTimeoutSec == 0 && strings.TrimSpace(args.OnTimeout) != "" && args.TimeoutSeconds > 0 {
			autoTimeoutSec = args.TimeoutSeconds
		} else if waitTimeoutSec == 0 && args.TimeoutSeconds > 0 && strings.TrimSpace(args.OnTimeout) == "" {
			waitTimeoutSec = args.TimeoutSeconds
		}
		if waitTimeoutSec > 0 && autoTimeoutSec > 0 && waitTimeoutSec <= autoTimeoutSec {
			waitTimeoutSec = autoTimeoutSec + 15
		}

		resolvedTaskRef := s.enrichTaskRef(resolveTaskRefInput(args.TaskRef, args.Task, args.Issue))
		proj := strings.TrimSpace(args.Project)
		if proj == "" && resolvedTaskRef != nil && resolvedTaskRef.WorkspaceID != "" {
			proj = resolvedTaskRef.WorkspaceID
		}
		item, err := s.store.CreateItem(core.CreateItemRequest{
			OwnerUserID:  s.ownerScopeFromContext(ctx),
			Kind:         core.KindAsk,
			Title:        title,
			Summary:      args.Summary,
			Project:      proj,
			Source:       "mcp",
			SessionKey:   args.SessionKey,
			Batch:        args.Batch,
			Priority:     core.ItemPriority(args.Priority),
			RequireHuman: args.RequireHuman,
			TaskRef:      resolvedTaskRef,
			Ask: &core.AskSpec{
				Options:        args.Options,
				MultiSelect:    args.MultiSelect,
				AllowFreeText:  allowFreeText,
				Questions:      args.Questions,
				Attachments:    args.Attachments,
				Compare:        args.Compare,
				TimeoutSeconds: autoTimeoutSec,
				OnTimeout:      args.OnTimeout,
			},
		})
		if err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		if !shouldWait || item.Status.IsTerminal() {
			return s.withItemReviewURL(nil, item), false
		}
		return s.waitForMCPItem(ctx, item.ID, waitTimeoutSec)

	case "askify_push":
		var args struct {
			Kind           string            `json:"kind"`
			Title          string            `json:"title"`
			Summary        string            `json:"summary"`
			Project        string            `json:"project"`
			SessionKey     string            `json:"session_key"`
			Batch          string            `json:"batch"`
			Priority       string            `json:"priority"`
			RequireHuman   bool              `json:"require_human"`
			Candidates     []core.Candidate  `json:"candidates"`
			Files          []blob.MemoryFile `json:"files"`
			Entry          string            `json:"entry"`
			Wait           bool              `json:"wait"`
			TimeoutSeconds int               `json:"timeout_seconds"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return map[string]string{"error": "invalid arguments: " + err.Error()}, true
		}
		if len(args.Files) > 0 {
			ref, meta, upErr := s.uploadMCPMemoryFiles(ctx, args.Title, args.Files, args.Entry)
			if upErr != nil {
				return map[string]string{"error": upErr.Error()}, true
			}
			label := firstNonEmpty(strings.TrimSpace(args.Entry), meta.Filename, args.Title, "bundle")
			args.Candidates = append(args.Candidates, core.Candidate{
				ID:      fmt.Sprintf("bundle-%d", len(args.Candidates)+1),
				Label:   label,
				RefType: core.RefBlob,
				Ref:     ref,
				AssetID: ref,
			})
			if strings.TrimSpace(args.Kind) == "" {
				args.Kind = string(core.KindPrototype)
			}
		}
		kind := core.ItemKind(strings.TrimSpace(args.Kind))
		if kind == "" {
			kind = inferKindFromCandidates(args.Candidates)
		}
		item, err := s.store.CreateItem(core.CreateItemRequest{
			OwnerUserID:  s.ownerScopeFromContext(ctx),
			Kind:         kind,
			Title:        args.Title,
			Summary:      args.Summary,
			Project:      args.Project,
			Source:       "mcp",
			SessionKey:   args.SessionKey,
			Batch:        args.Batch,
			Priority:     core.ItemPriority(args.Priority),
			RequireHuman: args.RequireHuman,
			Candidates:   args.Candidates,
		})
		if err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		if !args.Wait || item.Status.IsTerminal() {
			return s.withItemReviewURL(nil, item), false
		}
		return s.waitForMCPItem(ctx, item.ID, args.TimeoutSeconds)

	case "askify_list":
		var args struct {
			Status     string `json:"status"`
			Project    string `json:"project"`
			Kind       string `json:"kind"`
			SessionKey string `json:"session_key"`
			Batch      string `json:"batch"`
			Query      string `json:"query"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return map[string]string{"error": "invalid arguments: " + err.Error()}, true
		}
		items := s.store.ListItems(core.ListFilter{
			OwnerUserID: s.ownerScopeFromContext(ctx),
			Status:      args.Status,
			Project:     args.Project,
			Kind:        args.Kind,
			SessionKey:  args.SessionKey,
			Batch:       args.Batch,
			Query:       args.Query,
		})
		return map[string]any{
			"items": items,
			"count": len(items),
		}, false

	case "askify_collect":
		var args struct {
			SessionKey string `json:"session_key"`
			Batch      string `json:"batch"`
			Project    string `json:"project"`
			Peek       bool   `json:"peek"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return map[string]string{"error": "invalid arguments: " + err.Error()}, true
		}
		items, err := s.store.CollectItems(core.ListFilter{
			OwnerUserID: s.ownerScopeFromContext(ctx),
			SessionKey:  args.SessionKey,
			Batch:       args.Batch,
			Project:     args.Project,
		}, !args.Peek)
		if err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		return map[string]any{
			"items": items,
			"count": len(items),
		}, false

	case "askify_reply":
		var args struct {
			ID         string                         `json:"id"`
			Decision   string                         `json:"decision"`
			Winner     string                         `json:"winner"`
			Answers    map[string]core.QuestionAnswer `json:"answers"`
			Starred    []string                       `json:"starred"`
			Eliminated []string                       `json:"eliminated"`
			Comment    string                         `json:"comment"`
			By         string                         `json:"by"`
			Escalate   bool                           `json:"escalate"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return map[string]string{"error": "invalid arguments: " + err.Error()}, true
		}
		if _, ok := s.store.GetItemForUser(s.ownerScopeFromContext(ctx), args.ID); !ok {
			return map[string]string{mcpErrorKey: "item not found"}, true
		}
		if args.Escalate {
			item, err := s.store.EscalateItem(args.ID, args.By, args.Comment)
			if err != nil {
				return map[string]string{"error": err.Error()}, true
			}
			return item, false
		}
		by := strings.TrimSpace(args.By)
		if by == "" {
			by = "agent:mcp"
		}
		item, err := s.store.SubmitFeedback(args.ID, core.Feedback{
			Decision:   core.ItemStatus(args.Decision),
			AnsweredBy: by,
			Winner:     args.Winner,
			Answers:    args.Answers,
			Starred:    args.Starred,
			Eliminated: args.Eliminated,
			Comment:    args.Comment,
		})
		if err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		return item, false

	case "askify_push_artifact":
		var args struct {
			core.CreateArtifactRequest
			Task  string            `json:"task"`
			Issue string            `json:"issue"`
			Files []blob.MemoryFile `json:"files"`
			Entry string            `json:"entry"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return map[string]string{"error": "invalid arguments: " + err.Error()}, true
		}
		if len(args.Files) > 0 {
			ref, meta, upErr := s.uploadMCPMemoryFiles(ctx, firstNonEmpty(args.Filename, args.Title), args.Files, args.Entry)
			if upErr != nil {
				return map[string]string{"error": upErr.Error()}, true
			}
			args.RefType = core.RefBlob
			args.Ref = ref
			applyBlobMetaToArtifactRequest(&args.CreateArtifactRequest, meta)
			if strings.TrimSpace(args.Kind) == "" {
				args.Kind = core.ArtifactKindHTML
			}
		}
		if strings.TrimSpace(args.Source) == "" {
			args.Source = "mcp"
		}
		args.TaskRef = s.enrichTaskRef(resolveTaskRefInput(args.TaskRef, args.Task, args.Issue))
		if strings.TrimSpace(args.Project) == "" && args.TaskRef != nil && args.TaskRef.WorkspaceID != "" {
			args.Project = args.TaskRef.WorkspaceID
		}
		if err := s.prepareCreateArtifactRequest(ctx, &args.CreateArtifactRequest); err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		args.OwnerUserID = s.ownerScopeFromContext(ctx)
		created, err := s.store.CreateArtifact(args.CreateArtifactRequest)
		if err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		return buildArtifactCreateResponse(created), false

	case "askify_list_artifacts":
		var args struct {
			Kind        string `json:"kind"`
			SourceGroup string `json:"source_group"`
			Project     string `json:"project"`
			Tag         string `json:"tag"`
			Adopted     string `json:"adopted"`
			Roadmap     string `json:"roadmap"`
			Milestone   string `json:"milestone"`
			FolderPath  string `json:"folder_path"`
			FolderExact bool   `json:"folder_exact"`
			Task        string `json:"task"`
			Query       string `json:"query"`
			Dedup       *bool  `json:"dedup"`
			Limit       int    `json:"limit"`
		}
		if len(rawArgs) > 0 && string(rawArgs) != "null" {
			if err := json.Unmarshal(rawArgs, &args); err != nil {
				return map[string]string{"error": "invalid arguments: " + err.Error()}, true
			}
		}
		dedup := true
		if args.Dedup != nil {
			dedup = *args.Dedup
		}
		var qTaskRef *core.TaskRef
		if strings.TrimSpace(args.Task) != "" {
			qTaskRef = s.enrichTaskRef(core.ParseTaskRefString(args.Task, false))
		}
		res := s.store.ListArtifacts(core.ArtifactFilter{
			OwnerUserID:      s.ownerScopeFromContext(ctx),
			Kinds:            splitCSVQuery([]string{args.Kind}),
			SourceGroups:     splitCSVQuery([]string{args.SourceGroup}),
			Projects:         splitCSVQuery([]string{args.Project}),
			Tags:             splitCSVQuery([]string{args.Tag}),
			Adopted:          splitCSVQuery([]string{args.Adopted}),
			Roadmaps:         splitCSVQuery([]string{args.Roadmap}),
			Milestones:       splitCSVQuery([]string{args.Milestone}),
			FolderPath:       strings.TrimSpace(args.FolderPath),
			FolderExact:      args.FolderExact,
			TaskRef:          qTaskRef,
			Query:            strings.TrimSpace(args.Query),
			Dedup:            dedup,
			Limit:            args.Limit,
			TaskMetaResolver: s.artifactTaskMetaResolver(),
		}, s.artifactBlobResolver(ctx))
		return res, false

	case "askify_task_links":
		var args struct {
			TaskID      string `json:"task_id"`
			WorkspaceID string `json:"workspace_id"`
			ExternalRef string `json:"external_ref"`
			URL         string `json:"url"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return map[string]string{"error": "invalid arguments: " + err.Error()}, true
		}
		ref := s.enrichTaskRef(&core.TaskRef{
			WorkspaceID: strings.TrimSpace(args.WorkspaceID),
			TaskID:      strings.TrimSpace(args.TaskID),
			ExternalRef: strings.TrimSpace(args.ExternalRef),
			URL:         strings.TrimSpace(args.URL),
		})
		if ref == nil {
			return map[string]string{"error": "task_id, external_ref, or url is required"}, true
		}
		return s.store.GetTaskLinksForUser(s.ownerScopeFromContext(ctx), ref, s.artifactBlobResolver(ctx), s.artifactTaskMetaResolver()), false

	case "askify_workspace_create":
		if s.workspaces == nil {
			return map[string]string{"error": "workspace registry unavailable"}, true
		}
		var args workspace.CreateBuiltinWorkspaceRequest
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return map[string]string{"error": "invalid arguments: " + err.Error()}, true
		}
		args.OwnerUserID = s.ownerScopeFromContext(ctx)
		ws, err := s.workspaces.CreateBuiltinWorkspace(args)
		if err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		return map[string]any{"workspace": ws}, false

	case "askify_roadmap_create":
		if s.workspaces == nil {
			return map[string]string{"error": "workspace registry unavailable"}, true
		}
		var args struct {
			WorkspaceID string `json:"workspace_id"`
			workspace.CreateBuiltinRoadmapRequest
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return map[string]string{"error": "invalid arguments: " + err.Error()}, true
		}
		rm, err := s.workspaces.CreateBuiltinRoadmap(args.WorkspaceID, args.CreateBuiltinRoadmapRequest)
		if err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		return map[string]any{"roadmap": rm}, false

	case "askify_milestone_create":
		if s.workspaces == nil {
			return map[string]string{"error": "workspace registry unavailable"}, true
		}
		var args struct {
			WorkspaceID string `json:"workspace_id"`
			RoadmapID   string `json:"roadmap_id"`
			workspace.CreateBuiltinMilestoneRequest
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return map[string]string{"error": "invalid arguments: " + err.Error()}, true
		}
		rm, err := s.workspaces.CreateBuiltinMilestone(args.WorkspaceID, args.RoadmapID, args.CreateBuiltinMilestoneRequest)
		if err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		return map[string]any{"roadmap": rm}, false

	case "askify_task_create":
		if s.workspaces == nil {
			return map[string]string{"error": "workspace registry unavailable"}, true
		}
		var args workspace.CreateBuiltinTaskRequest
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return map[string]string{"error": "invalid arguments: " + err.Error()}, true
		}
		detail, err := s.workspaces.CreateBuiltinTask(args.WorkspaceID, args)
		if err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		return detail, false

	case "askify_task_update":
		if s.workspaces == nil {
			return map[string]string{"error": "workspace registry unavailable"}, true
		}
		var args struct {
			TaskID string `json:"task_id"`
			workspace.UpdateBuiltinTaskRequest
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return map[string]string{"error": "invalid arguments: " + err.Error()}, true
		}
		detail, err := s.workspaces.UpdateBuiltinTask(args.TaskID, args.UpdateBuiltinTaskRequest)
		if err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		return detail, false

	case "askify_task_get":
		if s.workspaces == nil {
			return map[string]string{"error": "workspace registry unavailable"}, true
		}
		var args struct {
			TaskID string `json:"task_id"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return map[string]string{"error": "invalid arguments: " + err.Error()}, true
		}
		detail, err := s.workspaces.GetTaskByID(args.TaskID)
		if err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		return detail, false

	case "askify_task_list":
		if s.workspaces == nil {
			return map[string]string{"error": "workspace registry unavailable"}, true
		}
		var args struct {
			WorkspaceID string `json:"workspace_id"`
			Status      string `json:"status"`
			Roadmap     string `json:"roadmap"`
			Milestone   string `json:"milestone"`
			Scope       string `json:"scope"`
			Query       string `json:"query"`
			Limit       int    `json:"limit"`
		}
		if len(rawArgs) > 0 && string(rawArgs) != "null" {
			if err := json.Unmarshal(rawArgs, &args); err != nil {
				return map[string]string{"error": "invalid arguments: " + err.Error()}, true
			}
		}
		wsID := strings.TrimSpace(args.WorkspaceID)
		if wsID == "" {
			wsID = workspace.BuiltinWorkspacesID
		}
		var archivedPtr *bool
		switch strings.ToLower(strings.TrimSpace(args.Scope)) {
		case "active":
			v := false
			archivedPtr = &v
		case "archive", "archived":
			v := true
			archivedPtr = &v
		}
		res, err := s.workspaces.ListTasks(wsID, workspace.TaskFilter{
			Archived:   archivedPtr,
			Status:     strings.TrimSpace(args.Status),
			Milestones: splitCSVQuery([]string{args.Milestone}),
			Query:      strings.TrimSpace(args.Query),
			Limit:      args.Limit,
		})
		if err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		return res, false

	case "askify_task_doc_set":
		if s.workspaces == nil {
			return map[string]string{"error": "workspace registry unavailable"}, true
		}
		var args struct {
			TaskID  string `json:"task_id"`
			Path    string `json:"path"`
			Title   string `json:"title"`
			Content string `json:"content"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return map[string]string{"error": "invalid arguments: " + err.Error()}, true
		}
		doc, err := s.workspaces.PutBuiltinTaskDoc(args.TaskID, args.Path, args.Title, args.Content)
		if err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		return map[string]any{"doc": doc}, false

	case "askify_notify":
		var args struct {
			Title     string `json:"title"`
			Body      string `json:"body"`
			Level     string `json:"level"`
			Project   string `json:"project"`
			Host      string `json:"host"`
			Source    string `json:"source"`
			URL       string `json:"url"`
			DedupeKey string `json:"dedupe_key"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return map[string]string{"error": "invalid arguments: " + err.Error()}, true
		}
		src := strings.TrimSpace(args.Source)
		if src == "" {
			src = "mcp"
		}
		notice, err := s.store.CreateNotice(core.CreateNoticeRequest{
			OwnerUserID: s.ownerScopeFromContext(ctx),
			Title:       args.Title,
			Body:        args.Body,
			Level:       core.NoticeLevel(args.Level),
			Project:     args.Project,
			Host:        args.Host,
			Source:      src,
			URL:         args.URL,
			DedupeKey:   args.DedupeKey,
		})
		if err != nil {
			return map[string]string{"error": err.Error()}, true
		}
		return notice, false

	default:
		return map[string]string{"error": fmt.Sprintf("unknown tool %q", name)}, true
	}
}

func (s *Server) waitForMCPItem(ctx context.Context, id string, timeoutSeconds int) (any, bool) {
	waitCtx := ctx
	if timeoutSeconds > 0 {
		var cancel context.CancelFunc
		waitCtx, cancel = context.WithTimeout(ctx, time.Duration(timeoutSeconds)*time.Second)
		defer cancel()
	}
	done, err := s.store.Wait(waitCtx, id)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return map[string]string{"error": "wait timed out", "id": id}, true
		}
		return map[string]string{"error": err.Error(), "id": id}, true
	}
	return done, false
}

func inferKindFromCandidates(cands []core.Candidate) core.ItemKind {
	if len(cands) == 0 {
		return core.KindMarkdown
	}
	for _, c := range cands {
		ref := strings.ToLower(strings.TrimSpace(c.Ref))
		if c.RefType == core.RefInline || strings.HasSuffix(ref, ".md") {
			return core.KindMarkdown
		}
		if c.RefType == core.RefURL || strings.HasSuffix(ref, ".html") || strings.HasSuffix(ref, ".htm") {
			return core.KindPrototype
		}
	}
	return core.KindVisual
}

type mcpToolSchemaProp struct {
	Type        string   `json:"type"`
	Description string   `json:"description,omitempty"`
	Enum        []string `json:"enum,omitempty"`
}

type mcpToolInputSchema struct {
	Type       string                       `json:"type"`
	Required   []string                     `json:"required,omitempty"`
	Properties map[string]mcpToolSchemaProp `json:"properties"`
}

func buildNotifyMCPToolDef() map[string]any {
	const (
		propTypeString = "string"
		schemaObjType  = "object"
		fieldTitle     = "title"
		fieldProject   = "project"
	)
	var schema map[string]any
	raw, err := json.Marshal(struct {
		Name        string             `json:"name"`
		Description string             `json:"description"`
		InputSchema mcpToolInputSchema `json:"inputSchema"`
	}{
		Name:        "askify_notify",
		Description: "向 askify 通知中心发送一条单向非阻塞提醒（不进入审阅 pending 队列，不阻塞等待回复；支持按 dedupe_key 折叠去重与免打扰时段静默）。",
		InputSchema: mcpToolInputSchema{
			Type:     schemaObjType,
			Required: []string{fieldTitle},
			Properties: map[string]mcpToolSchemaProp{
				fieldTitle:   {Type: propTypeString, Description: "通知标题（必填）"},
				"body":       {Type: propTypeString, Description: "可选正文说明"},
				"level":      {Type: propTypeString, Enum: []string{"info", "success", "warn", "error"}, Description: "级别（默认 info；error 在免打扰开启紧急穿透时照常提醒）"},
				fieldProject: {Type: propTypeString, Description: "所属项目名"},
				"url":        {Type: propTypeString, Description: "可选外部跳转链接（仅允许 http/https）"},
				"dedupe_key": {Type: propTypeString, Description: "可选折叠去重键（同 key 多次触发会合并计数并在 60s 内防刷屏）"},
				"source":     {Type: propTypeString, Description: "可选来源标识（默认 mcp）"},
				"host":       {Type: propTypeString, Description: "可选来源主机名"},
			},
		},
	})
	if err != nil {
		return map[string]any{}
	}
	_ = json.Unmarshal(raw, &schema)
	return schema
}

func mcpToolDefinitions() []map[string]any {
	return []map[string]any{
		buildNotifyMCPToolDef(),
		{
			"name":        "askify_ask",
			"description": "向 askify 推送统一提问与验收卡（支持单题快选、1–4 题结构化连问、逐题 Note、异构富媒体预览、回到对话聊聊与异步超时自动放行）。",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"title":    map[string]any{"type": "string", "description": "提问总标题（与 question 等价）"},
					"question": map[string]any{"type": "string", "description": "核心问题标题（单题模式）"},
					"summary":  map[string]any{"type": "string", "description": "可选背景说明（支持 Markdown）"},
					"options": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type":     "object",
							"required": []string{"key", "label"},
							"properties": map[string]any{
								"key":         map[string]any{"type": "string"},
								"label":       map[string]any{"type": "string"},
								"desc":        map[string]any{"type": "string"},
								"recommended": map[string]any{"type": "boolean"},
								"preview":     map[string]any{"type": "object", "description": "可选异构富媒体预览（image/html/markdown/code/video/audio/model/url）"},
								"previews":    map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
							},
						},
					},
					"questions": map[string]any{
						"type":        "array",
						"description": "结构化连问（1–4 题），每题含 id/header/question/options/multi_select/attachments/compare",
						"items":       map[string]any{"type": "object"},
					},
					"attachments":          map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
					"compare":              map[string]any{"type": "object", "description": "改前/改后对比块 {before, after}"},
					"multi_select":         map[string]any{"type": "boolean"},
					"allow_free_text":      map[string]any{"type": "boolean"},
					"project":              map[string]any{"type": "string"},
					"session_key":          map[string]any{"type": "string", "description": "会话绑定键，便于后续免 ID 批量拉取"},
					"batch":                map[string]any{"type": "string", "description": "可选批次标签"},
					"priority":             map[string]any{"type": "string", "enum": []string{"urgent", "high", "normal", "low"}},
					"require_human":        map[string]any{"type": "boolean"},
					"wait":                 map[string]any{"type": "boolean", "default": true},
					"timeout_seconds":      map[string]any{"type": "integer", "minimum": 0, "description": "配合 on_timeout 时表示服务端自动放行超时秒数，否则表示等待超时秒数"},
					"auto_timeout_seconds": map[string]any{"type": "integer", "minimum": 0, "description": "显式指定服务端无人响应自动放行秒数"},
					"on_timeout":           map[string]any{"type": "string", "enum": []string{"wait", "auto_recommended", "auto_first"}},
					"wait_timeout_seconds": map[string]any{"type": "integer", "minimum": 0},
				},
			},
		},
		{
			"name":        "askify_push",
			"description": "推送单产物展示或 2..N 方案对比（截图路径、本地 HTML 原型目录、http(s) URL 或内联 Markdown）并可选阻塞等待反馈。",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"title"},
				"properties": map[string]any{
					"kind":          map[string]any{"type": "string", "enum": []string{"visual", "prototype", "markdown"}},
					"title":         map[string]any{"type": "string"},
					"summary":       map[string]any{"type": "string"},
					"project":       map[string]any{"type": "string"},
					"session_key":   map[string]any{"type": "string"},
					"batch":         map[string]any{"type": "string"},
					"priority":      map[string]any{"type": "string", "enum": []string{"urgent", "high", "normal", "low"}},
					"require_human": map[string]any{"type": "boolean"},
					"candidates": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type":     "object",
							"required": []string{"ref"},
							"properties": map[string]any{
								"id":       map[string]any{"type": "string"},
								"label":    map[string]any{"type": "string"},
								"ref_type": map[string]any{"type": "string", "enum": []string{"path", "url", "inline"}},
								"ref":      map[string]any{"type": "string"},
								"note":     map[string]any{"type": "string"},
							},
						},
					},
					"files":           mcpFilesInputSchema("可选：一次性提交多文件 HTML/CSS/JS 静态目录打包为 archive（如 [{path:'index.html',content:'...'},{path:'app.js',content:'...'}]）"),
					"entry":           map[string]any{"type": "string", "description": "可选：配合 files 指定非根入口页相对路径（如 lessons/0001-raft.html）"},
					"wait":            map[string]any{"type": "boolean", "default": false},
					"timeout_seconds": map[string]any{"type": "integer", "minimum": 0},
				},
			},
		},
		{
			"name":        "askify_list",
			"description": "按队列优先级顺序查询待处理（pending）或历史条目，供主 Agent 巡检调度。",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"status":      map[string]any{"type": "string", "enum": []string{"pending", "done", "all", "approved", "changes_requested", "answered", "dismissed"}},
					"project":     map[string]any{"type": "string"},
					"kind":        map[string]any{"type": "string", "enum": []string{"visual", "prototype", "markdown", "ask"}},
					"session_key": map[string]any{"type": "string"},
					"batch":       map[string]any{"type": "string"},
					"query":       map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "askify_collect",
			"description": "免输 ID 批量拉取本会话或指定批次中已完成且尚未消费的回执（默认写入已读游标，peek=true 时只读不标记）。",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"session_key": map[string]any{"type": "string"},
					"batch":       map[string]any{"type": "string"},
					"project":     map[string]any{"type": "string"},
					"peek":        map[string]any{"type": "boolean", "default": false},
				},
			},
		},
		{
			"name":        "askify_reply",
			"description": "由外部脚本或主 Agent 提交代答回执，或将疑难条目升级转人工处理（escalate=true）。",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"id"},
				"properties": map[string]any{
					"id":         map[string]any{"type": "string"},
					"decision":   map[string]any{"type": "string", "enum": []string{"approved", "changes_requested", "answered", "dismissed"}},
					"winner":     map[string]any{"type": "string"},
					"answers":    map[string]any{"type": "object", "description": "结构化题目回答映射：{ \"<q_id>\": { \"selected\": [...], \"note\": \"...\" } }"},
					"starred":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"eliminated": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"comment":    map[string]any{"type": "string"},
					"by":         map[string]any{"type": "string"},
					"escalate":   map[string]any{"type": "boolean"},
				},
			},
		},
		{
			"name":        "askify_push_artifact",
			"description": "向统一产物管理中心非阻塞直推独立产物（不占待审红点，支持 blob/path/url/inline，同机本地文件可直接传 ref_type=path 或设 snapshot=true 转存快照）。",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"title"},
				"properties": map[string]any{
					"title":       map[string]any{"type": "string", "description": "产物标题"},
					"description": map[string]any{"type": "string", "description": "可选说明"},
					"kind":        map[string]any{"type": "string", "description": "image|html|markdown|code|video|audio|model|url|file"},
					"ref_type":    map[string]any{"type": "string", "enum": []string{"blob", "path", "url", "inline"}},
					"ref":         map[string]any{"type": "string", "description": "blob_id、本地绝对路径或 http(s):// URL"},
					"content":     map[string]any{"type": "string", "description": "当 ref_type=inline 时的内联内容"},
					"files":       mcpFilesInputSchema("可选：一次性提交多文件 HTML/CSS/JS 打包为 archive（[{path, content}]）"),
					"entry":       map[string]any{"type": "string", "description": "可选：配合 files 指定非根入口页相对路径（如 lessons/0001-raft.html）"},
					"filename":    map[string]any{"type": "string"},
					"project":     map[string]any{"type": "string"},
					"folder_path": map[string]any{"type": "string", "description": "可选虚拟目录路径，如 prototypes/homepage（自动创建各级父目录）"},
					"tags":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"pinned":      map[string]any{"type": "boolean"},
					"snapshot":    map[string]any{"type": "boolean", "description": "当 ref_type=path 时是否自动转存为 Blob/OSS 快照"},
				},
			},
		},
		{
			"name":        "askify_list_artifacts",
			"description": "检索统一产物管理中心中的独立产物与历史审阅/提问产物（默认按 blob_id 去重聚合）。",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"kind":         map[string]any{"type": "string"},
					"source_group": map[string]any{"type": "string", "description": "standalone|review|note"},
					"project":      map[string]any{"type": "string"},
					"folder_path":  map[string]any{"type": "string", "description": "按虚拟目录过滤（如 prototypes/homepage 或 __unfiled__）"},
					"folder_exact": map[string]any{"type": "boolean", "description": "仅匹配当前层目录（默认 false 递归含子目录）"},
					"tag":          map[string]any{"type": "string"},
					"adopted":      map[string]any{"type": "string", "description": "adopted|rejected|pending|standalone"},
					"query":        map[string]any{"type": "string"},
					"dedup":        map[string]any{"type": "boolean"},
					"limit":        map[string]any{"type": "integer"},
				},
			},
		},
		{
			"name":        "askify_workspace_create",
			"description": "Create a writable builtin workspace inside askify for native roadmaps, milestones, and tasks.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"id"},
				"properties": map[string]any{
					"id":          map[string]any{"type": "string", "description": "Slug workspace ID, e.g. my-project"},
					"name":        map[string]any{"type": "string"},
					"description": map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "askify_roadmap_create",
			"description": "Create a roadmap under a builtin workspace (supports checkpoint_policy: task|milestone|release|manual).",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"workspace_id", "id", "title"},
				"properties": map[string]any{
					"workspace_id":      map[string]any{"type": "string"},
					"id":                map[string]any{"type": "string"},
					"title":             map[string]any{"type": "string"},
					"description":       map[string]any{"type": "string"},
					"naming":            map[string]any{"type": "string", "description": "version|phase|custom"},
					"checkpoint_policy": map[string]any{"type": "string", "description": "task|milestone|release|manual"},
					"doc_markdown":      map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "askify_milestone_create",
			"description": "Create a milestone under a builtin roadmap (checkpoint override: inherit|required|skip).",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"workspace_id", "roadmap_id", "id", "title"},
				"properties": map[string]any{
					"workspace_id":   map[string]any{"type": "string"},
					"roadmap_id":     map[string]any{"type": "string"},
					"id":             map[string]any{"type": "string"},
					"title":          map[string]any{"type": "string"},
					"target_version": map[string]any{"type": "string"},
					"due_date":       map[string]any{"type": "string", "description": "YYYY-MM-DD"},
					"description":    map[string]any{"type": "string"},
					"acceptance":     map[string]any{"type": "string"},
					"checkpoint":     map[string]any{"type": "string", "description": "inherit|required|skip"},
				},
			},
		},
		{
			"name":        "askify_task_create",
			"description": "Create a builtin task with sequential ID (tsk-YYYYMMDD-NNN) and optional named Markdown documents.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"workspace_id", "title"},
				"properties": map[string]any{
					"workspace_id":          map[string]any{"type": "string"},
					"auto_create_workspace": map[string]any{"type": "boolean"},
					"title":                 map[string]any{"type": "string"},
					"description":           map[string]any{"type": "string"},
					"status":                map[string]any{"type": "string", "description": "planning|in_progress|review|blocked|completed|cancelled"},
					"priority":              map[string]any{"type": "string", "description": "P0|P1|P2|P3"},
					"roadmap":               map[string]any{"type": "string"},
					"milestone":             map[string]any{"type": "string"},
					"parent":                map[string]any{"type": "string"},
					"depends_on":            map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"checkpoint":            map[string]any{"type": "string", "description": "inherit|required|skip"},
					"labels":                map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"docs":                  map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
				},
			},
		},
		{
			"name":        "askify_task_update",
			"description": "Update a builtin task's status, priority, roadmap/milestone binding, checkpoint, or archive flag.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"task_id"},
				"properties": map[string]any{
					"task_id":     map[string]any{"type": "string"},
					"title":       map[string]any{"type": "string"},
					"description": map[string]any{"type": "string"},
					"status":      map[string]any{"type": "string"},
					"priority":    map[string]any{"type": "string"},
					"roadmap":     map[string]any{"type": "string"},
					"milestone":   map[string]any{"type": "string"},
					"checkpoint":  map[string]any{"type": "string"},
					"archived":    map[string]any{"type": "boolean"},
				},
			},
		},
		{
			"name":        "askify_task_get",
			"description": "Fetch a single task by global ID along with all its attached Markdown documents.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"task_id"},
				"properties": map[string]any{
					"task_id": map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "askify_task_list",
			"description": "List tasks in a workspace (defaults to __builtin__ across all builtin workspaces).",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspace_id": map[string]any{"type": "string"},
					"status":       map[string]any{"type": "string"},
					"roadmap":      map[string]any{"type": "string"},
					"milestone":    map[string]any{"type": "string"},
					"scope":        map[string]any{"type": "string", "description": "active|archive|all"},
					"query":        map[string]any{"type": "string"},
					"limit":        map[string]any{"type": "integer"},
				},
			},
		},
		{
			"name":        "askify_task_doc_set",
			"description": "Create or overwrite a named Markdown document (e.g. prd.md, design.md) under a builtin task.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"task_id", "path", "content"},
				"properties": map[string]any{
					"task_id": map[string]any{"type": "string"},
					"path":    map[string]any{"type": "string"},
					"title":   map[string]any{"type": "string"},
					"content": map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "askify_task_links",
			"description": "Fetch all Ask decisions and artifacts linked to a task or external issue.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"task_id":      map[string]any{"type": "string", "description": "Task ID such as tsk-20261221-001 or FernFlow dir name"},
					"workspace_id": map[string]any{"type": "string"},
					"external_ref": map[string]any{"type": "string", "description": "External issue reference such as owner/repo#42"},
					"url":          map[string]any{"type": "string"},
				},
			},
		},
	}
}

func mcpFilesInputSchema(desc string) map[string]any {
	return map[string]any{
		"type":        "array",
		"description": desc,
		"items": map[string]any{
			"type":     "object",
			"required": []string{"path", "content"},
			"properties": map[string]any{
				"path":    map[string]any{"type": "string"},
				"content": map[string]any{"type": "string"},
			},
		},
	}
}

func (s *Server) uploadMCPMemoryFiles(ctx context.Context, name string, files []blob.MemoryFile, entry string) (string, *blob.Meta, error) {
	if s.blobs == nil {
		return "", nil, errors.New("blob store not configured")
	}
	limit := s.maxArchiveBytes
	if limit <= 0 {
		limit = 50 * 1024 * 1024
	}
	var buf bytes.Buffer
	if _, _, err := blob.PackMemoryFilesTarGz(files, &buf, limit); err != nil {
		return "", nil, err
	}
	archiveName := strings.TrimSpace(name)
	if archiveName == "" {
		archiveName = "mcp-bundle"
	}
	meta, err := s.blobs.PutArchive(ctx, archiveName, &buf, limit)
	if err != nil {
		return "", nil, err
	}
	cleanEntry := strings.TrimSpace(entry)
	if cleanEntry == "" {
		return meta.ID, meta, nil
	}
	normEntry, err := blob.CleanSubPath(cleanEntry)
	if err != nil || normEntry == "" {
		return "", nil, fmt.Errorf("invalid entry path %q", entry)
	}
	if len(meta.Files) > 0 && !slices.Contains(meta.Files, normEntry) {
		return "", nil, fmt.Errorf("entry file %q not found in uploaded files", normEntry)
	}
	return meta.ID + "/" + normEntry, meta, nil
}
