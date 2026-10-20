package ragdoc

// 本文件实现「自动标签 / 元数据」：不依赖大模型，纯启发式的关键词抽取 + 内置规则归类。
//
// 说明：biz_rag_document 目前没有可写的元数据列（如 metadata / json 字段），因此按约定
// 不新增列，只把标签写入 biz_rag_document_tag；标签本身即元数据。若后续框架为用户区文档表
// 增加 JSON 列，可在此处把标签集合与关键统计（字符数、分块数）一并写入。

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"nextrag--git/internal/ragtext"
	"nextrag--git/pkg/idgen"
)

const (
	// maxSuggestTags 是自动关键词标签的数量上限（默认 5）。
	maxSuggestTags = 5
	// titleWeight 是标题中关键词相对正文的权重倍数（标题命中更可信）。
	titleWeight = 3
	// minContentFreq 是仅出现在正文的关键词被保留所需的最小出现次数（去噪）。
	minContentFreq = 2
	// maxAutoTagText 是参与分析的正文最大字节数，避免超大文档拖慢请求。
	maxAutoTagText = 20 << 10
	// autoTagBatchMax 是批量自动打标签一次最多处理的文档数。
	autoTagBatchMax = 50
)

// tagRule 是一条内置归类规则：命中 Keywords 中任意一个即归入 Category。
// 规则表按顺序匹配、先命中先归类，用常量定义便于阅读与维护。
type tagRule struct {
	Category string
	Keywords []string
}

// tagRules 是内置归类规则表。关键词会先与文本做归一化后的「整句包含」匹配（复用 ragtext.ContainsPhrase）。
var tagRules = []tagRule{
	{Category: "制度", Keywords: []string{"制度", "规定", "规章", "条例", "办法", "细则", "章程", "规范", "policy", "regulation"}},
	{Category: "流程", Keywords: []string{"流程", "步骤", "工序", "工作流", "审批", "环节", "workflow", "process", "procedure"}},
	{Category: "合同", Keywords: []string{"合同", "协议", "条款", "甲方", "乙方", "签约", "续约", "contract", "agreement", "nda"}},
	{Category: "技术", Keywords: []string{"技术", "架构", "接口", "api", "部署", "配置", "代码", "数据库", "算法", "服务", "system", "engine"}},
	{Category: "财务", Keywords: []string{"财务", "预算", "报销", "发票", "成本", "费用", "会计", "税务", "finance", "budget", "invoice"}},
	{Category: "人事", Keywords: []string{"人事", "招聘", "入职", "离职", "考勤", "绩效", "薪酬", "培训", "社保", "hr", "recruit", "payroll"}},
	{Category: "法务", Keywords: []string{"法律", "法规", "合规", "诉讼", "纠纷", "知识产权", "legal", "compliance"}},
	{Category: "安全", Keywords: []string{"安全", "权限", "加密", "漏洞", "风控", "鉴权", "security", "permission"}},
	{Category: "产品", Keywords: []string{"产品", "需求", "原型", "版本", "迭代", "功能", "product", "requirement", "roadmap"}},
	{Category: "运维", Keywords: []string{"运维", "监控", "告警", "日志", "备份", "扩容", "发布", "ops", "monitor", "deploy"}},
}

