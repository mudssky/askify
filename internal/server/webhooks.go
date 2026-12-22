package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/mudssky/askify/internal/core"
)

const maxInboundWebhookBytes = 1 * 1024 * 1024

func (s *Server) handleInboundWebhookNotify(w http.ResponseWriter, r *http.Request) {
	s.processInboundWebhook(w, r, strings.TrimSpace(r.PathValue("token")), "")
}

func (s *Server) handleInboundWebhookNtfy(w http.ResponseWriter, r *http.Request) {
	s.processInboundWebhook(w, r, "", strings.TrimSpace(r.PathValue("topic")))
}

func (s *Server) processInboundWebhook(w http.ResponseWriter, r *http.Request, pathToken, ntfyTopic string) {
	if s.notifications == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "notification hub unavailable")
		return
	}
	rawToken := extractInboundWebhookToken(r, pathToken)
	tokRec, ok := s.notifications.MatchInboundToken(rawToken)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "invalid or disabled webhook token")
		return
	}
	if !s.notifications.AllowWebhookRequest(tokRec.ID) {
		w.Header().Set("Retry-After", "60")
		writeJSONError(w, http.StatusTooManyRequests, "webhook rate limit exceeded")
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxInboundWebhookBytes))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "failed to read webhook payload")
		return
	}

	formatHint := core.InboundWebhookFormat(strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format"))))
	if ntfyTopic != "" && formatHint == "" {
		formatHint = core.InboundFormatNtfy
	}
	if formatHint == "" {
		formatHint = tokRec.DefaultFormat
	}
	if !formatHint.IsValid() {
		formatHint = core.InboundFormatAuto
	}

	reqs, err := parseInboundWebhookRequests(formatHint, r.Header, body, tokRec, ntfyTopic)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	created := make([]*core.Notice, 0, len(reqs))
	for _, req := range reqs {
		n, createErr := s.store.CreateNotice(req)
		if createErr != nil {
			writeStoreError(w, createErr)
			return
		}
		created = append(created, n)
	}

	writeJSON(w, http.StatusCreated, struct {
		OK      bool           `json:"ok"`
		Count   int            `json:"count"`
		Notices []*core.Notice `json:"notices"`
	}{
		OK:      true,
		Count:   len(created),
		Notices: created,
	})
}

func extractInboundWebhookToken(r *http.Request, pathToken string) string {
	if t := strings.TrimSpace(pathToken); t != "" {
		return t
	}
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); auth != "" {
		const prefix = "Bearer "
		if len(auth) > len(prefix) && strings.EqualFold(auth[:len(prefix)], prefix) {
			return strings.TrimSpace(auth[len(prefix):])
		}
	}
	if h := strings.TrimSpace(r.Header.Get("X-Webhook-Token")); h != "" {
		return h
	}
	if h := strings.TrimSpace(r.Header.Get(core.AuthHeaderName)); h != "" {
		return h
	}
	return strings.TrimSpace(r.URL.Query().Get("token"))
}

func parseInboundWebhookRequests(
	format core.InboundWebhookFormat,
	headers http.Header,
	body []byte,
	tok core.InboundWebhookToken,
	ntfyTopic string,
) ([]core.CreateNoticeRequest, error) {
	resolved := format
	if resolved == "" || resolved == core.InboundFormatAuto {
		resolved = detectInboundFormat(headers, body, ntfyTopic)
	}

	var (
		reqs []core.CreateNoticeRequest
		err  error
	)
	switch resolved {
	case core.InboundFormatNtfy:
		reqs, err = parseNtfyInbound(headers, body, ntfyTopic)
	case core.InboundFormatAlertmanager:
		reqs, err = parseAlertmanagerInbound(body)
	case core.InboundFormatGatus:
		reqs, err = parseGatusInbound(body)
	case core.InboundFormatGitHub, core.InboundFormatGitea:
		reqs, err = parseGitForgeInbound(headers, body, string(resolved))
	default:
		reqs, err = parseGenericJSONInbound(body)
	}
	if err != nil {
		return nil, err
	}

	defaultSource := strings.TrimSpace(tok.DefaultSource)
	if defaultSource == "" {
		defaultSource = "webhook:" + strings.TrimSpace(tok.Name)
	}
	for i := range reqs {
		if strings.TrimSpace(reqs[i].Source) == "" {
			reqs[i].Source = defaultSource
		}
		if strings.TrimSpace(reqs[i].Project) == "" && strings.TrimSpace(tok.DefaultProject) != "" {
			reqs[i].Project = strings.TrimSpace(tok.DefaultProject)
		}
		if reqs[i].Level == "" {
			reqs[i].Level = core.NoticeInfo
		}
		if reqs[i].URL != "" && core.ValidateURLRef(reqs[i].URL) != nil {
			reqs[i].URL = ""
		}
	}
	return reqs, nil
}

