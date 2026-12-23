package core

import (
	"encoding/json"
	"math"
	"sort"
	"strings"
	"time"
)

const sqliteTimestampLayout = "2006-01-02T15:04:05.000000000Z"

func formatSQLiteTime(t time.Time) string {
	return t.UTC().Format(sqliteTimestampLayout)
}

func parseFlexibleTime(raw string) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC()
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC()
	}
	return time.Time{}
}

func marshalMetaJSON(meta map[string]any) string {
	if len(meta) == 0 {
		return "{}"
	}
	b, err := json.Marshal(meta)
	if err != nil || len(b) == 0 {
		return "{}"
	}
	return string(b)
}

func unmarshalMetaJSON(raw []byte) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil || len(out) == 0 {
		return nil
	}
	return out
}

type telemetrySummaryRow struct {
	CreatedAt    time.Time
	Entry        string
	Agent        string
	Command      string
	OK           bool
	ErrorCode    string
	DurationMS   int64
	HumanWaitMS  int64
	AutoReleased bool
	AssetKind    string
	UserID       string
	Username     string
	DeviceID     string
	DeviceName   string
	Host         string
	OS           string
	Arch         string
}

type bucketAgg struct {
	key        string
	count      int
	failed     int
	durationMS int64
}

type telemetrySummaryAccumulator struct {
	from              time.Time
	to                time.Time
	total             int
	success           int
	failed            int
	totalDurationMS   int64
	totalHumanWaitMS  int64
	humanWaitSamples  int
	autoReleasedCount int
	uniqueUsers       map[string]struct{}
	uniqueDevices     map[string]struct{}
	daily             map[string]*TelemetryDailyPoint
	errors            map[string]*bucketAgg
	agents            map[string]*bucketAgg
	entries           map[string]*bucketAgg
	commands          map[string]*bucketAgg
	assetKinds        map[string]*bucketAgg
	devices           map[string]*TelemetryDeviceBucket
	users             map[string]*TelemetryUserBucket
}

func newTelemetrySummaryAccumulator(from, to time.Time) *telemetrySummaryAccumulator {
	return &telemetrySummaryAccumulator{
		from:          from.UTC(),
		to:            to.UTC(),
		uniqueUsers:   make(map[string]struct{}),
		uniqueDevices: make(map[string]struct{}),
		daily:         make(map[string]*TelemetryDailyPoint),
		errors:        make(map[string]*bucketAgg),
		agents:        make(map[string]*bucketAgg),
		entries:       make(map[string]*bucketAgg),
		commands:      make(map[string]*bucketAgg),
		assetKinds:    make(map[string]*bucketAgg),
		devices:       make(map[string]*TelemetryDeviceBucket),
		users:         make(map[string]*TelemetryUserBucket),
	}
}

func (a *telemetrySummaryAccumulator) Add(r telemetrySummaryRow) {
	a.total++
	if r.OK {
		a.success++
	} else {
		a.failed++
	}
	if r.DurationMS > 0 {
		a.totalDurationMS += r.DurationMS
	}
	if r.HumanWaitMS > 0 {
		a.totalHumanWaitMS += r.HumanWaitMS
		a.humanWaitSamples++
	}
	if r.AutoReleased {
		a.autoReleasedCount++
	}

	a.addDailyRow(r)
	addTelemetryBucket(a.agents, r.Agent, r.OK, r.DurationMS)
	addTelemetryBucket(a.entries, r.Entry, r.OK, r.DurationMS)
	addTelemetryBucket(a.commands, r.Command, r.OK, r.DurationMS)
	if r.AssetKind != "" && r.AssetKind != "none" {
		addTelemetryBucket(a.assetKinds, r.AssetKind, r.OK, r.DurationMS)
	}
	if !r.OK && r.ErrorCode != "" {
		addTelemetryBucket(a.errors, r.ErrorCode, r.OK, r.DurationMS)
	}
	a.addUserRow(r)
	a.addDeviceRow(r)
}

func (a *telemetrySummaryAccumulator) addDailyRow(r telemetrySummaryRow) {
	day := r.CreatedAt.UTC().Format("2006-01-02")
	dp := a.daily[day]
	if dp == nil {
		dp = &TelemetryDailyPoint{Date: day}
		a.daily[day] = dp
	}
	dp.Total++
	if r.OK {
		dp.Success++
	} else {
		dp.Failed++
	}
}

func addTelemetryBucket(m map[string]*bucketAgg, key string, ok bool, durationMS int64) {
	if key == "" {
		return
	}
	b := m[key]
	if b == nil {
		b = &bucketAgg{key: key}
		m[key] = b
	}
	b.count++
	if !ok {
		b.failed++
	}
	if durationMS > 0 {
		b.durationMS += durationMS
	}
}

func (a *telemetrySummaryAccumulator) addUserRow(r telemetrySummaryRow) {
	if r.UserID == "" && r.Username == "" {
		return
	}
	uKey := r.UserID
	if uKey == "" {
		uKey = r.Username
	}
	a.uniqueUsers[uKey] = struct{}{}
	ub := a.users[uKey]
	if ub == nil {
		ub = &TelemetryUserBucket{
			UserID:   r.UserID,
			Username: r.Username,
		}
		a.users[uKey] = ub
	}
	if ub.Username == "" && r.Username != "" {
		ub.Username = r.Username
	}
	ub.Count++
	if !r.OK {
		ub.Failed++
	}
	if r.CreatedAt.After(ub.LastSeenAt) {
		ub.LastSeenAt = r.CreatedAt.UTC()
	}
}

