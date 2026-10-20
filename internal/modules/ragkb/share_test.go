package ragkb

import (
	"testing"

	"nextrag--git/pkg/idgen"
)

func TestShareTableName(t *testing.T) {
	if got := (KBShare{}).TableName(); got != "biz_rag_kb_share" {
		t.Fatalf("表名不符: %s", got)
	}
}

// 权限归一化：空值默认只读，read 合法，白名单外拒绝。
func TestNormalizePermission(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"", PermissionRead, false},
		{"  ", PermissionRead, false},
		{"read", PermissionRead, false},
		{" read ", PermissionRead, false},
		{"write", "", true},
		{"admin", "", true},
	}
	for _, c := range cases {
		got, err := normalizePermission(c.in)
		if c.wantErr {
			if err == nil {
				t.Fatalf("输入 %q 应报错", c.in)
			}
			continue
		}
		if err != nil {
			t.Fatalf("输入 %q 不应报错: %v", c.in, err)
		}
		if got != c.want {
			t.Fatalf("输入 %q 期望 %q 实得 %q", c.in, c.want, got)
		}
	}
}

// 目标租户校验：0 拒绝，等于提供方自身拒绝，其它通过。
func TestValidateShareTarget(t *testing.T) {
	if err := validateShareTarget(1, 0); err == nil {
		t.Fatalf("目标租户为 0 应拒绝")
	}
	if err := validateShareTarget(7, 7); err == nil {
		t.Fatalf("目标租户等于自身应拒绝")
	}
	if err := validateShareTarget(7, 8); err != nil {
		t.Fatalf("不同租户不应报错: %v", err)
	}
}

// 未命中计算：保序、去重、跳过 0，且排除已命中。
func TestUnmatchedIDs(t *testing.T) {
	req := []int64{10, 11, 10, 0, 12, 13}
	matched := []int64{11}
	got := unmatchedIDs(req, matched)
	want := []int64{10, 12, 13}
	if len(got) != len(want) {
		t.Fatalf("长度不符: got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("顺序/内容不符: got %v want %v", got, want)
		}
	}
	if unmatchedIDs(nil, matched) != nil {
		t.Fatalf("空请求应为 nil")
	}
	if got := unmatchedIDs(req, req); len(got) != 0 {
		t.Fatalf("全部命中时应为空: %v", got)
	}
}

// dataset 合并：自有在前、共享在后，去重、跳过空串。
func TestMergeDatasetIDs(t *testing.T) {
	got := mergeDatasetIDs([]string{"d1", "", "d2"}, []string{"d2", "d3", ""})
	want := []string{"d1", "d2", "d3"}
	if len(got) != len(want) {
		t.Fatalf("长度不符: got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("内容/顺序不符: got %v want %v", got, want)
		}
	}
	if mergeDatasetIDs(nil, nil) != nil {
		t.Fatalf("全空应为 nil")
	}
}

func TestUnmatchedIDsRangeGuard(t *testing.T) {
	// 仅用 idgen.ID 覆盖一层：确认纯函数与 idgen 类型对齐（0 会被跳过）。
	var z idgen.ID
	if unmatchedIDs([]int64{int64(z), 5}, nil)[0] != 5 {
		t.Fatalf("应跳过 0 保留 5")
	}
}
