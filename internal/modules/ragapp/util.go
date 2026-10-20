package ragapp

import (
	"encoding/json"
	"strings"
	"time"

	"nextrag--git/pkg/idgen"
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

// nowUTC 返回当前 UTC 时间（框架统一以 UTC 存储）。
func nowUTC() time.Time { return time.Now().UTC() }

// likeArg 转义 LIKE 通配符。
func likeArg(s string) string {
	r := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_")
	return "%" + r.Replace(s) + "%"
}

// ids64 把 ID 列表转成 int64 列表（gorm In 查询用）。
func ids64(ids []idgen.ID) []int64 {
	out := make([]int64, len(ids))
	for i, v := range ids {
		out[i] = int64(v)
	}
	return out
}

// jsonTextOrEmpty 规整写入 JSON 文本列的值：空串保持空串，其余按原文保留。
func jsonTextOrEmpty(s string) string { return strings.TrimSpace(s) }

// kbIDsText 把 ID 列表编码成 JSON 数组文本入库。
func kbIDsText(ids []idgen.ID) string {
	if len(ids) == 0 {
		return "[]"
	}
	b, err := json.Marshal(ids)
	if err != nil {
		return "[]"
	}
	return string(b)
}

// parseKBIDs 把库里的 JSON 文本还原成 ID 列表，永远返回非 nil 切片。
func parseKBIDs(s string) []idgen.ID {
	out := []idgen.ID{}
	s = strings.TrimSpace(s)
	if s == "" {
		return out
	}
	var ids []idgen.ID
	if err := json.Unmarshal([]byte(s), &ids); err != nil {
		return out
	}
	if ids == nil {
		return out
	}
	return ids
}
