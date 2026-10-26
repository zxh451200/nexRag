package ragdoc

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

// OOXML（docx / xlsx / pptx）正文抽取：只用标准库 zip + xml，不引入第三方依赖。
// 目标是把企业最常见的 Office 文档在 native / none 引擎下变成可检索文本（表格转 Markdown）；
// RAGFlow 仍可拿原始字节走 deepdoc，抽取文本只用于留存 / 校对 / 重建索引。
// 边界：仅 OOXML（.docx/.xlsx/.pptx 及其 macro-enabled 变体）；旧版 .doc/.xls/.ppt 为 OLE 复合文档，不解析。

const (
	maxOfficePartBytes = 32 << 20 // 单个 XML 部件解压后上限
	maxOfficeTotal     = 64 << 20 // 一次抽取读取的部件累计上限
	maxOfficeSheets    = 20
	maxOfficeRows      = 2000
	maxOfficeCols      = 64
	maxOfficeSlides    = 200
)

var officeMimeKind = map[string]string{
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document":   "docx",
	"application/vnd.ms-word.document.macroenabled.12":                          "docx",
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":         "xlsx",
	"application/vnd.ms-excel.sheet.macroenabled.12":                            "xlsx",
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": "pptx",
	"application/vnd.ms-powerpoint.presentation.macroenabled.12":                "pptx",
}

var officeExtKind = map[string]string{
	".docx": "docx", ".docm": "docx",
	".xlsx": "xlsx", ".xlsm": "xlsx",
	".pptx": "pptx", ".pptm": "pptx",
}

// officeCanonicalMime 是各类型的标准 Content-Type（上传方缺失时补齐）。
var officeCanonicalMime = map[string]string{
	"docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	"xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	"pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
}

func canonicalOfficeMime(kind string) string { return officeCanonicalMime[kind] }

var legacyOfficeExt = map[string]bool{".doc": true, ".xls": true, ".ppt": true}

var legacyOfficeMime = map[string]bool{
	"application/msword":            true,
	"application/vnd.ms-excel":      true,
	"application/vnd.ms-powerpoint": true,
}

// officeKind 返回 OOXML 类型（docx/xlsx/pptx）或空串。
func officeKind(filename, contentType string) string {
	if k := officeMimeKind[normalizeMime(contentType)]; k != "" {
		return k
	}
	return officeExtKind[strings.ToLower(filepathExt(filename))]
}

// isOfficeDoc 报告是否为可解析的 OOXML 文档。
func isOfficeDoc(filename, contentType string) bool { return officeKind(filename, contentType) != "" }

// isLegacyOfficeDoc 报告是否为旧版 OLE Office（.doc/.xls/.ppt），这类需要转换或 RAGFlow。
func isLegacyOfficeDoc(filename, contentType string) bool {
	return legacyOfficeMime[normalizeMime(contentType)] || legacyOfficeExt[strings.ToLower(filepathExt(filename))]
}

// extractOfficeText 抽取 OOXML 正文（段落 + 表格 Markdown）。
func extractOfficeText(data []byte, filename, contentType string) (string, error) {
	kind := officeKind(filename, contentType)
	if kind == "" {
		return "", errors.New("office: unsupported format")
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		if bytes.HasPrefix(data, []byte{0xD0, 0xCF, 0x11, 0xE0}) {
			return "", errors.New("office: encrypted or legacy OLE file (convert to OOXML)")
		}
		return "", fmt.Errorf("office: not a valid OOXML package: %w", err)
	}
	var text string
	switch kind {
	case "docx":
		text, err = docxText(zr)
	case "xlsx":
		text, err = xlsxText(zr)
	case "pptx":
		text, err = pptxText(zr)
	default:
		err = errors.New("office: unsupported format")
	}
	if err != nil {
		return "", err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", errors.New("office: no extractable text")
	}
	return truncateUTF8(text, maxStoredTextBytes), nil
}

// readZipPart 读取指定部件；不存在时返回 ok=false。带解压上限，防 zip bomb。
func readZipPart(zr *zip.Reader, name string) (data []byte, ok bool, err error) {
	var f *zip.File
	for _, item := range zr.File {
		if item.Name == name {
			f = item
			break
		}
	}
	if f == nil {
		return nil, false, nil
	}
	if f.UncompressedSize64 > maxOfficePartBytes {
		return nil, true, fmt.Errorf("office: part %s too large", name)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, true, err
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, maxOfficePartBytes+1))
	if err != nil {
		return nil, true, err
	}
	if len(b) > maxOfficePartBytes {
		return nil, true, fmt.Errorf("office: part %s too large", name)
	}
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	return b, true, nil
}

