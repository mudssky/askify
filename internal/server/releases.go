package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mudssky/askify/internal/core"
)

// DesktopReleaseInfo 描述某个操作系统/架构对应的最新桌面端可更新产物。
type DesktopReleaseInfo struct {
	Available   bool   `json:"available"`
	OS          string `json:"os"`
	Arch        string `json:"arch"`
	Version     string `json:"version,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
	Size        int64  `json:"size,omitempty"`
	Filename    string `json:"filename,omitempty"`
	PublishedAt string `json:"published_at,omitempty"`
	Notes       string `json:"notes,omitempty"`
	DownloadURL string `json:"download_url,omitempty"`
}

type desktopReleaseManifest struct {
	Version     string                                 `json:"version,omitempty"`
	Notes       string                                 `json:"notes,omitempty"`
	PublishedAt string                                 `json:"published_at,omitempty"`
	Artifacts   map[string]desktopReleaseArtifactEntry `json:"artifacts,omitempty"`
}

type desktopReleaseArtifactEntry struct {
	Filename    string `json:"filename,omitempty"`
	Version     string `json:"version,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
	Size        int64  `json:"size,omitempty"`
	PublishedAt string `json:"published_at,omitempty"`
	Notes       string `json:"notes,omitempty"`
}

type releaseHashCacheEntry struct {
	size    int64
	modTime int64
	sha256  string
}

type releaseHashCache struct {
	mu      sync.Mutex
	entries map[string]releaseHashCacheEntry
}

func (c *releaseHashCache) getOrCompute(path string, info os.FileInfo) (string, error) {
	c.mu.Lock()
	if c.entries == nil {
		c.entries = map[string]releaseHashCacheEntry{}
	}
	if cached, ok := c.entries[path]; ok && cached.size == info.Size() && cached.modTime == info.ModTime().UnixNano() {
		c.mu.Unlock()
		return cached.sha256, nil
	}
	c.mu.Unlock()

	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	sum := hex.EncodeToString(h.Sum(nil))

	c.mu.Lock()
	c.entries[path] = releaseHashCacheEntry{
		size:    info.Size(),
		modTime: info.ModTime().UnixNano(),
		sha256:  sum,
	}
	c.mu.Unlock()
	return sum, nil
}

func defaultDesktopArtifactFilename(goos, goarch string) string {
	name := fmt.Sprintf("%s%s-%s", core.DesktopBinaryPrefix, goos, goarch)
	if goos == "windows" {
		name += ".exe"
	}
	return name
}

func sanitizePlatformToken(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || len(s) > 24 {
		return ""
	}
	for _, r := range s {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
			return ""
		}
	}
	return s
}

func isSafeReleaseFilename(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	if strings.ContainsAny(name, `/\`) {
		return false
	}
	if filepath.Base(name) != name {
		return false
	}
	return strings.HasPrefix(name, core.DesktopBinaryPrefix)
}

func (s *Server) resolveDesktopRelease(goos, goarch string) (DesktopReleaseInfo, error) {
	res := DesktopReleaseInfo{
		Available: false,
		OS:        goos,
		Arch:      goarch,
	}
	dir := strings.TrimSpace(s.releasesDir)
	if dir == "" {
		return res, nil
	}

	var manifest desktopReleaseManifest
	if raw, err := os.ReadFile(filepath.Join(dir, "manifest.json")); err == nil {
		_ = json.Unmarshal(raw, &manifest)
	}

	platformKey := goos + "/" + goarch
	entry, hasEntry := manifest.Artifacts[platformKey]
	filename := strings.TrimSpace(entry.Filename)
	if filename == "" {
		filename = defaultDesktopArtifactFilename(goos, goarch)
	}
	if !isSafeReleaseFilename(filename) {
		return res, nil
	}

	fullPath := filepath.Join(dir, filename)
	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() || info.Size() <= 0 {
		return res, nil
	}

	sum := strings.ToLower(strings.TrimSpace(entry.SHA256))
	if len(sum) != 64 || (hasEntry && entry.Size > 0 && entry.Size != info.Size()) {
		computed, hashErr := s.releaseHashes.getOrCompute(fullPath, info)
		if hashErr != nil {
			return res, hashErr
		}
		sum = computed
	}

	ver := strings.TrimSpace(entry.Version)
	if ver == "" {
		ver = strings.TrimSpace(manifest.Version)
	}
	if ver == "" {
		ver = s.version
	}

	publishedAt := strings.TrimSpace(entry.PublishedAt)
	if publishedAt == "" {
		publishedAt = strings.TrimSpace(manifest.PublishedAt)
	}
	if publishedAt == "" {
		publishedAt = info.ModTime().UTC().Format(time.RFC3339)
	}

	notes := strings.TrimSpace(entry.Notes)
	if notes == "" {
		notes = strings.TrimSpace(manifest.Notes)
	}

	res.Available = true
	res.Version = ver
	res.SHA256 = sum
	res.Size = info.Size()
	res.Filename = filename
	res.PublishedAt = publishedAt
	res.Notes = notes
	res.DownloadURL = "/api/desktop/release/download/" + filename
	return res, nil
}

func (s *Server) handleDesktopReleaseLatest(w http.ResponseWriter, r *http.Request) {
	goos := sanitizePlatformToken(r.URL.Query().Get("os"))
	goarch := sanitizePlatformToken(r.URL.Query().Get("arch"))
	if goos == "" || goarch == "" {
		writeJSONError(w, http.StatusBadRequest, "missing or invalid os/arch query parameters")
		return
	}
	info, err := s.resolveDesktopRelease(goos, goarch)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("resolve desktop release: %v", err))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleDesktopReleaseDownload(w http.ResponseWriter, r *http.Request) {
	dir := strings.TrimSpace(s.releasesDir)
	if dir == "" {
		writeJSONError(w, http.StatusNotFound, "desktop releases not configured")
		return
	}
	filename := r.PathValue("filename")
	if !isSafeReleaseFilename(filename) {
		writeJSONError(w, http.StatusBadRequest, "invalid release filename")
		return
	}
	fullPath := filepath.Join(dir, filename)
	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() {
		writeJSONError(w, http.StatusNotFound, "desktop release artifact not found")
		return
	}
	if sum, hashErr := s.releaseHashes.getOrCompute(fullPath, info); hashErr == nil {
		w.Header().Set("X-Checksum-SHA256", sum)
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, fullPath)
}
