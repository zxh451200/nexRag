package ragengine

import (
	"encoding/csv"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// native_extract.go：native 引擎的「表格」结构化抽取（M7 多模态的表格部分）。
//
// 目标：从文档文本里识别表格，产出一段既保留原始结构、又便于向量 / 关键词命中的检索文本，
// 让表格内容也能被检索命中。纯本地、零外部依赖（仅标准库）。
//
// 支持三类来源：
//   a) HTML 表格：正则匹配 <table>/<tr>/<td>|<th>，去标签并做 HTML 实体最小还原；
//   b) Markdown 管道表：连续含 "|" 的行，且第二行是 |---|:--:| 之类的对齐分隔行；
//   c) CSV / TSV：按 contentType 或文件扩展名判定，用 encoding/csv 解析（分隔符按扩展名选 , 或 \t）。
//
// 说明（如实）：本文件只做「表格」抽取。图片 OCR / 图表理解需要外部视觉模型，本轮不实现，
// 故 Capabilities 里的 Multimodal 仅代表「表格」已支持，图片理解仍请切 ragflow 等外部引擎。

// TableBlock 是从文本中抽取出的一个表格块。Kind 固定为 "table"。
type TableBlock struct {
	Kind  string // 固定 "table"
	Title string // 表格标题 / 说明（来源无标题时为空）
	Rows  int    // 数据行数（不含表头）
	Cols  int    // 列数
	Text  string // 检索文本：紧凑表格形式 + 「列名=值」自然语言形式，二者以 \n 分隔
}

const (
	// tableKind 是 TableBlock.Kind 的固定取值。
	tableKind = "table"
	// tableChunkPrefix 是表格块在 native 分块内容前的前缀标记（块结构无 metadata 字段时的约定）。
	tableChunkPrefix = "[表格] "
	// defaultMaxTables 单次抽取保留的最大表数，避免一份文档里的碎表过多。
	defaultMaxTables = 20
	// maxTableRows 单表最多保留的数据行数，超出即截断。
	maxTableRows = 200
	// maxTableCellChars 单元格内容的最大字符数，超出即截断。
	maxTableCellChars = 500
	// tableTruncatedMark 截断标记，追加在 Text 末尾。
	tableTruncatedMark = "...(已截断)"
)

var (
	htmlTableRe = regexp.MustCompile(`(?is)<table\b[^>]*>(.*?)</table>`)
	htmlRowRe   = regexp.MustCompile(`(?is)<tr\b[^>]*>(.*?)</tr>`)
	htmlCellRe  = regexp.MustCompile(`(?is)<t([hd])\b[^>]*>(.*?)</t[hd]>`)
	htmlTagRe   = regexp.MustCompile(`(?s)<[^>]*>`)
	htmlBrRe    = regexp.MustCompile(`(?is)<br\s*/?>`)
)

// sourceText 把原始字节解码成可解析文本：保留换行 / 制表（表格解析依赖行结构），
// 去除 NUL 与不可打印控制字符，非法 UTF-8 以空格替换。与 toText 不同，本函数不折叠行。
func sourceText(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(len(data))
	for _, r := range strings.ToValidUTF8(string(data), " ") {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			b.WriteRune(r)
		case r < 0x20:
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// extractTables 从文本里识别并抽取表格：HTML 表格、Markdown 管道表、CSV / TSV。
// 无表格时返回 nil（调用方据此保持与旧行为完全一致）。
func extractTables(filename, contentType, text string) []TableBlock {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	var out []TableBlock
	out = append(out, extractHTMLTables(text)...)
	out = append(out, extractMarkdownTables(text)...)
	out = append(out, extractCSVTables(filename, contentType, text)...)
	if len(out) > defaultMaxTables {
		out = out[:defaultMaxTables]
	}
	return out
}

// extractHTMLTables 抽取 <table> 表格：第一个含 <th> 的行为表头，没有则取第一行。
func extractHTMLTables(text string) []TableBlock {
	var out []TableBlock
	for _, tm := range htmlTableRe.FindAllStringSubmatch(text, -1) {
		rowMatches := htmlRowRe.FindAllStringSubmatch(tm[1], -1)
		var rows [][]string
		var rowHasTh []bool
		for _, rm := range rowMatches {
			cellMatches := htmlCellRe.FindAllStringSubmatch(rm[1], -1)
			row := make([]string, 0, len(cellMatches))
			hasTh := false
			for _, cm := range cellMatches {
				if strings.EqualFold(cm[1], "h") {
					hasTh = true
				}
				row = append(row, cleanHTMLCell(cm[2]))
			}
			if !hasAnyCell(row) {
				continue
			}
			rows = append(rows, row)
			rowHasTh = append(rowHasTh, hasTh)
		}
		if len(rows) == 0 {
			continue
		}
		headerIdx := 0
		for i, hasTh := range rowHasTh {
			if hasTh {
				headerIdx = i
				break
			}
		}
		header := rows[headerIdx]
		dataRows := make([][]string, 0, len(rows)-1)
		for i, r := range rows {
			if i == headerIdx {
				continue
			}
			dataRows = append(dataRows, r)
		}
		out = append(out, buildTableBlock("", header, dataRows))
	}
	return out
}

// cleanHTMLCell 去标签、还原 HTML 实体并归一空白。
func cleanHTMLCell(s string) string {
	s = htmlBrRe.ReplaceAllString(s, " ")
	s = htmlTagRe.ReplaceAllString(s, "")
	s = decodeHTMLEntities(s)
	return strings.Join(strings.Fields(s), " ")
}

// decodeHTMLEntities 做 HTML 实体最小还原（&amp; 放最后，避免二次解码）。
func decodeHTMLEntities(s string) string {
	return strings.NewReplacer(
		"&quot;", "\"",
		"&#39;", "'",
		"&apos;", "'",
		"&lt;", "<",
		"&gt;", ">",
		"&nbsp;", " ",
		"&amp;", "&",
	).Replace(s)
}

// extractMarkdownTables 抽取 Markdown 管道表：连续含 "|" 的行，第二行是分隔行。
func extractMarkdownTables(text string) []TableBlock {
	lines := strings.Split(text, "\n")
	var out []TableBlock
	for i := 0; i+1 < len(lines); i++ {
		if !strings.Contains(lines[i], "|") || isMarkdownSeparator(lines[i]) {
			continue
		}
		if !isMarkdownSeparator(lines[i+1]) {
			continue
		}
		header := splitPipeRow(lines[i])
		if !hasAnyCell(header) {
			continue
		}
		dataRows := make([][]string, 0, 8)
		j := i + 2
		for ; j < len(lines); j++ {
			ln := lines[j]
			if strings.TrimSpace(ln) == "" || !strings.Contains(ln, "|") {
				break
			}
			if isMarkdownSeparator(ln) {
				continue
			}
			row := splitPipeRow(ln)
			if !hasAnyCell(row) {
				continue
			}
			dataRows = append(dataRows, row)
		}
		out = append(out, buildTableBlock("", header, dataRows))
		i = j - 1
	}
	return out
}

// isMarkdownSeparator 判断一行是否是 Markdown 表分隔行（如 |---|:--:|---:|）。
func isMarkdownSeparator(line string) bool {
	s := strings.TrimSpace(line)
	if !strings.Contains(s, "|") || !strings.Contains(s, "-") {
		return false
	}
	s = strings.Trim(s, "|")
	any := false
	for _, cell := range strings.Split(s, "|") {
		cell = strings.TrimSpace(cell)
		if cell == "" {
			continue
		}
		dashes := strings.Trim(cell, ":")
		if dashes == "" || strings.Trim(dashes, "-") != "" {
			return false
		}
		any = true
	}
	return any
}

// splitPipeRow 按 "|" 切分一行并去掉首尾的 "|" 与空白。
func splitPipeRow(line string) []string {
	s := strings.TrimSpace(line)
	s = strings.Trim(s, "|")
	parts := strings.Split(s, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

// extractCSVTables 抽取 CSV / TSV：按 contentType 或扩展名判定，分隔符按扩展名选 , 或 \t。
func extractCSVTables(filename, contentType, text string) []TableBlock {
	ext := strings.ToLower(filepath.Ext(filename))
	ct := strings.ToLower(contentType)
	isCSV := strings.Contains(ct, "csv") || ext == ".csv" || ext == ".tsv"
	if !isCSV {
		return nil
	}
	comma := ','
	if ext == ".tsv" || strings.Contains(ct, "tsv") || strings.Contains(ct, "tab-separated") {
		comma = '\t'
	}
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = comma
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	r.TrimLeadingSpace = true
	records, err := r.ReadAll()
	if len(records) == 0 || (err != nil && len(records) < 2) {
		return nil
	}
	header := records[0]
	if !hasAnyCell(header) {
		return nil
	}
	return []TableBlock{buildTableBlock("", header, records[1:])}
}

// buildTableBlock 组装一个 TableBlock：限制规模、生成紧凑 + 自然语言两种检索文本。
func buildTableBlock(title string, header []string, dataRows [][]string) TableBlock {
	truncated := false
	if len(dataRows) > maxTableRows {
		dataRows = dataRows[:maxTableRows]
		truncated = true
	}
	cleanHeader := make([]string, len(header))
	for i, h := range header {
		cleanHeader[i] = truncateCell(h, &truncated)
	}
	rows := make([][]string, 0, len(dataRows))
	for _, r := range dataRows {
		cr := make([]string, len(r))
		for i, cell := range r {
			cr[i] = truncateCell(cell, &truncated)
		}
		if !hasAnyCell(cr) {
			continue
		}
		rows = append(rows, cr)
	}
	cols := len(cleanHeader)
	for _, r := range rows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	lines := make([]string, 0, len(rows)*2+1)
	lines = append(lines, strings.Join(cleanHeader, " | "))
	for _, r := range rows {
		lines = append(lines, strings.Join(r, " | "))
	}
	for _, r := range rows {
		lines = append(lines, nlRow(cleanHeader, r))
	}
	text := strings.Join(lines, "\n")
	if truncated {
		text += "\n" + tableTruncatedMark
	}
	return TableBlock{Kind: tableKind, Title: title, Rows: len(rows), Cols: cols, Text: text}
}

// nlRow 把一行渲染成「列名=值；列名=值」的自然语言形式（列名缺失时用「列N」占位）。
func nlRow(header, row []string) string {
	parts := make([]string, 0, len(row))
	for i, v := range row {
		name := ""
		if i < len(header) {
			name = strings.TrimSpace(header[i])
		}
		if name == "" {
			name = fmt.Sprintf("列%d", i+1)
		}
		parts = append(parts, name+"="+v)
	}
	return strings.Join(parts, "；")
}

// truncateCell 截断过长的单元格（按字符计数），命中截断时置位 truncated。
func truncateCell(s string, truncated *bool) string {
	r := []rune(s)
	if len(r) <= maxTableCellChars {
		return s
	}
	*truncated = true
	return string(r[:maxTableCellChars])
}

// hasAnyCell 判断一行里是否至少有一个非空单元格。
func hasAnyCell(row []string) bool {
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return true
		}
	}
	return false
}
