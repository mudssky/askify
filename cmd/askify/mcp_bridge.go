package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/mudssky/askify/internal/blob"
)

// isLoopbackBaseURL 判断服务端基址是否指向本机回环地址（localhost / 127.0.0.1 / ::1）。
// 同机回环可直接走 ref_type=path 零拷贝；跨机远端则由 stdio 桥自动上传本地文件并改写为 blob。
func isLoopbackBaseURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return true
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" || host == "localhost" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// rewriteMCPPayloadForRemote 拦截发往远端服务端的 MCP tools/call 请求，
// 自动将参数树中引用的本机文件路径上传为 Blob 并改写为 ref_type="blob"；
// 若目标为本机回环且未强制上传，则直接原样透传。
func rewriteMCPPayloadForRemote(ctx context.Context, client *apiClient, raw []byte, forceUpload bool) ([]byte, error) {
	if client == nil || (!forceUpload && isLoopbackBaseURL(client.baseURL)) {
		return raw, nil
	}

	var envelope map[string]any
	if json.Unmarshal(raw, &envelope) != nil {
		// 非合法 JSON-RPC 对象行原样透传给上游处理，避免吞掉协议错误
		return raw, nil //nolint:nilerr // non-object JSON-RPC lines are intentionally passed through
	}
	method, _ := envelope["method"].(string)
	if method != "tools/call" {
		return raw, nil
	}
	params, ok := envelope["params"].(map[string]any)
	if !ok {
		return raw, nil
	}
	toolName, _ := params["name"].(string)
	switch toolName {
	case "askify_push_artifact", "askify_ask", "askify_push":
	default:
		return raw, nil
	}
	argsMap, ok := params["arguments"].(map[string]any)
	if !ok {
		return raw, nil
	}

	rewritten, err := rewriteLocalPathsInValue(ctx, client, argsMap, toolName == "askify_push_artifact")
	if err != nil {
		return nil, err
	}
	if !rewritten {
		return raw, nil
	}
	encoded, err := json.Marshal(envelope)
	if err != nil {
		return nil, fmt.Errorf("encode rewritten MCP payload: %w", err)
	}
	return encoded, nil
}

func rewriteLocalPathsInValue(ctx context.Context, client *apiClient, val any, isTopArtifact bool) (bool, error) {
	switch node := val.(type) {
	case map[string]any:
		changed := false
		if didUpload, err := maybeUploadLocalRefMap(ctx, client, node, isTopArtifact); err != nil {
			return false, err
		} else if didUpload {
			changed = true
		}
		for _, v := range node {
			subChanged, err := rewriteLocalPathsInValue(ctx, client, v, false)
			if err != nil {
				return false, err
			}
			if subChanged {
				changed = true
			}
		}
		return changed, nil
	case []any:
		changed := false
		for _, elem := range node {
			subChanged, err := rewriteLocalPathsInValue(ctx, client, elem, false)
			if err != nil {
				return false, err
			}
			if subChanged {
				changed = true
			}
		}
		return changed, nil
	default:
		return false, nil
	}
}

func maybeUploadLocalRefMap(ctx context.Context, client *apiClient, m map[string]any, allowImplicitPath bool) (bool, error) {
	rawRef, hasRef := m["ref"].(string)
	ref := strings.TrimSpace(rawRef)
	if !hasRef || ref == "" {
		return false, nil
	}
	refType, _ := m["ref_type"].(string)
	refType = strings.ToLower(strings.TrimSpace(refType))

	shouldUpload := false
	switch refType {
	case "path":
		shouldUpload = true
	case "":
		if allowImplicitPath && looksLikeExistingLocalPath(ref) {
			shouldUpload = true
		}
	default:
		return false, nil
	}
	if !shouldUpload {
		return false, nil
	}

	cleanPath := filepath.Clean(ref)
	if _, err := os.Stat(cleanPath); err != nil {
		return false, fmt.Errorf("local path %q not found on client machine: %w", cleanPath, err)
	}
	meta, err := client.uploadLocalPath(ctx, cleanPath, false)
	if err != nil {
		return false, fmt.Errorf("auto-upload local path %q failed: %w", cleanPath, err)
	}

	m["ref_type"] = "blob"
	m["ref"] = meta.ID
	if fn, _ := m["filename"].(string); strings.TrimSpace(fn) == "" && strings.TrimSpace(meta.Filename) != "" {
		m["filename"] = meta.Filename
	}
	if ct, _ := m["mime"].(string); strings.TrimSpace(ct) == "" && strings.TrimSpace(meta.ContentType) != "" {
		m["mime"] = meta.ContentType
	}
	if _, hasSize := m["size"]; !hasSize && meta.Size > 0 {
		m["size"] = meta.Size
	}
	if allowImplicitPath {
		if k, _ := m["kind"].(string); strings.TrimSpace(k) == "" && meta.Kind == blob.KindArchive {
			m["kind"] = "html"
		}
	}
	return true, nil
}

func looksLikeExistingLocalPath(ref string) bool {
	lower := strings.ToLower(ref)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(ref, "f-") || strings.HasPrefix(ref, "d-") {
		return false
	}
	_, err := os.Stat(filepath.Clean(ref))
	return err == nil
}

func extractJSONRPCID(raw []byte) any {
	var msg struct {
		ID any `json:"id"`
	}
	if err := json.Unmarshal(raw, &msg); err != nil {
		return nil
	}
	return msg.ID
}

type jsonRPCErrorBody struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type jsonRPCErrorEnvelope struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      any              `json:"id,omitempty"`
	Error   jsonRPCErrorBody `json:"error"`
}

func encodeJSONRPCError(id any, code int, msg string) string {
	b, err := json.Marshal(jsonRPCErrorEnvelope{
		JSONRPC: "2.0",
		ID:      id,
		Error: jsonRPCErrorBody{
			Code:    code,
			Message: msg,
		},
	})
	if err != nil {
		return `{"jsonrpc":"2.0","error":{"code":-32000,"message":"internal marshal error"}}`
	}
	return string(b)
}
