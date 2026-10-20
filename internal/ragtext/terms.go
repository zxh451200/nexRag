package ragtext

import (
	"strings"
	"unicode"
)

// Terms 从文本抽取检索 / 建图用的「词项」：中文取字符二元组、英文数字取整词（小写）。
// 口径与检索流水线的关键词抽取一致：按非词字符切段、去停用词、保序去重；max>0 时最多返回 max 个。
// 放在 ragtext 是为了让 native 本地引擎的图谱增强（internal/ragengine）与检索链路共用同一套口径，避免漂移。
func Terms(s string, max int) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	out := make([]string, 0, 16)
	seen := make(map[string]bool, 16)
	// add 返回 false 表示已达上限，调用方应停止；重复词项返回 true（跳过但继续）。
	add := func(w string) bool {
		if w == "" || seen[w] {
			return true
		}
		if max > 0 && len(out) >= max {
			return false
		}
		seen[w] = true
		out = append(out, w)
		return true
	}
	for _, seg := range splitSegments(s) {
		if containsCJK(seg) {
			r := []rune(Norm(seg))
			for i := 0; i+1 < len(r); i++ {
				g := string(r[i : i+2])
				if isStopBigram(g) {
					continue
				}
				if !add(g) {
					return out
				}
			}
			continue
		}
		if w := strings.ToLower(seg); len([]rune(w)) >= 2 && !latinStopWords[w] {
			if !add(w) {
				return out
			}
		}
	}
	return out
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

// stopBigrams 是常见疑问 / 虚词二元组（作为词项时丢弃）。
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
