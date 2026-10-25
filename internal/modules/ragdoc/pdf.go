package ragdoc

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha256"
	"image"
	"image/png"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/image/ccitt"
)

// PDF 扫描页图片提取：支持 DCTDecode(JPEG)、FlateDecode 1-bit/8-bit Gray、CCITTFaxDecode(G3/G4)。
// JBIG2 / JPX 需要外部解码器，暂不支持（回退原 PDF，并在 last_error 说明）。
const (
	pdfMaxImages    = 20
	pdfMinImageSize = 1024
	pdfMaxImageSize = 20 << 20
)

// isPDFDoc 报告文档是否为 PDF。
func isPDFDoc(filename, contentType string) bool {
	ct := normalizeMime(contentType)
	if ct == "application/pdf" || ct == "application/x-pdf" {
		return true
	}
	return strings.EqualFold(filepathExt(filename), ".pdf")
}

func filepathExt(name string) string {
	name = strings.TrimSpace(name)
	i := strings.LastIndexByte(name, '.')
	if i < 0 {
		return ""
	}
	return name[i:]
}

// pdfHasTextLayer 用启发式判断 PDF 是否已有可提取文本层：同时出现 /Font 与 BT/ET 文本对象。
func pdfHasTextLayer(data []byte) bool {
	if !bytes.Contains(data, []byte("/Font")) {
		return false
	}
	return bytes.Contains(data, []byte("BT")) && bytes.Contains(data, []byte("ET"))
}

type pdfImageStream struct {
	dict string
	raw  []byte
}

var (
	pdfWidthRe     = regexp.MustCompile(`(?i)/Width\s+(\d+)`)
	pdfHeightRe    = regexp.MustCompile(`(?i)/Height\s+(\d+)`)
	pdfBPCRe       = regexp.MustCompile(`(?i)/BitsPerComponent\s+(\d+)`)
	pdfKRe         = regexp.MustCompile(`(?i)/K\s+(-?\d+)`)
	pdfColumnsRe   = regexp.MustCompile(`(?i)/Columns\s+(\d+)`)
	pdfRowsRe      = regexp.MustCompile(`(?i)/Rows\s+(\d+)`)
	pdfBlackIs1Re  = regexp.MustCompile(`(?i)/BlackIs1\s+(true|false)`)
	pdfByteAlignRe = regexp.MustCompile(`(?i)/EncodedByteAlign\s+(true|false)`)
)

// pdfImageStreams 扫描所有 stream 段，返回「上游 8KB 字典 + 原始流字节」。
func pdfImageStreams(data []byte) []pdfImageStream {
	out := make([]pdfImageStream, 0, 4)
	for pos := 0; pos < len(data); {
		i := bytes.Index(data[pos:], []byte("stream"))
		if i < 0 {
			break
		}
		start := pos + i
		if start >= 3 && string(data[start-3:start]) == "end" {
			pos = start + 6
			continue
		}
		dictStart := start - 8192
		if dictStart < 0 {
			dictStart = 0
		}
		dict := string(data[dictStart:start])
		// 去掉上游对象残留：只保留当前对象（从最后一个 obj / endobj 之后开始）。
		if idx := strings.LastIndex(dict, "endobj"); idx >= 0 {
			dict = dict[idx+len("endobj"):]
		} else if idx := strings.LastIndex(dict, " obj"); idx >= 0 {
			dict = dict[idx+len(" obj"):]
		}
		body := start + len("stream")
		if body < len(data) && data[body] == '\r' {
			body++
		}
		if body < len(data) && data[body] == '\n' {
			body++
		}
		end := bytes.Index(data[body:], []byte("endstream"))
		if end < 0 {
			break
		}
		raw := bytes.TrimRight(data[body:body+end], "\r\n \t")
		pos = body + end + len("endstream")
		if !strings.Contains(dict, "/Image") {
			continue
		}
		out = append(out, pdfImageStream{dict: dict, raw: raw})
	}
	return out
}

// pdfEmbeddedPageImages 提取扫描页图片并统一转成 OCR 可直接消费的格式：
//   - DCTDecode：直接返回 JPEG 字节；
//   - FlateDecode + Gray / 1-bit：解压后转 PNG；
//   - 其它编码跳过。
func pdfEmbeddedPageImages(ctx context.Context, data []byte) []ocrTile {
	out := make([]ocrTile, 0, 4)
	seen := map[[32]byte]bool{}
	add := func(tile ocrTile) {
		if len(tile.data) < pdfMinImageSize || len(tile.data) > pdfMaxImageSize {
			return
		}
		sum := sha256.Sum256(tile.data)
		if seen[sum] {
			return
		}
		seen[sum] = true
		out = append(out, tile)
	}
	for _, st := range pdfImageStreams(data) {
		lower := strings.ToLower(st.dict)
		switch {
		case strings.Contains(lower, "/dctdecode"):
			if bytes.HasPrefix(st.raw, []byte{0xff, 0xd8, 0xff}) && bytes.HasSuffix(st.raw, []byte{0xff, 0xd9}) {
				add(ocrTile{data: st.raw, mime: "image/jpeg"})
			}
		case strings.Contains(lower, "/flatedecode"):
			if img, ok := decodeFlatePDFImage(st.dict, st.raw); ok {
				var buf bytes.Buffer
				if err := png.Encode(&buf, img); err == nil {
					add(ocrTile{data: buf.Bytes(), mime: "image/png"})
				}
			}
		case strings.Contains(lower, "/ccittfaxdecode"):
			if img, ok := decodeCCITTPDFImage(st.dict, st.raw); ok {
				var buf bytes.Buffer
				if err := png.Encode(&buf, img); err == nil {
					add(ocrTile{data: buf.Bytes(), mime: "image/png"})
				}
			}
		case strings.Contains(lower, "/jbig2decode"):
			if tile, ok := runExternalDecoder(ctx, "jbig2", st.dict, st.raw); ok {
				add(tile)
			}
		case strings.Contains(lower, "/jpxdecode"):
			if tile, ok := runExternalDecoder(ctx, "jpx", st.dict, st.raw); ok {
				add(tile)
			}
		}
		if len(out) >= pdfMaxImages {
			break
		}
	}
	return out
}

