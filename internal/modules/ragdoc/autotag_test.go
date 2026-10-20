package ragdoc

import (
	"strings"
	"testing"

	"nextrag--git/pkg/idgen"
)

func containsTag(tags []string, want string) bool {
	for _, tag := range tags {
		if tag == want {
			return true
		}
	}
	return false
}

func equalTags(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func equalIDs(a, b []idgen.ID) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// 关键词覆盖：正文高频词应被抽到。
func TestSuggestTagsKeywordCoverage(t *testing.T) {
	tags := SuggestTags("发票报销", strings.Repeat("发票 报销 发票 ", 6))
	if !containsTag(tags, "发票") {
		t.Fatalf("期望抽到「发票」，实际: %v", tags)
	}
}

// 英文词也应被抽到（长度 >= 2、非停用词）。
func TestSuggestTagsEnglishWord(t *testing.T) {
	tags := SuggestTags("", strings.Repeat("gateway proxy ", 4))
	if !containsTag(tags, "gateway") {
		t.Fatalf("期望抽到 gateway，实际: %v", tags)
	}
}

// 规则命中：按命中关键词归入内置类别。
func TestSuggestTagsRuleMatch(t *testing.T) {
	if tags := SuggestTags("采购合同", "本协议由甲方与乙方签署，甲方负责付款。"); !containsTag(tags, "合同") {
		t.Fatalf("期望命中「合同」类别，实际: %v", tags)
	}
	if tags := SuggestTags("", "本季度需要报销发票并提交预算。"); !containsTag(tags, "财务") {
		t.Fatalf("期望命中「财务」类别，实际: %v", tags)
	}
	if tags := SuggestTags("员工手册", "本制度规定了考勤与请假流程，员工需遵守。"); !containsTag(tags, "制度") || !containsTag(tags, "流程") {
		t.Fatalf("期望命中「制度 / 流程」，实际: %v", tags)
	}
}

// 上限：无规则命中时，关键词标签数量不超过 maxSuggestTags。
func TestSuggestTagsCap(t *testing.T) {
	content := strings.Repeat("苹果 香蕉 橙子 葡萄 西瓜 草莓 柠檬 ", 3)
	tags := SuggestTags("", content)
	if len(tags) != maxSuggestTags {
		t.Fatalf("长度应当为 %d，实际 %d: %v", maxSuggestTags, len(tags), tags)
	}
	for _, cat := range []string{"制度", "流程", "合同", "技术", "财务", "人事", "法务", "安全", "产品", "运维"} {
		if containsTag(tags, cat) {
			t.Fatalf("不应命中规则类别 %s: %v", cat, tags)
		}
	}
}

// 去重：关键词与规则类别同名时只出现一次。
func TestSuggestTagsDedupe(t *testing.T) {
	tags := SuggestTags("合同", strings.Repeat("合同 ", 5))
	n := 0
	for _, tag := range tags {
		if tag == "合同" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("「合同」应只出现一次，实际 %d 次: %v", n, tags)
	}
}

// 空输入 / 纯停用词：不产生任何标签。
func TestSuggestTagsEmptyInput(t *testing.T) {
	if tags := SuggestTags("", ""); len(tags) != 0 {
		t.Fatalf("空输入应为空，实际: %v", tags)
	}
	if tags := SuggestTags("", "我们可以并且因为这个"); len(tags) != 0 {
		t.Fatalf("纯停用词应为空，实际: %v", tags)
	}
}

// 幂等：已存在的标签不再重复返回（大小写不敏感）。
func TestNewTagsIdempotent(t *testing.T) {
	if got := newTags([]string{"x"}, []string{"x"}); len(got) != 0 {
		t.Fatalf("幂等应返回空，实际: %v", got)
	}
	if got := newTags([]string{"x", "y"}, []string{"X"}); !equalTags(got, []string{"y"}) {
		t.Fatalf("大小写不敏感去重失败: %v", got)
	}
	if got := newTags([]string{"A", "a", "b"}, nil); !equalTags(got, []string{"A", "b"}) {
		t.Fatalf("建议内部去重失败: %v", got)
	}
	if got := newTags(nil, []string{"x"}); len(got) != 0 {
		t.Fatalf("空建议应返回空，实际: %v", got)
	}
}

// 批量：按顺序去重、跳过 0、并受上限保护。
func TestBatchIDs(t *testing.T) {
	got := batchIDs([]idgen.ID{1, 2, 2, 3, 0, 4, 5}, 3)
	if !equalIDs(got, []idgen.ID{1, 2, 3}) {
		t.Fatalf("batchIDs 结果错误: %v", got)
	}
	if got := batchIDs(nil, autoTagBatchMax); len(got) != 0 {
		t.Fatalf("nil 输入应返回空: %v", got)
	}
	if got := batchIDs([]idgen.ID{1, 2}, 0); len(got) != 0 {
		t.Fatalf("limit <= 0 应返回空: %v", got)
	}
}

// 关键统计：规则表应覆盖任务列出的核心类别。
func TestTagRulesCoverCoreCategories(t *testing.T) {
	want := map[string]bool{"制度": false, "流程": false, "合同": false, "技术": false, "财务": false, "人事": false}
	for _, rule := range tagRules {
		if _, ok := want[rule.Category]; ok {
			want[rule.Category] = true
		}
		if len(rule.Keywords) == 0 {
			t.Fatalf("规则 %s 缺少关键词", rule.Category)
		}
	}
	for cat, ok := range want {
		if !ok {
			t.Fatalf("规则表缺少核心类别 %s", cat)
		}
	}
}