// tagStopwords 是关键词候选的停用词表（常见中英文功能词 / 噪声二元组），命中即丢弃。
var tagStopwords = map[string]struct{}{
	// 中文（多为二元组形式的虚词 / 高频噪声）
	"我们": {}, "你们": {}, "他们": {}, "她们": {}, "它们": {},
	"这个": {}, "那个": {}, "这些": {}, "那些": {}, "一个": {}, "一种": {}, "一些": {},
	"可以": {}, "不能": {}, "不会": {}, "没有": {}, "什么": {}, "怎么": {},
	"为了": {}, "因为": {}, "所以": {}, "但是": {}, "如果": {}, "或者": {},
	"而且": {}, "并且": {}, "以及": {}, "通过": {}, "进行": {}, "相关": {},
	"以下": {}, "以上": {}, "如下": {}, "同时": {}, "由于": {}, "作为": {},
	"需要": {}, "应该": {}, "将会": {}, "已经": {}, "正在": {}, "分别": {},
	"例如": {}, "比如": {}, "其中": {}, "其他": {}, "所有": {}, "任何": {},
	"每个": {}, "各种": {}, "不同": {}, "相同": {}, "可能": {}, "必须": {},
	"予以": {}, "按照": {}, "根据": {}, "关于": {}, "对于": {}, "只是": {},
	"就是": {}, "还是": {}, "也是": {}, "不是": {}, "这种": {}, "那样": {},
	"如何": {}, "是否": {}, "主要": {}, "一般": {}, "通常": {}, "目前": {},
	"当前": {}, "以来": {}, "之后": {}, "之前": {}, "之一": {}, "之间": {},
	"方面": {}, "情况": {}, "使得": {}, "从而": {}, "进而": {}, "能够": {},
	// 英文
	"the": {}, "and": {}, "for": {}, "with": {}, "that": {}, "this": {},
	"from": {}, "are": {}, "was": {}, "were": {}, "will": {}, "shall": {},
	"have": {}, "has": {}, "had": {}, "not": {}, "but": {}, "you": {},
	"your": {}, "our": {}, "their": {}, "its": {}, "his": {}, "her": {},
	"they": {}, "them": {}, "been": {}, "being": {}, "may": {}, "can": {},
	"could": {}, "should": {}, "would": {}, "into": {}, "onto": {}, "over": {},
	"under": {}, "per": {}, "via": {}, "about": {}, "than": {}, "then": {},
	"also": {}, "such": {}, "which": {}, "what": {}, "when": {}, "where": {},
	"who": {}, "whom": {}, "how": {}, "all": {}, "any": {}, "each": {},
	"both": {}, "more": {}, "most": {}, "some": {}, "other": {}, "only": {},
	"own": {}, "same": {}, "too": {}, "very": {}, "just": {},
}

// reWordRuns 把文本切成「纯英文/数字词」或「连续汉字块」；两段之间以空白 / 其它字符分隔。
var reWordRuns = regexp.MustCompile(`[A-Za-z0-9]+|[\p{Han}]+`)

// SuggestTags 从标题 + 正文给出建议标签（去重后返回）：
// 1. 用关键词候选（英文/数字词 + 汉字二元组，去停用词，按「正文频次 + 标题频次 x 权重」排序）取前 maxSuggestTags 个；
// 2. 叠加内置规则表命中的归类标签（如「制度 / 流程 / 合同 / 技术 / 财务 / 人事」等）。
//
// 纯函数：不依赖 DB、引擎或大模型，便于单测与复用。
func SuggestTags(title, content string) []string {
	text := title + "\n" + content
	out := make([]string, 0, maxSuggestTags)
	seen := make(map[string]struct{}, maxSuggestTags)
	add := func(tag string) {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			return
		}
		key := strings.ToLower(tag)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		out = append(out, tag)
	}
	for _, kw := range extractKeywords(title, content, maxSuggestTags) {
		add(kw)
	}
	for _, cat := range matchRuleCategories(text) {
		add(cat)
	}
	return out
}

// extractKeywords 抽取关键词候选并排序取前 limit 个。
func extractKeywords(title, content string, limit int) []string {
	if limit <= 0 {
		return nil
	}
	type counter struct{ content, title int }
	counts := make(map[string]*counter)
	add := func(text string, isTitle bool) {
		for _, tok := range tokenize(text) {
			if _, bad := tagStopwords[tok]; bad {
				continue
			}
			c := counts[tok]
			if c == nil {
				c = &counter{}
				counts[tok] = c
			}
			if isTitle {
				c.title++
			} else {
				c.content++
			}
		}
	}
	add(title, true)
	add(content, false)

	kept := make([]string, 0, len(counts))
	for tok, c := range counts {
		if c.content >= minContentFreq || c.title >= 1 {
			kept = append(kept, tok)
		}
	}
	sort.Slice(kept, func(i, j int) bool {
		ci, cj := counts[kept[i]], counts[kept[j]]
		wi := ci.content + ci.title*titleWeight
		wj := cj.content + cj.title*titleWeight
		if wi != wj {
			return wi > wj
		}
		return kept[i] < kept[j] // 同分按词典序，保证结果稳定
	})
	if len(kept) > limit {
		kept = kept[:limit]
	}
	return kept
}

