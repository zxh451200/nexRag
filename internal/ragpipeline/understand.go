package ragpipeline

// 本文件是「查询理解」（不依赖大模型，纯启发式；没有模型也能跑）：意图路由、多轮改写、
// 子问题分解、HyDE、关键词抽取。它与 pipeline.go 的「答案质量」两道门（置信度 / 忠实度）
// 共同构成本轮补齐的查询理解 + 答案质量能力，供 ragchat / ragapi / ragchannel / ragapp / ragops 共用。
//
// 说明：docs/ 属框架区禁止修改，故本策略以包内注释形式记录在源码中。

import (
	"strings"
	"unicode"

	"nextrag--git/internal/ragllm"
	"nextrag--git/internal/ragtext"
)

// 意图（Intent）取值：
//   - knowledge：知识库问答（默认）；
//   - smalltalk：问候 / 感谢 / 告别等闲聊；
//   - unsupported：明显非知识类请求（写代码 / 翻译 / 创作等）。
const (
	IntentKnowledge   = "knowledge"
	IntentSmalltalk   = "smalltalk"
	IntentUnsupported = "unsupported"
)

// 查询理解的启发式上限。
const (
	maxSubQueries       = 3  // 子问题最多保留 3 条
	maxSearchQueries    = 3  // SearchQueries 最多返回 3 条
	maxKeywords         = 12 // 关键词最多保留 12 个
	minSubQuestionRunes = 2  // 子问题片段至少 2 字才保留
	smalltalkMaxRunes   = 8  // 归一化后不超过该长度、且含问候词，才判为闲聊
)

// Understanding 是一次「查询理解」的结果（纯启发式，无模型也能跑）。
type Understanding struct {
	Rewritten  string   `json:"rewritten,omitempty"`  // 多轮改写后的检索问句（无指代时等于原问句）
	Intent     string   `json:"intent"`               // knowledge | smalltalk | unsupported
	SubQueries []string `json:"subQueries,omitempty"` // 子问题（单问句时为空）
	HyDE       string   `json:"hyde,omitempty"`       // 关键词密集的假设性表述，仅用于额外检索
	Keywords   []string `json:"keywords,omitempty"`   // 去停用词后的关键词（词 / 二元组）
}

// Understand 对用户问句做启发式查询理解：意图路由、多轮改写、子问题分解、HyDE、关键词。
// 不依赖 DB 与外部模型。
func Understand(question string, history []ragllm.Message) Understanding {
	q := strings.TrimSpace(question)
	u := Understanding{Rewritten: q, Intent: IntentKnowledge}
	key := matchKey(q)
	switch {
	case isSmalltalk(key):
		u.Intent = IntentSmalltalk
		return u
	case isUnsupported(key):
		u.Intent = IntentUnsupported
		return u
	}

	// 多轮改写：当前问句含指代且历史里有上一条用户问句时，把上一问主干并入。
	if hasPronoun(q) {
		if prev := lastUserQuestion(history, q); prev != "" {
			if topic := topicOf(prev); topic != "" {
				u.Rewritten = topic + " " + q
			}
		}
	}

	u.SubQueries = splitSubQuestions(q)
	u.Keywords = keywordsOf(u.Rewritten)
	u.HyDE = hydeOf(u.Keywords)
	return u
}

// SearchQueries 返回融合检索用的查询串：去重后 [Rewritten, HyDE, 子问题...]，最多 3 条。
func (u Understanding) SearchQueries() []string {
	raw := make([]string, 0, len(u.SubQueries)+2)
	raw = append(raw, u.Rewritten, u.HyDE)
	raw = append(raw, u.SubQueries...)
	out := make([]string, 0, maxSearchQueries)
	seen := make(map[string]bool, len(raw))
	for _, q := range raw {
		q = strings.TrimSpace(q)
		if q == "" {
			continue
		}
		k := matchKey(q)
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, q)
		if len(out) >= maxSearchQueries {
			break
		}
	}
	return out
}

// smalltalkPhrases 是闲聊短语表：问候 / 感谢 / 告别 / 确认 / 自我介绍。
var smalltalkPhrases = []string{
	"你好", "您好", "嗨", "哈喽", "hello", "hi", "在吗", "在不在",
	"早上好", "早安", "下午好", "晚上好", "晚安",
	"谢谢", "谢谢你", "感谢", "多谢", "辛苦了", "thanks", "thankyou",
	"再见", "拜拜", "bye", "回头见", "下次见", "下次聊",
	"好的", "收到", "明白", "知道了", "嗯", "嗯嗯", "ok", "okay",
	"你是谁", "你叫什么", "你叫什么名字", "你会什么",
}

// smalltalkGreetWords 是归一化后「包含即算问候」的短词（配合长度上限使用）。
var smalltalkGreetWords = []string{"你好", "您好", "嗨", "哈喽"}

var smalltalkSet = func() map[string]struct{} {
	m := make(map[string]struct{}, len(smalltalkPhrases))
	for _, p := range smalltalkPhrases {
		m[matchKey(p)] = struct{}{}
	}
	return m
}()

