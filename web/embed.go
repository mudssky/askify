package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var embeddedDist embed.FS

// DistFS 返回去掉 dist 前缀后的只读前端静态文件系统，供 askify serve 内嵌托管。
func DistFS() (fs.FS, error) {
	return fs.Sub(embeddedDist, "dist")
}
