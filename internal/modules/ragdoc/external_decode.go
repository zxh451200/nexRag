package ragdoc

// 可选外部解码器钩子：JBIG2 / JPX 需要原生解码器，本仓库不引入 CGO/AGPL 依赖。
// 部署方可通过环境变量挂一个命令：
//   NEXRAG_JBIG2_DECODER="C:/tools/jbig2dec-wrapper.exe"
//   NEXRAG_JPX_DECODER="C:/tools/openjpeg-wrapper.exe"
// 协议：stdin 收到原始编码流；stdout 必须输出 PNG 或 JPEG；可用环境变量
// PDF_WIDTH / PDF_HEIGHT / PDF_FILTER 读取 PDF 字典里的尺寸与过滤器。
// 未配置时保持 pdfUnsupportedScanEncodings 的明确降级。

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

const externalDecoderTimeout = 30 * time.Second

type limitedBuffer struct {
	buf bytes.Buffer
	max int
}

func (w *limitedBuffer) Write(p []byte) (int, error) {
	if w.buf.Len()+len(p) > w.max {
		return 0, fmt.Errorf("output exceeds %d bytes", w.max)
	}
	return w.buf.Write(p)
}

func (w *limitedBuffer) Bytes() []byte { return w.buf.Bytes() }

func externalDecoderEnv(kind string) string {
	if kind == "jbig2" {
		return strings.TrimSpace(os.Getenv("NEXRAG_JBIG2_DECODER"))
	}
	return strings.TrimSpace(os.Getenv("NEXRAG_JPX_DECODER"))
}

// runExternalDecoder 调用外部解码器把 JBIG2/JPX 原始流转成图片（PNG/JPEG）。
func runExternalDecoder(ctx context.Context, kind, dict string, raw []byte) (ocrTile, bool) {
	cmdline := externalDecoderEnv(kind)
	if cmdline == "" {
		return ocrTile{}, false
	}
	args := strings.Fields(cmdline)
	if len(args) == 0 {
		return ocrTile{}, false
	}
	ctx, cancel := context.WithTimeout(ctx, externalDecoderTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	w, h := pdfImageSize(dict)
	cmd.Env = append(os.Environ(),
		fmt.Sprintf("PDF_WIDTH=%d", w),
		fmt.Sprintf("PDF_HEIGHT=%d", h),
		"PDF_FILTER="+kind,
	)
	cmd.Stdin = bytes.NewReader(raw)
	out := &limitedBuffer{max: pdfMaxImageSize}
	cmd.Stdout = out
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return ocrTile{}, false
	}
	data := out.Bytes()
	switch {
	case bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G'}):
		return ocrTile{data: data, mime: "image/png"}, true
	case bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}):
		return ocrTile{data: data, mime: "image/jpeg"}, true
	}
	return ocrTile{}, false
}
