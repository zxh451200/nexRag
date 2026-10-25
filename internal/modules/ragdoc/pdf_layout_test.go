package ragdoc

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// buildLayoutPDF 构造一个最小可解析的数字版 PDF（Helvetica + 绝对定位文本）。
func buildLayoutPDF(content string) []byte {
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, 0, len(objects))
	for i, obj := range objects {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, obj)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return b.Bytes()
}

func TestPDFLayoutTable(t *testing.T) {
	content := strings.Join([]string{
		"BT /F1 12 Tf",
		"1 0 0 1 72 720 Tm (Name) Tj",
		"1 0 0 1 200 720 Tm (Age) Tj",
		"1 0 0 1 260 720 Tm (City) Tj",
		"1 0 0 1 72 700 Tm (Alice) Tj",
		"1 0 0 1 200 700 Tm (30) Tj",
		"1 0 0 1 260 700 Tm (Beijing) Tj",
		"1 0 0 1 72 680 Tm (Bob) Tj",
		"1 0 0 1 200 680 Tm (25) Tj",
		"1 0 0 1 260 680 Tm (Shanghai) Tj",
		"1 0 0 1 72 660 Tm (Carol) Tj",
		"1 0 0 1 200 660 Tm (40) Tj",
		"1 0 0 1 260 660 Tm (Shenzhen) Tj",
		"1 0 0 1 72 620 Tm (Policy text after the table.) Tj",
		"1 0 0 1 300 30 Tm (1) Tj",
		"ET",
	}, "\n")
	pdfData := buildLayoutPDF(content)
	if !pdfHasTextLayer(pdfData) {
		t.Fatal("生成的 PDF 应包含文本层")
	}
	text, err := pdfLayoutText(pdfData)
	if err != nil {
		t.Fatalf("pdfLayoutText: %v", err)
	}
	for _, want := range []string{
		"| Name | Age | City |",
		"| --- | --- | --- |",
		"| Alice | 30 | Beijing |",
		"| Bob | 25 | Shanghai |",
		"| Carol | 40 | Shenzhen |",
		"Policy text after the table.",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("版面文本缺少 %q\n---\n%s", want, text)
		}
	}
	if strings.HasSuffix(strings.TrimSpace(text), "1") {
		t.Fatalf("纯页码行应被过滤: %q", text)
	}
	if strings.Index(text, "Name") > strings.Index(text, "Policy") {
		t.Fatalf("阅读顺序错误（表格应在段落之前）:\n%s", text)
	}
}

func TestPDFVectorTableMLPath(t *testing.T) {
	content := strings.Join([]string{
		// 用 m/l 画线（不是 re 矩形）：同上的 3 列网格，表头行缺少内部竖线
		"72 700 m 372 700 l S",
		"72 600 m 372 600 l S",
		"72 650 m 372 650 l S",
		"72 680 m 372 680 l S",
		"72 600 m 72 700 l S",
		"372 600 m 372 700 l S",
		"172 600 m 172 680 l S",
		"272 600 m 272 680 l S",
		"BT /F1 12 Tf",
		"1 0 0 1 150 690 Tm (Merged Header M/L) Tj",
		"1 0 0 1 90 660 Tm (A) Tj",
		"1 0 0 1 190 660 Tm (B) Tj",
		"1 0 0 1 290 660 Tm (C) Tj",
		"1 0 0 1 90 620 Tm (1) Tj",
		"1 0 0 1 190 620 Tm (2) Tj",
		"1 0 0 1 290 620 Tm (3) Tj",
		"ET",
	}, "\n")
	text, err := pdfLayoutText(buildLayoutPDF(content))
	if err != nil {
		t.Fatalf("pdfLayoutText: %v", err)
	}
	for _, want := range []string{"Merged Header M/L", "| A | B | C |", "| 1 | 2 | 3 |"} {
		if !strings.Contains(text, want) {
			t.Fatalf("m/l 矢量线表格缺少 %q\n---\n%s", want, text)
		}
	}
}