// ---------- DOCX ----------

func docxText(zr *zip.Reader) (string, error) {
	doc, ok, err := readZipPart(zr, "word/document.xml")
	if err != nil {
		return "", err
	}
	if !ok {
		return "", errors.New("office: word/document.xml missing")
	}
	var out strings.Builder
	dec := xml.NewDecoder(bytes.NewReader(doc))
	var para, cell strings.Builder
	var rows [][]string
	var row []string
	inTable, inCell, inText, inDeleted := 0, false, false, false
	heading := 0
	flushPara := func() {
		s := strings.TrimSpace(collapseSpace(para.String()))
		para.Reset()
		if s == "" {
			heading = 0
			return
		}
		if heading > 0 {
			out.WriteString(strings.Repeat("#", heading) + " " + s + "\n\n")
		} else {
			out.WriteString(s + "\n\n")
		}
		heading = 0
	}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("office: parse document.xml: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "tbl":
				if inTable == 0 {
					rows, row = nil, nil
				}
				inTable++
			case "tr":
				if inTable == 1 {
					row = nil
				}
			case "tc":
				if inTable == 1 {
					inCell = true
					cell.Reset()
				}
			case "p":
				if inTable == 0 {
					para.Reset()
				}
			case "pStyle":
				if inTable == 0 {
					if v := officeAttr(t, "val"); v != "" {
						heading = headingLevel(v)
					}
				}
			case "t":
				inText = true
			case "tab":
				if inCell {
					cell.WriteByte(' ')
				} else if inTable == 0 {
					para.WriteByte(' ')
				}
			case "br", "cr":
				if inCell {
					cell.WriteByte(' ')
				} else if inTable == 0 {
					para.WriteByte('\n')
				}
			case "del":
				inDeleted = true
			}
		case xml.CharData:
			if !inText || inDeleted {
				continue
			}
			if inCell {
				cell.Write(t)
			} else if inTable == 0 {
				para.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "del":
				inDeleted = false
			case "p":
				if inTable == 0 {
					flushPara()
				} else if inCell && cell.Len() > 0 {
					cell.WriteByte(' ')
				}
			case "tc":
				if inTable == 1 {
					row = append(row, cleanCell(cell.String()))
					cell.Reset()
					inCell = false
				}
			case "tr":
				if inTable == 1 && len(row) > 0 {
					rows = append(rows, row)
					row = nil
				}
			case "tbl":
				if inTable == 1 {
					out.WriteString(renderOfficeMarkdownTable(rows))
					rows, row = nil, nil
					inCell = false
				}
				if inTable > 0 {
					inTable--
				}
			}
		}
	}
	if inTable > 0 {
		out.WriteString(renderOfficeMarkdownTable(rows))
	}
	return out.String(), nil
}

func headingLevel(style string) int {
	s := strings.ToLower(strings.TrimSpace(style))
	if s == "title" {
		return 1
	}
	if !strings.HasPrefix(s, "heading") {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(s, "heading")))
	if err != nil || n < 1 || n > 6 {
		return 0
	}
	return n
}

// ---------- XLSX ----------

type xlsxSheet struct {
	name  string
	relID string
}

func xlsxText(zr *zip.Reader) (string, error) {
	workbook, ok, err := readZipPart(zr, "xl/workbook.xml")
	if err != nil {
		return "", err
	}
	if !ok {
		return "", errors.New("office: xl/workbook.xml missing")
	}
	sheets, date1904 := parseWorkbook(workbook)
	rels := parseWorkbookRels(zr)
	shared := parseSharedStrings(zr)
	dateStyles := parseDateStyles(zr)

	if len(sheets) > maxOfficeSheets {
		sheets = sheets[:maxOfficeSheets]
	}
	var out strings.Builder
	total := 0
	for i, sh := range sheets {
		target := rels[sh.relID]
		if target == "" {
			target = fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1)
		}
		target = resolveZipTarget("xl/workbook.xml", target)
		raw, ok, rerr := readZipPart(zr, target)
		if rerr != nil || !ok {
			continue
		}
		total += len(raw)
		if total > maxOfficeTotal {
			break
		}
		rows := parseSheetRows(raw, shared, dateStyles, date1904)
		if len(rows) == 0 {
			continue
		}
		name := strings.TrimSpace(sh.name)
		if name == "" {
			name = fmt.Sprintf("Sheet%d", i+1)
		}
		out.WriteString("## " + name + "\n\n")
		out.WriteString(renderOfficeMarkdownTable(rows))
		out.WriteByte('\n')
		if out.Len() > maxStoredTextBytes {
			break
		}
	}
	if strings.TrimSpace(out.String()) == "" {
		return "", errors.New("office: no worksheet data")
	}
	return out.String(), nil
}

