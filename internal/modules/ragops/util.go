package ragops

import (
	"encoding/json"
	"strings"
	"time"

	"nextrag--git/pkg/idgen"
)

func ids64(ids []idgen.ID) []int64 {
	out := make([]int64, len(ids))
	for i, v := range ids {
		out[i] = int64(v)
	}
	return out
}

// likeArg 转义 LIKE 通配符。
func likeArg(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(s) + "%"
}

// normJSON 把任意 JSON 文本规整成合法文本；空 / 非法时用 fallback。
func normJSON(raw json.RawMessage, fallback string) string {
	v := strings.TrimSpace(string(raw))
	if v == "" || v == "null" || !json.Valid([]byte(v)) {
		return fallback
	}
	return v
}

// rawJSON 是 normJSON 的反向。
func rawJSON(s, fallback string) json.RawMessage {
	if strings.TrimSpace(s) == "" || !json.Valid([]byte(s)) {
		return json.RawMessage(fallback)
	}
	return json.RawMessage(s)
}

// encodeStrings 把字符串切片编码成 JSON 数组文本。
func encodeStrings(v []string) string {
	if len(v) == 0 {
		return "[]"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}

// decodeStrings 解析 JSON 数组文本。
func decodeStrings(s string) []string {
	out := []string{}
	if strings.TrimSpace(s) == "" {
		return out
	}
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return []string{}
	}
	if out == nil {
		out = []string{}
	}
	return out
}

// trimAll 去空白并丢掉空串。
func trimAll(v []string) []string {
	out := make([]string, 0, len(v))
	for _, s := range v {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// parseIDs 解析字符串 ID 列表（忽略空串与非法项）。
func parseIDs(list []string) []idgen.ID {
	out := make([]idgen.ID, 0, len(list))
	for _, s := range list {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		if id, err := idgen.Parse(s); err == nil && id != 0 {
			out = append(out, id)
		}
	}
	return out
}

// parseOneID 解析单个 ID 字符串；空串或非法返回 0。
func parseOneID(s string) idgen.ID {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	id, err := idgen.Parse(s)
	if err != nil {
		return 0
	}
	return id
}

// mustJSON 把任意值编码成 JSON；失败返回 null。
func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage("null")
	}
	return b
}

// truncateStr 按 rune 截断。
func truncateStr(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// splitWords 把换行 / 逗号分隔的敏感词文本拆成切片。
func splitWords(s string) []string {
	f := strings.FieldsFunc(s, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == '\uFF0C' || r == ';' || r == '\uFF1B' || r == '\t'
	})
	out := make([]string, 0, len(f))
	for _, w := range f {
		if w = strings.TrimSpace(w); w != "" {
			out = append(out, w)
		}
	}
	return out
}

// today 返回本地时区的今天（YYYY-MM-DD）。
func today() string { return time.Now().Format("2006-01-02") }

func dayBefore(days int) string {
	if days <= 1 {
		return today()
	}
	return time.Now().AddDate(0, 0, -(days - 1)).Format("2006-01-02")
}

// similarity 是两段文本的字符二元组 Jaccard 相似度（0..1）。
func similarity(a, b string) float64 {
	ga, gb := bigrams(a), bigrams(b)
	if len(ga) == 0 || len(gb) == 0 {
		return 0
	}
	inter := 0
	for g, c := range ga {
		if c2, ok := gb[g]; ok {
			inter += min(c, c2)
		}
	}
	total := 0
	for _, c := range ga {
		total += c
	}
	for _, c := range gb {
		total += c
	}
	union := total - inter
	if union <= 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

func bigrams(s string) map[string]int {
	s = strings.ToLower(strings.Join(strings.Fields(s), ""))
	r := []rune(s)
	m := make(map[string]int, len(r))
	for i := 0; i+1 < len(r); i++ {
		m[string(r[i:i+2])]++
	}
	return m
}

// windowDays 把 window 字符串（"1d"/"7d"/"30d"）解析成天数，默认 1。
func windowDays(w string) int {
	w = strings.TrimSpace(strings.ToLower(w))
	w = strings.TrimSuffix(w, "d")
	if w == "" {
		return 1
	}
	n := 0
	for _, r := range w {
		if r < '0' || r > '9' {
			return 1
		}
		n = n*10 + int(r-'0')
	}
	if n <= 0 {
		return 1
	}
	return n
}
