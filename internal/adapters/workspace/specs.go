package workspace

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	defaultSpecMaxLines  = 400
	defaultSpecMaxBytes  = 20 * 1024
	defaultSpecStaleDays = 180
)

var (
	specPlaceholderRe = regexp.MustCompile(`(?i)(\bTODO\b|\bTBD\b|\[fill\s+in\]|\[待补充\]|\[占位\]|<!--\s*template\s*-->|<placeholder>)`)
	specDateRe        = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

func (r *Registry) loadSpecReport(ws *discoveredWorkspace, events []TelemetryEvent, now time.Time) SpecReport {
	report := SpecReport{
		Docs:         []SpecDoc{},
		HasTelemetry: len(events) > 0,
	}

	// 从历史事件统计每篇 Spec 的召回热度与易碎次数（spec match / spec audit）。
	hitCounts := map[string]int{}
	staleHits := map[string]int{}
	hasMatchTelemetry := false
	for _, ev := range events {
		if ev.Action == "spec" && ev.Subaction == "match" {
			hasMatchTelemetry = true
			for _, rel := range extractStringSlice(ev.Payload, "matched_specs") {
				norm := normalizeSpecRel(rel)
				if norm != "" {
					hitCounts[norm]++
				}
			}
		}
		if ev.Action == "spec" && ev.Subaction == "audit" {
			for _, rel := range extractStringSlice(ev.Payload, "stale_paths_by_spec") {
				norm := normalizeSpecRel(rel)
				if norm != "" {
					staleHits[norm]++
				}
			}
		}
	}

	var specRoots []string
	if ws.fernflowDir != "" {
		specRoots = append(specRoots, filepath.Join(ws.fernflowDir, "spec"))
	}
	if ws.trellisDir != "" {
		specRoots = append(specRoots, filepath.Join(ws.trellisDir, "spec"))
	}

	seenRel := map[string]bool{}
	staleCutoff := now.AddDate(0, 0, -defaultSpecStaleDays)

	for _, specRoot := range specRoots {
		info, err := os.Lstat(specRoot)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		_ = filepath.WalkDir(specRoot, func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if strings.HasPrefix(d.Name(), ".") && d.Name() != "." {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
				return nil
			}
			rel, err := filepath.Rel(specRoot, path)
			if err != nil {
				return nil
			}
			relSlash := filepath.ToSlash(rel)
			if seenRel[relSlash] {
				return nil
			}
			seenRel[relSlash] = true

			doc, ok := inspectSpecFile(path, relSlash, staleCutoff)
			if !ok {
				return nil
			}
			normKey := normalizeSpecRel(relSlash)
			doc.HitCount = hitCounts[normKey]
			doc.StaleHits = staleHits[normKey]

			report.Docs = append(report.Docs, doc)
			report.Summary.Total++
			report.Summary.TotalBytes += doc.SizeBytes
			report.Summary.TotalLines += doc.LineCount

			switch doc.Status {
			case "archived":
				report.Summary.Archived++
			case "deprecated":
				report.Summary.Deprecated++
			case "superseded":
				report.Summary.Superseded++
			default:
				report.Summary.Active++
			}
			if doc.Oversized {
				report.Summary.OversizedCount++
				report.OversizedDocs = append(report.OversizedDocs, doc)
			}
			if doc.TemplateStub {
				report.Summary.StubCount++
				report.TemplateStubs = append(report.TemplateStubs, doc)
			}
			if doc.Unverified {
				report.Summary.UnverifiedCount++
			}
			if doc.Stale {
				report.Summary.StaleCount++
			}
			if doc.Status == "active" && doc.HitCount > 0 {
				report.HotSpecs = append(report.HotSpecs, doc)
			}
			if hasMatchTelemetry && doc.Status == "active" && doc.HitCount == 0 && !isIndexDoc(relSlash) {
				report.Summary.ZombieCount++
				report.ZombieSpecs = append(report.ZombieSpecs, doc)
			}
			if doc.StaleHits > 0 {
				report.Summary.FragileCount++
				report.FragileSpecs = append(report.FragileSpecs, doc)
			}
			return nil
		})
	}

	sort.Slice(report.Docs, func(i, j int) bool {
		return report.Docs[i].RelPath < report.Docs[j].RelPath
	})
	sort.Slice(report.OversizedDocs, func(i, j int) bool {
		if report.OversizedDocs[i].LineCount != report.OversizedDocs[j].LineCount {
			return report.OversizedDocs[i].LineCount > report.OversizedDocs[j].LineCount
		}
		return report.OversizedDocs[i].SizeBytes > report.OversizedDocs[j].SizeBytes
	})
	sort.Slice(report.HotSpecs, func(i, j int) bool {
		if report.HotSpecs[i].HitCount != report.HotSpecs[j].HitCount {
			return report.HotSpecs[i].HitCount > report.HotSpecs[j].HitCount
		}
		return report.HotSpecs[i].RelPath < report.HotSpecs[j].RelPath
	})
	sort.Slice(report.FragileSpecs, func(i, j int) bool {
		if report.FragileSpecs[i].StaleHits != report.FragileSpecs[j].StaleHits {
			return report.FragileSpecs[i].StaleHits > report.FragileSpecs[j].StaleHits
		}
		return report.FragileSpecs[i].RelPath < report.FragileSpecs[j].RelPath
	})
	sort.Slice(report.ZombieSpecs, func(i, j int) bool {
		if report.ZombieSpecs[i].SizeBytes != report.ZombieSpecs[j].SizeBytes {
			return report.ZombieSpecs[i].SizeBytes > report.ZombieSpecs[j].SizeBytes
		}
		return report.ZombieSpecs[i].RelPath < report.ZombieSpecs[j].RelPath
	})

	return report
}

