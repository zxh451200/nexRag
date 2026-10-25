package ragdoc

// 可选外部 OCR 框（bbox）钩子：扫描页几何版面需要带坐标的 OCR。
// 部署方设置：
//   NEXRAG_OCR_BOX_CMD="C:/tools/paddleocr-wrapper.exe"
// 协议：stdin 收到图片字节；stdout 输出 JSON：
//   {"width":400,"height":240,"words":[{"text":"Name","x":40,"y":40,"w":40,"h":16}, ...]}
// 坐标原点为图片左上角（top-left）。未配置或失败时自动回退到视觉模型 OCR。

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"
)

const externalOCRTimeout = 45 * time.Second

type ocrBoxWord struct {
	Text string  `json:"text"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	W    float64 `json:"w"`
	H    float64 `json:"h"`
}

type ocrBoxResponse struct {
	Width  float64      `json:"width"`
	Height float64      `json:"height"`
	Words  []ocrBoxWord `json:"words"`
}

// ocrLayoutFromBoxes 把 OCR 词框还原成行/单元格并复用表格识别输出 Markdown。
func ocrLayoutFromBoxes(resp *ocrBoxResponse) string {
	if resp == nil || len(resp.Words) == 0 || resp.Width <= 0 || resp.Height <= 0 {
		return ""
	}
	words := append([]ocrBoxWord(nil), resp.Words...)
	sort.SliceStable(words, func(i, j int) bool {
		if words[i].Y != words[j].Y {
			return words[i].Y < words[j].Y // top-left：Y 越小越靠上
		}
		return words[i].X < words[j].X
	})
	lines := make([]pdfLine, 0, len(words)/5+1)
	var currentCY float64
	hasLine := false
	for _, w := range words {
		text := strings.TrimSpace(w.Text)
		if text == "" {
			continue
		}
		cy := w.Y + w.H/2
		tol := w.H * 0.6
		if tol < 3 {
			tol = 3
		}
		if !hasLine || cy-currentCY > tol {
			// PDF 坐标 Y 向上；这里把 top-left 转成 bottom-up，便于复用 renderLines。
			lines = append(lines, pdfLine{page: 1, y: resp.Height - cy})
			currentCY = cy
			hasLine = true
		}
		ln := &lines[len(lines)-1]
		cellX := w.X
		cellW := w.W
		if cellW <= 0 {
			cellW = float64(len([]rune(text))) * w.H * 0.5
		}
		if len(ln.cells) > 0 {
			last := &ln.cells[len(ln.cells)-1]
			gap := cellX - (last.x + estimateCellWidth(last.text, w.H))
			if gap <= w.H*0.8 {
				last.text += " " + text
				continue
			}
		}
		ln.cells = append(ln.cells, pdfCell{x: cellX, text: text})
	}
	for i := range lines {
		lines[i].cells = normalizeCells(lines[i].cells)
	}
	return renderLines(lines)
}

func estimateCellWidth(text string, h float64) float64 {
	// 粗略估计：中文按 1em，其余按 0.5em。
	w := 0.0
	for _, r := range text {
		if r > 127 {
			w += h
		} else {
			w += h * 0.5
		}
	}
	return w
}

func ocrBoxCommand() string { return strings.TrimSpace(os.Getenv("NEXRAG_OCR_BOX_CMD")) }

// runOCRBoxes 调用外部 OCR 框命令；失败返回 error，由调用方回退视觉 OCR。
func runOCRBoxes(ctx context.Context, tile ocrTile) (*ocrBoxResponse, error) {
	cmdline := ocrBoxCommand()
	if cmdline == "" {
		return nil, fmt.Errorf("ocr box command not configured")
	}
	args := strings.Fields(cmdline)
	if len(args) == 0 {
		return nil, fmt.Errorf("ocr box command empty")
	}
	ctx, cancel := context.WithTimeout(ctx, externalOCRTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Stdin = bytes.NewReader(tile.data)
	out := &limitedBuffer{max: 8 << 20}
	cmd.Stdout = out
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ocr box command: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}
	var resp ocrBoxResponse
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		return nil, fmt.Errorf("ocr box json: %w", err)
	}
	return &resp, nil
}

// ocrBoxLayout 尝试用外部 OCR 框还原版面；未配置/失败/无文字返回空串。
func (s *Service) ocrBoxLayout(ctx context.Context, tile ocrTile) string {
	resp, err := runOCRBoxes(ctx, tile)
	if err != nil {
		return ""
	}
	return ocrLayoutFromBoxes(resp)
}
