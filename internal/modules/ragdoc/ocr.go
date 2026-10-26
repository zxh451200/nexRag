package ragdoc

import (
	"context"
	"path/filepath"
	"strings"

	"nextrag--git/internal/ragllm"
)

// ocrPrompt 是送给多模态模型的 OCR 指令：保持阅读顺序，表格用 Markdown 输出，不要额外解释。
const ocrPrompt = "请识别图片中的全部文字，保持自然阅读顺序；表格用 Markdown 表格输出；不要添加解释、标题或代码围栏。"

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
// 大图（> ocrTilePixels）先切块再逐块识别，避免单次输入过大；部分块失败时保留成功的文本。
func (s *Service) ocrText(ctx context.Context, mime string, data []byte) (string, error) {
	cfg, err := s.models.OCRConfig(ctx)
	if err != nil {
		return "", err
	}
	client := ragllm.New(cfg)
	tiles := splitLargeImage(data, mime)
	parts := make([]string, 0, len(tiles))
	var lastErr error
	for _, tile := range tiles {
		text, terr := client.ChatVision(ctx, ocrPrompt, [][]byte{tile.data}, tile.mime, ragllm.ChatOptions{})
		if terr != nil {
			lastErr = terr
			continue
		}
		if strings.TrimSpace(text) != "" {
			parts = append(parts, text)
		}
	}
	if len(parts) == 0 {
		if lastErr != nil {
			return "", lastErr
		}
		return "", nil
	}
	return strings.Join(parts, "\n"), nil
}

// ingestPlan 是「送引擎 + 留存正文」的决策结果。
type ingestPlan struct {
	payload     []byte
	payloadType string
	note        string // 非空表示 OCR 回退原因（写入 last_error）
	text        string // 留存的正文（文件原文 / OCR 文本）
	textSource  string // file | ocr | ""
}

// planIngest 决定送引擎的内容与留存正文：
//   - 非图片：原样送引擎；文本类文档按 UTF-8 留存正文；PDF / OOXML 先做控制面正文抽取；
//   - 图片：先 OCR，成功则用 OCR 文本送引擎并留存；失败/未配置时回退原始字节并记录原因。
func (s *Service) planIngest(ctx context.Context, contentType, filename string, data []byte) ingestPlan {
	// PDF：数字版优先做版面还原（表格 -> Markdown）；扫描件逐页 OCR；都不行回退原 PDF。
	if isPDFDoc(filename, contentType) {
		if pdfHasTextLayer(data) {
			if text, err := pdfLayoutText(data); err == nil {
				payload, payloadType := data, contentType
				// RAGFlow 自带 deepdoc，原始 PDF 交给它解析效果更好；native / none 用版面文本。
				if !s.usesRagflowEngine(ctx) {
					payload, payloadType = []byte(text), "text/plain"
				}
				return ingestPlan{payload: payload, payloadType: payloadType, text: text, textSource: "file"}
			}
		} else if text := s.ocrPDF(ctx, data); strings.TrimSpace(text) != "" {
			return ingestPlan{payload: []byte(text), payloadType: "text/plain", text: text, textSource: "ocr"}
		} else if enc := pdfUnsupportedScanEncodings(data); len(enc) > 0 {
			return ingestPlan{
				payload: data, payloadType: contentType,
				note: "ocr skipped: unsupported scan encoding: " + strings.Join(enc, ", "),
			}
		}
		return ingestPlan{payload: data, payloadType: contentType}
	}
	// Office（OOXML）：控制面直接抽正文/表格，native / none 引擎按文本入库；
	// RAGFlow 仍送原始文件（deepdoc 解析更强），但同样留存抽取文本供校对 / 重建索引。
	if isOfficeDoc(filename, contentType) {
		text, oerr := extractOfficeText(data, filename, contentType)
		if oerr == nil {
			payload, payloadType := data, contentType
			if !s.usesRagflowEngine(ctx) {
				payload, payloadType = []byte(text), "text/plain"
			} else if payloadType == "" || normalizeMime(payloadType) == "application/octet-stream" {
				payloadType = canonicalOfficeMime(officeKind(filename, contentType))
			}
			return ingestPlan{payload: payload, payloadType: payloadType, text: text, textSource: "file"}
		}
		return ingestPlan{
			payload: data, payloadType: contentType,
			note: "office extract skipped: " + oerr.Error(),
		}
	}
	if isLegacyOfficeDoc(filename, contentType) && !s.usesRagflowEngine(ctx) {
		// .doc/.xls/.ppt 是 OLE 复合文档，标准库不解析；RAGFlow 的 deepdoc 可处理，native 只能明确降级。
		return ingestPlan{
			payload: data, payloadType: contentType,
			note: "office extract skipped: legacy .doc/.xls/.ppt requires RAGFlow or conversion to OOXML",
		}
	}
	if !isImageDoc(filename, contentType) {
		plan := ingestPlan{payload: data, payloadType: contentType}
		if text, ok := extractDocumentText(data, contentType, filename); ok {
			plan.text, plan.textSource = text, "file"
		}
		return plan
	}
	text, err := s.ocrText(ctx, imageMime(filename, contentType), data)
	if err != nil {
		return ingestPlan{payload: data, payloadType: contentType, note: "ocr skipped: " + err.Error()}
	}
	if strings.TrimSpace(text) == "" {
		return ingestPlan{payload: data, payloadType: contentType, note: "ocr skipped: empty text"}
	}
	return ingestPlan{payload: []byte(text), payloadType: "text/plain", text: text, textSource: "ocr"}
}

// usesRagflowEngine 报告当前配置的引擎是否为 RAGFlow（其 deepdoc 解析优于控制面版面还原）。
func (s *Service) usesRagflowEngine(ctx context.Context) bool {
	cfg := s.models.ResolveConfig(ctx)
	return strings.EqualFold(strings.TrimSpace(cfg.Kind), "ragflow")
}

// ocrPDF 对 PDF 内嵌的扫描页图片逐页 OCR，按页序拼接；失败页跳过（全部失败返回空串）。
// 配置了 NEXRAG_OCR_BOX_CMD 时优先用带坐标 OCR 还原版面，失败再回退视觉模型。
func (s *Service) ocrPDF(ctx context.Context, data []byte) string {
	tiles := pdfEmbeddedPageImages(ctx, data)
	if len(tiles) == 0 {
		return ""
	}
	parts := make([]string, 0, len(tiles))
	for _, tile := range tiles {
		if ocrBoxCommand() != "" {
			if text := s.ocrBoxLayout(ctx, tile); strings.TrimSpace(text) != "" {
				parts = append(parts, text)
				continue
			}
		}
		text, err := s.ocrText(ctx, tile.mime, tile.data)
		if err != nil {
			continue
		}
		if strings.TrimSpace(text) != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n\n")
}

// ingestPayload 是 planIngest 的旧签名包装（保留既有测试与调用口径）。
func (s *Service) ingestPayload(ctx context.Context, contentType, filename string, data []byte) (payload []byte, payloadType, note string) {
	plan := s.planIngest(ctx, contentType, filename, data)
	return plan.payload, plan.payloadType, plan.note
}
