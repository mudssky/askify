package blob

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	defaultInlineMaxBytes = 20 * 1024 * 1024
	maxInlineImageBytes   = 2 * 1024 * 1024
)

var (
	reStylesheetLink = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	reExternalScript = regexp.MustCompile(`(?is)<script\b([^>]*)>\s*</script>`)
	reImgTag         = regexp.MustCompile(`(?is)<img\b[^>]*>`)
	reAttrHref       = regexp.MustCompile(`(?is)\bhref\s*=\s*(?:"([^"]+)"|'([^']+)')`)
	reAttrSrc        = regexp.MustCompile(`(?is)\bsrc\s*=\s*(?:"([^"]+)"|'([^']+)')`)
	reAttrRel        = regexp.MustCompile(`(?is)\brel\s*=\s*(?:"([^"]+)"|'([^']+)')`)
	reAttrType       = regexp.MustCompile(`(?is)\btype\s*=\s*(?:"([^"]+)"|'([^']+)')`)
	reCloseStyle     = regexp.MustCompile(`(?i)</style`)
	reCloseScript    = regexp.MustCompile(`(?i)</script`)
)

// InlineLocalHTML 将本地 HTML 页面引用的相对 CSS、JS 与小型本地图片轻量内联为单个自包含 HTML 字节流，
// 零 Node/Vite 外部构建依赖；外网 URL（http/https/data/协议相对）保持原样不抓取。
func InlineLocalHTML(htmlPath string, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = defaultInlineMaxBytes
	}
	absHTML, err := filepath.Abs(strings.TrimSpace(htmlPath))
	if err != nil {
		return nil, fmt.Errorf("%w: resolve html path: %w", ErrInvalidBlob, err)
	}
	info, err := os.Stat(absHTML) // #nosec G703 -- explicit local file path validated by caller
	if err != nil {
		return nil, fmt.Errorf("%w: stat html %s: %w", ErrInvalidBlob, htmlPath, err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%w: %s is a directory, expected html file", ErrInvalidBlob, htmlPath)
	}
	if info.Size() > maxBytes {
		return nil, fmt.Errorf("%w: html file exceeds limit (%d MB)", ErrTooLarge, maxBytes/(1024*1024))
	}

	raw, err := os.ReadFile(absHTML) // #nosec G304,G703 -- validated regular local HTML file
	if err != nil {
		return nil, err
	}
	baseDir := filepath.Dir(absHTML)
	budget := maxBytes - int64(len(raw))
	out := string(raw)

	out, err = inlineStylesheets(out, baseDir, &budget, maxBytes)
	if err != nil {
		return nil, err
	}
	out, err = inlineScripts(out, baseDir, &budget, maxBytes)
	if err != nil {
		return nil, err
	}
	out, err = inlineImages(out, baseDir, &budget, maxBytes)
	if err != nil {
		return nil, err
	}
	return []byte(out), nil
}

func inlineStylesheets(html, baseDir string, budget *int64, maxBytes int64) (string, error) {
	var limitErr error
	out := reStylesheetLink.ReplaceAllStringFunc(html, func(tag string) string {
		if limitErr != nil || !strings.EqualFold(extractAttr(reAttrRel, tag), "stylesheet") {
			return tag
		}
		href := extractAttr(reAttrHref, tag)
		data, ok := readLocalAsset(baseDir, href, *budget)
		if !ok {
			return tag
		}
		*budget -= int64(len(data))
		if *budget < 0 {
			limitErr = fmt.Errorf("%w: inlined HTML exceeds limit (%d MB)", ErrTooLarge, maxBytes/(1024*1024))
			return tag
		}
		safeCSS := reCloseStyle.ReplaceAllString(string(data), `<\/style`)
		return fmt.Sprintf("<style data-inlined=%q>\n%s\n</style>", href, safeCSS)
	})
	return out, limitErr
}

