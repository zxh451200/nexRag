package ragdoc

// PDF 版面还原 + 表格提取（数字版 PDF，字符坐标级）。
//
// 依赖 github.com/ledongthuc/pdf（BSD-3，rsc.io/pdf 的维护分支）读取每页字符的
// X/Y/宽度/字号；据此重建行、按间距切分单元格、用「连续多行 + 列锚点对齐」启发式
// 识别表格并输出 Markdown 表格。扫描件仍走 OCR（pdf.go），本文件不处理扫描页的版面。

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	pdf "github.com/ledongthuc/pdf"
)

const (
	pdfLineTolerance   = 3.0  // 同一行的 Y 容差（pt）
	pdfCellGapRatio    = 0.55 // 单元格切分阈值 = 字号 * 该比例（至少 5pt）
	pdfMinCellGap      = 5.0
	pdfColumnTolerance = 12.0 // 列锚点聚类/对齐容差（pt）
	pdfTableMinRows    = 3    // 至少 3 行（表头 + 2 行）才认作表格
	pdfTableMaxCols    = 12
	pdfMinLayoutRunes  = 20 // 少于该字符数视为版面抽取失败，回退原 PDF
)

type pdfChar struct {
	x, y, w, size float64
	s             string
}

type pdfCell struct {
	x    float64
	text string
}

type pdfLine struct {
	page  int
	y     float64
	cells []pdfCell
}

// pdfLayoutText 提取数字版 PDF 的版面文本（含 Markdown 表格）。出错或内容过少返回 error。
func pdfLayoutText(data []byte) (text string, err error) {
	defer func() {
		if r := recover(); r != nil {
			text, err = "", fmt.Errorf("pdf layout: malformed pdf: %v", r)
		}
	}()
	reader, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", err
	}
	parts := make([]string, 0, reader.NumPage())
	for pageNo := 1; pageNo <= reader.NumPage(); pageNo++ {
		page := reader.Page(pageNo)
		content := page.Content()
		chars := make([]pdfChar, 0, len(content.Text))
		for _, t := range content.Text {
			if t.S == "" || t.S == "\x00" {
				continue
			}
			chars = append(chars, pdfChar{x: t.X, y: t.Y, w: t.W, size: t.FontSize, s: t.S})
		}
		rects := make([]pdfRect, 0, len(content.Rect))
		for _, r := range content.Rect {
			rects = append(rects, pdfRect{x0: r.Min.X, y0: r.Min.Y, x1: r.Max.X, y1: r.Max.Y})
		}
		pathLines := pdfPathLines(readPageContent(page))
		if text := renderPDFPage(pageNo, chars, rects, pathLines); strings.TrimSpace(text) != "" {
			parts = append(parts, text)
		}
	}
	text = strings.Join(parts, "\n\n")
	if utf8.RuneCountInString(strings.TrimSpace(text)) < pdfMinLayoutRunes {
		return "", fmt.Errorf("pdf layout: too little text")
	}
	return text, nil
}

// renderPDFPage 处理单页：矢量线表格优先（可识别合并单元格）；否则表格/分栏文本启发式。
func renderPDFPage(page int, chars []pdfChar, rects []pdfRect, pathLines []pdfVecLine) string {
	if len(chars) == 0 {
		return ""
	}
	if vt := buildVectorTable(chars, rects, pathLines); vt != nil {
		above := make([]pdfChar, 0, len(chars)/2)
		below := make([]pdfChar, 0, len(chars)/2)
		for _, c := range chars {
			cy := c.y
			if cy > vt.bbox.y1+1 {
				above = append(above, c)
			} else if cy < vt.bbox.y0-1 {
				below = append(below, c)
			}
			// bbox 内的字符已进入表格；边界附近字符忽略，避免重复。
		}
		parts := make([]string, 0, 3)
		if t := strings.TrimSpace(renderCharRegion(page, above)); t != "" {
			parts = append(parts, t)
		}
		parts = append(parts, vt.markdown)
		if t := strings.TrimSpace(renderCharRegion(page, below)); t != "" {
			parts = append(parts, t)
		}
		return strings.Join(parts, "\n\n")
	}
	return renderCharRegion(page, chars)
}

