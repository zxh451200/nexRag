package ragdoc

// PDF 内容流里的路径线段解析（m/l/re + S/s/f/B 等），用于识别用 m/l 画线的表格。
// 只关心「画出来的直线段」；曲线/文本/图像忽略。CTM（cm/q/Q）会应用到坐标上。

import (
	"bytes"
	"io"
	"math"
	"strconv"

	pdf "github.com/ledongthuc/pdf"
)

type pdfMatrix struct{ a, b, c, d, e, f float64 }

func identityMatrix() pdfMatrix { return pdfMatrix{1, 0, 0, 1, 0, 0} }

func (m pdfMatrix) apply(x, y float64) (float64, float64) {
	return m.a*x + m.c*y + m.e, m.b*x + m.d*y + m.f
}

// compose 返回「先应用 m、再应用 n」的矩阵（行向量约定）。
func compose(m, n pdfMatrix) pdfMatrix {
	return pdfMatrix{
		a: m.a*n.a + m.b*n.c,
		b: m.a*n.b + m.b*n.d,
		c: m.c*n.a + m.d*n.c,
		d: m.c*n.b + m.d*n.d,
		e: m.e*n.a + m.f*n.c + n.e,
		f: m.e*n.b + m.f*n.d + n.f,
	}
}

type pdfSegment struct{ x0, y0, x1, y1 float64 }

type contentTokenKind int

const (
	tokEOF contentTokenKind = iota
	tokNumber
	tokName
	tokOp
	tokOther
)

type contentToken struct {
	kind contentTokenKind
	num  float64
	s    string
}

type contentLexer struct {
	b []byte
	i int
}

func (l *contentLexer) skipSpace() {
	for l.i < len(l.b) {
		c := l.b[l.i]
		if c == '%' {
			for l.i < len(l.b) && l.b[l.i] != '\n' && l.b[l.i] != '\r' {
				l.i++
			}
			continue
		}
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\f' || c == 0 {
			l.i++
			continue
		}
		break
	}
}

func (l *contentLexer) next() contentToken {
	l.skipSpace()
	if l.i >= len(l.b) {
		return contentToken{kind: tokEOF}
	}
	c := l.b[l.i]
	switch {
	case c == '(':
		l.skipString()
		return contentToken{kind: tokOther}
	case c == '<':
		if l.i+1 < len(l.b) && l.b[l.i+1] == '<' {
			l.skipDict()
		} else {
			l.skipHexString()
		}
		return contentToken{kind: tokOther}
	case c == '[':
		l.skipArray()
		return contentToken{kind: tokOther}
	case c == '/':
		l.i++
		start := l.i
		for l.i < len(l.b) && !isDelimiter(l.b[l.i]) {
			l.i++
		}
		return contentToken{kind: tokName, s: string(l.b[start:l.i])}
	case c == '+' || c == '-' || c == '.' || (c >= '0' && c <= '9'):
		start := l.i
		l.i++
		for l.i < len(l.b) {
			d := l.b[l.i]
			if (d >= '0' && d <= '9') || d == '.' || d == '+' || d == '-' || d == 'e' || d == 'E' {
				l.i++
				continue
			}
			break
		}
		f, _ := strconv.ParseFloat(string(l.b[start:l.i]), 64)
		return contentToken{kind: tokNumber, num: f}
	default:
		start := l.i
		for l.i < len(l.b) && !isDelimiter(l.b[l.i]) {
			l.i++
		}
		op := string(l.b[start:l.i])
		if op == "BI" {
			l.skipInlineImage()
			return contentToken{kind: tokOp, s: "BI"}
		}
		if op == "" {
			l.i++
			return contentToken{kind: tokOther}
		}
		return contentToken{kind: tokOp, s: op}
	}
}