func detectInboundFormat(headers http.Header, body []byte, ntfyTopic string) core.InboundWebhookFormat {
	if ntfyTopic != "" || headers.Get("X-Title") != "" || headers.Get("Priority") != "" {
		return core.InboundFormatNtfy
	}
	if headers.Get("X-Github-Event") != "" {
		return core.InboundFormatGitHub
	}
	if headers.Get("X-Gitea-Event") != "" {
		return core.InboundFormatGitea
	}
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" || !strings.HasPrefix(trimmed, "{") {
		if headers.Get("Title") != "" || trimmed != "" {
			return core.InboundFormatNtfy
		}
		return core.InboundFormatJSON
	}
	var probe map[string]json.RawMessage
	if json.Unmarshal(body, &probe) != nil {
		return core.InboundFormatNtfy
	}
	if _, ok := probe["alerts"]; ok {
		return core.InboundFormatAlertmanager
	}
	if _, hasEndpoint := probe["endpoint"]; hasEndpoint {
		if _, hasResult := probe["result"]; hasResult {
			return core.InboundFormatGatus
		}
	}
	if _, hasTopic := probe["topic"]; hasTopic {
		if _, hasMsg := probe["message"]; hasMsg {
			return core.InboundFormatNtfy
		}
	}
	return core.InboundFormatJSON
}

func parseGenericJSONInbound(body []byte) ([]core.CreateNoticeRequest, error) {
	var raw struct {
		Title     string           `json:"title"`
		Body      string           `json:"body"`
		Message   string           `json:"message"`
		Level     core.NoticeLevel `json:"level"`
		Project   string           `json:"project"`
		Host      string           `json:"host"`
		Source    string           `json:"source"`
		URL       string           `json:"url"`
		DedupeKey string           `json:"dedupe_key"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("invalid JSON webhook body: %w", err)
	}
	msgBody := strings.TrimSpace(raw.Body)
	if msgBody == "" {
		msgBody = strings.TrimSpace(raw.Message)
	}
	title := strings.TrimSpace(raw.Title)
	if title == "" {
		title = msgBody
		msgBody = ""
	}
	if title == "" {
		return nil, fmt.Errorf("%w: title is required", core.ErrInvalidInput)
	}
	return []core.CreateNoticeRequest{{
		Title:     title,
		Body:      msgBody,
		Level:     normalizeInboundLevel(string(raw.Level)),
		Project:   strings.TrimSpace(raw.Project),
		Host:      strings.TrimSpace(raw.Host),
		Source:    strings.TrimSpace(raw.Source),
		URL:       strings.TrimSpace(raw.URL),
		DedupeKey: strings.TrimSpace(raw.DedupeKey),
	}}, nil
}

func parseNtfyInbound(headers http.Header, body []byte, topic string) ([]core.CreateNoticeRequest, error) {
	trimmed := strings.TrimSpace(string(body))
	if strings.HasPrefix(trimmed, "{") {
		var payload struct {
			Topic    string   `json:"topic"`
			Title    string   `json:"title"`
			Message  string   `json:"message"`
			Priority any      `json:"priority"`
			Tags     []string `json:"tags"`
			Click    string   `json:"click"`
		}
		if json.Unmarshal(body, &payload) == nil && (payload.Title != "" || payload.Message != "") {
			proj := strings.TrimSpace(payload.Topic)
			if proj == "" {
				proj = topic
			}
			title := strings.TrimSpace(payload.Title)
			msgBody := strings.TrimSpace(payload.Message)
			if title == "" {
				title = msgBody
				msgBody = ""
			}
			return []core.CreateNoticeRequest{{
				Title:   title,
				Body:    msgBody,
				Level:   ntfyPriorityToLevel(fmt.Sprint(payload.Priority), strings.Join(payload.Tags, ",")),
				Project: proj,
				Source:  "ntfy",
				URL:     strings.TrimSpace(payload.Click),
			}}, nil
		}
	}

	title := firstNonEmpty(headers.Get("Title"), headers.Get("X-Title"))
	msgBody := trimmed
	if title == "" {
		switch {
		case topic != "" && msgBody != "":
			title = msgBody
			msgBody = ""
		case topic != "":
			title = "ntfy: " + topic
		default:
			title = msgBody
			msgBody = ""
		}
	}
	if title == "" {
		return nil, fmt.Errorf("%w: ntfy payload is empty", core.ErrInvalidInput)
	}
	prio := firstNonEmpty(headers.Get("Priority"), headers.Get("X-Priority"))
	tags := firstNonEmpty(headers.Get("Tags"), headers.Get("X-Tags"))
	click := firstNonEmpty(headers.Get("Click"), headers.Get("X-Click"))
	return []core.CreateNoticeRequest{{
		Title:   title,
		Body:    msgBody,
		Level:   ntfyPriorityToLevel(prio, tags),
		Project: strings.TrimSpace(topic),
		Source:  "ntfy",
		URL:     strings.TrimSpace(click),
	}}, nil
}

func ntfyPriorityToLevel(priorityRaw, tagsRaw string) core.NoticeLevel {
	p := strings.ToLower(strings.TrimSpace(priorityRaw))
	switch p {
	case "5", "max", "urgent":
		return core.NoticeError
	case "4", "high":
		return core.NoticeWarn
	}
	tags := strings.ToLower(tagsRaw)
	if strings.Contains(tags, "rotating_light") || strings.Contains(tags, "skull") || strings.Contains(tags, "error") {
		return core.NoticeError
	}
	if strings.Contains(tags, "warning") || strings.Contains(tags, "warn") {
		return core.NoticeWarn
	}
	if strings.Contains(tags, "white_check_mark") || strings.Contains(tags, "success") {
		return core.NoticeSuccess
	}
	return core.NoticeInfo
}

func parseGatusInbound(body []byte) ([]core.CreateNoticeRequest, error) {
	var payload struct {
		Endpoint struct {
			Name  string `json:"name"`
			Group string `json:"group"`
			URL   string `json:"url"`
		} `json:"endpoint"`
		Alert struct {
			Description string `json:"description"`
		} `json:"alert"`
		Result struct {
			Success bool     `json:"success"`
			Status  int      `json:"status"`
			Errors  []string `json:"errors"`
		} `json:"result"`
		Resolved bool `json:"resolved"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("invalid gatus payload: %w", err)
	}
	name := strings.TrimSpace(payload.Endpoint.Name)
	if name == "" {
		name = strings.TrimSpace(payload.Endpoint.URL)
	}
	if name == "" {
		return nil, fmt.Errorf("%w: gatus endpoint name is empty", core.ErrInvalidInput)
	}
	level := core.NoticeError
	statusText := "异常告警"
	if payload.Resolved || payload.Result.Success {
		level = core.NoticeSuccess
		statusText = "已恢复"
	}
	var detailParts []string
	if payload.Alert.Description != "" {
		detailParts = append(detailParts, payload.Alert.Description)
	}
	if payload.Result.Status > 0 {
		detailParts = append(detailParts, "HTTP "+strconv.Itoa(payload.Result.Status))
	}
	if len(payload.Result.Errors) > 0 {
		detailParts = append(detailParts, strings.Join(payload.Result.Errors, "; "))
	}
	return []core.CreateNoticeRequest{{
		Title:     fmt.Sprintf("[Gatus] %s %s", name, statusText),
		Body:      strings.Join(detailParts, " · "),
		Level:     level,
		Project:   strings.TrimSpace(payload.Endpoint.Group),
		Source:    "gatus",
		URL:       strings.TrimSpace(payload.Endpoint.URL),
		DedupeKey: "gatus:" + strings.ToLower(payload.Endpoint.Group+":"+name),
	}}, nil
}

