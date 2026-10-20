package ragapi

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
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

// nowUTC 返回当前 UTC 时间。
func nowUTC() time.Time { return time.Now().UTC() }

// sha256hex 返回文本的 sha256 十六进制摘要（用于 API Key 存储与校验）。
func sha256hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// newAPIKey 生成形如 sk-<40 位十六进制> 的明文 key。
func newAPIKey() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "sk-" + hex.EncodeToString(b), nil
}

// keyPrefixOf 取明文 key 的前 8 位作为展示前缀。
func keyPrefixOf(key string) string {
	if len(key) <= 8 {
		return key
	}
	return key[:8]
}

// likeArg 转义 LIKE 通配符。
func likeArg(s string) string {
	r := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_")
	return "%" + r.Replace(s) + "%"
}

// ids64 把 ID 列表转成 int64 列表。
func ids64(ids []idgen.ID) []int64 {
	out := make([]int64, len(ids))
	for i, v := range ids {
		out[i] = int64(v)
	}
	return out
}

// hasScope 报告 scopes（逗号分隔）是否包含 code；空 scopes 视为全允许。
func hasScope(scopes, code string) bool {
	scopes = strings.TrimSpace(scopes)
	if scopes == "" {
		return true
	}
	for _, s := range strings.Split(scopes, ",") {
		if strings.EqualFold(strings.TrimSpace(s), code) {
			return true
		}
	}
	return false
}

// kbIDsText / parseKBIDs：KB ID 列表与 JSON 文本列互转。
func kbIDsText(ids []idgen.ID) string {
	if len(ids) == 0 {
		return "[]"
	}
	parts := make([]string, len(ids))
	for i := range ids {
		parts[i] = "\"" + ids[i].String() + "\""
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func parseKBIDs(s string) []idgen.ID {
	out := []idgen.ID{}
	s = strings.TrimSpace(s)
	if s == "" || s == "[]" {
		return out
	}
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		p = strings.Trim(p, "\"")
		if p == "" {
			continue
		}
		id, err := idgen.Parse(p)
		if err != nil {
			continue
		}
		out = append(out, id)
	}
	return out
}
