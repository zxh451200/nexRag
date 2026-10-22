package ragops

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"

	"nextrag--git/pkg/excel"
)

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func TestParseQuestionFileCSV(t *testing.T) {
	// 带表头 + 空行 + 第二列噪声：只取每行第一列，跳过表头与空行。
	csv := "\ufeff问题,备注\n报销流程是什么？,a\n\n年假怎么申请？,b\n"
	got, err := parseQuestionFile("questions.csv", b64(csv), "", "")
	if err != nil {
		t.Fatalf("csv: %v", err)
	}
	if len(got) != 2 || got[0] != "报销流程是什么？" || got[1] != "年假怎么申请？" {
		t.Fatalf("csv 解析结果不符: %#v", got)
	}
}

func TestParseQuestionFileDataURL(t *testing.T) {
	// 容忍前端 FileReader.readAsDataURL 的 data URL 前缀。
	durl := "data:text/csv;base64," + b64("A\nB\n")
	got, err := parseQuestionFile("q.csv", durl, "", "")
	if err != nil {
		t.Fatalf("dataurl: %v", err)
	}
	if len(got) != 2 || got[0] != "A" || got[1] != "B" {
		t.Fatalf("dataurl 解析结果不符: %#v", got)
	}
}

func TestParseQuestionFileXLSX(t *testing.T) {
	var buf bytes.Buffer
	x := excel.NewWriter(&buf)
	s, err := x.NewSheet("问题", excel.SheetOptions{Header: []string{"question"}})
	if err != nil {
		t.Fatalf("new sheet: %v", err)
	}
	for _, q := range []string{"退货政策是什么？", "发票怎么开？"} {
		if err := s.WriteRow(q); err != nil {
			t.Fatalf("write row: %v", err)
		}
	}
	if err := x.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	got, err := parseQuestionFile("questions.xlsx", base64.StdEncoding.EncodeToString(buf.Bytes()), "", "")
	if err != nil {
		t.Fatalf("xlsx: %v", err)
	}
	if len(got) != 2 || got[0] != "退货政策是什么？" || got[1] != "发票怎么开？" {
		t.Fatalf("xlsx 解析结果不符: %#v", got)
	}
}

func TestParseQuestionFileBad(t *testing.T) {
	cases := []struct {
		name    string
		file    string
		content string
	}{
		{"非法 base64", "q.csv", "!!!not-base64!!!"},
		{"空文件", "q.csv", b64("")},
		{"只有表头", "q.csv", b64("问题\n")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseQuestionFile(tc.file, tc.content, "", ""); err == nil {
				t.Fatalf("期望报错，实际通过")
			}
		})
	}
}

func TestParseQuestionFileLimits(t *testing.T) {
	// 超过 2MB 应被拒。
	big := strings.Repeat("a", maxImportBytes+1)
	if _, err := parseQuestionFile("q.txt", base64.StdEncoding.EncodeToString([]byte(big)), "", ""); err == nil {
		t.Fatalf("超限文件应被拒")
	}
	// 超过 500 条应截断到 500。
	lines := make([]string, maxImportQuestions+50)
	for i := range lines {
		lines[i] = "q" + strings.Repeat("x", 1)
	}
	got, err := parseQuestionFile("q.txt", b64(strings.Join(lines, "\n")), "", "")
	if err != nil {
		t.Fatalf("截断用例: %v", err)
	}
	if len(got) != maxImportQuestions {
		t.Fatalf("应截断到 %d，实际 %d", maxImportQuestions, len(got))
	}
}

func TestParseQuestionFileColumnByHeader(t *testing.T) {
	// 问题在第二列、带表头：自动按表头（question/q/问题）识别列。
	csv := "备注,问题\n噪声,报销流程是什么？\n噪声,年假怎么申请？\n"
	got, err := parseQuestionFile("two-col.csv", b64(csv), "", "")
	if err != nil {
		t.Fatalf("header col: %v", err)
	}
	if len(got) != 2 || got[0] != "报销流程是什么？" || got[1] != "年假怎么申请？" {
		t.Fatalf("按表头识别列失败: %#v", got)
	}
	// 显式指定列名（等于自动结果）。
	got2, err := parseQuestionFile("two-col.csv", b64(csv), "", "问题")
	if err != nil || len(got2) != 2 || got2[1] != "年假怎么申请？" {
		t.Fatalf("按列名指定失败: %#v err=%v", got2, err)
	}
	// 指定不存在列 -> 明确报错。
	if _, err := parseQuestionFile("two-col.csv", b64(csv), "", "不存在列"); err == nil {
		t.Fatal("指定不存在列应报错")
	}
	// 指定列号 2：不跳过表头（序号指定按原始行）。
	got3, err := parseQuestionFile("two-col.csv", b64(csv), "", "2")
	if err != nil || len(got3) != 3 || got3[0] != "问题" {
		t.Fatalf("按列号指定失败: %#v err=%v", got3, err)
	}
}

func TestParseQuestionFileXLSXSheet(t *testing.T) {
	var buf bytes.Buffer
	x := excel.NewWriter(&buf)
	s1, err := x.NewSheet("第一", excel.SheetOptions{Header: []string{"问题"}})
	if err != nil {
		t.Fatalf("sheet1: %v", err)
	}
	_ = s1.WriteRow("表一问题")
	s2, err := x.NewSheet("第二", excel.SheetOptions{Header: []string{"问题"}})
	if err != nil {
		t.Fatalf("sheet2: %v", err)
	}
	_ = s2.WriteRow("表二问题")
	if err := x.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	b := base64.StdEncoding.EncodeToString(buf.Bytes())
	got, err := parseQuestionFile("q.xlsx", b, "第二", "")
	if err != nil || len(got) != 1 || got[0] != "表二问题" {
		t.Fatalf("按名称选 sheet 失败: %#v err=%v", got, err)
	}
	got1, err := parseQuestionFile("q.xlsx", b, "1", "")
	if err != nil || len(got1) != 1 || got1[0] != "表一问题" {
		t.Fatalf("按序号选 sheet 失败: %#v err=%v", got1, err)
	}
}
