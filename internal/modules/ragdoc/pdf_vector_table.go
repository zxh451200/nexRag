package ragdoc

// 矢量线表格（PDF 用 re 画边框/单元格）：用矩形里抽出的细横线/竖线构建网格；
// 缺失的内部竖线/横线视为合并单元格，文本落在合并区域的左上单元格（Markdown 无法表达 colspan）。
// 说明：ledongthuc/pdf 的 Content().Rect 只收集 "re" 矩形；用 m/l 画线的表格仍走文本坐标启发式。

import (
	"fmt"
	"sort"
	"strings"
)

type pdfRect struct {
	x0, y0, x1, y1 float64
}

type pdfVecLine struct {
	horizontal bool
	pos        float64 // y（横线）或 x（竖线）
	start, end float64 // 线的起点/终点
}

type pdfVectorTable struct {
	bbox     pdfRect
	markdown string
}

const (
	pdfVecLineTolerance = 2.5
	pdfVecBoundaryTol   = 3.0
	pdfVecMaxGrid       = 40
)

// buildVectorTable 从字符、矩形与内容流路径线段中识别一张矢量线表格；识别失败返回 nil。
func buildVectorTable(chars []pdfChar, rects []pdfRect, pathLines []pdfVecLine) *pdfVectorTable {
	lines := make([]pdfVecLine, 0, len(rects)+len(pathLines))
	lines = append(lines, pathLines...)
	for _, r := range rects {
		w, h := r.x1-r.x0, r.y1-r.y0
		switch {
		case h <= 2 && w >= 20:
			lines = append(lines, pdfVecLine{horizontal: true, pos: (r.y0 + r.y1) / 2, start: r.x0, end: r.x1})
		case w <= 2 && h >= 10:
			lines = append(lines, pdfVecLine{horizontal: false, pos: (r.x0 + r.x1) / 2, start: r.y0, end: r.y1})
		}
	}
	if len(lines) < 4 {
		return nil
	}
	xs := make([]float64, 0, 8)
	ys := make([]float64, 0, 8)
	for _, l := range lines {
		if l.horizontal {
			ys = append(ys, l.pos)
		} else {
			xs = append(xs, l.pos)
		}
	}
	xs = clusterCoords(xs, pdfVecLineTolerance)
	ys = clusterCoords(ys, pdfVecLineTolerance)
	if len(xs) < 2 || len(ys) < 2 || len(xs) > pdfVecMaxGrid || len(ys) > pdfVecMaxGrid {
		return nil
	}
	bbox := pdfRect{x0: xs[0], y0: ys[0], x1: xs[len(xs)-1], y1: ys[len(ys)-1]}
	if bbox.x1-bbox.x0 < 40 || bbox.y1-bbox.y0 < 20 {
		return nil
	}
	cols, rows := len(xs)-1, len(ys)-1
	if cols*rows < 2 {
		return nil
	}
	uf := newDSU(cols * rows)
	cellID := func(r, c int) int { return r*cols + c }
	// 行索引自下而上：r=0 是 bbox 最底行。
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			if c+1 < cols && !hasVerticalLine(lines, xs[c+1], ys[r], ys[r+1]) {
				uf.union(cellID(r, c), cellID(r, c+1))
			}
			if r+1 < rows && !hasHorizontalLine(lines, ys[r+1], xs[c], xs[c+1]) {
				uf.union(cellID(r, c), cellID(r+1, c))
			}
		}
	}
	// 字符按阅读顺序（上到下、左到右）分配到网格单元格。
	ordered := append([]pdfChar(nil), chars...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].y != ordered[j].y {
			return ordered[i].y > ordered[j].y
		}
		return ordered[i].x < ordered[j].x
	})
	cellText := make([]strings.Builder, cols*rows)
	assigned := false
	for _, ch := range ordered {
		cx, cy := ch.x+ch.w/2, ch.y
		if cx < bbox.x0-1 || cx > bbox.x1+1 || cy < bbox.y0-1 || cy > bbox.y1+1 {
			continue
		}
		c := coordIndex(xs, cx)
		r := coordIndex(ys, cy)
		if c < 0 || c >= cols || r < 0 || r >= rows {
			continue
		}
		cellText[cellID(r, c)].WriteString(ch.s)
		assigned = true
	}
	if !assigned {
		return nil
	}
	// 每个合并区域的代表：最上一行 + 最左一列。
	rep := make(map[int]int, cols*rows)
	for r := rows - 1; r >= 0; r-- {
		for c := 0; c < cols; c++ {
			root := uf.find(cellID(r, c))
			if _, ok := rep[root]; !ok {
				rep[root] = cellID(r, c)
			}
		}
	}
	groupText := func(root int) string {
		var b strings.Builder
		for r := rows - 1; r >= 0; r-- {
			for c := 0; c < cols; c++ {
				if uf.find(cellID(r, c)) != root {
					continue
				}
				t := strings.TrimSpace(cellText[cellID(r, c)].String())
				if t == "" {
					continue
				}
				if b.Len() > 0 {
					b.WriteString(" ")
				}
				b.WriteString(t)
			}
		}
		return strings.TrimSpace(b.String())
	}
	// 首行若整行属于同一合并区域（跨所有列），作为标题行，不当作表头。
	caption := ""
	skipTop := false
	if rows > 1 {
		root0 := uf.find(cellID(rows-1, 0))
		same := true
		for c := 1; c < cols; c++ {
			if uf.find(cellID(rows-1, c)) != root0 {
				same = false
				break
			}
		}
		if same {
			if t := groupText(root0); t != "" {
				caption, skipTop = t, true
			}
		}
	}
	// 组装可视行（上到下）。
	tableRows := make([][]string, 0, rows)
	for tr := 0; tr < rows; tr++ {
		if skipTop && tr == 0 {
			continue
		}
		r := rows - 1 - tr
		row := make([]string, cols)
		for c := 0; c < cols; c++ {
			id := cellID(r, c)
			root := uf.find(id)
			if rep[root] == id {
				row[c] = groupText(root)
			}
		}
		tableRows = append(tableRows, row)
	}
	nonEmpty := false
	for _, r := range tableRows {
		for _, c := range r {
			if strings.TrimSpace(c) != "" {
				nonEmpty = true
			}
		}
	}
	if !nonEmpty {
		return nil
	}
	return &pdfVectorTable{bbox: bbox, markdown: renderRectTable(caption, tableRows)}
}

