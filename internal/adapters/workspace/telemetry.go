package workspace

import (
	"bufio"
	"bytes"
	"encoding/json"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
)

var eventFileRe = regexp.MustCompile(`^events-\d{4}-(?:0[1-9]|1[0-2])\.jsonl$`)

const (
	maxReportFeedbacks     = 50
	FeedbackStatusOpen     = "open"
	FeedbackStatusResolved = "resolved"
	FeedbackStatusWontfix  = "wontfix"
)

func parseEventsJSONLBytes(raw []byte) []TelemetryEvent {
	var out []TelemetryEvent
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 64*1024), 2*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var ev TelemetryEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		if ev.Action == "" {
			continue
		}
		out = append(out, ev)
	}
	return out
}

func filterTelemetryEvents(all []TelemetryEvent, filter EventFilter, now time.Time) []TelemetryEvent {
	var cutoff time.Time
	if filter.Days > 0 {
		cutoff = now.AddDate(0, 0, -filter.Days)
	}
	actionFilter := strings.ToLower(strings.TrimSpace(filter.Action))
	queryFilter := strings.ToLower(strings.TrimSpace(filter.Query))

	out := make([]TelemetryEvent, 0, len(all))
	for _, ev := range all {
		if !cutoff.IsZero() {
			if ts, ok := parseEventTime(ev.Timestamp); ok && ts.Before(cutoff) {
				continue
			}
		}
		if filter.OnlyFail && ev.OK {
			continue
		}
		if actionFilter != "" {
			key := strings.ToLower(formatActionKey(ev))
			if key != actionFilter && strings.ToLower(ev.Action) != actionFilter {
				continue
			}
		}
		if queryFilter != "" {
			haystack := strings.ToLower(strings.Join([]string{
				ev.WorkspaceID,
				ev.WorkspaceName,
				ev.Action,
				ev.Subaction,
				ev.Host,
				ev.TaskID,
				ev.Scope,
				ev.ErrorCode,
				ev.ErrorType,
				ev.CwdRel,
				strings.Join(ev.ArgsSummary, " "),
				extractStringField(ev.Payload, "category"),
				extractStringField(ev.Payload, "severity"),
				extractStringField(ev.Payload, "summary"),
				extractStringField(ev.Payload, "cmd"),
				extractStringField(ev.Payload, "suggestion"),
				extractStringField(ev.Payload, "target_event_id"),
				extractStringField(ev.Payload, "status"),
				extractStringField(ev.Payload, "note"),
			}, " "))
			if !strings.Contains(haystack, queryFilter) {
				continue
			}
		}
		out = append(out, ev)
	}
	return out
}

