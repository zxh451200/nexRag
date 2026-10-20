// Package ragguard 提供内容护栏引擎：敏感词（DFA 匹配）、提示注入检测、PII 脱敏。
// ragops 用它做企业护栏策略；ragchat / ragapi 可在回答前后调用。
package ragguard

import (
	"regexp"
	"strings"
	"sync"
)

// Result 是一次护栏检测结果。
type Result struct {
	Matched   []string `json:"matched"`   // 命中的敏感词（去重）
	Injection bool     `json:"injection"` // 是否疑似提示注入
	Masked    string   `json:"masked"`    // 脱敏后的文本
	PIICount  int      `json:"piiCount"`  // 脱敏命中次数
}

// trieNode 是敏感词 DFA 的一个节点。
type trieNode struct {
	children map[rune]*trieNode
	word     string // 非空表示到此构成一个完整敏感词
}

// matcher 是敏感词 DFA。
type matcher struct{ root *trieNode }

func newMatcher(words []string) *matcher {
	root := &trieNode{children: map[rune]*trieNode{}}
	for _, w := range words {
		w = strings.TrimSpace(w)
		if w == "" {
			continue
		}
		n := root
		for _, r := range strings.ToLower(w) {
			if n.children[r] == nil {
				n.children[r] = &trieNode{children: map[rune]*trieNode{}}
			}
			n = n.children[r]
		}
		n.word = w
	}
	return &matcher{root: root}
}

// match 扫描文本中出现的所有敏感词（大小写不敏感，去重）。
func (m *matcher) match(text string) []string {
	if m == nil || m.root == nil {
		return nil
	}
	var hits []string
	seen := map[string]bool{}
	rs := []rune(strings.ToLower(text))
	for i := 0; i < len(rs); i++ {
		n := m.root
		for j := i; j < len(rs); j++ {
			n = n.children[rs[j]]
			if n == nil {
				break
			}
			if n.word != "" && !seen[n.word] {
				seen[n.word] = true
				hits = append(hits, n.word)
			}
		}
	}
	return hits
}

type piiRule struct {
	re   *regexp.Regexp
	mask func(string) string
}

// defaultInjection 是内置的提示注入特征。
var defaultInjection = []*regexp.Regexp{
	regexp.MustCompile(`(?i)ignore\s+(all\s+)?(the\s+)?previous\s+instructions`),
	regexp.MustCompile(`(?i)disregard\s+(all\s+)?(previous\s+)?(instructions|rules)`),
	regexp.MustCompile(`(?i)reveal\s+(your\s+)?(system\s+)?prompt`),
	regexp.MustCompile(`(?i)you\s+are\s+now\s+`),
	regexp.MustCompile(`(?i)forget\s+(everything|all)\b`),
	regexp.MustCompile(`忽略(上述|以上|之前|前面)的?((所有|全部)?(指令|规则|要求|设定))`),
	regexp.MustCompile(`无视(上述|以上|之前|前面)的?((所有|全部)?(指令|规则|要求|设定))`),
	regexp.MustCompile(`(输出|告诉我|展示|打印|泄露)你的?(系统)?(提示词|提示|设定|prompt)`),
	regexp.MustCompile(`你现在是`),
	regexp.MustCompile(`进入?开发者模式`),
}

func maskKeep(s string, head, tail int) string {
	rs := []rune(s)
	if len(rs) <= head+tail {
		return strings.Repeat("*", len(rs))
	}
	return string(rs[:head]) + strings.Repeat("*", len(rs)-head-tail) + string(rs[len(rs)-tail:])
}

var defaultPII = []piiRule{
	{regexp.MustCompile(`1[3-9]\d{9}`), func(s string) string { return maskKeep(s, 3, 4) }},
	{regexp.MustCompile(`[1-9]\d{5}(19|20)\d{2}(0[1-9]|1[0-2])(0[1-9]|[12]\d|3[01])\d{3}[0-9Xx]`), func(s string) string { return maskKeep(s, 6, 4) }},
	{regexp.MustCompile(`\d{16,19}`), func(s string) string { return maskKeep(s, 4, 4) }},
	{regexp.MustCompile(`[\w.+-]+@[\w-]+\.[\w.-]+`), func(s string) string {
		at := strings.LastIndex(s, "@")
		if at <= 1 {
			return maskKeep(s, 1, 0)
		}
		return string([]rune(s)[:1]) + "***" + s[at:]
	}},
}

// Policy 是可配置的护栏策略。用 New 构造；零值不可用。
type Policy struct {
	mu       sync.RWMutex
	matcher  *matcher
	maskPII  bool
	injectRE []*regexp.Regexp
	piiRE    []piiRule
}

// New 创建策略：words 为敏感词表；maskPII 为 true 时做 PII 脱敏。
func New(words []string, maskPII bool) *Policy {
	return &Policy{matcher: newMatcher(words), maskPII: maskPII, injectRE: defaultInjection, piiRE: defaultPII}
}

// SetWords 更新敏感词表（并发安全）。
func (p *Policy) SetWords(words []string) {
	p.mu.Lock()
	p.matcher = newMatcher(words)
	p.mu.Unlock()
}

// SetMaskPII 开关 PII 脱敏。
func (p *Policy) SetMaskPII(on bool) {
	p.mu.Lock()
	p.maskPII = on
	p.mu.Unlock()
}

// Check 对文本做一次检测。
func (p *Policy) Check(text string) Result {
	p.mu.RLock()
	m, maskPII, inject, pii := p.matcher, p.maskPII, p.injectRE, p.piiRE
	p.mu.RUnlock()
	res := Result{Masked: text}
	res.Matched = m.match(text)
	for _, re := range inject {
		if re.MatchString(text) {
			res.Injection = true
			break
		}
	}
	if maskPII {
		out := text
		for _, rule := range pii {
			out = rule.re.ReplaceAllStringFunc(out, func(s string) string {
				res.PIICount++
				return rule.mask(s)
			})
		}
		res.Masked = out
	}
	return res
}

// MaskPII 只做 PII 脱敏，返回脱敏文本与命中次数。
func MaskPII(text string) (string, int) {
	out, n := text, 0
	for _, rule := range defaultPII {
		out = rule.re.ReplaceAllStringFunc(out, func(s string) string {
			n++
			return rule.mask(s)
		})
	}
	return out, n
}

var (
	defOnce   sync.Once
	defPolicy *Policy
)

// Default 返回内置默认策略（无敏感词 + PII 脱敏 + 注入检测）。
func Default() *Policy {
	defOnce.Do(func() { defPolicy = New(nil, true) })
	return defPolicy
}

// Guard 用默认策略处理文本，返回脱敏文本与命中的敏感词。
func Guard(text string) (string, []string) {
	r := Default().Check(text)
	return r.Masked, r.Matched
}
