package ragorch

import (
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"
)

var timeLayouts = []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02"}

// parseTime 解析日期 / 日期时间；空串或 nil 返回 nil。
func parseTime(s *string) (*time.Time, error) {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil, nil
	}
	v := strings.TrimSpace(*s)
	for _, l := range timeLayouts {
		if t, err := time.Parse(l, v); err == nil {
			return &t, nil
		}
	}
	return nil, &time.ParseError{Value: v, Message: "unsupported time format"}
}

// likeArg 转义 LIKE 通配符。
func likeArg(s string) string {
	r := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_")
	return "%" + r.Replace(s) + "%"
}

// clip 截断字符串，避免超长错误文本写入定长列；截断后保证是合法 UTF-8。
func clip(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) && len(s) > 0 {
		s = s[:len(s)-1]
	}
	return s
}

// jsonOf 把值序列化成 JSON 文本；nil 或失败返回空串。
func jsonOf(v any) string {
	if v == nil {
		return ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

// jsonRawOrEmpty 把库里的 JSON 文本转成 RawMessage；空或非法时返回 {}。
func jsonRawOrEmpty(s string) json.RawMessage {
	t := strings.TrimSpace(s)
	if t == "" || !json.Valid([]byte(t)) {
		return json.RawMessage("{}")
	}
	return json.RawMessage(t)
}

// graphJSON 把工作流 graph 文本转成 RawMessage；空或非法时返回空图。
func graphJSON(s string) json.RawMessage {
	t := strings.TrimSpace(s)
	if t == "" || !json.Valid([]byte(t)) {
		return json.RawMessage("{\"nodes\":[],\"edges\":[]}")
	}
	return json.RawMessage(t)
}