func (a *telemetrySummaryAccumulator) addDeviceRow(r telemetrySummaryRow) {
	if r.DeviceID == "" && r.Host == "" {
		return
	}
	dKey := r.DeviceID
	if dKey == "" {
		dKey = "host:" + r.Host
	}
	a.uniqueDevices[dKey] = struct{}{}
	db := a.devices[dKey]
	if db == nil {
		db = &TelemetryDeviceBucket{
			DeviceID:   r.DeviceID,
			DeviceName: r.DeviceName,
			Host:       r.Host,
			OS:         r.OS,
			Arch:       r.Arch,
		}
		a.devices[dKey] = db
	}
	if db.DeviceName == "" {
		db.DeviceName = r.DeviceName
	}
	if db.Host == "" {
		db.Host = r.Host
	}
	if db.OS == "" {
		db.OS = r.OS
	}
	if db.Arch == "" {
		db.Arch = r.Arch
	}
	db.Count++
	if !r.OK {
		db.Failed++
	}
	if r.CreatedAt.After(db.LastSeenAt) {
		db.LastSeenAt = r.CreatedAt.UTC()
	}
}

func (a *telemetrySummaryAccumulator) buildDailySeries() []TelemetryDailyPoint {
	if !a.from.IsZero() && !a.to.IsZero() && !a.to.Before(a.from) {
		startDay := time.Date(a.from.Year(), a.from.Month(), a.from.Day(), 0, 0, 0, 0, time.UTC)
		endDay := time.Date(a.to.Year(), a.to.Month(), a.to.Day(), 0, 0, 0, 0, time.UTC)
		spanDays := int(endDay.Sub(startDay)/(24*time.Hour)) + 1
		if spanDays >= 1 && spanDays <= 95 {
			series := make([]TelemetryDailyPoint, 0, spanDays)
			for cur := startDay; !cur.After(endDay); cur = cur.AddDate(0, 0, 1) {
				key := cur.Format("2006-01-02")
				if dp, ok := a.daily[key]; ok {
					series = append(series, *dp)
				} else {
					series = append(series, TelemetryDailyPoint{Date: key})
				}
			}
			return series
		}
	}
	series := make([]TelemetryDailyPoint, 0, len(a.daily))
	for _, dp := range a.daily {
		series = append(series, *dp)
	}
	sort.Slice(series, func(i, j int) bool { return series[i].Date < series[j].Date })
	return series
}

func (a *telemetrySummaryAccumulator) Build() *TelemetrySummary {
	out := &TelemetrySummary{
		From:              a.from,
		To:                a.to,
		TotalCalls:        a.total,
		SuccessCalls:      a.success,
		FailedCalls:       a.failed,
		HumanWaitSamples:  a.humanWaitSamples,
		AutoReleasedCount: a.autoReleasedCount,
		UniqueUsers:       len(a.uniqueUsers),
		UniqueDevices:     len(a.uniqueDevices),
		Daily:             make([]TelemetryDailyPoint, 0, len(a.daily)),
		TopErrors:         bucketsToSlice(a.errors, 10),
		ByAgent:           bucketsToSlice(a.agents, 12),
		ByEntry:           bucketsToSlice(a.entries, 8),
		ByCommand:         bucketsToSlice(a.commands, 15),
		ByAssetKind:       bucketsToSlice(a.assetKinds, 10),
		ByDevice:          make([]TelemetryDeviceBucket, 0, len(a.devices)),
		ByUser:            make([]TelemetryUserBucket, 0, len(a.users)),
	}
	if a.total > 0 {
		out.SuccessRate = math.Round(float64(a.success)*1000/float64(a.total)) / 10
		out.AvgDurationMS = a.totalDurationMS / int64(a.total)
		out.AutoReleaseRate = math.Round(float64(a.autoReleasedCount)*1000/float64(a.total)) / 10
	}
	if a.humanWaitSamples > 0 {
		out.AvgHumanWaitMS = a.totalHumanWaitMS / int64(a.humanWaitSamples)
	}

	// 补全窗口内的连续日期轴（最多 95 天，超出时只输出有数据的日期）
	out.Daily = a.buildDailySeries()

	for _, db := range a.devices {
		out.ByDevice = append(out.ByDevice, *db)
	}
	sort.Slice(out.ByDevice, func(i, j int) bool {
		if out.ByDevice[i].Count != out.ByDevice[j].Count {
			return out.ByDevice[i].Count > out.ByDevice[j].Count
		}
		return out.ByDevice[i].LastSeenAt.After(out.ByDevice[j].LastSeenAt)
	})
	if len(out.ByDevice) > 20 {
		out.ByDevice = out.ByDevice[:20]
	}

	for _, ub := range a.users {
		out.ByUser = append(out.ByUser, *ub)
	}
	sort.Slice(out.ByUser, func(i, j int) bool {
		if out.ByUser[i].Count != out.ByUser[j].Count {
			return out.ByUser[i].Count > out.ByUser[j].Count
		}
		return out.ByUser[i].LastSeenAt.After(out.ByUser[j].LastSeenAt)
	})
	if len(out.ByUser) > 30 {
		out.ByUser = out.ByUser[:30]
	}

	return out
}

func bucketsToSlice(m map[string]*bucketAgg, limit int) []TelemetryBucket {
	out := make([]TelemetryBucket, 0, len(m))
	for _, b := range m {
		avg := int64(0)
		if b.count > 0 {
			avg = b.durationMS / int64(b.count)
		}
		out = append(out, TelemetryBucket{
			Key:    b.key,
			Count:  b.count,
			Failed: b.failed,
			AvgMS:  avg,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Key < out[j].Key
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}