func computeTelemetryReport(all []TelemetryEvent, days int, now time.Time) TelemetryReport {
	report := TelemetryReport{
		Days:        days,
		DailyTrend:  []DailyPoint{},
		ByAction:    []ActionStat{},
		ByHost:      []NamedCount{},
		ByTask:      []NamedCount{},
		ByError:     []NamedCount{},
		ZeroHitDirs: []NamedCount{},
		Feedbacks:   []TelemetryFeedbackItem{},
	}

	windowed := filterTelemetryEvents(all, EventFilter{Days: days}, now)
	if len(windowed) == 0 {
		return report
	}

	dailyMap := map[string]*DailyPoint{}
	actionMap := map[string]*actionAcc{}
	hostMap := map[string]*NamedCount{}
	taskMap := map[string]*NamedCount{}
	errorMap := map[string]int{}
	zeroDirMap := map[string]int{}
	feedbacks := make([]TelemetryFeedbackItem, 0)
	durations := make([]float64, 0, len(windowed))
	var sumDuration float64

	for _, ev := range windowed {
		report.TotalEvents++
		if ev.OK {
			report.SuccessEvents++
		} else {
			report.ErrorEvents++
			code := strings.TrimSpace(ev.ErrorCode)
			if code == "" {
				code = strings.TrimSpace(ev.ErrorType)
			}
			if code == "" {
				code = "unknown_error"
			}
			errorMap[code]++
		}

		if ev.DurationMs >= 0 {
			durations = append(durations, ev.DurationMs)
			sumDuration += ev.DurationMs
		}

		dayKey := extractDateDay(ev.Timestamp)
		if dayKey != "" {
			pt, ok := dailyMap[dayKey]
			if !ok {
				pt = &DailyPoint{Date: dayKey}
				dailyMap[dayKey] = pt
			}
			pt.Total++
			if !ev.OK {
				pt.Errors++
			}
		}

		aKey := formatActionKey(ev)
		acc, ok := actionMap[aKey]
		if !ok {
			acc = &actionAcc{key: aKey}
			actionMap[aKey] = acc
		}
		acc.count++
		if !ev.OK {
			acc.errors++
		}
		if ev.DurationMs >= 0 {
			acc.totalMs += ev.DurationMs
		}

		hostKey := strings.TrimSpace(ev.Host)
		if hostKey == "" {
			hostKey = "unknown"
		}
		hc, ok := hostMap[hostKey]
		if !ok {
			hc = &NamedCount{Name: hostKey}
			hostMap[hostKey] = hc
		}
		hc.Count++
		if !ev.OK {
			hc.Errors++
		}

		if taskID := strings.TrimSpace(ev.TaskID); taskID != "" {
			tc, ok := taskMap[taskID]
			if !ok {
				tc = &NamedCount{Name: taskID}
				taskMap[taskID] = tc
			}
			tc.Count++
			if !ev.OK {
				tc.Errors++
			}
		}

		if ev.Payload != nil {
			if trunc, _ := ev.Payload["truncated"].(bool); trunc {
				report.TruncatedCount++
			} else if refTrunc, _ := ev.Payload["refs_truncated"].(bool); refTrunc {
				report.TruncatedCount++
			}
			noActiveSpecs, _ := ev.Payload["no_active_specs"].(bool)
			if zh, _ := ev.Payload["zero_hit"].(bool); zh && !noActiveSpecs {
				report.ZeroHitCount++
				for _, dir := range extractStringSlice(ev.Payload, "candidate_dirs") {
					if dir != "" {
						zeroDirMap[dir]++
					}
				}
			}
		}
		if fb, ok := extractFeedbackItem(ev); ok {
			feedbacks = append(feedbacks, fb)
		}
	}

	report.SuccessRate = roundOneDecimal(float64(report.SuccessEvents) * 100 / float64(report.TotalEvents))
	if len(durations) > 0 {
		report.AvgDurationMs = roundOneDecimal(sumDuration / float64(len(durations)))
		sort.Float64s(durations)
		p95Idx := int(math.Ceil(0.95*float64(len(durations)))) - 1
		if p95Idx < 0 {
			p95Idx = 0
		}
		if p95Idx >= len(durations) {
			p95Idx = len(durations) - 1
		}
		report.P95DurationMs = roundOneDecimal(durations[p95Idx])
	}

	for _, pt := range dailyMap {
		report.DailyTrend = append(report.DailyTrend, *pt)
	}
	sort.Slice(report.DailyTrend, func(i, j int) bool {
		return report.DailyTrend[i].Date < report.DailyTrend[j].Date
	})

	for _, acc := range actionMap {
		avg := 0.0
		if acc.count > 0 {
			avg = roundOneDecimal(acc.totalMs / float64(acc.count))
		}
		report.ByAction = append(report.ByAction, ActionStat{
			Key:    acc.key,
			Count:  acc.count,
			Errors: acc.errors,
			AvgMs:  avg,
		})
	}
	sort.Slice(report.ByAction, func(i, j int) bool {
		if report.ByAction[i].Count != report.ByAction[j].Count {
			return report.ByAction[i].Count > report.ByAction[j].Count
		}
		return report.ByAction[i].Key < report.ByAction[j].Key
	})

	report.ByHost = sortNamedCounts(hostMap, 12)
	report.ByTask = sortNamedCounts(taskMap, 12)
	report.ByError = sortSimpleCounts(errorMap, 10)
	report.ZeroHitDirs = sortSimpleCounts(zeroDirMap, 10)

	// 从全量事件按时间升序折叠 feedback resolve 状态，确保跨时间窗解决也能反映最新处理结果。
	resolutions := foldFeedbackResolutions(all)
	openCount := 0
	for i := range feedbacks {
		if st, ok := resolutions[feedbacks[i].EventID]; ok {
			feedbacks[i].Status = st.status
			if st.status != FeedbackStatusOpen {
				feedbacks[i].ResolvedAt = st.resolvedAt
				feedbacks[i].ResolutionNote = st.note
			}
		}
		if feedbacks[i].Status == "" {
			feedbacks[i].Status = FeedbackStatusOpen
		}
		if feedbacks[i].Status == FeedbackStatusOpen {
			openCount++
		}
	}

	report.FeedbackCount = len(feedbacks)
	report.FeedbackOpenCount = openCount
	if len(feedbacks) > 0 {
		// 未处理（open）优先置顶，已处理/已忽略沉底；同组内按时间倒序排列。
		sort.Slice(feedbacks, func(i, j int) bool {
			openI := feedbacks[i].Status == FeedbackStatusOpen
			openJ := feedbacks[j].Status == FeedbackStatusOpen
			if openI != openJ {
				return openI
			}
			if feedbacks[i].Timestamp != feedbacks[j].Timestamp {
				return feedbacks[i].Timestamp > feedbacks[j].Timestamp
			}
			return feedbacks[i].EventID > feedbacks[j].EventID
		})
		if len(feedbacks) > maxReportFeedbacks {
			feedbacks = feedbacks[:maxReportFeedbacks]
		}
		report.Feedbacks = feedbacks
	}

	return report
}

