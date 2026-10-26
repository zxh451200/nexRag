package ragdoc

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func testZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func TestOfficeKindDetection(t *testing.T) {
	cases := []struct {
		name, mime, want string
	}{
		{"a.docx", "", "docx"},
		{"a.DOCX", "", "docx"},
		{"a.xlsm", "", "xlsx"},
		{"a.pptx", "", "pptx"},
		{"", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "xlsx"},
		{"", "application/octet-stream", ""},
	}
	for _, c := range cases {
		if got := officeKind(c.name, c.mime); got != c.want {
			t.Fatalf("officeKind(%q,%q)=%q want %q", c.name, c.mime, got, c.want)
		}
	}
	if !isLegacyOfficeDoc("old.doc", "") || isOfficeDoc("old.doc", "") {
		t.Fatalf("legacy .doc classification wrong")
	}
	if canonicalOfficeMime("docx") == "" {
		t.Fatalf("canonical docx mime empty")
	}
}

func TestDocxTextParsesParagraphsHeadingsTables(t *testing.T) {
	doc := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
<w:body>
<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>报销制度</w:t></w:r></w:p>
<w:p><w:r><w:t>员工</w:t></w:r><w:r><w:t>提交发票。</w:t></w:r></w:p>
<w:p><w:r><w:t>保留</w:t></w:r><w:del><w:r><w:t>已删除</w:t></w:r></w:del><w:r><w:t>正文</w:t></w:r></w:p>
<w:tbl>
<w:tr><w:tc><w:p><w:r><w:t>项目</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>金额</w:t></w:r></w:p></w:tc></w:tr>
<w:tr><w:tc><w:p><w:r><w:t>差旅</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>100</w:t></w:r></w:p></w:tc></w:tr>
</w:tbl>
</w:body></w:document>`
	data := testZip(t, map[string]string{"word/document.xml": doc, "[Content_Types].xml": `<Types/>`})
	text, err := extractOfficeText(data, "制度.docx", "")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	for _, want := range []string{"# 报销制度", "员工提交发票。", "保留正文", "| 项目 | 金额 |", "| 差旅 | 100 |"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "已删除") {
		t.Fatalf("deleted text should be skipped:\n%s", text)
	}
}

func TestXlsxTextParsesSharedInlineNumbersAndDates(t *testing.T) {
	workbook := `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
<sheets><sheet name="报销" sheetId="1" r:id="rId1"/><sheet name="人员" sheetId="2" r:id="rId2"/></sheets></workbook>`
	rels := `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Target="/xl/worksheets/sheet2.xml"/></Relationships>`
	shared := `<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
<si><t>姓名</t></si><si><t>金额</t></si><si><t>日期</t></si><si><t>张三</t></si></sst>`
	styles := `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
<cellXfs count="2"><xf numFmtId="0"/><xf numFmtId="14"/></cellXfs></styleSheet>`
	sheet1 := `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>
<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="C1" t="s"><v>2</v></c></row>
<row r="2"><c r="A2" t="s"><v>3</v></c><c r="B2"><v>123.5</v></c><c r="C2" s="1"><v>45292</v></c></row>
</sheetData></worksheet>`
	sheet2 := `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>
<row r="1"><c r="A1" t="inlineStr"><is><t>内联文本</t></is></c><c r="C1"><v>7</v></c></row>
</sheetData></worksheet>`
	data := testZip(t, map[string]string{
		"xl/workbook.xml":            workbook,
		"xl/_rels/workbook.xml.rels": rels,
		"xl/sharedStrings.xml":       shared,
		"xl/styles.xml":              styles,
		"xl/worksheets/sheet1.xml":   sheet1,
		"xl/worksheets/sheet2.xml":   sheet2,
	})
	text, err := extractOfficeText(data, "报销.xlsx", "")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	for _, want := range []string{"## 报销", "| 姓名 | 金额 | 日期 |", "| 张三 | 123.5 | 2024-01-01 |", "## 人员", "内联文本"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "45292") {
		t.Fatalf("date serial should be formatted:\n%s", text)
	}
}

func TestPptxTextOrdersSlidesAndTables(t *testing.T) {
	slide := func(title, body string) string {
		return `<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><p:cSld><p:spTree>
<p:sp><p:txBody><a:p><a:r><a:t>` + title + `</a:t></a:r></a:p><a:p><a:r><a:t>` + body + `</a:t></a:r></a:p></p:txBody></p:sp>
</p:spTree></p:cSld></p:sld>`
	}
	table := `<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><p:cSld><p:spTree>
<a:tbl><a:tr><a:tc><a:txBody><a:p><a:r><a:t>列1</a:t></a:r></a:p></a:txBody></a:tc><a:tc><a:txBody><a:p><a:r><a:t>列2</a:t></a:r></a:p></a:txBody></a:tc></a:tr>
<a:tr><a:tc><a:txBody><a:p><a:r><a:t>甲</a:t></a:r></a:p></a:txBody></a:tc><a:tc><a:txBody><a:p><a:r><a:t>乙</a:t></a:r></a:p></a:txBody></a:tc></a:tr></a:tbl>
</p:spTree></p:cSld></p:sld>`
	data := testZip(t, map[string]string{
		"ppt/slides/slide2.xml":  slide("第三页标题", "第三页正文"),
		"ppt/slides/slide10.xml": slide("第十页", "最后"),
		"ppt/slides/slide1.xml":  table,
	})
	text, err := extractOfficeText(data, "演示.pptx", "")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	i1 := strings.Index(text, "## Slide 1")
	i2 := strings.Index(text, "## Slide 2")
	i10 := strings.Index(text, "## Slide 10")
	if i1 < 0 || i2 < 0 || i10 < 0 || !(i1 < i2 && i2 < i10) {
		t.Fatalf("slides not in numeric order:\n%s", text)
	}
	for _, want := range []string{"| 列1 | 列2 |", "| 甲 | 乙 |", "第三页标题", "第十页"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
}

func TestOfficeErrors(t *testing.T) {
	if _, err := extractOfficeText([]byte("not a zip"), "a.docx", ""); err == nil {
		t.Fatalf("invalid zip should fail")
	}
	ole := append([]byte{0xD0, 0xCF, 0x11, 0xE0}, make([]byte, 32)...)
	if _, err := extractOfficeText(ole, "a.docx", ""); err == nil || !strings.Contains(err.Error(), "OLE") {
		t.Fatalf("OLE should fail with explicit error, got %v", err)
	}
	data := testZip(t, map[string]string{"word/document.xml": `<w:document xmlns:w="x"><w:body></w:body></w:document>`})
	if _, err := extractOfficeText(data, "empty.docx", ""); err == nil {
		t.Fatalf("empty document should fail")
	}
	if _, err := extractOfficeText(testZip(t, map[string]string{}), "a.xlsx", ""); err == nil {
		t.Fatalf("missing workbook should fail")
	}
}
