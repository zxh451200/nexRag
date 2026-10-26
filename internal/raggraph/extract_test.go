package raggraph

import "testing"

func pairKey(a, b string) [2]string {
	if a > b {
		a, b = b, a
	}
	return [2]string{a, b}
}

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"  Hello, World! ": "helloworld",
		"张三 ABC-1":         "张三abc1",
		"":                 "",
		"···":              "",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Fatalf("Normalize(%q)=%q want %q", in, got, want)
		}
	}
}

func TestExtractKeepsRepeatedEntitiesAndCooccurrence(t *testing.T) {
	text := "张三负责报销流程。报销流程需要发票。张三提交发票。"
	ex := Extract(text)

	for _, want := range []string{"张三", "发票", "报销流程"} {
		if ex.Counts[want] < 1 {
			t.Fatalf("entity %q missing, counts=%v", want, ex.Counts)
		}
	}
	// 只在单句出现一次的词不应成为实体（如「负责」「需要」）。
	for _, unwanted := range []string{"负责", "需要", "提交"} {
		if _, ok := ex.Counts[unwanted]; ok {
			t.Fatalf("single-sentence term %q should be dropped, counts=%v", unwanted, ex.Counts)
		}
	}
	// 长词「报销流程」的子串（且没有独立出现更多次）不应单独成为实体。
	for _, sub := range []string{"销流", "流程", "报销"} {
		if _, ok := ex.Counts[sub]; ok {
			t.Fatalf("substring %q of longer entity should be dropped, counts=%v", sub, ex.Counts)
		}
	}
	if ex.Display["张三"] != "张三" || ex.Display["报销流程"] != "报销流程" {
		t.Fatalf("display names wrong: %v", ex.Display)
	}
	if ex.Relations[pairKey("张三", "报销流程")] == 0 {
		t.Fatalf("missing relation 张三-报销流程: %v", ex.Relations)
	}
	if ex.Relations[pairKey("张三", "发票")] == 0 {
		t.Fatalf("missing relation 张三-发票: %v", ex.Relations)
	}
	// 未同句出现的实体不应产生关系。
	if ex.Relations[pairKey("负责", "发票")] != 0 {
		t.Fatalf("unexpected relation for dropped entity: %v", ex.Relations)
	}
}

func TestExtractEnglish(t *testing.T) {
	text := "Deploy the NexRAG gateway. The NexRAG gateway serves queries. Gateway logs are rotated."
	ex := Extract(text)
	if ex.Counts["nexrag"] < 2 {
		t.Fatalf("nexrag should be kept: %v", ex.Counts)
	}
	if ex.Counts["gateway"] < 2 {
		t.Fatalf("gateway should be kept: %v", ex.Counts)
	}
	if _, ok := ex.Counts["the"]; ok {
		t.Fatalf("stopword kept: %v", ex.Counts)
	}
	if _, ok := ex.Counts["logs"]; ok {
		t.Fatalf("single-sentence word kept: %v", ex.Counts)
	}
	if ex.Relations[pairKey("nexrag", "gateway")] == 0 {
		t.Fatalf("missing english relation: %v", ex.Relations)
	}
}

func TestExtractSingleSentenceKeepsTerms(t *testing.T) {
	ex := Extract("张三负责报销流程")
	if ex.Counts["张三"] == 0 || ex.Counts["报销流程"] == 0 {
		t.Fatalf("single sentence should keep terms: %v", ex.Counts)
	}
	if len(ex.Relations) == 0 {
		t.Fatalf("single sentence should yield co-occurrence relations: %v", ex.Relations)
	}
}

func TestExtractEmpty(t *testing.T) {
	ex := Extract("   \n\t ")
	if len(ex.Counts) != 0 || len(ex.Relations) != 0 {
		t.Fatalf("empty text should yield nothing: %v %v", ex.Counts, ex.Relations)
	}
}