func TestPDFVectorTableMergedHeader(t *testing.T) {
	content := strings.Join([]string{
		// 网格：x=72/172/272/372，y=600/650/680/700；表头行（680-700）缺少内部竖线 -> 合并
		"72 700 300 1 re",
		"72 600 300 1 re",
		"72 650 300 1 re",
		"72 680 300 1 re",
		"72 600 1 100 re",
		"372 600 1 100 re",
		"172 600 1 80 re",
		"272 600 1 80 re",
		"BT /F1 12 Tf",
		"1 0 0 1 150 690 Tm (Merged Header) Tj",
		"1 0 0 1 90 660 Tm (A) Tj",
		"1 0 0 1 190 660 Tm (B) Tj",
		"1 0 0 1 290 660 Tm (C) Tj",
		"1 0 0 1 90 620 Tm (1) Tj",
		"1 0 0 1 190 620 Tm (2) Tj",
		"1 0 0 1 290 620 Tm (3) Tj",
		"ET",
	}, "\n")
	text, err := pdfLayoutText(buildLayoutPDF(content))
	if err != nil {
		t.Fatalf("pdfLayoutText: %v", err)
	}
	for _, want := range []string{
		"Merged Header",
		"| A | B | C |",
		"| --- | --- | --- |",
		"| 1 | 2 | 3 |",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("矢量线表格缺少 %q\n---\n%s", want, text)
		}
	}
	if strings.Index(text, "Merged Header") > strings.Index(text, "| A | B | C |") {
		t.Fatalf("合并标题应在表头之前:\n%s", text)
	}
}

func TestPDFLayoutTwoColumns(t *testing.T) {
	lines := []string{
		"BT /F1 12 Tf",
		"1 0 0 1 72 780 Tm (Two Column Report Title) Tj",
	}
	for i := 0; i < 10; i++ {
		y := 740 - i*20
		lines = append(lines,
			fmt.Sprintf("1 0 0 1 72 %d Tm (Left body text line %d goes here.) Tj", y, i+1),
			fmt.Sprintf("1 0 0 1 330 %d Tm (Right body text line %d goes here.) Tj", y, i+1),
		)
	}
	lines = append(lines, "ET")
	text, err := pdfLayoutText(buildLayoutPDF(strings.Join(lines, "\n")))
	if err != nil {
		t.Fatalf("pdfLayoutText: %v", err)
	}
	leftFirst := strings.Index(text, "Left body text line 1")
	leftLast := strings.Index(text, "Left body text line 10")
	rightFirst := strings.Index(text, "Right body text line 1")
	if leftFirst < 0 || leftLast < 0 || rightFirst < 0 {
		t.Fatalf("双栏文本缺失:\n%s", text)
	}
	if leftLast > rightFirst {
		t.Fatalf("阅读顺序错误：应先读完左栏再读右栏\n---\n%s", text)
	}
	if strings.Index(text, "Two Column Report Title") > leftFirst {
		t.Fatalf("标题应在正文之前:\n%s", text)
	}
}

func TestPDFLayoutParagraph(t *testing.T) {
	content := strings.Join([]string{
		"BT /F1 12 Tf",
		"1 0 0 1 72 720 Tm (First paragraph line.) Tj",
		"1 0 0 1 72 700 Tm (Second paragraph line.) Tj",
		"ET",
	}, "\n")
	text, err := pdfLayoutText(buildLayoutPDF(content))
	if err != nil {
		t.Fatalf("pdfLayoutText: %v", err)
	}
	if strings.Contains(text, "|") {
		t.Fatalf("普通段落不应被识别为表格:\n%s", text)
	}
	if !strings.Contains(text, "First paragraph line.") || !strings.Contains(text, "Second paragraph line.") {
		t.Fatalf("段落文本缺失:\n%s", text)
	}
	if strings.Index(text, "First") > strings.Index(text, "Second") {
		t.Fatalf("阅读顺序错误:\n%s", text)
	}
}