// renderCharRegion 对一组字符做「文本表格识别 -> 分栏重排 -> 渲染」。
func renderCharRegion(page int, chars []pdfChar) string {
	lines := groupPDFLines(page, chars)
	if len(lines) == 0 {
		return ""
	}
	if tables := detectPDFTables(lines); len(tables) > 0 {
		return renderLines(lines)
	}
	segments := splitColumns(lines, detectGutters(chars))
	parts := make([]string, 0, len(segments))
	for _, seg := range segments {
		if t := strings.TrimSpace(renderLines(seg)); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n\n")
}

type pdfGutter struct {
	start, end float64
}

// detectGutters 用字符的 X 覆盖区间找「贯穿整页的空白竖沟」，用于识别 2/3 栏版面。
// 只接受宽度 ≥ 8% 页面跨度、位置在中间区域的沟，避免把表格列间距误判为分栏。
func detectGutters(chars []pdfChar) []pdfGutter {
	if len(chars) < 20 {
		return nil
	}
	type iv struct{ a, b float64 }
	ivs := make([]iv, 0, len(chars))
	minX, maxX := chars[0].x, chars[0].x
	for _, c := range chars {
		b := c.x + c.w
		if c.w <= 0 {
			b = c.x + 1
		}
		ivs = append(ivs, iv{c.x, b})
		if c.x < minX {
			minX = c.x
		}
		if b > maxX {
			maxX = b
		}
	}
	span := maxX - minX
	if span < 120 {
		return nil
	}
	sort.Slice(ivs, func(i, j int) bool { return ivs[i].a < ivs[j].a })
	merged := make([]iv, 0, len(ivs))
	for _, v := range ivs {
		if n := len(merged); n > 0 && v.a <= merged[n-1].b+2 {
			if v.b > merged[n-1].b {
				merged[n-1].b = v.b
			}
			continue
		}
		merged = append(merged, v)
	}
	out := make([]pdfGutter, 0, 2)
	for i := 1; i < len(merged); i++ {
		start, end := merged[i-1].b, merged[i].a
		width := end - start
		mid := (start + end) / 2
		if width < span*0.08 || width < 24 {
			continue
		}
		rel := (mid - minX) / span
		if rel < 0.25 || rel > 0.75 {
			continue
		}
		out = append(out, pdfGutter{start: start, end: end})
	}
	return out
}

// splitColumns 按竖沟把**每个行内的单元格**拆到各栏；同一 Y 上左右两栏的文字会被拆成两行，
// 再按「通栏行 -> 第 1 栏 -> 第 2 栏」输出，避免双栏正文按 Y 交错。
func splitColumns(lines []pdfLine, gutters []pdfGutter) [][]pdfLine {
	if len(gutters) == 0 || len(lines) < 10 {
		return [][]pdfLine{lines}
	}
	cols := make([][]pdfLine, len(gutters)+1)
	full := make([]pdfLine, 0, 8)
	for _, ln := range lines {
		buckets := make([][]pdfCell, len(gutters)+1)
		spans := false
		for _, c := range ln.cells {
			col := 0
			for _, g := range gutters {
				if c.x > g.start && c.x < g.end {
					spans = true
				}
				if c.x >= g.end {
					col++
				}
			}
			buckets[col] = append(buckets[col], c)
		}
		if spans {
			full = append(full, ln)
			continue
		}
		for i, b := range buckets {
			if len(b) == 0 {
				continue
			}
			cols[i] = append(cols[i], pdfLine{page: ln.page, y: ln.y, cells: b})
		}
	}
	nonEmpty := 0
	for _, c := range cols {
		if len(c) >= 5 {
			nonEmpty++
		}
	}
	if nonEmpty < 2 {
		return [][]pdfLine{lines}
	}
	out := make([][]pdfLine, 0, len(cols)+1)
	if len(full) > 0 {
		out = append(out, full)
	}
	for _, c := range cols {
		if len(c) > 0 {
			out = append(out, c)
		}
	}
	return out
}
func groupPDFLines(page int, chars []pdfChar) []pdfLine {
	if len(chars) == 0 {
		return nil
	}
	sort.SliceStable(chars, func(i, j int) bool {
		if chars[i].y != chars[j].y {
			return chars[i].y > chars[j].y
		}
		return chars[i].x < chars[j].x
	})
	lines := make([]pdfLine, 0, len(chars)/20+1)
	for _, ch := range chars {
		n := len(lines)
		if n == 0 || lines[n-1].y-ch.y > pdfLineTolerance {
			lines = append(lines, pdfLine{page: page, y: ch.y})
			n++
		}
		lines[n-1].cells = appendCharToCells(lines[n-1].cells, ch)
	}
	for i := range lines {
		lines[i].cells = normalizeCells(lines[i].cells)
	}
	out := lines[:0]
	for _, ln := range lines {
		if len(ln.cells) > 0 {
			out = append(out, ln)
		}
	}
	return out
}

// appendCharToCells 把字符并入当前行：与上一字符间距超过阈值时新开单元格。
func appendCharToCells(cells []pdfCell, ch pdfChar) []pdfCell {
	if len(cells) == 0 {
		return []pdfCell{{x: ch.x, text: ch.s}}
	}
	last := &cells[len(cells)-1]
	// 该行尚不知道上一字符的结束位置，用「本单元格起点 + 已累计文本估算宽度」不准确；
	// 改为在 normalizeCells 阶段用字符序列重切，这里先按字符 X 与上一个单元格起点做粗分组。
	gap := ch.x - last.x
	threshold := ch.size*pdfCellGapRatio + pdfMinCellGap
	if gap > threshold && len([]rune(last.text)) >= 2 {
		return append(cells, pdfCell{x: ch.x, text: ch.s})
	}
	last.text += ch.s
	return cells
}

// normalizeCells 依据字符边界把粗分组细化为单元格：用相邻字符的 X 差判断词/列间距。
// 由于 appendCharToCells 已按字符 X 与单元格起点粗分，这里主要做空白归一化与去空。
func normalizeCells(cells []pdfCell) []pdfCell {
	out := cells[:0]
	for _, c := range cells {
		c.text = strings.TrimSpace(c.text)
		if c.text == "" {
			continue
		}
		out = append(out, c)
	}
	return out
}

// renderLines 输出一组同页行的阅读顺序文本：普通行按 Y 从上到下拼接；识别出的表格输出 Markdown。
func renderLines(lines []pdfLine) string {
	if len(lines) == 0 {
		return ""
	}
	tables := detectPDFTables(lines)
	var b strings.Builder
	for i := 0; i < len(lines); {
		if tb, ok := tables[i]; ok {
			if b.Len() > 0 {
				b.WriteString("\n\n")
			}
			b.WriteString(renderMarkdownTable(tb))
			i = tb.end
			continue
		}
		ln := lines[i]
		parts := make([]string, 0, len(ln.cells))
		for _, c := range ln.cells {
			parts = append(parts, c.text)
		}
		text := strings.TrimSpace(strings.Join(parts, "  "))
		// 跳过纯页码行（扫描件/数字 PDF 的页脚噪音）。
		if isPageNumberLine(text) {
			i++
			continue
		}
		if text != "" {
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.WriteString(text)
		}
		i++
	}
	return strings.TrimSpace(b.String())
}

func isPageNumberLine(s string) bool {
	if len(s) == 0 || len(s) > 6 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

type pdfTable struct {
	start, end int // [start,end)
	rows       [][]string
}

// detectPDFTables 用「连续多行 + 至少 2 个列锚点对齐」识别表格。
func detectPDFTables(lines []pdfLine) map[int]pdfTable {
	out := map[int]pdfTable{}
	for i := 0; i < len(lines); i++ {
		if len(lines[i].cells) < 2 {
			continue
		}
		anchors := cellAnchors(lines[i])
		if len(anchors) < 2 {
			continue
		}
		j := i + 1
		for j < len(lines) {
			if !tableRowCompatible(lines[j-1], lines[j], anchors) {
				break
			}
			anchors = mergeAnchors(anchors, cellAnchors(lines[j]))
			j++
		}
		if j-i < pdfTableMinRows || len(anchors) < 2 || len(anchors) > pdfTableMaxCols {
			continue
		}
		rows := make([][]string, 0, j-i)
		for k := i; k < j; k++ {
			rows = append(rows, alignRow(lines[k].cells, anchors))
		}
		if !tableLooksReal(rows, len(anchors)) {
			continue
		}
		out[i] = pdfTable{start: i, end: j, rows: rows}
		i = j - 1
	}
	return out
}

// tableLooksReal 用「3 列以上，或 2 列但单元格很短（键值表）」过滤双栏正文的误判。
func tableLooksReal(rows [][]string, cols int) bool {
	if cols >= 3 {
		return true
	}
	total, n := 0, 0
	for _, r := range rows {
		for _, c := range r {
			c = strings.TrimSpace(c)
			if c == "" {
				continue
			}
			total += utf8.RuneCountInString(c)
			n++
		}
	}
	return n > 0 && total/n <= 30
}

func cellAnchors(ln pdfLine) []float64 {
	xs := make([]float64, 0, len(ln.cells))
	for _, c := range ln.cells {
		xs = append(xs, c.x)
	}
	sort.Float64s(xs)
	return mergeAnchors(nil, xs)
}

// mergeAnchors 把相近的 X 合并为列锚点。
func mergeAnchors(dst, xs []float64) []float64 {
	all := append(append([]float64{}, dst...), xs...)
	sort.Float64s(all)
	out := make([]float64, 0, len(all))
	for _, x := range all {
		if len(out) == 0 || x-out[len(out)-1] > pdfColumnTolerance {
			out = append(out, x)
		}
	}
	return out
}

// tableRowCompatible 判断两行是否属于同一张表：行距合理、至少 2 个单元格对齐到锚点。
func tableRowCompatible(prev, cur pdfLine, anchors []float64) bool {
	if len(cur.cells) < 2 || len(cur.cells) > pdfTableMaxCols+2 {
		return false
	}
	gap := prev.y - cur.y
	if gap <= 2 || gap > 80 { // 行距 2..80pt（覆盖正文与 OCR 框常见的较大行距）
		return false
	}
	matched := 0
	for _, c := range cur.cells {
		for _, a := range anchors {
			if absf(c.x-a) <= pdfColumnTolerance {
				matched++
				break
			}
		}
	}
	return matched >= 2
}

func alignRow(cells []pdfCell, anchors []float64) []string {
	row := make([]string, len(anchors))
	for _, c := range cells {
		best, bestDist := -1, pdfColumnTolerance+0.001
		for i, a := range anchors {
			if d := absf(c.x - a); d < bestDist {
				best, bestDist = i, d
			}
		}
		if best < 0 {
			continue
		}
		if row[best] == "" {
			row[best] = c.text
		} else {
			row[best] += " " + c.text
		}
	}
	return row
}

func renderMarkdownTable(tb pdfTable) string {
	if len(tb.rows) == 0 {
		return ""
	}
	cols := 0
	for _, r := range tb.rows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	var b strings.Builder
	writeRow := func(r []string) {
		b.WriteString("|")
		for i := 0; i < cols; i++ {
			v := ""
			if i < len(r) {
				v = escapeTableCell(r[i])
			}
			b.WriteString(" ")
			b.WriteString(v)
			b.WriteString(" |")
		}
		b.WriteString("\n")
	}
	writeRow(tb.rows[0])
	b.WriteString("|")
	for i := 0; i < cols; i++ {
		b.WriteString(" --- |")
	}
	b.WriteString("\n")
	for _, r := range tb.rows[1:] {
		writeRow(r)
	}
	return strings.TrimRight(b.String(), "\n")
}

func escapeTableCell(s string) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "|", "\\|")
	return strings.ReplaceAll(s, "\n", " ")
}

func absf(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
