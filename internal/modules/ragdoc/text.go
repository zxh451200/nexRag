package ragdoc

import (
	"bytes"
	"image"
	"image/png"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// maxStoredTextBytes 是单文档留存正文的上限（1 MiB）；超出按 UTF-8 边界截断。
const maxStoredTextBytes = 1 << 20

// ocrTilePixels 是触发大图切分的像素阈值（约 2000x2000）；小于该值整图 OCR。
const ocrTilePixels = 4_000_000

// textMimeTypes 是可直接按 UTF-8 文本留存正文的 MIME。
var textMimeTypes = map[string]bool{
	"application/json":       true,
	"application/xml":        true,
	"application/x-yaml":     true,
	"application/yaml":       true,
	"application/csv":        true,
	"application/markdown":   true,
	"application/x-ndjson":   true,
	"application/sql":        true,
	"application/javascript": true,
}

// textExts 是可直接按 UTF-8 文本留存正文的扩展名。
var textExts = map[string]bool{
	".txt": true, ".md": true, ".markdown": true, ".csv": true, ".tsv": true,
	".json": true, ".jsonl": true, ".xml": true, ".yaml": true, ".yml": true,
	".log": true, ".html": true, ".htm": true, ".sql": true, ".ini": true, ".conf": true,
}

// extractDocumentText 把可读文本类文档转成留存正文；二进制（PDF / Office 由各自解析器处理）返回 ok=false。
// 判定同时看 MIME 与扩展名（上传方 contentType 可能缺失或不准）。
func extractDocumentText(data []byte, contentType, filename string) (string, bool) {
	if len(data) == 0 || bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return "", false
	}
	ct := normalizeMime(contentType)
	if !strings.HasPrefix(ct, "text/") && !textMimeTypes[ct] &&
		!textExts[strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))] {
		return "", false
	}
	return truncateUTF8(string(data), maxStoredTextBytes), true
}

// truncateUTF8 按字节上限截断，并回退到最近的 UTF-8 字符边界。
func truncateUTF8(s string, max int) string {
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// ocrTile 是一块待识别图片（大图切分后的分块）。
type ocrTile struct {
	data []byte
	mime string
}

// splitLargeImage 对大图做 2x2（或按长宽比 1x4 / 4x1）重叠切分，降低单次视觉模型输入尺寸。
// 仅处理标准库可解码的 PNG / JPEG；其它格式或解码失败时原样返回单块。
func splitLargeImage(data []byte, mime string) []ocrTile {
	fallback := []ocrTile{{data: data, mime: mime}}
	if mime != "image/png" && mime != "image/jpeg" {
		return fallback
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return fallback
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 || w*h <= ocrTilePixels {
		return fallback
	}
	cols, rows := 2, 2
	switch {
	case h >= 3*w:
		cols, rows = 1, 4
	case w >= 3*h:
		cols, rows = 4, 1
	}
	tileW := (w + cols - 1) / cols
	tileH := (h + rows - 1) / rows
	overlapX, overlapY := tileW/20, tileH/20
	out := make([]ocrTile, 0, cols*rows)
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			x0, y0 := c*tileW, r*tileH
			x1, y1 := x0+tileW, y0+tileH
			if x0 > 0 {
				x0 -= overlapX
			}
			if y0 > 0 {
				y0 -= overlapY
			}
			if x1 < w {
				x1 += overlapX
			}
			if y1 < h {
				y1 += overlapY
			}
			rect := image.Rect(x0, y0, x1, y1)
			sub, ok := img.(interface {
				SubImage(r image.Rectangle) image.Image
			})
			if !ok {
				return fallback
			}
			var buf bytes.Buffer
			if err := png.Encode(&buf, sub.SubImage(rect)); err != nil {
				return fallback
			}
			out = append(out, ocrTile{data: buf.Bytes(), mime: "image/png"})
		}
	}
	if len(out) == 0 {
		return fallback
	}
	return out
}