func clusterCoords(vals []float64, tol float64) []float64 {
	if len(vals) == 0 {
		return nil
	}
	sort.Float64s(vals)
	out := make([]float64, 0, len(vals))
	group := []float64{vals[0]}
	flush := func() {
		sum := 0.0
		for _, v := range group {
			sum += v
		}
		out = append(out, sum/float64(len(group)))
	}
	for _, v := range vals[1:] {
		if v-group[len(group)-1] <= tol {
			group = append(group, v)
			continue
		}
		flush()
		group = []float64{v}
	}
	flush()
	return dedupeCoords(out, tol)
}

func dedupeCoords(vals []float64, tol float64) []float64 {
	if len(vals) < 2 {
		return vals
	}
	out := vals[:1]
	for _, v := range vals[1:] {
		if v-out[len(out)-1] > tol {
			out = append(out, v)
		}
	}
	return out
}

func coordIndex(bounds []float64, v float64) int {
	for i := 0; i+1 < len(bounds); i++ {
		if v >= bounds[i]-pdfVecBoundaryTol && v <= bounds[i+1]+pdfVecBoundaryTol {
			return i
		}
	}
	return -1
}

func hasVerticalLine(lines []pdfVecLine, x, y0, y1 float64) bool {
	for _, l := range lines {
		if l.horizontal {
			continue
		}
		if absf(l.pos-x) <= pdfVecBoundaryTol && l.start <= y0+pdfVecBoundaryTol && l.end >= y1-pdfVecBoundaryTol {
			return true
		}
	}
	return false
}

func hasHorizontalLine(lines []pdfVecLine, y, x0, x1 float64) bool {
	for _, l := range lines {
		if !l.horizontal {
			continue
		}
		if absf(l.pos-y) <= pdfVecBoundaryTol && l.start <= x0+pdfVecBoundaryTol && l.end >= x1-pdfVecBoundaryTol {
			return true
		}
	}
	return false
}

func renderRectTable(caption string, rows [][]string) string {
	var b strings.Builder
	if caption != "" {
		b.WriteString(caption)
		b.WriteString("\n\n")
	}
	if len(rows) == 0 {
		return strings.TrimRight(b.String(), "\n")
	}
	cols := 0
	for _, r := range rows {
		if len(r) > cols {
			cols = len(r)
		}
	}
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
	writeRow(rows[0])
	b.WriteString("|")
	for i := 0; i < cols; i++ {
		b.WriteString(" --- |")
	}
	b.WriteString("\n")
	for _, r := range rows[1:] {
		writeRow(r)
	}
	return strings.TrimRight(b.String(), "\n")
}

type dsu struct{ p []int }

func newDSU(n int) *dsu {
	p := make([]int, n)
	for i := range p {
		p[i] = i
	}
	return &dsu{p: p}
}

func (d *dsu) find(x int) int {
	for d.p[x] != x {
		d.p[x] = d.p[d.p[x]]
		x = d.p[x]
	}
	return x
}

func (d *dsu) union(a, b int) {
	ra, rb := d.find(a), d.find(b)
	if ra != rb {
		d.p[rb] = ra
	}
}

// String 便于测试失败时输出表格结构。
func (t *pdfVectorTable) String() string {
	return fmt.Sprintf("bbox=%v markdown=%q", t.bbox, t.markdown)
}
