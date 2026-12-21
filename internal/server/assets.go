package server

import (
	"errors"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/mudssky/agent-bench/internal/core"
)

// handleAsset 处理受控只读本地资源代理：
//   - GET /api/assets/{itemId}/{assetId}
//   - GET /api/assets/{itemId}/{assetId}/{subpath...}
//
// 安全边界（Reference-first）：
// 1. 仅允许访问已登记在合法 Item 中的 RefPath 资产（按 itemId + assetId 精确查找）；
// 2. 拒绝任何包含 ".." 或空字节的相对子路径；
// 3. 使用 filepath.EvalSymlinks 解析登记根路径与目标路径，严格校验目标仍在登记根路径内部，彻底阻止符号链接逃逸。
func (s *Server) handleAsset(w http.ResponseWriter, r *http.Request) {
	itemID := r.PathValue("itemId")
	assetID := r.PathValue("assetId")
	subPath := r.PathValue("subpath")

	item, ok := s.store.GetItem(itemID)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "item not found")
		return
	}

	registeredPath := findRegisteredLocalAssetPath(item, assetID)
	if registeredPath == "" {
		writeJSONError(w, http.StatusNotFound, "asset not registered on item")
		return
	}

	targetPath, redirectToDir, status, err := resolveSafeAssetPath(registeredPath, subPath)
	if err != nil {
		writeJSONError(w, status, err.Error())
		return
	}
	if redirectToDir && !strings.HasSuffix(r.URL.Path, "/") {
		// 目录型 HTML 原型缺尾部斜杠时 302 补齐，确保 HTML 内部的相对资源（./app.js / ./style.css）正确解析。
		http.Redirect(w, r, r.URL.Path+"/", http.StatusFound)
		return
	}

	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, targetPath)
}

func findRegisteredLocalAssetPath(item *core.Item, assetID string) string {
	if item == nil || assetID == "" {
		return ""
	}
	for i := range item.Candidates {
		if item.Candidates[i].RefType == core.RefPath && item.Candidates[i].AssetID == assetID {
			return item.Candidates[i].Ref
		}
	}
	if item.Ask == nil {
		return ""
	}
	matchMedia := func(m *core.MediaAsset) string {
		if m != nil && m.RefType == core.RefPath && m.AssetID == assetID {
			return m.Ref
		}
		return ""
	}
	matchSlice := func(list []core.MediaAsset) string {
		for i := range list {
			if p := matchMedia(&list[i]); p != "" {
				return p
			}
		}
		return ""
	}
	matchOptions := func(opts []core.AskOption) string {
		for i := range opts {
			if p := matchMedia(opts[i].Preview); p != "" {
				return p
			}
			if p := matchSlice(opts[i].Previews); p != "" {
				return p
			}
		}
		return ""
	}
	if item.Ask.Compare != nil {
		if p := matchMedia(item.Ask.Compare.Before); p != "" {
			return p
		}
		if p := matchMedia(item.Ask.Compare.After); p != "" {
			return p
		}
	}
	if p := matchSlice(item.Ask.Attachments); p != "" {
		return p
	}
	if p := matchOptions(item.Ask.Options); p != "" {
		return p
	}
	for qi := range item.Ask.Questions {
		q := &item.Ask.Questions[qi]
		if q.Compare != nil {
			if p := matchMedia(q.Compare.Before); p != "" {
				return p
			}
			if p := matchMedia(q.Compare.After); p != "" {
				return p
			}
		}
		if p := matchSlice(q.Attachments); p != "" {
			return p
		}
		if p := matchOptions(q.Options); p != "" {
			return p
		}
	}
	return ""
}

func resolveSafeAssetPath(registeredPath, rawSubPath string) (resolved string, isDirRoot bool, status int, err error) {
	if strings.ContainsRune(rawSubPath, 0) {
		return "", false, http.StatusBadRequest, errors.New("invalid null byte in asset path")
	}

	cleanRoot := filepath.Clean(registeredPath)
	realRoot, err := filepath.EvalSymlinks(cleanRoot)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, http.StatusNotFound, errors.New("registered asset does not exist on disk")
		}
		return "", false, http.StatusForbidden, errors.New("unable to resolve registered asset")
	}
	rootInfo, err := os.Stat(realRoot)
	if err != nil {
		return "", false, http.StatusNotFound, errors.New("registered asset stat failed")
	}

	// 单文件资产：不允许携带任何子路径，直接返回已解析的真实文件。
	if !rootInfo.IsDir() {
		if strings.Trim(rawSubPath, "/") != "" {
			return "", false, http.StatusForbidden, errors.New("subpath not allowed for file asset")
		}
		return realRoot, false, http.StatusOK, nil
	}

	// 目录资产（如本地静态 HTML 原型目录）：先校验并清理子路径。
	trimmed := strings.TrimPrefix(rawSubPath, "/")
	if trimmed == "" {
		indexCandidate := filepath.Join(realRoot, "index.html")
		realIndex, err := verifyWithinRoot(realRoot, indexCandidate)
		if err != nil {
			return "", false, http.StatusForbidden, err
		}
		if info, statErr := os.Stat(realIndex); statErr != nil || info.IsDir() {
			return "", false, http.StatusNotFound, errors.New("directory asset has no index.html")
		}
		return realIndex, true, http.StatusOK, nil
	}

	// 在 URL path 层面拦截任意 ".." 段，再做系统路径拼接。
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == ".." || strings.Contains(seg, "\\") {
			return "", false, http.StatusForbidden, errors.New("path traversal rejected")
		}
	}
	cleanedRel := strings.TrimPrefix(path.Clean("/"+trimmed), "/")
	candidate := filepath.Join(realRoot, filepath.FromSlash(cleanedRel))

	realTarget, err := verifyWithinRoot(realRoot, candidate)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, http.StatusNotFound, errors.New("asset subpath not found")
		}
		return "", false, http.StatusForbidden, err
	}

	info, err := os.Stat(realTarget)
	if err != nil {
		return "", false, http.StatusNotFound, errors.New("asset subpath not found")
	}
	if info.IsDir() {
		// 目录访问只允许回落到 index.html，不暴露目录列表。
		nestedIndex, err := verifyWithinRoot(realRoot, filepath.Join(realTarget, "index.html"))
		if err != nil {
			return "", false, http.StatusForbidden, err
		}
		return nestedIndex, false, http.StatusOK, nil
	}
	return realTarget, false, http.StatusOK, nil
}

// verifyWithinRoot 解析目标路径（含符号链接）并确保其严格位于 realRoot 目录内。
func verifyWithinRoot(realRoot, target string) (string, error) {
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(realRoot, realTarget)
	if err != nil {
		return "", errors.New("symlink escape rejected")
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", errors.New("symlink escape rejected")
	}
	return realTarget, nil
}
