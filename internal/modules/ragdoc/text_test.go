package ragdoc

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestExtractDocumentText(t *testing.T) {
	txt := []byte("报销流程：提交发票后 3 个工作日到账。")
	got, ok := extractDocumentText(txt, "text/plain; charset=utf-8", "policy.txt")
	if !ok || got != string(txt) {
		t.Fatalf("text/plain 抽取 = %q, %v", got, ok)
	}
	// 扩展名兜底（contentType 缺失）
	if got, ok := extractDocumentText(txt, "", "notes.md"); !ok || got != string(txt) {
		t.Fatalf("md 扩展名抽取 = %q, %v", got, ok)
	}
	// 二进制 / 非法 UTF-8 / PDF 不应被当成文本
	if _, ok := extractDocumentText([]byte{0x00, 0x01, 0x02}, "text/plain", "a.txt"); ok {
		t.Fatal("含 NUL 的字节不应留存为文本")
	}
	if _, ok := extractDocumentText([]byte{0xff, 0xfe, 0xfd}, "text/plain", "a.txt"); ok {
		t.Fatal("非法 UTF-8 不应留存为文本")
	}
	if _, ok := extractDocumentText(txt, "application/pdf", "a.pdf"); ok {
		t.Fatal("PDF 不应按文本留存")
	}
}

func TestTruncateUTF8KeepsRuneBoundary(t *testing.T) {
	s := strings.Repeat("中", 10) // 每个 3 字节
	got := truncateUTF8(s, 7)    // 7 落在第二个字符中间
	if !utf8.ValidString(got) {
		t.Fatalf("截断后不是合法 UTF-8: %q", got)
	}
	if len(got) != 6 {
		t.Fatalf("截断长度 = %d, want 6", len(got))
	}
}

func TestSplitLargeImage(t *testing.T) {
	mk := func(w, h int) []byte {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for x := 0; x < w; x += 7 {
			img.Set(x, 0, color.RGBA{R: 255, A: 255})
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatalf("png.Encode: %v", err)
		}
		return buf.Bytes()
	}
	big := mk(3000, 2000)
	tiles := splitLargeImage(big, "image/png")
	if len(tiles) != 4 {
		t.Fatalf("3000x2000 应切 4 块, got %d", len(tiles))
	}
	for i, tile := range tiles {
		if _, err := png.Decode(bytes.NewReader(tile.data)); err != nil {
			t.Fatalf("第 %d 块不是合法 PNG: %v", i, err)
		}
		if tile.mime != "image/png" {
			t.Fatalf("第 %d 块 mime = %q", i, tile.mime)
		}
	}
	small := mk(200, 100)
	if got := splitLargeImage(small, "image/png"); len(got) != 1 {
		t.Fatalf("小图不应切分, got %d", len(got))
	}
	if got := splitLargeImage(big, "image/webp"); len(got) != 1 {
		t.Fatalf("非 PNG/JPEG 不应切分, got %d", len(got))
	}
	if got := splitLargeImage([]byte("not-an-image"), "image/png"); len(got) != 1 {
		t.Fatalf("解码失败应回退单块, got %d", len(got))
	}
}
