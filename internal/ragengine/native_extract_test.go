package ragengine

import (
	"fmt"
	"strings"
	"testing"
)

func TestSourceTextKeepsLines(t *testing.T) {
	if got := sourceText(nil); got != "" {
		t.Fatalf("nil -> %q", got)
	}
	got := sourceText([]byte("a\x00b\nc\td"))
	if want := "a b\nc\td"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestExtractHTMLTable(t *testing.T) {
	html := `<html><body>
<table>
<tr><th>名称</th><th>数量</th><th>备注</th></tr>
<tr><td>苹果 &amp; 梨</td><td>3</td><td>&lt;鲜&gt;</td></tr>
<tr><td>"香蕉"</td><td>&nbsp;5</td><td>it&#39;s ok</td></tr>
</table>
</body></html>`
	blocks := extractTables("a.html", "text/html", html)
	if len(blocks) != 1 {
		t.Fatalf("blocks = %d, want 1", len(blocks))
	}
	b := blocks[0]
	if b.Kind != "table" {
		t.Fatalf("kind = %q", b.Kind)
	}
	if b.Rows != 2 || b.Cols != 3 {
		t.Fatalf("rows/cols = %d/%d, want 2/3", b.Rows, b.Cols)
	}
	// 紧凑形式：表头行 + 每行以 " | " 拼接。
	if !strings.Contains(b.Text, "名称 | 数量 | 备注") {
		t.Fatalf("missing compact header: %q", b.Text)
	}
	if !strings.Contains(b.Text, "苹果 & 梨 | 3 | <鲜>") {
		t.Fatalf("missing compact row: %q", b.Text)
	}
	if !strings.Contains(b.Text, `"香蕉" | 5 | it's ok`) {
		t.Fatalf("missing entity-decoded compact row: %q", b.Text)
	}
	// 自然语言形式：列名=值；列名=值。
	if !strings.Contains(b.Text, "名称=苹果 & 梨；数量=3；备注=<鲜>") {
		t.Fatalf("missing NL row: %q", b.Text)
	}
	if !strings.Contains(b.Text, "备注=it's ok") {
		t.Fatalf("missing NL row 2: %q", b.Text)
	}
}

func TestExtractHTMLTableWithoutHeader(t *testing.T) {
	html := `<table><tr><td>姓名</td><td>年龄</td></tr><tr><td>张三</td><td>28</td></tr></table>`
	blocks := extractTables("a.html", "text/html", html)
	if len(blocks) != 1 {
		t.Fatalf("blocks = %d, want 1", len(blocks))
	}
	b := blocks[0]
	// 没有 <th> -> 第一行当表头。
	if b.Rows != 1 || b.Cols != 2 {
		t.Fatalf("rows/cols = %d/%d, want 1/2", b.Rows, b.Cols)
	}
	if !strings.Contains(b.Text, "姓名=张三；年龄=28") {
		t.Fatalf("missing NL row: %q", b.Text)
	}
}

func TestExtractMarkdownTable(t *testing.T) {
	md := "说明文字。\n\n| 产品 | 价格 | 库存 |\n|:--|--:|:--:|\n| A 型 | 10 | 有 |\n| B 型 | 20 | 无 |\n\n后续文字。"
	blocks := extractTables("x.md", "text/markdown", md)
	if len(blocks) != 1 {
		t.Fatalf("blocks = %d, want 1", len(blocks))
	}
	b := blocks[0]
	if b.Rows != 2 || b.Cols != 3 {
		t.Fatalf("rows/cols = %d/%d, want 2/3", b.Rows, b.Cols)
	}
	if !strings.Contains(b.Text, "产品 | 价格 | 库存") {
		t.Fatalf("missing header: %q", b.Text)
	}
	if !strings.Contains(b.Text, "产品=A 型；价格=10；库存=有") {
		t.Fatalf("missing NL row: %q", b.Text)
	}
}

func TestExtractMarkdownTableRequiresSeparator(t *testing.T) {
	// 只有含 "|" 的普通行、没有对齐分隔行 -> 不算表格。
	if got := extractTables("x.md", "text/markdown", "a | b | c\njust text"); got != nil {
		t.Fatalf("pipe without separator should not be a table: %+v", got)
	}
}

func TestExtractCSVTable(t *testing.T) {
	csvText := "id,name,desc\n1,Alice,\"hello, world\"\n2,Bob,plain\n"
	blocks := extractTables("data.csv", "text/csv", csvText)
	if len(blocks) != 1 {
		t.Fatalf("blocks = %d, want 1", len(blocks))
	}
	b := blocks[0]
	if b.Rows != 2 || b.Cols != 3 {
		t.Fatalf("rows/cols = %d/%d, want 2/3", b.Rows, b.Cols)
	}
	if !strings.Contains(b.Text, "id | name | desc") {
		t.Fatalf("missing header: %q", b.Text)
	}
	if !strings.Contains(b.Text, "desc=hello, world") {
		t.Fatalf("quoted field not parsed: %q", b.Text)
	}
}

func TestExtractTSVTable(t *testing.T) {
	tsv := "city\tpop\nShanghai\t2400\nBeijing\t2100\n"
	blocks := extractTables("data.tsv", "text/tab-separated-values", tsv)
	if len(blocks) != 1 {
		t.Fatalf("blocks = %d, want 1", len(blocks))
	}
	b := blocks[0]
	if b.Rows != 2 || b.Cols != 2 {
		t.Fatalf("rows/cols = %d/%d, want 2/2", b.Rows, b.Cols)
	}
	if !strings.Contains(b.Text, "city=Shanghai；pop=2400") {
		t.Fatalf("missing NL row: %q", b.Text)
	}
}

func TestExtractCSVOnlyWhenCSV(t *testing.T) {
	// 文件名 / contentType 都不是 CSV -> 不做 CSV 解析（这里按 Markdown 规则也不成表）。
	got := extractTables("note.txt", "text/plain", "a,b,c\n1,2,3")
	if got != nil {
		t.Fatalf("non-csv should not parse as table: %+v", got)
	}
}

func TestExtractNoTablesReturnsNil(t *testing.T) {
	if got := extractTables("a.txt", "text/plain", "这是一段普通文本，没有表格。\n第二行也没有。"); got != nil {
		t.Fatalf("plain text -> %+v", got)
	}
	if got := extractTables("a.txt", "text/plain", "   \n  "); got != nil {
		t.Fatalf("blank -> %+v", got)
	}
}

func TestExtractTableTextHasBothForms(t *testing.T) {
	md := "| 键 | 值 |\n|---|---|\n| host | 127.0.0.1 |\n"
	blocks := extractTables("x.md", "text/markdown", md)
	if len(blocks) != 1 {
		t.Fatalf("blocks = %d, want 1", len(blocks))
	}
	text := blocks[0].Text
	if !strings.Contains(text, "键 | 值") || !strings.Contains(text, "host | 127.0.0.1") {
		t.Fatalf("missing compact form: %q", text)
	}
	if !strings.Contains(text, "键=host；值=127.0.0.1") {
		t.Fatalf("missing NL form: %q", text)
	}
	// 两种形式之间用 "\n" 分隔。
	if !strings.Contains(text, "\n") {
		t.Fatalf("forms should be separated by newline: %q", text)
	}
}

func TestExtractLargeTableTruncated(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("| 编号 | 内容 |\n|---|:---|\n")
	for i := 0; i < 205; i++ {
		fmt.Fprintf(&sb, "| %d | 值%d |\n", i, i)
	}
	blocks := extractTables("big.md", "text/markdown", sb.String())
	if len(blocks) != 1 {
		t.Fatalf("blocks = %d, want 1", len(blocks))
	}
	b := blocks[0]
	if b.Rows != maxTableRows {
		t.Fatalf("rows = %d, want capped %d", b.Rows, maxTableRows)
	}
	if !strings.HasSuffix(b.Text, tableTruncatedMark) {
		t.Fatalf("missing truncation mark: %q", b.Text[max(0, len(b.Text)-40):])
	}
}

func TestExtractLongCellTruncated(t *testing.T) {
	long := strings.Repeat("x", maxTableCellChars+100)
	md := "| 字段 |\n|---|\n| " + long + " |\n"
	blocks := extractTables("x.md", "text/markdown", md)
	if len(blocks) != 1 {
		t.Fatalf("blocks = %d, want 1", len(blocks))
	}
	b := blocks[0]
	if b.Rows != 1 {
		t.Fatalf("rows = %d, want 1", b.Rows)
	}
	if !strings.HasSuffix(b.Text, tableTruncatedMark) {
		t.Fatalf("missing truncation mark")
	}
	if strings.Contains(b.Text, strings.Repeat("x", maxTableCellChars+1)) {
		t.Fatalf("cell should be truncated to %d chars", maxTableCellChars)
	}
}

func TestExtractMaxTablesCap(t *testing.T) {
	var sb strings.Builder
	for i := 0; i < defaultMaxTables+5; i++ {
		fmt.Fprintf(&sb, "| h%d |\n|---|\n| v%d |\n\n", i, i)
	}
	blocks := extractTables("many.md", "text/markdown", sb.String())
	if len(blocks) != defaultMaxTables {
		t.Fatalf("blocks = %d, want capped %d", len(blocks), defaultMaxTables)
	}
	for _, b := range blocks {
		if b.Kind != "table" {
			t.Fatalf("kind = %q", b.Kind)
		}
	}
}