func parseAlertmanagerInbound(body []byte) ([]core.CreateNoticeRequest, error) {
	var payload struct {
		Status string `json:"status"`
		Alerts []struct {
			Status       string            `json:"status"`
			Labels       map[string]string `json:"labels"`
			Annotations  map[string]string `json:"annotations"`
			GeneratorURL string            `json:"generatorURL"`
			Fingerprint  string            `json:"fingerprint"`
		} `json:"alerts"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("invalid alertmanager payload: %w", err)
	}
	if len(payload.Alerts) == 0 {
		return nil, fmt.Errorf("%w: alertmanager alerts array is empty", core.ErrInvalidInput)
	}

	reqs := make([]core.CreateNoticeRequest, 0, len(payload.Alerts))
	for _, a := range payload.Alerts {
		alertName := firstNonEmpty(a.Labels["alertname"], "Alert")
		status := strings.ToLower(firstNonEmpty(a.Status, payload.Status))
		severity := strings.ToLower(a.Labels["severity"])
		level := core.NoticeWarn
		if status == "resolved" {
			level = core.NoticeSuccess
		} else if severity == "critical" || severity == string(core.NoticeError) || severity == "page" {
			level = core.NoticeError
		}
		title := fmt.Sprintf("[%s] %s", strings.ToUpper(status), alertName)
		if summary := strings.TrimSpace(a.Annotations["summary"]); summary != "" {
			title = summary
		}
		detail := firstNonEmpty(a.Annotations["description"], a.Annotations["message"])
		dedupe := strings.TrimSpace(a.Fingerprint)
		if dedupe == "" {
			dedupe = "am:" + alertName + ":" + a.Labels["instance"]
		}
		reqs = append(reqs, core.CreateNoticeRequest{
			Title:     title,
			Body:      detail,
			Level:     level,
			Project:   firstNonEmpty(a.Labels["service"], a.Labels["job"], a.Labels["namespace"]),
			Host:      strings.TrimSpace(a.Labels["instance"]),
			Source:    "alertmanager",
			URL:       strings.TrimSpace(a.GeneratorURL),
			DedupeKey: dedupe,
		})
	}
	return reqs, nil
}

func parseGitForgeInbound(headers http.Header, body []byte, forge string) ([]core.CreateNoticeRequest, error) {
	event := firstNonEmpty(headers.Get("X-Github-Event"), headers.Get("X-Gitea-Event"), "event")
	var payload struct {
		Action     string `json:"action"`
		Ref        string `json:"ref"`
		Repository struct {
			FullName string `json:"full_name"`
			Name     string `json:"name"`
			HTMLURL  string `json:"html_url"`
		} `json:"repository"`
		WorkflowRun struct {
			Name       string `json:"name"`
			Conclusion string `json:"conclusion"`
			Status     string `json:"status"`
			HTMLURL    string `json:"html_url"`
		} `json:"workflow_run"`
		Issue struct {
			Number  int    `json:"number"`
			Title   string `json:"title"`
			HTMLURL string `json:"html_url"`
		} `json:"issue"`
		PullRequest struct {
			Number  int    `json:"number"`
			Title   string `json:"title"`
			HTMLURL string `json:"html_url"`
		} `json:"pull_request"`
		Release struct {
			TagName string `json:"tag_name"`
			Name    string `json:"name"`
			HTMLURL string `json:"html_url"`
		} `json:"release"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("invalid %s webhook payload: %w", forge, err)
	}
	repo := firstNonEmpty(payload.Repository.FullName, payload.Repository.Name)
	level := core.NoticeInfo
	title := fmt.Sprintf("%s %s", repo, event)
	detail := payload.Action
	link := payload.Repository.HTMLURL
	dedupe := ""

	switch event {
	case "workflow_run":
		wf := firstNonEmpty(payload.WorkflowRun.Name, "Workflow")
		concl := strings.ToLower(firstNonEmpty(payload.WorkflowRun.Conclusion, payload.WorkflowRun.Status))
		title = fmt.Sprintf("%s · %s (%s)", repo, wf, concl)
		switch concl {
		case "failure", "timed_out":
			level = core.NoticeError
		case "success":
			level = core.NoticeSuccess
		case "cancelled":
			level = core.NoticeWarn
		}
		link = firstNonEmpty(payload.WorkflowRun.HTMLURL, link)
		dedupe = fmt.Sprintf("%s:wf:%s:%s", forge, repo, wf)
	case "issues":
		title = fmt.Sprintf("%s #%d %s (%s)", repo, payload.Issue.Number, payload.Issue.Title, payload.Action)
		link = firstNonEmpty(payload.Issue.HTMLURL, link)
		dedupe = fmt.Sprintf("%s:issue:%s#%d", forge, repo, payload.Issue.Number)
	case "pull_request":
		title = fmt.Sprintf("%s PR #%d %s (%s)", repo, payload.PullRequest.Number, payload.PullRequest.Title, payload.Action)
		link = firstNonEmpty(payload.PullRequest.HTMLURL, link)
		dedupe = fmt.Sprintf("%s:pr:%s#%d", forge, repo, payload.PullRequest.Number)
	case "release":
		tag := firstNonEmpty(payload.Release.TagName, payload.Release.Name)
		title = fmt.Sprintf("%s 发布 %s", repo, tag)
		level = core.NoticeSuccess
		link = firstNonEmpty(payload.Release.HTMLURL, link)
	case "push":
		branch := strings.TrimPrefix(payload.Ref, "refs/heads/")
		title = fmt.Sprintf("%s 推送至 %s", repo, firstNonEmpty(branch, "main"))
	}

	return []core.CreateNoticeRequest{{
		Title:     strings.TrimSpace(title),
		Body:      strings.TrimSpace(detail),
		Level:     level,
		Project:   strings.TrimSpace(payload.Repository.Name),
		Source:    forge,
		URL:       strings.TrimSpace(link),
		DedupeKey: dedupe,
	}}, nil
}

func normalizeInboundLevel(raw string) core.NoticeLevel {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "success", "ok", "resolved":
		return core.NoticeSuccess
	case "warn", "warning":
		return core.NoticeWarn
	case string(core.NoticeError), "err", "critical", "fatal", "danger":
		return core.NoticeError
	default:
		return core.NoticeInfo
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