func parseWorkbook(raw []byte) ([]xlsxSheet, bool) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var sheets []xlsxSheet
	date1904 := false
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "workbookPr":
			v := strings.ToLower(strings.TrimSpace(officeAttr(se, "date1904")))
			date1904 = v == "1" || v == "true"
		case "sheet":
			sh := xlsxSheet{name: officeAttr(se, "name")}
			for _, a := range se.Attr {
				// r:id 的命名空间前缀在不同生成器下不一致，按 Local 名取。
				if a.Name.Local == "id" && a.Name.Space != "" {
					sh.relID = a.Value
				}
			}
			sheets = append(sheets, sh)
		}
	}
	return sheets, date1904
}

func parseWorkbookRels(zr *zip.Reader) map[string]string {
	raw, ok, err := readZipPart(zr, "xl/_rels/workbook.xml.rels")
	if err != nil || !ok {
		return nil
	}
	dec := xml.NewDecoder(bytes.NewReader(raw))
	out := map[string]string{}
	for {
		tok, err := dec.Token()
		if err != nil {
			return out
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "Relationship" {
			id, target := officeAttr(se, "Id"), officeAttr(se, "Target")
			if id != "" && target != "" {
				out[id] = target
			}
		}
	}
}

func parseSharedStrings(zr *zip.Reader) []string {
	raw, ok, err := readZipPart(zr, "xl/sharedStrings.xml")
	if err != nil || !ok {
		return nil
	}
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var out []string
	var cur strings.Builder
	inSI, inT := false, false
	for {
		tok, err := dec.Token()
		if err != nil {
			return out
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "si":
				inSI = true
				cur.Reset()
			case "t":
				inT = true
			}
		case xml.CharData:
			if inSI && inT {
				cur.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inT = false
			case "si":
				out = append(out, cur.String())
				inSI = false
			}
		}
	}
}

// parseDateStyles 返回 cellXfs 下标 -> 是否日期格式。
func parseDateStyles(zr *zip.Reader) map[int]bool {
	raw, ok, err := readZipPart(zr, "xl/styles.xml")
	if err != nil || !ok {
		return nil
	}
	custom := map[int]bool{}
	dec := xml.NewDecoder(bytes.NewReader(raw))
	inCellXfs := false
	xf := make([]int, 0, 16)
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "numFmt":
				id, _ := strconv.Atoi(officeAttr(t, "numFmtId"))
				if code := officeAttr(t, "formatCode"); id > 0 && isDateFormatCode(code) {
					custom[id] = true
				}
			case "cellXfs":
				inCellXfs = true
			case "xf":
				if inCellXfs {
					id, _ := strconv.Atoi(officeAttr(t, "numFmtId"))
					xf = append(xf, id)
				}
			}
		case xml.EndElement:
			if t.Name.Local == "cellXfs" {
				inCellXfs = false
			}
		}
	}
	out := make(map[int]bool, len(xf))
	for i, id := range xf {
		if builtinDateFmt[id] || custom[id] {
			out[i] = true
		}
	}
	return out
}

var builtinDateFmt = map[int]bool{
	14: true, 15: true, 16: true, 17: true, 18: true, 19: true, 20: true, 21: true, 22: true,
	27: true, 28: true, 29: true, 30: true, 31: true, 32: true, 33: true, 34: true, 35: true, 36: true,
	45: true, 46: true, 47: true,
	50: true, 51: true, 52: true, 53: true, 54: true, 55: true, 56: true, 57: true, 58: true,
}

func isDateFormatCode(code string) bool {
	code = strings.ToLower(strings.TrimSpace(code))
	if code == "" {
		return false
	}
	// 去掉引号字面量、[Red] 等颜色/条件段、转义字符，避免把普通文本格式误判成日期。
	var b strings.Builder
	inQuote := false
	for i := 0; i < len(code); i++ {
		c := code[i]
		switch {
		case c == '"':
			inQuote = !inQuote
		case inQuote:
		case c == '[':
			if j := strings.IndexByte(code[i:], ']'); j >= 0 {
				i += j
			}
		case c == '\\':
			i++
		default:
			b.WriteByte(c)
		}
	}
	clean := b.String()
	return strings.ContainsAny(clean, "ymdhs")
}