func inlineScripts(html, baseDir string, budget *int64, maxBytes int64) (string, error) {
	var limitErr error
	out := reExternalScript.ReplaceAllStringFunc(html, func(tag string) string {
		if limitErr != nil {
			return tag
		}
		src := extractAttr(reAttrSrc, tag)
		data, ok := readLocalAsset(baseDir, src, *budget)
		if !ok {
			return tag
		}
		*budget -= int64(len(data))
		if *budget < 0 {
			limitErr = fmt.Errorf("%w: inlined HTML exceeds limit (%d MB)", ErrTooLarge, maxBytes/(1024*1024))
			return tag
		}
		safeJS := reCloseScript.ReplaceAllString(string(data), `<\/script`)
		if scriptType := extractAttr(reAttrType, tag); scriptType != "" {
			return fmt.Sprintf("<script type=%q data-inlined=%q>\n%s\n</script>", scriptType, src, safeJS)
		}
		return fmt.Sprintf("<script data-inlined=%q>\n%s\n</script>", src, safeJS)
	})
	return out, limitErr
}

func inlineImages(html, baseDir string, budget *int64, maxBytes int64) (string, error) {
	var limitErr error
	out := reImgTag.ReplaceAllStringFunc(html, func(tag string) string {
		if limitErr != nil {
			return tag
		}
		src := extractAttr(reAttrSrc, tag)
		imgLimit := min(*budget, int64(maxInlineImageBytes))
		data, ok := readLocalAsset(baseDir, src, imgLimit)
		if !ok {
			return tag
		}
		encoded := base64.StdEncoding.EncodeToString(data)
		*budget -= int64(len(encoded))
		if *budget < 0 {
			limitErr = fmt.Errorf("%w: inlined HTML exceeds limit (%d MB)", ErrTooLarge, maxBytes/(1024*1024))
			return tag
		}
		mimeType := DetectContentType(src, data)
		dataURI := fmt.Sprintf("data:%s;base64,%s", mimeType, encoded)
		return replaceAttrValue(reAttrSrc, tag, "src", dataURI)
	})
	return out, limitErr
}

func extractAttr(re *regexp.Regexp, tag string) string {
	m := re.FindStringSubmatch(tag)
	if len(m) < 3 {
		return ""
	}
	if m[1] != "" {
		return strings.TrimSpace(m[1])
	}
	return strings.TrimSpace(m[2])
}

func replaceAttrValue(re *regexp.Regexp, tag, attrName, newVal string) string {
	return re.ReplaceAllString(tag, fmt.Sprintf("%s=%q", attrName, newVal))
}

func isLocalRelativeAssetRef(ref string) bool {
	s := strings.TrimSpace(ref)
	if s == "" {
		return false
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "http://") ||
		strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "//") ||
		strings.HasPrefix(lower, "data:") ||
		strings.HasPrefix(lower, "blob:") ||
		strings.HasPrefix(lower, "#") ||
		strings.HasPrefix(lower, "/") {
		return false
	}
	return true
}

func readLocalAsset(baseDir, ref string, maxBytes int64) ([]byte, bool) {
	if !isLocalRelativeAssetRef(ref) || maxBytes <= 0 {
		return nil, false
	}
	cleanRef, _, _ := strings.Cut(ref, "?")
	cleanRef, _, _ = strings.Cut(cleanRef, "#")
	if cleanRef == "" {
		return nil, false
	}
	target := filepath.Clean(filepath.Join(baseDir, filepath.FromSlash(cleanRef)))
	info, err := os.Stat(target) // #nosec G703 -- local asset resolved from user-specified HTML directory
	if err != nil || info.IsDir() || !info.Mode().IsRegular() || info.Size() > maxBytes {
		return nil, false
	}
	data, err := os.ReadFile(target) // #nosec G304,G703 -- verified regular file within budget
	if err != nil {
		return nil, false
	}
	return data, true
}
