package ragdoc

import (
	"context"
	"path/filepath"
	"strings"

	"nextrag--git/internal/ragllm"
)

// ocrPrompt 是送给多模态模型的 OCR 指令：只取图上的文字，不要额外解释。
const ocrPrompt = "请识别这张图片中的全部文字，只输出识别到的文本，不要添加解释、标题或格式标记。"

// imageMimeTypes 是支持 OCR 的图片 MIME。
var imageMimeTypes = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/jpg":  true,
	"image/webp": true,
	"image/gif":  true,
	"image/bmp":  true,
	"image/tiff": true,
}

// imageExts 是支持 OCR 的图片扩展名（contentType 缺失时按文件名判定）。
var imageExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".webp": true,
	".gif": true, ".bmp": true, ".tif": true, ".tiff": true,
}

// isImageDoc 报告文档是否为可 OCR 的图片（按 contentType 或扩展名判定）。
func isImageDoc(filename, contentType string) bool {
	if imageMimeTypes[normalizeMime(contentType)] {
		return true
	}
	return imageExts[strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))]
}

// normalizeMime 去掉 contentType 的参数（如 ; charset=utf-8）并转小写。
func normalizeMime(contentType string) string {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	if i := strings.Index(ct, ";"); i >= 0 {
		ct = strings.TrimSpace(ct[:i])
	}
	return ct
}

// imageMime 推断用于 data URL 的图片 MIME：优先用已知 contentType，否则按扩展名，最后兜底 image/png。
func imageMime(filename, contentType string) string {
	if ct := normalizeMime(contentType); imageMimeTypes[ct] {
		return ct
	}
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(filename))) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".bmp":
		return "image/bmp"
	case ".tif", ".tiff":
		return "image/tiff"
	}
	if ct := normalizeMime(contentType); ct != "" {
		return ct
	}
	return "image/png"
}

// ocrText 用 OCR 配置（kind=ocr，缺失回退 kind=llm）把图片识别成文本。
func (s *Service) ocrText(ctx context.Context, mime string, data []byte) (string, error) {
	cfg, err := s.models.OCRConfig(ctx)
	if err != nil {
		return "", err
	}
	return ragllm.New(cfg).ChatVision(ctx, ocrPrompt, [][]byte{data}, mime, ragllm.ChatOptions{})
}

// ingestPayload 决定「送引擎的内容」：
//   - 非图片：原样返回原始字节与 contentType；
//   - 图片：先 OCR 取文本，成功则用 OCR 文本（contentType=text/plain）送引擎；
//     未配置 OCR/vision 或 OCR 失败时不硬失败，回退原始字节（保留既有行为），并以非空 note 说明原因。
func (s *Service) ingestPayload(ctx context.Context, contentType, filename string, data []byte) (payload []byte, payloadType, note string) {
	if !isImageDoc(filename, contentType) {
		return data, contentType, ""
	}
	text, err := s.ocrText(ctx, imageMime(filename, contentType), data)
	if err != nil {
		return data, contentType, "ocr skipped: " + err.Error()
	}
	if strings.TrimSpace(text) == "" {
		return data, contentType, "ocr skipped: empty text"
	}
	return []byte(text), "text/plain", ""
}