func inspectSpecFile(fullPath, relSlash string, staleCutoff time.Time) (SpecDoc, bool) {
	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() {
		return SpecDoc{}, false
	}
	raw, err := os.ReadFile(fullPath)
	if err != nil {
		return SpecDoc{}, false
	}
	content := string(raw)
	meta, body := parseSimpleFrontmatter(content)

	lineCount := strings.Count(content, "\n")
	if len(content) > 0 && !strings.HasSuffix(content, "\n") {
		lineCount++
	}

	status := strings.ToLower(firstMetaScalar(meta, "status"))
	if isArchivedSpecPath(relSlash) {
		status = "archived"
	} else if status == "" {
		status = "active"
	}

	title := firstMetaScalar(meta, "title")
	if title == "" {
		title = extractMarkdownTitle(body, filepath.Base(relSlash))
	}
	scope := firstMetaScalar(meta, "scope")
	repos := extractMetaList(meta, "repos", "repo")
	lastVerified := firstMetaScalar(meta, "last_verified", "verified_at", "verified")

	doc := SpecDoc{
		RelPath:      relSlash,
		Title:        title,
		Status:       status,
		Scope:        scope,
		Repos:        repos,
		LastVerified: lastVerified,
		SizeBytes:    info.Size(),
		LineCount:    lineCount,
	}

	if status == "active" && !isIndexDoc(relSlash) {
		if lineCount > defaultSpecMaxLines || info.Size() > defaultSpecMaxBytes {
			doc.Oversized = true
			doc.Issues = append(doc.Issues, "oversized")
		}
		if specPlaceholderRe.MatchString(body) {
			doc.TemplateStub = true
			doc.Issues = append(doc.Issues, "template_stub")
		}
		if lastVerified == "" {
			doc.Unverified = true
			doc.Issues = append(doc.Issues, "unverified")
		} else if specDateRe.MatchString(lastVerified) {
			if parsed, err := time.Parse("2006-01-02", lastVerified); err == nil && parsed.Before(staleCutoff) {
				doc.Stale = true
				doc.Issues = append(doc.Issues, "stale_verified")
			}
		}
	}

	return doc, true
}

func isArchivedSpecPath(relSlash string) bool {
	parts := strings.Split(strings.ToLower(relSlash), "/")
	for _, p := range parts[:len(parts)-1] {
		if p == "archive" || p == "_archive" {
			return true
		}
	}
	return false
}

func isIndexDoc(relSlash string) bool {
	base := strings.ToLower(filepath.Base(relSlash))
	return base == "index.md" || base == "readme.md"
}

func normalizeSpecRel(rel string) string {
	s := filepath.ToSlash(strings.TrimSpace(rel))
	s = strings.TrimPrefix(s, "./")
	for _, prefix := range []string{".fernflow/spec/", ".trellis/spec/", "spec/"} {
		if strings.HasPrefix(s, prefix) {
			s = strings.TrimPrefix(s, prefix)
		}
	}
	return s
}

// parseSimpleFrontmatter 解析标准 Markdown 顶部 YAML 子集 frontmatter（兼容标量、行内数组与缩进列表）。
func parseSimpleFrontmatter(content string) (map[string][]string, string) {
	clean := strings.TrimPrefix(content, "\xef\xbb\xbf")
	lines := strings.Split(clean, "\n")
	if len(lines) < 3 || strings.TrimSpace(lines[0]) != "---" {
		return nil, clean
	}
	endIdx := -1
	for i := 1; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if t == "---" || t == "..." {
			endIdx = i
			break
		}
	}
	if endIdx < 0 {
		return nil, clean
	}

	meta := map[string][]string{}
	currentListKey := ""
	for _, rawLine := range lines[1:endIdx] {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "- ") && currentListKey != "" {
			val := unquoteYAML(strings.TrimSpace(strings.TrimPrefix(trimmed, "- ")))
			if val != "" {
				meta[currentListKey] = append(meta[currentListKey], val)
			}
			continue
		}
		idx := strings.Index(trimmed, ":")
		if idx <= 0 {
			currentListKey = ""
			continue
		}
		key := strings.ToLower(strings.TrimSpace(trimmed[:idx]))
		val := strings.TrimSpace(trimmed[idx+1:])
		if val == "" {
			currentListKey = key
			continue
		}
		currentListKey = ""
		if strings.HasPrefix(val, "[") && strings.HasSuffix(val, "]") {
			inner := strings.TrimSpace(val[1 : len(val)-1])
			if inner != "" {
				for _, item := range strings.Split(inner, ",") {
					v := unquoteYAML(strings.TrimSpace(item))
					if v != "" {
						meta[key] = append(meta[key], v)
					}
				}
			}
			continue
		}
		if v := unquoteYAML(val); v != "" {
			meta[key] = []string{v}
		}
	}

	body := strings.Join(lines[endIdx+1:], "\n")
	return meta, body
}

func unquoteYAML(s string) string {
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return s[1 : len(s)-1]
	}
	return s
}

func firstMetaScalar(meta map[string][]string, keys ...string) string {
	for _, k := range keys {
		if vals := meta[k]; len(vals) > 0 && strings.TrimSpace(vals[0]) != "" {
			return strings.TrimSpace(vals[0])
		}
	}
	return ""
}

func extractMetaList(meta map[string][]string, keys ...string) []string {
	seen := map[string]bool{}
	var out []string
	for _, k := range keys {
		for _, v := range meta[k] {
			v = strings.TrimSpace(v)
			if v != "" && !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
	}
	return out
}
