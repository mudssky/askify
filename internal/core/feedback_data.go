package core

import (
	"encoding/json"
	"strings"
)

const redactedSecretValue = "***"

var sensitiveFeedbackKeyTokens = []string{
	"password",
	"passwd",
	"secret",
	"token",
	"apikey",
	"accesskey",
	"privatekey",
	"credential",
	"authorization",
	"cookie",
}

// CloneFeedbackData 递归深拷贝结构化微应用回执数据，避免外部修改污染 Store 内存态。
func CloneFeedbackData(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	return cloneAnyMap(in, false)
}

// RedactFeedbackData 深拷贝并将敏感键（password / token / secret / api_key 等）对应的非空标量值脱敏为 "***"。
func RedactFeedbackData(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	return cloneAnyMap(in, true)
}

func cloneAnyMap(in map[string]any, redact bool) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		if redact && isSensitiveFeedbackKey(k) {
			out[k] = redactSensitiveValue(v)
			continue
		}
		out[k] = cloneAnyValue(v, redact)
	}
	return out
}

func cloneAnyValue(v any, redact bool) any {
	switch typed := v.(type) {
	case nil, bool, string, int, int64, float64:
		return typed
	case map[string]any:
		return cloneAnyMap(typed, redact)
	case []any:
		out := make([]any, len(typed))
		for i, elem := range typed {
			out[i] = cloneAnyValue(elem, redact)
		}
		return out
	default:
		// 兼容其他 Go 切片/结构体：经 JSON 规范化为通用 map/slice/scalar。
		raw, err := json.Marshal(typed)
		if err != nil {
			return typed
		}
		var normalized any
		if err := json.Unmarshal(raw, &normalized); err != nil {
			return typed
		}
		return cloneAnyValue(normalized, redact)
	}
}

func redactSensitiveValue(v any) any {
	switch typed := v.(type) {
	case nil:
		return nil
	case string:
		if strings.TrimSpace(typed) == "" {
			return ""
		}
		return redactedSecretValue
	case map[string]any:
		return cloneAnyMap(typed, true)
	case []any:
		out := make([]any, len(typed))
		for i, elem := range typed {
			out[i] = redactSensitiveValue(elem)
		}
		return out
	default:
		return redactedSecretValue
	}
}

func isSensitiveFeedbackKey(key string) bool {
	var b strings.Builder
	b.Grow(len(key))
	for _, r := range strings.ToLower(strings.TrimSpace(key)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	norm := b.String()
	if norm == "" {
		return false
	}
	for _, tok := range sensitiveFeedbackKeyTokens {
		if strings.Contains(norm, tok) {
			return true
		}
	}
	return false
}
