// Package ragmention 解析协作文本里的 @ 提及，并把「有人提到了你」投递到框架的站内消息中心
// （modules/message：顶栏铃铛、/message 页、SSE 实时提醒都已由框架提供，这里只负责解析与发信，
// 不再自建第二套收件箱）。
package ragmention

import (
	"context"
	"strings"
	"unicode"

	"gorm.io/gorm"

	"nextrag--git/core/tenant"
	"nextrag--git/pkg/idgen"
)

const (
	// MaxMentions 是一段文本里最多解析多少个 @ 提及（防止刷量）。
	MaxMentions = 20
	// MaxRecipients 是一段文本最多通知的人数。
	MaxRecipients = 50
	// MaxContentRunes 是消息正文保留的字符数。
	MaxContentRunes = 400
)

// Notifier 将一条消息发给多个收件人（由调用方注入，通常包一层 message.Service.Send）。
type Notifier func(ctx context.Context, to []idgen.ID, title, content, link string) error

// isNameRune 判断字符是否属于用户名/昵称允许的字符（含 CJK 字母、数字、下划线、点、连字符）。
// 用 Unicode 类别而不是 \w，是因为中文昵称（@张三）是最常见写法。
func isNameRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '.' || r == '-'
}

// Tokens 返回文本里被 @ 的名字，去重保序，最多 MaxMentions 个。
// 前一个字符也是名字字符时不算提及（避免把 a@b.com 的域名当成 @b.com）。
func Tokens(text string) []string {
	if !strings.ContainsRune(text, '@') {
		return nil
	}
	r := []rune(text)
	out := make([]string, 0, 4)
	seen := make(map[string]bool, 4)
	for i := 0; i < len(r); i++ {
		if r[i] != '@' || (i > 0 && isNameRune(r[i-1])) {
			continue
		}
		j := i + 1
		for j < len(r) && isNameRune(r[j]) {
			j++
		}
		name := strings.Trim(string(r[i+1:j]), "_.-")
		i = j - 1
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
		if len(out) >= MaxMentions {
			break
		}
	}
	return out
}

// ClipRunes 按字符截断，避免多字节字符被截半。
func ClipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

type userRow struct {
	ID int64 `gorm:"column:id"`
}

// Recipients 在当前租户的 sys_user 里按用户名/昵称精确匹配这些名字，排除发起人自己。
// sys_user 走原生 SQL（不经过模型），所以租户与软删除条件要自己带上；只取在职可用的用户。
func Recipients(ctx context.Context, db *gorm.DB, names []string, actorID idgen.ID) ([]idgen.ID, error) {
	if db == nil || len(names) == 0 {
		return nil, nil
	}
	tid, ok := tenant.From(ctx)
	if !ok {
		return nil, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(names)), ",")
	sql := "SELECT id FROM sys_user" +
		" WHERE tenant_id = ? AND deleted_at IS NULL AND status = '1' AND id <> ?" +
		" AND (username IN (" + ph + ") OR nickname IN (" + ph + "))"
	args := make([]any, 0, 2+2*len(names))
	args = append(args, int64(tid), int64(actorID))
	for _, n := range names {
		args = append(args, n)
	}
	for _, n := range names {
		args = append(args, n)
	}
	var rows []userRow
	if err := db.WithContext(ctx).Raw(sql, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]idgen.ID, 0, len(rows))
	seen := make(map[int64]bool, len(rows))
	for _, r := range rows {
		if r.ID == 0 || seen[r.ID] {
			continue
		}
		seen[r.ID] = true
		out = append(out, idgen.ID(r.ID))
		if len(out) >= MaxRecipients {
			break
		}
	}
	return out, nil
}

// Notify 解析 text 里的 @ 提及并给命中的用户各发一条站内消息，返回实际通知的人数。
// 通知是协作内容的附属动作：解析或发信失败都不应让主操作失败，所以只回报数、不上抛错误。
func Notify(ctx context.Context, db *gorm.DB, send Notifier, actorID idgen.ID, actorName, text, title, link string) int {
	if send == nil {
		return 0
	}
	names := Tokens(text)
	if len(names) == 0 {
		return 0
	}
	to, err := Recipients(ctx, db, names, actorID)
	if err != nil || len(to) == 0 {
		return 0
	}
	name := strings.TrimSpace(actorName)
	content := text
	if name != "" {
		content = name + ": " + text
	}
	content = ClipRunes(content, MaxContentRunes)
	if err := send(ctx, to, ClipRunes(title, 200), content, ClipRunes(link, 500)); err != nil {
		return 0
	}
	return len(to)
}
