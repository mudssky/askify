package server

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/mudssky/askify/internal/core"
)

type notificationConfigResponse struct {
	DeliveryPolicy core.DeliveryPolicy            `json:"delivery_policy"`
	Routing        NotificationRoutingStatus      `json:"routing"`
	InboundTokens  []core.InboundWebhookTokenView `json:"inbound_tokens"`
	Outbound       []core.OutboundChannelView     `json:"outbound"`
}

func (s *Server) buildNotificationConfigResponse() notificationConfigResponse {
	cfg := s.notifications.Config()
	inboundViews := make([]core.InboundWebhookTokenView, 0, len(cfg.InboundTokens))
	for _, tok := range cfg.InboundTokens {
		inboundViews = append(inboundViews, tok.RedactedView())
	}
	outboundViews := make([]core.OutboundChannelView, 0, len(cfg.Outbound))
	for _, ch := range cfg.Outbound {
		outboundViews = append(outboundViews, ch.RedactedView())
	}
	return notificationConfigResponse{
		DeliveryPolicy: cfg.EffectiveDeliveryPolicy(),
		Routing:        s.notifications.RoutingStatus(time.Now().UTC()),
		InboundTokens:  inboundViews,
		Outbound:       outboundViews,
	}
}

func (s *Server) handleGetNotificationConfig(w http.ResponseWriter, _ *http.Request) {
	if s.notifications == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "notification hub unavailable")
		return
	}
	writeJSON(w, http.StatusOK, s.buildNotificationConfigResponse())
}