// isSmalltalk 判定闲聊：精确命中短语表，或短句且含问候词。
func isSmalltalk(key string) bool {
	if key == "" {
		return false
	}
	if _, ok := smalltalkSet[key]; ok {
		return true
	}
	if len([]rune(key)) <= smalltalkMaxRunes {
		for _, w := range smalltalkGreetWords {
			if strings.Contains(key, w) {
				return true
			}
		}
	}
	return false
}

// politePrefixes 是请求前缀，判定「非知识类」前先剥掉。
var politePrefixes = []string{"请问", "请帮忙", "请帮我", "帮我", "帮忙", "麻烦", "给我", "你能", "能否", "可以", "请"}

// unsupportedPrefixes 是明显非知识类的动作前缀（写代码 / 翻译 / 创作等）。
var unsupportedPrefixes = []string{
	"写代码", "写段代码", "写一段代码", "写个代码", "生成代码", "编程", "写程序", "写个程序",
	"debug", "改代码", "优化代码", "解释代码",
	"翻译", "translate",
	"写诗", "写一首诗", "写首", "写作文", "写小说", "写故事", "写邮件", "写一封", "写周报", "写总结",
	"画画", "画一张", "画个", "作曲", "写歌",
}

// isUnsupported 判定非知识类：剥掉礼貌前缀后，命中动作前缀表即视为 unsupported。
func isUnsupported(key string) bool {
	k := key
	for changed := true; changed; {
		changed = false
		for _, p := range politePrefixes {
			if strings.HasPrefix(k, p) && len([]rune(k)) > len([]rune(p)) {
				k = strings.TrimPrefix(k, p)
				changed = true
			}
		}
	}
	for _, u := range unsupportedPrefixes {
		if strings.HasPrefix(k, u) {
			return true
		}
	}
	return false
}

// multiPronouns 是多字指代词。
var multiPronouns = []string{"这个", "那个", "上面", "上述", "刚才", "这些", "那些", "其中"}

// excludedBeforeCi 是「此」的前置字黑名单（因此 / 如此 / 彼此 / 由此 等不算指代）。
var excludedBeforeCi = map[rune]bool{'因': true, '如': true, '彼': true, '为': true, '由': true, '就': true, '以': true, '故': true, '致': true, '至': true}

// hasPronoun 判定问句是否含指代词（存在即认为依赖上文）。
func hasPronoun(s string) bool {
	r := []rune(s)
	for i, c := range r {
		switch c {
		case '它', '她':
			return true
		case '他':
			if i == 0 || (r[i-1] != '其' && r[i-1] != '别' && r[i-1] != '无') {
				return true
			}
		case '该':
			if i == 0 || (r[i-1] != '应' && r[i-1] != '不' && r[i-1] != '本' && r[i-1] != '活') {
				return true
			}
		case '此':
			if i == 0 || !excludedBeforeCi[r[i-1]] {
				return true
			}
		}
	}
	for _, p := range multiPronouns {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

// lastUserQuestion 取历史里最近一条用户问句（跳过与当前问句相同者），用于多轮改写。
func lastUserQuestion(history []ragllm.Message, current string) string {
	cur := matchKey(current)
	for i := len(history) - 1; i >= 0; i-- {
		m := history[i]
		if !strings.EqualFold(strings.TrimSpace(m.Role), "user") {
			continue
		}
		content := strings.TrimSpace(m.Content)
		if content == "" || matchKey(content) == cur {
			continue
		}
		return content
	}
	return ""
}

// questionStopWords 是问题主干提取时去掉的疑问 / 虚词（长的在前，避免残留）。
var questionStopWords = []string{
	"如何", "怎么样", "怎样", "怎么", "什么是", "什么", "为啥", "为什么", "哪一个", "哪里", "哪个", "多少",
	"是不是", "是否", "能否", "请问", "帮我", "帮忙", "麻烦", "告诉", "介绍一下", "介绍", "一下",
	"的话", "的时候", "的", "了", "吗", "呢", "吧", "啊", "呀", "么", "请",
}

// topicOf 从上一问里提取主干（去掉疑问 / 虚词与标点），用于把指代词替换成上文主题。
func topicOf(prev string) string {
	s := strings.TrimSpace(prev)
	for _, w := range questionStopWords {
		s = strings.ReplaceAll(s, w, "")
	}
	s = stripPunct(s)
	if len([]rune(s)) >= minSubQuestionRunes {
		return s
	}
	return strings.Join(keywordsOf(prev), "")
}

// subQuestionSeps 是子问题切分的分隔符 / 连接词（长的在前）。
var subQuestionSeps = []string{"并且", "以及", "还有", "和", "、", "；", ";", "？", "?", "！", "!", "。", "\n"}

// splitSubQuestions 按连接词与标点把多问句切成子问题；只有 1 个片段时返回 nil。
func splitSubQuestions(q string) []string {
	const sep = "\x00"
	s := q
	for _, d := range subQuestionSeps {
		s = strings.ReplaceAll(s, d, sep)
	}
	parts := strings.Split(s, sep)
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(strings.Trim(p, "，,、 　"))
		k := matchKey(p)
		if len([]rune(k)) < minSubQuestionRunes || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, p)
	}
	if len(out) <= 1 {
		return nil
	}
	if len(out) > maxSubQueries {
		out = out[:maxSubQueries]
	}
	return out
}

