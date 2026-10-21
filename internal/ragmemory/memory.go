// Package ragmemory 提供「长期记忆」：跨会话记住用户背景，并在问答时按相关性召回注入提示词。
//
// 设计取舍：
//   - **不依赖大模型**：显式写入（「记住…」指令或管理接口）+ 关键词相关性召回（ragtext.Relevance），
//     因此在没有模型的环境也能用；不假装做「LLM 自动抽取」（那需要模型且不可测）。
//   - **不依赖向量库**：召回在控制面侧对候选集排序，规模可控（候选按用户最近 N 条截断）。
//   - 默认**不启用**注入（由调用方 NEXRAG_LONGTERM_MEMORY 控制），避免改变既有问答行为。
package ragmemory

import (
	"context"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	"nextrag--git/core/database"
	"nextrag--git/internal/ragcrypto"
	"nextrag--git/internal/ragtext"
	"nextrag--git/pkg/idgen"
)

// maxContentRunes 是单条记忆的内容上限（防止把整段对话塞进记忆）。
const maxContentRunes = 500

// recallCandidates 是召回时读取的候选条数上限（按最近更新截断）。
const recallCandidates = 200

// Memory 对应表 biz_rag_memory。
type Memory struct {
	database.TenantModel
	UserRef     string     `gorm:"column:user_ref"`
	Content     string     `gorm:"column:content"`
	ContentHash string     `gorm:"column:content_hash"`
	Tags        string     `gorm:"column:tags"`
	Source      string     `gorm:"column:source"`
	HitCount    int        `gorm:"column:hit_count"`
	ExpireAt    *time.Time `gorm:"column:expire_at"`
}

// TableName 指定表名。
func (Memory) TableName() string { return "biz_rag_memory" }

// Normalize 归一化：折叠空白。
func Normalize(s string) string { return strings.Join(strings.Fields(s), " ") }

// ContentHash 是内容的稳定指纹（小写归一化后的 sha256），用于「同一用户重复记住同一内容」幂等去重。
func ContentHash(s string) string {
	return ragcrypto.DigestHex([]byte(strings.ToLower(Normalize(s))))
}

// clipRunes 截断到 n 个字符（按 rune，避免截断半个多字节字符）。
func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// rememberPrefixes 是「显式记忆」的触发前缀（按长到短匹配）。
var rememberPrefixes = []string{"请记住", "帮我记住", "记住", "记一下", "牢记"}

// IsRememberCommand 报告 q 是否为显式记忆指令，并返回要记住的内容。
// 例：「记住：我叫张三」「请记住 项目代号是 Neptune」→ 命中并返回后半段。
func IsRememberCommand(q string) (string, bool) {
	t := strings.TrimSpace(q)
	for _, p := range rememberPrefixes {
		if !strings.HasPrefix(t, p) {
			continue
		}
		body := strings.TrimSpace(strings.TrimPrefix(t, p))
		body = strings.TrimLeft(body, "：:，,、。. ")
		body = Normalize(body)
		if body != "" {
			return clipRunes(body, maxContentRunes), true
		}
	}
	return "", false
}

// rankMemories 按与 query 的相关性排序：只保留 score>0，按 score 降序、同分按更新时间降序，取前 topK。
// 独立成纯函数便于单测（不碰数据库）。
func rankMemories(items []Memory, query string, topK int) []Memory {
	type scored struct {
		m     Memory
		score float64
	}
	ranked := make([]scored, 0, len(items))
	for _, m := range items {
		s := ragtext.Relevance(query, m.Content)
		if s <= 0 {
			continue
		}
		ranked = append(ranked, scored{m: m, score: s})
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return ranked[i].m.UpdatedAt.After(ranked[j].m.UpdatedAt)
	})
	if topK > 0 && len(ranked) > topK {
		ranked = ranked[:topK]
	}
	out := make([]Memory, len(ranked))
	for i := range ranked {
		out[i] = ranked[i].m
	}
	return out
}

// Service 是长期记忆业务层。
type Service struct{ db *gorm.DB }

// NewService 创建服务。
func NewService(db *gorm.DB) *Service { return &Service{db: db} }

// Remember 记住一条（按 (userRef, contentHash) 幂等：已存在则刷新标签 / 更新时间，不新增行）。
func (s *Service) Remember(ctx context.Context, userRef, content, tags, source string) (*Memory, error) {
	content = clipRunes(Normalize(content), maxContentRunes)
	if content == "" {
		return nil, nil
	}
	hash := ContentHash(content)
	var m Memory
	err := s.db.WithContext(ctx).Where("user_ref = ? AND content_hash = ?", userRef, hash).Limit(1).Find(&m).Error
	if err != nil {
		return nil, err
	}
	if m.ID != 0 {
		if strings.TrimSpace(tags) != "" {
			m.Tags = tags
		}
		if err := s.db.WithContext(ctx).Model(&Memory{}).Where("id = ?", int64(m.ID)).
			Update("tags", m.Tags).Error; err != nil {
			return nil, err
		}
		return &m, nil
	}
	m = Memory{UserRef: userRef, Content: content, ContentHash: hash, Tags: strings.TrimSpace(tags), Source: strings.TrimSpace(source)}
	if err := s.db.WithContext(ctx).Create(&m).Error; err != nil {
		return nil, err
	}
	return &m, nil
}

// Recall 返回与 question 最相关的记忆（至多 topK 条）；命中的记忆累加 hit_count（best-effort）。
func (s *Service) Recall(ctx context.Context, userRef, question string, topK int) ([]Memory, error) {
	if strings.TrimSpace(userRef) == "" || topK <= 0 {
		return nil, nil
	}
	now := time.Now().UTC()
	var rows []Memory
	err := s.db.WithContext(ctx).
		Where("user_ref = ? AND (expire_at IS NULL OR expire_at > ?)", userRef, now).
		Order("id DESC").Limit(recallCandidates).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	chosen := rankMemories(rows, question, topK)
	if len(chosen) == 0 {
		return nil, nil
	}
	ids := make([]int64, 0, len(chosen))
	for i := range chosen {
		ids = append(ids, int64(chosen[i].ID))
	}
	_ = s.db.WithContext(ctx).Model(&Memory{}).Where("id IN ?", ids).
		UpdateColumn("hit_count", gorm.Expr("hit_count + 1")).Error
	return chosen, nil
}

// List 分页列出某用户的记忆（keyword 为空时不过滤）。
func (s *Service) List(ctx context.Context, userRef, keyword string, page, pageSize int) ([]Memory, int64, error) {
	base := s.db.WithContext(ctx).Model(&Memory{})
	if u := strings.TrimSpace(userRef); u != "" {
		base = base.Where("user_ref = ?", u)
	}
	if kw := strings.TrimSpace(keyword); kw != "" {
		base = base.Where("content LIKE ?", "%"+kw+"%")
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Memory
	if err := base.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// Forget 删除指定记忆。
func (s *Service) Forget(ctx context.Context, ids []idgen.ID) error {
	if len(ids) == 0 {
		return nil
	}
	raw := make([]int64, len(ids))
	for i, v := range ids {
		raw[i] = int64(v)
	}
	return s.db.WithContext(ctx).Where("id IN ?", raw).Delete(&Memory{}).Error
}
