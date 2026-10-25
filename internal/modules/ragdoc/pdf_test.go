package ragdoc

import (
	"bytes"
	"compress/zlib"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"strings"
	"testing"
)

func makeJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 255), G: uint8(y % 255), B: uint8((x + y) % 255), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func makePDFWithJPEG(jpeg []byte, withFont bool) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	b.WriteString("1 0 obj\n<< /Type /XObject /Subtype /Image /Width 220 /Height 220 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length ")
	fmt.Fprintf(&b, "%d >>\nstream\n", len(jpeg))
	b.Write(jpeg)
	b.WriteString("\nendstream\nendobj\n")
	if withFont {
		b.WriteString("2 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n")
		b.WriteString("BT /F1 12 Tf 72 720 Td (hello) Tj ET\n")
	}
	b.WriteString("%%EOF\n")
	return b.Bytes()
}

func makePDFWithFlateImage(w, h int) []byte {
	rowBytes := (w + 7) / 8
	raw := make([]byte, rowBytes*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if (x/10+y/10)%2 == 0 {
				raw[y*rowBytes+x/8] |= 1 << (7 - uint(x%8))
			}
		}
	}
	var comp bytes.Buffer
	zw := zlib.NewWriter(&comp)
	_, _ = zw.Write(raw)
	_ = zw.Close()
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n1 0 obj\n")
	fmt.Fprintf(&b, "<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 1 /Filter /FlateDecode /Length %d >>\nstream\n", w, h, comp.Len())
	b.Write(comp.Bytes())
	b.WriteString("\nendstream\nendobj\n%%EOF\n")
	return b.Bytes()
}

func TestPDFEmbeddedJPEGs(t *testing.T) {
	jpg := makeJPEG(t, 200, 200)
	if len(jpg) < pdfMinImageSize {
		t.Fatalf("测试 JPEG 太小: %d", len(jpg))
	}
	pdf := makePDFWithJPEG(jpg, false)
	tiles := pdfEmbeddedPageImages(context.Background(), pdf)
	if len(tiles) != 1 {
		t.Fatalf("内嵌 JPEG 提取数 = %d, want 1", len(tiles))
	}
	if tiles[0].mime != "image/jpeg" {
		t.Fatalf("mime = %q, want image/jpeg", tiles[0].mime)
	}
	if !bytes.Equal(tiles[0].data, jpg) {
		t.Fatalf("提取内容与原始 JPEG 不一致（len %d vs %d）", len(tiles[0].data), len(jpg))
	}

	// 同一张图重复两次：按内容去重。
	dup := append(append([]byte{}, pdf...), pdf...)
	if got := pdfEmbeddedPageImages(context.Background(), dup); len(got) != 1 {
		t.Fatalf("重复图片应去重, got %d", len(got))
	}

	// 非 PDF / 无图片：返回空。
	if got := pdfEmbeddedPageImages(context.Background(), []byte("not a pdf")); len(got) != 0 {
		t.Fatalf("非 PDF 不应提取图片, got %d", len(got))
	}
	plain := []byte("%PDF-1.4\n1 0 obj << /Type /XObject /Subtype /Image /Filter /FlateDecode /Length 3 >> stream\nabc\nendstream endobj\n%%EOF")
	if got := pdfEmbeddedPageImages(context.Background(), plain); len(got) != 0 {
		t.Fatalf("缺少 Width/Height 不应提取, got %d", len(got))
	}
}

func TestPDFEmbeddedFlateImage(t *testing.T) {
	pdfData := makePDFWithFlateImage(400, 400)
	tiles := pdfEmbeddedPageImages(context.Background(), pdfData)
	if len(tiles) != 1 {
		t.Fatalf("Flate 位图提取数 = %d, want 1", len(tiles))
	}
	if tiles[0].mime != "image/png" {
		t.Fatalf("mime = %q, want image/png", tiles[0].mime)
	}
	img, err := png.Decode(bytes.NewReader(tiles[0].data))
	if err != nil {
		t.Fatalf("PNG 解码失败: %v", err)
	}
	if img.Bounds().Dx() != 400 || img.Bounds().Dy() != 400 {
		t.Fatalf("尺寸 = %v, want 400x400", img.Bounds())
	}
}

