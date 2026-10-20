package ragagent

import (
	"encoding/json"
	"strings"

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

// rawJSON 是 normJSON 的反向：库里的文本 -> 接口返回的 JSON。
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

// decodeStrings 解析 JSON 数组文本；失败返回空切片。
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
