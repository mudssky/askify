package core

import (
	"math"
	"strings"
)

// AnnotationRect 表示相对于原图宽高的归一化矩形坐标（范围 [0, 1]）。
type AnnotationRect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// AnnotationPixelRect 表示换算到原图自然分辨率的像素坐标，方便视觉与文本 Agent 精准定位。
type AnnotationPixelRect struct {
	X           int `json:"x"`
	Y           int `json:"y"`
	W           int `json:"w"`
	H           int `json:"h"`
	ImageWidth  int `json:"image_width,omitempty"`
	ImageHeight int `json:"image_height,omitempty"`
}

// ImageAnnotation 描述单张图片/截图上的一个拖拽矩形批注框（每张图独立从 1 开始编号）。
type ImageAnnotation struct {
	ID        string               `json:"id,omitempty"`
	AssetRef  string               `json:"asset_ref"`
	AssetName string               `json:"asset_name,omitempty"`
	Index     int                  `json:"index"`
	Rect      AnnotationRect       `json:"rect"`
	PixelRect *AnnotationPixelRect `json:"pixel_rect,omitempty"`
	Color     string               `json:"color,omitempty"`
	Comment   string               `json:"comment,omitempty"`
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return math.Round(v*10000) / 10000
}

// NormalizeImageAnnotations 规范化并深拷贝图片批注框切片：
// 1. 将归一化坐标钳制在 [0, 1] 范围内；
// 2. 按 asset_ref 分组为每张图重新分配独立的 1..N 序号。
func NormalizeImageAnnotations(in []ImageAnnotation) []ImageAnnotation {
	if len(in) == 0 {
		return nil
	}
	perAssetCount := make(map[string]int)
	out := make([]ImageAnnotation, 0, len(in))
	for _, raw := range in {
		ref := strings.TrimSpace(raw.AssetRef)
		if ref == "" {
			continue
		}
		x := clamp01(raw.Rect.X)
		y := clamp01(raw.Rect.Y)
		w := clamp01(raw.Rect.W)
		h := clamp01(raw.Rect.H)
		if x+w > 1 {
			w = clamp01(1 - x)
		}
		if y+h > 1 {
			h = clamp01(1 - y)
		}
		if w <= 0 || h <= 0 {
			continue
		}
		key := strings.ToLower(ref)
		perAssetCount[key]++
		cp := ImageAnnotation{
			ID:        strings.TrimSpace(raw.ID),
			AssetRef:  ref,
			AssetName: strings.TrimSpace(raw.AssetName),
			Index:     perAssetCount[key],
			Rect:      AnnotationRect{X: x, Y: y, W: w, H: h},
			Color:     strings.TrimSpace(raw.Color),
			Comment:   strings.TrimSpace(raw.Comment),
		}
		if cp.Color == "" {
			cp.Color = "#e53935"
		}
		if raw.PixelRect != nil {
			pr := *raw.PixelRect
			cp.PixelRect = &pr
		}
		out = append(out, cp)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func cloneImageAnnotations(in []ImageAnnotation) []ImageAnnotation {
	if len(in) == 0 {
		return nil
	}
	out := make([]ImageAnnotation, len(in))
	for i, a := range in {
		cp := a
		if a.PixelRect != nil {
			pr := *a.PixelRect
			cp.PixelRect = &pr
		}
		out[i] = cp
	}
	return out
}