// decodeCCITTPDFImage 解码 CCITT G3/G4 传真位图（PDF /CCITTFaxDecode）。
// K<0 = G4，K=0 = G3 一维，K>0 = G3 二维；BlackIs1/EncodedByteAlign 按 DecodeParms 映射。
func decodeCCITTPDFImage(dict string, raw []byte) (image.Image, bool) {
	w, h := pdfImageSize(dict)
	if w <= 0 || h <= 0 || w > 1<<20 || h > 20000 {
		return nil, false
	}
	sub := ccitt.Group4
	if m := pdfKRe.FindStringSubmatch(dict); len(m) >= 2 {
		if k, err := strconv.Atoi(m[1]); err == nil && k >= 0 {
			sub = ccitt.Group3
		}
	}
	opts := &ccitt.Options{}
	if m := pdfBlackIs1Re.FindStringSubmatch(dict); len(m) >= 2 {
		opts.Invert = strings.EqualFold(m[1], "true")
	}
	if m := pdfByteAlignRe.FindStringSubmatch(dict); len(m) >= 2 {
		opts.Align = strings.EqualFold(m[1], "true")
	}
	rowBytes := (w + 7) / 8
	want := rowBytes * h
	decoded, err := io.ReadAll(io.LimitReader(ccitt.NewReader(bytes.NewReader(raw), ccitt.MSB, sub, w, h, opts), int64(want)+1))
	if err != nil || len(decoded) < want {
		return nil, false
	}
	img := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		row := decoded[y*rowBytes : (y+1)*rowBytes]
		for x := 0; x < w; x++ {
			bit := (row[x/8] >> (7 - uint(x%8))) & 1
			v := uint8(0)
			if bit == 1 { // ccitt.NewReader 输出 1=白、0=黑
				v = 255
			}
			img.Pix[y*img.Stride+x] = v
		}
	}
	return img, true
}

// pdfImageSize 读取 Width/Height（缺失时回退 DecodeParms 的 Columns/Rows）。
func pdfImageSize(dict string) (int, int) {
	w, h := 0, 0
	if m := pdfWidthRe.FindStringSubmatch(dict); len(m) >= 2 {
		w, _ = strconv.Atoi(m[1])
	}
	if m := pdfHeightRe.FindStringSubmatch(dict); len(m) >= 2 {
		h, _ = strconv.Atoi(m[1])
	}
	if w == 0 {
		if m := pdfColumnsRe.FindStringSubmatch(dict); len(m) >= 2 {
			w, _ = strconv.Atoi(m[1])
		}
	}
	if h == 0 {
		if m := pdfRowsRe.FindStringSubmatch(dict); len(m) >= 2 {
			h, _ = strconv.Atoi(m[1])
		}
	}
	return w, h
}

// pdfUnsupportedScanEncodings 报告扫描页里存在但当前无解码器的编码（JBIG2/JPX）。
func pdfUnsupportedScanEncodings(data []byte) []string {
	seen := map[string]bool{}
	for _, st := range pdfImageStreams(data) {
		lower := strings.ToLower(st.dict)
		if strings.Contains(lower, "/jbig2decode") {
			seen["JBIG2"] = true
		}
		if strings.Contains(lower, "/jpxdecode") {
			seen["JPX"] = true
		}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// decodeFlatePDFImage 解压并还原 FlateDecode 的灰度/1-bit 位图（不支持 Predictor）。
func decodeFlatePDFImage(dict string, raw []byte) (image.Image, bool) {
	if strings.Contains(strings.ToLower(dict), "/predictor") {
		return nil, false
	}
	wm, hm := pdfWidthRe.FindStringSubmatch(dict), pdfHeightRe.FindStringSubmatch(dict)
	if len(wm) < 2 || len(hm) < 2 {
		return nil, false
	}
	w, err1 := strconv.Atoi(wm[1])
	h, err2 := strconv.Atoi(hm[1])
	if err1 != nil || err2 != nil || w <= 0 || h <= 0 || w*h > 40_000_000 {
		return nil, false
	}
	bpc := 8
	if bm := pdfBPCRe.FindStringSubmatch(dict); len(bm) >= 2 {
		bpc, _ = strconv.Atoi(bm[1])
	}
	zr, err := zlib.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, false
	}
	defer zr.Close()
	decoded, err := io.ReadAll(io.LimitReader(zr, pdfMaxImageSize))
	if err != nil {
		return nil, false
	}
	switch bpc {
	case 1:
		rowBytes := (w + 7) / 8
		if len(decoded) < rowBytes*h {
			return nil, false
		}
		img := image.NewGray(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			row := decoded[y*rowBytes : (y+1)*rowBytes]
			for x := 0; x < w; x++ {
				bit := (row[x/8] >> (7 - uint(x%8))) & 1
				v := uint8(255)
				if bit == 1 {
					v = 0
				}
				img.Pix[y*img.Stride+x] = v
			}
		}
		return img, true
	case 8:
		if len(decoded) < w*h {
			return nil, false
		}
		img := image.NewGray(image.Rect(0, 0, w, h))
		copy(img.Pix, decoded[:w*h])
		return img, true
	}
	return nil, false
}