func parseSheetRows(raw []byte, shared []string, dateStyles map[int]bool, date1904 bool) [][]string {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var rows [][]string
	var row []string
	inRow, inV, inIs, inT := false, false, false, false
	var val, inline strings.Builder
	col, styleIdx := 0, 0
	kind, hasStyle := "", false
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "row":
				inRow, row, col = true, nil, 0
			case "c":
				if !inRow {
					continue
				}
				ref := officeAttr(t, "r")
				if ref != "" {
					col = xlsxColIndex(ref)
				}
				kind = strings.ToLower(officeAttr(t, "t"))
				styleIdx, hasStyle = 0, false
				if s := officeAttr(t, "s"); s != "" {
					if n, err := strconv.Atoi(s); err == nil {
						styleIdx, hasStyle = n, true
					}
				}
				val.Reset()
				inline.Reset()
			case "v":
				inV = true
			case "is":
				inIs = true
			case "t":
				if inIs {
					inT = true
				}
			}
		case xml.CharData:
			if inV {
				val.Write(t)
			} else if inIs && inT {
				inline.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "v":
				inV = false
			case "t":
				inT = false
			case "is":
				inIs = false
			case "c":
				if !inRow {
					continue
				}
				text := cellValue(kind, val.String(), inline.String(), shared, styleIdx, hasStyle, dateStyles, date1904)
				if col < maxOfficeCols {
					for len(row) <= col {
						row = append(row, "")
					}
					if text != "" {
						row[col] = text
					}
				}
				col++
			case "row":
				if inRow {
					row = trimTrailingEmpty(row)
					if len(row) > 0 {
						rows = append(rows, row)
					}
					if len(rows) >= maxOfficeRows {
						return rows
					}
					inRow = false
				}
			}
		}
	}
	return rows
}

func cellValue(kind, v, inline string, shared []string, styleIdx int, hasStyle bool, dateStyles map[int]bool, date1904 bool) string {
	switch kind {
	case "s":
		idx, err := strconv.Atoi(strings.TrimSpace(v))
		if err == nil && idx >= 0 && idx < len(shared) {
			return cleanCell(shared[idx])
		}
		return ""
	case "inlinestr":
		return cleanCell(inline)
	case "b":
		if strings.TrimSpace(v) == "1" {
			return "TRUE"
		}
		return "FALSE"
	case "e":
		return ""
	}
	raw := strings.TrimSpace(v)
	if raw == "" {
		return ""
	}
	if hasStyle && dateStyles[styleIdx] {
		if f, err := strconv.ParseFloat(raw, 64); err == nil && f > 0 {
			return formatExcelSerial(f, date1904)
		}
	}
	return cleanCell(raw)
}

