package ragchannel

import "testing"

func TestHandoffKeywordsDefault(t *testing.T) {
	got := handoffKeywords(map[string]string{})
	if len(got) != len(defaultHandoffKeywords) {
		t.Fatalf("默认触发词数量 = %d, want %d", len(got), len(defaultHandoffKeywords))
	}
	// 默认词必须是完整短语：裸「人工」会把「人工智能」也误判成转人工。
	for _, k := range got {
		if k == "人工" {
			t.Fatalf("默认触发词不能是裸「人工」")
		}
	}
}

func TestHandoffKeywordsParse(t *testing.T) {
	cases := []struct {
		raw  string
		want int
	}{
		{"", len(defaultHandoffKeywords)},
		{"客服,售后", 2},
		{"客服，售后；报销、发票", 4},
		{"只此一家", 1},
		{" , ; ,, ", len(defaultHandoffKeywords)},
	}
	for _, c := range cases {
		got := handoffKeywords(map[string]string{"handoffKeywords": c.raw})
		if len(got) != c.want {
			t.Errorf("handoffKeywords(%q) = %v, want %d 个", c.raw, got, c.want)
		}
	}
}

func TestHandoffMatched(t *testing.T) {
	def := map[string]string{}
	yes := []string{"我要转人工", "人工客服在吗", "我要投诉", "麻烦找人工 服务"}
	no := []string{"人工智能怎么用", "你们的报销流程是什么", "发票开错了", "  "}
	for _, q := range yes {
		if !handoffMatched(q, def) {
			t.Errorf("应命中转人工: %q", q)
		}
	}
	for _, q := range no {
		if handoffMatched(q, def) {
			t.Errorf("不应命中转人工: %q", q)
		}
	}
	custom := map[string]string{"handoffKeywords": "报销有问题"}
	if !handoffMatched("我这单报销有问题", custom) {
		t.Error("自定义触发词未生效")
	}
	if handoffMatched("我要转人工", custom) {
		t.Error("配置了自定义词后仍应只用自定义词判定")
	}
}