type actionAcc struct {
	key     string
	count   int
	errors  int
	totalMs float64
}

func formatActionKey(ev TelemetryEvent) string {
	if strings.TrimSpace(ev.Subaction) != "" {
		return ev.Action + " " + ev.Subaction
	}
	return ev.Action
}

func parseEventTime(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func extractDateDay(ts string) string {
	if len(ts) >= 10 && specDateRe.MatchString(ts[:10]) {
		return ts[:10]
	}
	if t, ok := parseEventTime(ts); ok {
		return t.UTC().Format("2006-01-02")
	}
	return ""
}

func extractStringField(payload map[string]any, key string) string {
	if payload == nil {
		return ""
	}
	s, ok := payload[key].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}

func extractFeedbackItem(ev TelemetryEvent) (TelemetryFeedbackItem, bool) {
	if !ev.OK || strings.TrimSpace(ev.Action) != "feedback" || strings.TrimSpace(ev.Subaction) != "add" {
		return TelemetryFeedbackItem{}, false
	}
	summary := extractStringField(ev.Payload, "summary")
	if summary == "" {
		return TelemetryFeedbackItem{}, false
	}
	severity := extractStringField(ev.Payload, "severity")
	if severity == "" {
		severity = "medium"
	}
	category := extractStringField(ev.Payload, "category")
	if category == "" {
		category = "workflow"
	}
	return TelemetryFeedbackItem{
		EventID:       strings.TrimSpace(ev.EventID),
		Timestamp:     strings.TrimSpace(ev.Timestamp),
		WorkspaceID:   strings.TrimSpace(ev.WorkspaceID),
		WorkspaceName: strings.TrimSpace(ev.WorkspaceName),
		TaskID:        strings.TrimSpace(ev.TaskID),
		Host:          strings.TrimSpace(ev.Host),
		Category:      category,
		Severity:      severity,
		Status:        FeedbackStatusOpen,
		Summary:       summary,
		Cmd:           extractStringField(ev.Payload, "cmd"),
		Suggestion:    extractStringField(ev.Payload, "suggestion"),
	}, true
}

type feedbackResolutionState struct {
	status     string
	resolvedAt string
	note       string
}

func normalizeFeedbackStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case FeedbackStatusOpen:
		return FeedbackStatusOpen
	case FeedbackStatusResolved:
		return FeedbackStatusResolved
	case FeedbackStatusWontfix:
		return FeedbackStatusWontfix
	default:
		return ""
	}
}

// foldFeedbackResolutions 按时间升序折叠所有成功的 feedback resolve 事件，
// 避免底层存储按倒序返回事件时旧状态覆盖新状态。
func foldFeedbackResolutions(all []TelemetryEvent) map[string]feedbackResolutionState {
	type resolveRec struct {
		ts       string
		eventID  string
		targetID string
		status   string
		note     string
	}
	recs := make([]resolveRec, 0)
	for _, ev := range all {
		if !ev.OK || strings.TrimSpace(ev.Action) != "feedback" || strings.TrimSpace(ev.Subaction) != "resolve" {
			continue
		}
		targetID := extractStringField(ev.Payload, "target_event_id")
		status := normalizeFeedbackStatus(extractStringField(ev.Payload, "status"))
		if targetID == "" || status == "" {
			continue
		}
		recs = append(recs, resolveRec{
			ts:       strings.TrimSpace(ev.Timestamp),
			eventID:  strings.TrimSpace(ev.EventID),
			targetID: targetID,
			status:   status,
			note:     extractStringField(ev.Payload, "note"),
		})
	}
	if len(recs) == 0 {
		return nil
	}
	sort.Slice(recs, func(i, j int) bool {
		if recs[i].ts != recs[j].ts {
			return recs[i].ts < recs[j].ts
		}
		return recs[i].eventID < recs[j].eventID
	})
	states := make(map[string]feedbackResolutionState, len(recs))
	for _, r := range recs {
		if r.status == FeedbackStatusOpen {
			states[r.targetID] = feedbackResolutionState{status: FeedbackStatusOpen}
			continue
		}
		states[r.targetID] = feedbackResolutionState{
			status:     r.status,
			resolvedAt: r.ts,
			note:       r.note,
		}
	}
	return states
}

func extractStringSlice(payload map[string]any, key string) []string {
	if payload == nil {
		return nil
	}
	raw, ok := payload[key]
	if !ok || raw == nil {
		return nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out
}

func sortNamedCounts(m map[string]*NamedCount, limit int) []NamedCount {
	out := make([]NamedCount, 0, len(m))
	for _, v := range m {
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func sortSimpleCounts(m map[string]int, limit int) []NamedCount {
	if len(m) == 0 {
		return []NamedCount{}
	}
	out := make([]NamedCount, 0, len(m))
	for k, v := range m {
		out = append(out, NamedCount{Name: k, Count: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func roundOneDecimal(v float64) float64 {
	return math.Round(v*10) / 10
}