// hydeOf 用关键词拼一个「检索用的假设性表述」（关键词密集、无填充词，避免稀释检索分）。
func hydeOf(keywords []string) string {
	if len(keywords) == 0 {
		return ""
	}
	return strings.Join(keywords, " ")
}

// keywordsOf 用 ragtext 归一化后取「词 / 二元组」，去停用词，保序去重。
func keywordsOf(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	out := make([]string, 0, maxKeywords)
	seen := make(map[string]bool, maxKeywords)
	add := func(w string) {
		if w == "" || seen[w] || len(out) >= maxKeywords {
			return
		}
		seen[w] = true
		out = append(out, w)
	}
	for _, seg := range splitSegments(s) {
		if containsCJK(seg) {
			r := []rune(ragtext.Norm(seg))
			for i := 0; i+1 < len(r); i++ {
				g := string(r[i : i+2])
				if isStopBigram(g) {
					continue
				}
				add(g)
			}
			continue
		}
		if w := strings.ToLower(seg); len([]rune(w)) >= 2 && !latinStopWords[w] {
			add(w)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// matchKey 归一化用于「相等 / 前缀」判定：小写、去空白、去标点符号。
func matchKey(s string) string { return stripPunct(ragtext.Norm(s)) }

func stripPunct(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.IsPunct(r) || unicode.IsSymbol(r) || unicode.IsSpace(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// splitSegments 把文本按非词字符切成片段（保留 CJK / 字母 / 数字 / 下划线）。
func splitSegments(s string) []string {
	var out []string
	var b strings.Builder
	flush := func() {
		if t := strings.TrimSpace(b.String()); t != "" {
			out = append(out, t)
		}
		b.Reset()
	}
	for _, r := range s {
		if isWordRune(r) {
			b.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return out
}

func isWordRune(r rune) bool {
	return isCJK(r) || unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func isCJK(r rune) bool {
	switch {
	case r >= 0x4E00 && r <= 0x9FFF, // CJK 统一表意
		r >= 0x3400 && r <= 0x4DBF, // 扩展 A
		r >= 0xF900 && r <= 0xFAFF: // 兼容表意
		return true
	}
	return false
}

func containsCJK(s string) bool {
	for _, r := range s {
		if isCJK(r) {
			return true
		}
	}
	return false
}

// cjkStopChars 是单字停用词（二元组两字皆停用则丢弃）。
var cjkStopChars = map[rune]bool{
	'的': true, '了': true, '呢': true, '吗': true, '吧': true, '啊': true, '呀': true, '哈': true,
	'嗯': true, '是': true, '有': true, '着': true, '和': true, '与': true, '或': true, '及': true,
	'就': true, '在': true, '我': true, '你': true, '他': true, '她': true, '它': true, '请': true,
	'帮': true, '这': true, '那': true, '些': true, '个': true, '么': true, '怎': true, '什': true,
	'何': true, '哦': true, '噢': true, '好': true, '可': true, '以': true, '要': true, '还': true,
	'并': true, '会': true, '能': true, '把': true, '被': true, '给': true, '对': true, '从': true,
}

// stopBigrams 是常见疑问 / 虚词二元组（作为关键词时丢弃）。
var stopBigrams = map[string]bool{
	"如何": true, "怎么": true, "怎样": true, "什么": true, "为什": true, "为啥": true,
	"哪一": true, "哪里": true, "哪个": true, "是否": true, "能否": true, "可以": true,
	"请问": true, "一下": true, "我们": true, "你们": true, "他们": true, "她们": true,
	"这个": true, "那个": true, "这些": true, "那些": true, "以及": true, "并且": true,
	"还有": true, "或者": true, "还是": true, "需要": true, "知道": true, "了解": true,
	"告诉": true, "介绍": true, "帮我": true, "时候": true, "的话": true, "因为": true,
	"所以": true, "但是": true, "如果": true, "就是": true, "不是": true, "没有": true,
}

func isStopBigram(g string) bool {
	if stopBigrams[g] {
		return true
	}
	r := []rune(g)
	return len(r) == 2 && cjkStopChars[r[0]] && cjkStopChars[r[1]]
}

// latinStopWords 是英文停用词（按整词丢弃）。
var latinStopWords = map[string]bool{
	"the": true, "and": true, "for": true, "with": true, "that": true, "this": true,
	"what": true, "how": true, "why": true, "when": true, "where": true, "who": true,
	"which": true, "are": true, "was": true, "were": true, "be": true, "to": true,
	"of": true, "in": true, "on": true, "at": true, "it": true, "as": true, "by": true,
	"or": true, "do": true, "does": true, "can": true, "could": true, "should": true,
	"would": true, "please": true, "tell": true, "me": true, "about": true, "is": true,
	"you": true, "your": true, "a": true, "an": true, "i": true,
}