func isDelimiter(c byte) bool {
	switch c {
	case ' ', '\t', '\r', '\n', '\f', 0, '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	}
	return false
}

func (l *contentLexer) skipString() {
	depth := 0
	for l.i < len(l.b) {
		c := l.b[l.i]
		l.i++
		if c == '\\' && l.i < len(l.b) {
			l.i++
			continue
		}
		if c == '(' {
			depth++
		} else if c == ')' {
			depth--
			if depth == 0 {
				return
			}
		}
	}
}

func (l *contentLexer) skipHexString() {
	for l.i < len(l.b) {
		c := l.b[l.i]
		l.i++
		if c == '>' {
			return
		}
	}
}

func (l *contentLexer) skipDict() {
	depth := 0
	for l.i < len(l.b) {
		if l.i+1 < len(l.b) && l.b[l.i] == '<' && l.b[l.i+1] == '<' {
			depth++
			l.i += 2
			continue
		}
		if l.i+1 < len(l.b) && l.b[l.i] == '>' && l.b[l.i+1] == '>' {
			depth--
			l.i += 2
			if depth == 0 {
				return
			}
			continue
		}
		if l.b[l.i] == '(' {
			l.skipString()
			continue
		}
		l.i++
	}
}

func (l *contentLexer) skipArray() {
	depth := 0
	for l.i < len(l.b) {
		c := l.b[l.i]
		switch c {
		case '[':
			depth++
			l.i++
		case ']':
			depth--
			l.i++
			if depth == 0 {
				return
			}
		case '(':
			l.skipString()
		default:
			l.i++
		}
	}
}

func (l *contentLexer) skipInlineImage() {
	// BI ... ID <binary> EI：从 ID 后跳到独立 EI。
	for l.i < len(l.b) {
		idx := bytes.Index(l.b[l.i:], []byte("EI"))
		if idx < 0 {
			l.i = len(l.b)
			return
		}
		pos := l.i + idx
		beforeOK := pos == 0 || isDelimiter(l.b[pos-1])
		after := pos + 2
		afterOK := after >= len(l.b) || isDelimiter(l.b[after])
		l.i = after
		if beforeOK && afterOK {
			return
		}
	}
}

// pdfPathLines 解析页面内容流，返回描边/填充路径里的水平/垂直线段（已应用 CTM）。
func pdfPathLines(content []byte) []pdfVecLine {
	if len(content) == 0 {
		return nil
	}
	lex := &contentLexer{b: content}
	ctm := identityMatrix()
	stack := make([]pdfMatrix, 0, 4)
	operands := make([]float64, 0, 8)
	segments := make([]pdfSegment, 0, 16)
	var curX, curY, subX, subY float64
	hasCur := false
	out := make([]pdfVecLine, 0, 32)

	addSeg := func(x0, y0, x1, y1 float64) {
		tx0, ty0 := ctm.apply(x0, y0)
		tx1, ty1 := ctm.apply(x1, y1)
		segments = append(segments, pdfSegment{tx0, ty0, tx1, ty1})
	}
	commit := func(stroke bool) {
		if stroke {
			for _, s := range segments {
				dx, dy := math.Abs(s.x1-s.x0), math.Abs(s.y1-s.y0)
				switch {
				case dy <= 1.5 && dx >= 20:
					out = append(out, pdfVecLine{horizontal: true, pos: (s.y0 + s.y1) / 2, start: math.Min(s.x0, s.x1), end: math.Max(s.x0, s.x1)})
				case dx <= 1.5 && dy >= 20:
					out = append(out, pdfVecLine{horizontal: false, pos: (s.x0 + s.x1) / 2, start: math.Min(s.y0, s.y1), end: math.Max(s.y0, s.y1)})
				}
			}
		}
		segments = segments[:0]
	}

	for {
		tok := lex.next()
		switch tok.kind {
		case tokEOF:
			return out
		case tokNumber:
			operands = append(operands, tok.num)
			continue
		case tokName, tokOther:
			continue
		}
		op := tok.s
		switch op {
		case "cm":
			if len(operands) >= 6 {
				m := pdfMatrix{operands[len(operands)-6], operands[len(operands)-5], operands[len(operands)-4], operands[len(operands)-3], operands[len(operands)-2], operands[len(operands)-1]}
				ctm = compose(m, ctm)
			}
		case "q":
			stack = append(stack, ctm)
		case "Q":
			if n := len(stack); n > 0 {
				ctm = stack[n-1]
				stack = stack[:n-1]
			}
		case "m":
			if len(operands) >= 2 {
				curX, curY = operands[len(operands)-2], operands[len(operands)-1]
				subX, subY = curX, curY
				hasCur = true
			}
		case "l":
			if len(operands) >= 2 && hasCur {
				x, y := operands[len(operands)-2], operands[len(operands)-1]
				addSeg(curX, curY, x, y)
				curX, curY = x, y
			}
		case "re":
			if len(operands) >= 4 {
				x, y := operands[len(operands)-4], operands[len(operands)-3]
				w, h := operands[len(operands)-2], operands[len(operands)-1]
				addSeg(x, y, x+w, y)
				addSeg(x+w, y, x+w, y+h)
				addSeg(x+w, y+h, x, y+h)
				addSeg(x, y+h, x, y)
				curX, curY, subX, subY, hasCur = x, y, x, y, true
			}
		case "S", "s", "f", "F", "f*", "B", "B*", "b", "b*":
			if (op == "s" || op == "b" || op == "b*") && hasCur {
				addSeg(curX, curY, subX, subY)
			}
			commit(true)
			hasCur = false
		case "n", "W", "W*":
			commit(false)
			hasCur = false
		}
		operands = operands[:0]
	}
}

// readPageContent 读取页面内容流（支持单流/数组；Flate/ASCII85 由库解压）。
func readPageContent(page pdf.Page) (out []byte) {
	defer func() { _ = recover() }()
	c := page.V.Key("Contents")
	switch c.Kind() {
	case pdf.Stream:
		rc := c.Reader()
		defer rc.Close()
		b, _ := io.ReadAll(io.LimitReader(rc, 32<<20))
		return b
	case pdf.Array:
		var buf bytes.Buffer
		for i := 0; i < c.Len(); i++ {
			rc := c.Index(i).Reader()
			b, _ := io.ReadAll(io.LimitReader(rc, 16<<20))
			_ = rc.Close()
			buf.Write(b)
			buf.WriteByte('\n')
		}
		return buf.Bytes()
	}
	return nil
}