// tokenize 归一化后切词：英文/数字词（长度 >= 2，丢弃纯数字）与汉字二元组。
func tokenize(s string) []string {
	var out []string
	for _, raw := range reWordRuns.FindAllString(s, -1) {
		tok := ragtext.Norm(raw) // 复用 ragtext 归一化口径：小写、去空白
		if tok == "" {
			continue
		}
		if isHan(tok) {
			r := []rune(tok)
			for i := 0; i+1 < len(r); i++ {
				out = append(out, string(r[i:i+2]))
			}
			continue
		}
		if len(tok) < 2 || isDigits(tok) {
			continue
		}
		out = append(out, tok)
	}
	return out
}

// matchRuleCategories 返回文本命中的归类标签（按规则表顺序、去重）。
func matchRuleCategories(text string) []string {
	var out []string
	seen := make(map[string]struct{}, len(tagRules))
	for _, rule := range tagRules {
		if _, ok := seen[rule.Category]; ok {
			continue
		}
		for _, kw := range rule.Keywords {
			if ragtext.ContainsPhrase(kw, text) {
				seen[rule.Category] = struct{}{}
				out = append(out, rule.Category)
				break
			}
		}
	}
	return out
}

// newTags 返回 suggested 中尚未存在（大小写不敏感）的标签，保持 suggested 顺序并在内部去重。
// 幂等：newTags(suggested, suggested) 恒为空。
func newTags(suggested, existing []string) []string {
	if len(suggested) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(existing)+len(suggested))
	for _, t := range existing {
		seen[strings.ToLower(strings.TrimSpace(t))] = struct{}{}
	}
	out := make([]string, 0, len(suggested))
	for _, t := range suggested {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		key := strings.ToLower(t)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, t)
	}
	return out
}

// batchIDs 去重（保持顺序、跳过 0）并截断到 limit 个，作为批量自动打标签的上限保护。
func batchIDs(ids []idgen.ID, limit int) []idgen.ID {
	if limit <= 0 {
		return nil
	}
	out := make([]idgen.ID, 0, len(ids))
	seen := make(map[idgen.ID]struct{}, len(ids))
	for _, id := range ids {
		if id == 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func isHan(s string) bool {
	r := []rune(s)
	return len(r) > 0 && unicode.Is(unicode.Han, r[0])
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// documentText 尽力取回文档正文：从引擎分块拼接（标题之外的分析素材）。
// 无引擎 / 未解析 / 出错时返回空串，仅用标题参与分析，绝不因此报错中断。
func (s *Service) documentText(ctx context.Context, m *Document) string {
	if m.EngineDocID == "" {
		return ""
	}
	datasetID, err := s.kbs.EngineDatasetID(ctx, m.KBID)
	if err != nil || datasetID == "" {
		return ""
	}
	eng, err := s.models.Engine(ctx)
	if err != nil {
		return ""
	}
	chunks, err := eng.ListChunks(ctx, datasetID, m.EngineDocID)
	if err != nil {
		return ""
	}
	var b strings.Builder
	for _, ch := range chunks {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(ch.Content)
		if b.Len() >= maxAutoTagText {
			break
		}
	}
	return b.String()
}

// AutoTag 对单个文档做启发式自动打标签：读标题（正文从引擎分块尽力取回），
// 生成建议标签后与已有标签去重，写入 biz_rag_document_tag（复用现有表与创建逻辑，幂等）。
// 返回本次新增的标签。
func (s *Service) AutoTag(ctx context.Context, docID idgen.ID) ([]string, error) {
	m, err := s.get(ctx, docID)
	if err != nil {
		return nil, err
	}
	suggested := SuggestTags(m.Title, s.documentText(ctx, m))
	if len(suggested) == 0 {
		return nil, nil
	}
	existing, err := s.ListTags(ctx, docID)
	if err != nil {
		return nil, err
	}
	have := make([]string, len(existing))
	for i := range existing {
		have[i] = existing[i].Tag
	}
	var added []string
	for _, tag := range newTags(suggested, have) {
		row := DocumentTag{DocumentID: docID, Tag: tag}
		if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
			return added, err
		}
		added = append(added, tag)
	}
	return added, nil
}