func TestPDFEmbeddedCCITTImage(t *testing.T) {
	raw, err := os.ReadFile("../../deploy/rag/tools/fixtures/ccitt_g4_400.bin")
	if err != nil {
		t.Fatalf("读取 CCITT fixture: %v", err)
	}
	dict := "<< /Type /XObject /Subtype /Image /Width 400 /Height 400 /ColorSpace /DeviceGray /BitsPerComponent 1 /Filter /CCITTFaxDecode /DecodeParms << /K -1 /Columns 400 /Rows 400 /BlackIs1 false >> /Length " + fmt.Sprint(len(raw)) + " >>"
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n1 0 obj\n")
	b.WriteString(dict)
	b.WriteString("\nstream\n")
	b.Write(raw)
	b.WriteString("\nendstream\nendobj\n%%EOF\n")
	tiles := pdfEmbeddedPageImages(context.Background(), b.Bytes())
	if len(tiles) != 1 {
		t.Fatalf("CCITT 位图提取数 = %d, want 1", len(tiles))
	}
	img, err := png.Decode(bytes.NewReader(tiles[0].data))
	if err != nil {
		t.Fatalf("PNG 解码失败: %v", err)
	}
	if img.Bounds().Dx() != 400 || img.Bounds().Dy() != 400 {
		t.Fatalf("尺寸 = %v, want 400x400", img.Bounds())
	}
}

func TestPDFUnsupportedScanEncodings(t *testing.T) {
	jbig2 := []byte("%PDF-1.4\n1 0 obj << /Type /XObject /Subtype /Image /Width 10 /Height 10 /Filter /JBIG2Decode /Length 3 >> stream\nabc\nendstream endobj\n%%EOF")
	got := pdfUnsupportedScanEncodings(jbig2)
	if len(got) != 1 || got[0] != "JBIG2" {
		t.Fatalf("unsupported = %v, want [JBIG2]", got)
	}
}

func TestOCRLayoutFromBoxes(t *testing.T) {
	resp := &ocrBoxResponse{
		Width: 400, Height: 240,
		Words: []ocrBoxWord{
			{Text: "Name", X: 40, Y: 40, W: 40, H: 20},
			{Text: "Age", X: 140, Y: 40, W: 30, H: 20},
			{Text: "City", X: 220, Y: 40, W: 35, H: 20},
			{Text: "Alice", X: 40, Y: 90, W: 40, H: 20},
			{Text: "30", X: 140, Y: 90, W: 20, H: 20},
			{Text: "Beijing", X: 220, Y: 90, W: 60, H: 20},
			{Text: "Bob", X: 40, Y: 140, W: 30, H: 20},
			{Text: "25", X: 140, Y: 140, W: 20, H: 20},
			{Text: "Shanghai", X: 220, Y: 140, W: 70, H: 20},
			{Text: "Carol", X: 40, Y: 190, W: 45, H: 20},
			{Text: "40", X: 140, Y: 190, W: 20, H: 20},
			{Text: "Shenzhen", X: 220, Y: 190, W: 70, H: 20},
		},
	}
	text := ocrLayoutFromBoxes(resp)
	for _, want := range []string{
		"| Name | Age | City |",
		"| Alice | 30 | Beijing |",
		"| Bob | 25 | Shanghai |",
		"| Carol | 40 | Shenzhen |",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("OCR 框版面缺少 %q\n---\n%s", want, text)
		}
	}
}

func TestPDFHasTextLayer(t *testing.T) {
	jpg := makeJPEG(t, 200, 200)
	scan := makePDFWithJPEG(jpg, false)
	if pdfHasTextLayer(scan) {
		t.Fatal("纯扫描件不应判定为有文本层")
	}
	digital := makePDFWithJPEG(jpg, true)
	if !pdfHasTextLayer(digital) {
		t.Fatal("含 /Font + BT/ET 应判定为有文本层")
	}
	if !isPDFDoc("scan.PDF", "") || !isPDFDoc("x", "application/pdf") {
		t.Fatal("isPDFDoc 判定失败")
	}
	if isPDFDoc("a.txt", "text/plain") {
		t.Fatal("txt 不应判定为 PDF")
	}
}