func (s *Server) handleUpdateDeliveryPolicy(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	if s.notifications == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "notification hub unavailable")
		return
	}
	var req struct {
		DeliveryPolicy core.DeliveryPolicy `json:"delivery_policy"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !req.DeliveryPolicy.IsValid() {
		writeJSONError(w, http.StatusBadRequest, "invalid delivery_policy (want smart_single|external_only|broadcast)")
		return
	}
	if err := s.notifications.mutateConfig(func(cfg *core.NotificationHubConfig) error {
		cfg.DeliveryPolicy = req.DeliveryPolicy
		return nil
	}); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.buildNotificationConfigResponse())
}

type inboundTokenInput struct {
	Name           string                    `json:"name"`
	Enabled        *bool                     `json:"enabled"`
	DefaultSource  string                    `json:"default_source"`
	DefaultProject string                    `json:"default_project"`
	DefaultFormat  core.InboundWebhookFormat `json:"default_format"`
}

func (s *Server) handleCreateInboundToken(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	if s.notifications == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "notification hub unavailable")
		return
	}
	var req inboundTokenInput
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	secret, err := core.GenerateWebhookToken()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	fmtKind := req.DefaultFormat
	if fmtKind == "" {
		fmtKind = core.InboundFormatAuto
	}
	rec := core.InboundWebhookToken{
		ID:             core.GenerateHubRecordID("in"),
		Name:           strings.TrimSpace(req.Name),
		Enabled:        enabled,
		Token:          secret,
		DefaultSource:  strings.TrimSpace(req.DefaultSource),
		DefaultProject: strings.TrimSpace(req.DefaultProject),
		DefaultFormat:  fmtKind,
		CreatedAt:      nowStr,
		UpdatedAt:      nowStr,
	}
	if err := core.ValidateInboundToken(rec); err != nil {
		writeStoreError(w, err)
		return
	}
	if err := s.notifications.mutateConfig(func(cfg *core.NotificationHubConfig) error {
		cfg.InboundTokens = append(cfg.InboundTokens, rec)
		return nil
	}); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, struct {
		Token  core.InboundWebhookTokenView `json:"token"`
		Secret string                       `json:"secret"`
		Config notificationConfigResponse   `json:"config"`
	}{
		Token:  rec.RedactedView(),
		Secret: secret,
		Config: s.buildNotificationConfigResponse(),
	})
}

func (s *Server) handleUpdateInboundToken(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	if s.notifications == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "notification hub unavailable")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	var req inboundTokenInput
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)
	var updated core.InboundWebhookToken
	if err := s.notifications.mutateConfig(func(cfg *core.NotificationHubConfig) error {
		idx := slices.IndexFunc(cfg.InboundTokens, func(t core.InboundWebhookToken) bool { return t.ID == id })
		if idx < 0 {
			return fmt.Errorf("%w: inbound token %s", core.ErrNotFound, id)
		}
		cur := cfg.InboundTokens[idx]
		if strings.TrimSpace(req.Name) != "" {
			cur.Name = strings.TrimSpace(req.Name)
		}
		if req.Enabled != nil {
			cur.Enabled = *req.Enabled
		}
		cur.DefaultSource = strings.TrimSpace(req.DefaultSource)
		cur.DefaultProject = strings.TrimSpace(req.DefaultProject)
		if req.DefaultFormat != "" {
			cur.DefaultFormat = req.DefaultFormat
		}
		cur.UpdatedAt = nowStr
		if err := core.ValidateInboundToken(cur); err != nil {
			return err
		}
		cfg.InboundTokens[idx] = cur
		updated = cur
		return nil
	}); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Token  core.InboundWebhookTokenView `json:"token"`
		Config notificationConfigResponse   `json:"config"`
	}{
		Token:  updated.RedactedView(),
		Config: s.buildNotificationConfigResponse(),
	})
}

func (s *Server) handleRotateInboundToken(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	if s.notifications == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "notification hub unavailable")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	secret, err := core.GenerateWebhookToken()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)
	var updated core.InboundWebhookToken
	if err := s.notifications.mutateConfig(func(cfg *core.NotificationHubConfig) error {
		idx := slices.IndexFunc(cfg.InboundTokens, func(t core.InboundWebhookToken) bool { return t.ID == id })
		if idx < 0 {
			return fmt.Errorf("%w: inbound token %s", core.ErrNotFound, id)
		}
		cfg.InboundTokens[idx].Token = secret
		cfg.InboundTokens[idx].UpdatedAt = nowStr
		updated = cfg.InboundTokens[idx]
		return nil
	}); err != nil {
		writeStoreError(w, err)
		return
	}
	s.recordAuditFromRequest(r, core.AuditCategorySecurity, "security.webhook_token.rotate", "webhook_token", updated.ID, "rotated inbound webhook token "+updated.Name, map[string]any{
		auditMetaName: updated.Name,
	})
	writeJSON(w, http.StatusOK, struct {
		Token  core.InboundWebhookTokenView `json:"token"`
		Secret string                       `json:"secret"`
		Config notificationConfigResponse   `json:"config"`
	}{
		Token:  updated.RedactedView(),
		Secret: secret,
		Config: s.buildNotificationConfigResponse(),
	})
}

func (s *Server) handleDeleteInboundToken(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	if s.notifications == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "notification hub unavailable")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if err := s.notifications.DeleteInboundToken(id); err != nil {
		writeStoreError(w, err)
		return
	}
	s.recordAuditFromRequest(r, core.AuditCategorySecurity, "security.webhook_token.delete", "webhook_token", id, "deleted inbound webhook token", nil)
	writeJSON(w, http.StatusOK, s.buildNotificationConfigResponse())
}

type outboundChannelInput struct {
	ID       string                   `json:"id"`
	Name     string                   `json:"name"`
	Type     core.OutboundChannelType `json:"type"`
	Enabled  *bool                    `json:"enabled"`
	URL      string                   `json:"url"`
	Secret   string                   `json:"secret"`
	Headers  map[string]string        `json:"headers"`
	Events   []string                 `json:"events"`
	Levels   []core.NoticeLevel       `json:"levels"`
	Projects []string                 `json:"projects"`
}

func (s *Server) handleCreateOutboundChannel(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	if s.notifications == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "notification hub unavailable")
		return
	}
	var req outboundChannelInput
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	ch := core.OutboundChannelConfig{
		ID:        core.GenerateHubRecordID("out"),
		Name:      strings.TrimSpace(req.Name),
		Type:      req.Type,
		Enabled:   enabled,
		URL:       strings.TrimSpace(req.URL),
		Secret:    strings.TrimSpace(req.Secret),
		Headers:   cleanStringMap(req.Headers),
		Events:    cleanStringSlice(req.Events),
		Levels:    req.Levels,
		Projects:  cleanStringSlice(req.Projects),
		CreatedAt: nowStr,
		UpdatedAt: nowStr,
	}
	if err := core.ValidateOutboundChannel(ch); err != nil {
		writeStoreError(w, err)
		return
	}
	if err := s.notifications.mutateConfig(func(cfg *core.NotificationHubConfig) error {
		cfg.Outbound = append(cfg.Outbound, ch)
		return nil
	}); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, struct {
		Channel core.OutboundChannelView   `json:"channel"`
		Config  notificationConfigResponse `json:"config"`
	}{
		Channel: ch.RedactedView(),
		Config:  s.buildNotificationConfigResponse(),
	})
}

func (s *Server) handleUpdateOutboundChannel(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	if s.notifications == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "notification hub unavailable")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	var req outboundChannelInput
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)
	var updated core.OutboundChannelConfig
	if err := s.notifications.mutateConfig(func(cfg *core.NotificationHubConfig) error {
		idx := slices.IndexFunc(cfg.Outbound, func(c core.OutboundChannelConfig) bool { return c.ID == id })
		if idx < 0 {
			return fmt.Errorf("%w: outbound channel %s", core.ErrNotFound, id)
		}
		cur := cfg.Outbound[idx].Clone()
		cur.Name = strings.TrimSpace(req.Name)
		cur.Type = req.Type
		if req.Enabled != nil {
			cur.Enabled = *req.Enabled
		}
		cur.URL = strings.TrimSpace(req.URL)
		// 编辑态留空 Secret 时保留既有密钥，避免前端脱敏展示导致误清空
		if trimmedSecret := strings.TrimSpace(req.Secret); trimmedSecret != "" {
			cur.Secret = trimmedSecret
		}
		cur.Headers = cleanStringMap(req.Headers)
		cur.Events = cleanStringSlice(req.Events)
		cur.Levels = req.Levels
		cur.Projects = cleanStringSlice(req.Projects)
		cur.UpdatedAt = nowStr
		if err := core.ValidateOutboundChannel(cur); err != nil {
			return err
		}
		cfg.Outbound[idx] = cur
		updated = cur
		return nil
	}); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Channel core.OutboundChannelView   `json:"channel"`
		Config  notificationConfigResponse `json:"config"`
	}{
		Channel: updated.RedactedView(),
		Config:  s.buildNotificationConfigResponse(),
	})
}

func (s *Server) handleDeleteOutboundChannel(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	if s.notifications == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "notification hub unavailable")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if err := s.notifications.DeleteOutboundChannel(id); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.buildNotificationConfigResponse())
}

func (s *Server) handleTestOutboundChannel(w http.ResponseWriter, r *http.Request) {
	if s.notifications == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "notification hub unavailable")
		return
	}
	var req outboundChannelInput
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	secret := strings.TrimSpace(req.Secret)
	if secret == "" && strings.TrimSpace(req.ID) != "" {
		secret = s.notifications.FindOutboundSecret(strings.TrimSpace(req.ID))
	}
	ch := core.OutboundChannelConfig{
		ID:      strings.TrimSpace(req.ID),
		Name:    firstNonEmpty(req.Name, "Test Channel"),
		Type:    req.Type,
		Enabled: true,
		URL:     strings.TrimSpace(req.URL),
		Secret:  secret,
		Headers: cleanStringMap(req.Headers),
	}
	if err := core.ValidateOutboundChannel(ch); err != nil {
		writeStoreError(w, err)
		return
	}

	testCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	msg := core.OutboundMessage{
		Event:     core.OutboundEventNoticeCreated,
		Title:     fmt.Sprintf("[%s] 通知渠道连通测试", core.AppName),
		Body:      fmt.Sprintf("渠道「%s」配置正常，已成功收到 Askify 测试推送。", ch.Name),
		Level:     core.NoticeSuccess,
		Source:    core.AppName,
		ClickURL:  s.notifications.publicURL,
		Timestamp: time.Now().UTC(),
	}
	res := core.DeliverOutbound(testCtx, s.notifications.httpClient, ch, msg)
	writeJSON(w, http.StatusOK, res)
}

func cleanStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		tk := strings.TrimSpace(k)
		if tk != "" {
			out[tk] = strings.TrimSpace(v)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func cleanStringSlice(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if ts := strings.TrimSpace(s); ts != "" {
			out = append(out, ts)
		}
	}
	return out
}
