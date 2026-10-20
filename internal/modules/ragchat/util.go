package ragchat

import (
	"encoding/json"
	"strings"

	"nextrag--git/pkg/idgen"
)

// likeArg 转义 LIKE 通配符。
func likeArg(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(s) + "%"
}

// encodeIDs 把字符串 ID 列表编码成 JSON 数组文本；非法项与重复项跳过。
func encodeIDs(list []string) string {
	if len(list) == 0 {
		return "[]"
	}
	ids := make([]string, 0, len(list))
	seen := make(map[string]bool, len(list))
	for _, s := range list {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		if _, err := idgen.Parse(s); err != nil {
			continue
		}
		seen[s] = true
		ids = append(ids, s)
	}
	b, _ := json.Marshal(ids)
	return string(b)
}

// decodeIDs 把 JSON 数组文本解析成字符串 ID 列表；非法内容返回空列表。
func decodeIDs(text string) []string {
	out := []string{}
	if strings.TrimSpace(text) == "" {
		return out
	}
	var list []string
	if json.Unmarshal([]byte(text), &list) != nil {
		return out
	}
	return list
}

// parseIDList 把字符串 ID 列表解析成 idgen.ID；空项忽略，非法项返回 false。
func parseIDList(list []string) ([]idgen.ID, bool) {
	out := make([]idgen.ID, 0, len(list))
	for _, s := range list {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		id, err := idgen.Parse(s)
		if err != nil {
			return nil, false
		}
		out = append(out, id)
	}
	return out, true
}

// rawJSON 保证返回合法的 JSON（空 / 非法时返回 []）。
func rawJSON(s string) json.RawMessage {
	if strings.TrimSpace(s) == "" || !json.Valid([]byte(s)) {
		return json.RawMessage("[]")
	}
	return json.RawMessage(s)
}

// clipRunes 按字符（rune）截断，避免多字节字符被截半。
func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