func formatExcelSerial(v float64, date1904 bool) string {
	epoch := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	if date1904 {
		epoch = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	ms := int64(math.Round(v * 86400000))
	t := epoch.Add(time.Duration(ms) * time.Millisecond)
	switch {
	case v < 1:
		return t.Format("15:04:05")
	case math.Abs(v-math.Floor(v)) < 1e-9:
		return t.Format("2006-01-02")
	default:
		return t.Format("2006-01-02 15:04:05")
	}
}

func xlsxColIndex(ref string) int {
	n := 0
	for _, r := range ref {
		switch {
		case r >= 'A' && r <= 'Z':
			n = n*26 + int(r-'A') + 1
		case r >= 'a' && r <= 'z':
			n = n*26 + int(r-'a') + 1
		default:
			return n - 1
		}
	}
	return n - 1
}

// ---------- PPTX ----------

func pptxText(zr *zip.Reader) (string, error) {
	type slideFile struct {
		no   int
		name string
	}
	var slides []slideFile
	for _, f := range zr.File {
		name := f.Name
		if !strings.HasPrefix(name, "ppt/slides/slide") || !strings.HasSuffix(name, ".xml") {
			continue
		}
		mid := strings.TrimSuffix(strings.TrimPrefix(name, "ppt/slides/slide"), ".xml")
		no, err := strconv.Atoi(mid)
		if err != nil || no <= 0 {
			continue
		}
		slides = append(slides, slideFile{no: no, name: name})
	}
	if len(slides) == 0 {
		return "", errors.New("office: no slides found")
	}
	sort.Slice(slides, func(i, j int) bool { return slides[i].no < slides[j].no })
	if len(slides) > maxOfficeSlides {
		slides = slides[:maxOfficeSlides]
	}
	var out strings.Builder
	total := 0
	for _, s := range slides {
		raw, ok, err := readZipPart(zr, s.name)
		if err != nil || !ok {
			continue
		}
		total += len(raw)
		if total > maxOfficeTotal {
			break
		}
		text := parseSlide(raw)
		if strings.TrimSpace(text) == "" {
			continue
		}
		fmt.Fprintf(&out, "## Slide %d\n\n%s\n\n", s.no, text)
		if out.Len() > maxStoredTextBytes {
			break
		}
	}
	if strings.TrimSpace(out.String()) == "" {
		return "", errors.New("office: no slide text")
	}
	return out.String(), nil
}

func parseSlide(raw []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var out strings.Builder
	var para, cell strings.Builder
	var rows [][]string
	var row []string
	inTbl, inCell, inT := 0, false, false
	flushPara := func() {
		s := strings.TrimSpace(collapseSpace(para.String()))
		para.Reset()
		if s != "" {
			out.WriteString(s + "\n")
		}
	}
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "tbl":
				if inTbl == 0 {
					rows, row = nil, nil
				}
				inTbl++
			case "tr":
				if inTbl == 1 {
					row = nil
				}
			case "tc":
				if inTbl == 1 {
					inCell = true
					cell.Reset()
				}
			case "p":
				if inTbl == 0 {
					para.Reset()
				}
			case "t":
				inT = true
			case "br":
				if inTbl == 0 {
					para.WriteByte('\n')
				}
			}
		case xml.CharData:
			if !inT {
				continue
			}
			if inCell {
				cell.Write(t)
			} else if inTbl == 0 {
				para.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inT = false
			case "p":
				if inTbl == 0 {
					flushPara()
				} else if inCell && cell.Len() > 0 {
					cell.WriteByte(' ')
				}
			case "tc":
				if inTbl == 1 {
					row = append(row, cleanCell(cell.String()))
					cell.Reset()
					inCell = false
				}
			case "tr":
				if inTbl == 1 && len(row) > 0 {
					rows = append(rows, row)
					row = nil
				}
			case "tbl":
				if inTbl == 1 {
					out.WriteString(renderOfficeMarkdownTable(rows))
					rows, row = nil, nil
					inCell = false
				}
				if inTbl > 0 {
					inTbl--
				}
			}
		}
	}
	if inTbl > 0 {
		out.WriteString(renderOfficeMarkdownTable(rows))
	}
	return strings.TrimSpace(out.String())
}

// ---------- 通用 ----------

func officeAttr(se xml.StartElement, local string) string {
	for _, a := range se.Attr {
		if strings.EqualFold(a.Name.Local, local) {
			return a.Value
		}
	}
	return ""
}

func resolveZipTarget(base, target string) string {
	target = strings.ReplaceAll(strings.TrimSpace(target), "\\", "/")
	if target == "" {
		return ""
	}
	if strings.HasPrefix(target, "/") {
		return strings.TrimPrefix(target, "/")
	}
	if strings.HasPrefix(target, "xl/") || strings.HasPrefix(target, "ppt/") || strings.HasPrefix(target, "word/") {
		return target
	}
	return path.Clean(path.Join(path.Dir(base), target))
}

func trimTrailingEmpty(row []string) []string {
	for len(row) > 0 && strings.TrimSpace(row[len(row)-1]) == "" {
		row = row[:len(row)-1]
	}
	return row
}

// cleanCell 把单元格内容压成单行并转义 Markdown 表格分隔符。
func cleanCell(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	return strings.TrimSpace(collapseSpace(s))
}

func collapseSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// renderOfficeMarkdownTable 把行数组渲染成 Markdown 表（首行作表头，列数对齐）。
func renderOfficeMarkdownTable(rows [][]string) string {
	rows = normalizeTableRows(rows)
	if len(rows) == 0 {
		return ""
	}
	cols := 0
	for _, r := range rows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	if cols == 0 {
		return ""
	}
	var b strings.Builder
	writeRow := func(r []string) {
		b.WriteByte('|')
		for i := 0; i < cols; i++ {
			v := ""
			if i < len(r) {
				v = r[i]
			}
			b.WriteString(" " + v + " |")
		}
		b.WriteByte('\n')
	}
	writeRow(rows[0])
	b.WriteByte('|')
	for i := 0; i < cols; i++ {
		b.WriteString(" --- |")
	}
	b.WriteByte('\n')
	for _, r := range rows[1:] {
		writeRow(r)
	}
	return b.String()
}

func normalizeTableRows(rows [][]string) [][]string {
	out := make([][]string, 0, len(rows))
	for _, r := range rows {
		trimmed := trimTrailingEmpty(r)
		if len(trimmed) == 0 {
			continue
		}
		out = append(out, trimmed)
	}
	return out
}
