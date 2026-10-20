// Package ragusage 记录与汇总 AI 用量（按“天 + 来源 + 模型”聚合），供 ragapi / ragops 共用。
// 表 biz_rag_usage_daily，见 migrations/business/<engine>/012_ragusage.sql。
package ragusage

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"nextrag--git/core/database"
)

// Daily 是按“天 + 来源 + 模型”聚合的用量行；表 biz_rag_usage_daily。
type Daily struct {
	database.TenantModel
	Day              string `gorm:"column:day" json:"day"`
	Source           string `gorm:"column:source" json:"source"`
	Model            string `gorm:"column:model" json:"model"`
	Requests         int64  `gorm:"column:requests" json:"requests"`
	PromptTokens     int64  `gorm:"column:prompt_tokens" json:"promptTokens"`
	CompletionTokens int64  `gorm:"column:completion_tokens" json:"completionTokens"`
	TotalTokens      int64  `gorm:"column:total_tokens" json:"totalTokens"`
}

// TableName 指定表名。
func (Daily) TableName() string { return "biz_rag_usage_daily" }

// Usage 是一次调用的用量。
type Usage struct {
	Source           string
	Model            string
	Requests         int64
	PromptTokens     int64
	CompletionTokens int64
	TotalTokens      int64
	Day              string // 空则取今天（本地时区）
}

// Estimate 估算一段文本的 token 数（中文按 2 字一个 token 粗估，仅用于无 usage 返回时的兜底）。
func Estimate(text string) int {
	n := len([]rune(strings.TrimSpace(text)))
	if n == 0 {
		return 0
	}
	return (n + 1) / 2
}

// Record 累加一条用量（按 天 + 来源 + 模型 upsert）。
func Record(ctx context.Context, db *gorm.DB, u Usage) error {
	day := strings.TrimSpace(u.Day)
	if day == "" {
		day = time.Now().Format("2006-01-02")
	}
	src := strings.TrimSpace(u.Source)
	if src == "" {
		src = "unknown"
	}
	model := strings.TrimSpace(u.Model)
	reqs := u.Requests
	if reqs == 0 {
		reqs = 1
	}
	total := u.TotalTokens
	if total == 0 {
		total = u.PromptTokens + u.CompletionTokens
	}
	row := Daily{
		Day: day, Source: src, Model: model, Requests: reqs,
		PromptTokens: u.PromptTokens, CompletionTokens: u.CompletionTokens, TotalTokens: total,
	}
	return db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "tenant_id"}, {Name: "day"}, {Name: "source"}, {Name: "model"}},
		DoUpdates: clause.Assignments(map[string]any{
			"requests":          gorm.Expr("requests + ?", reqs),
			"prompt_tokens":     gorm.Expr("prompt_tokens + ?", u.PromptTokens),
			"completion_tokens": gorm.Expr("completion_tokens + ?", u.CompletionTokens),
			"total_tokens":      gorm.Expr("total_tokens + ?", total),
			"updated_at":        time.Now(),
		}),
	}).Create(&row).Error
}

// QueryRange 返回 [start, end] 闭区间内（按天字符串比较）的用量行，按天倒序。
func QueryRange(ctx context.Context, db *gorm.DB, start, end string) ([]Daily, error) {
	base := db.WithContext(ctx).Model(&Daily{})
	if strings.TrimSpace(start) != "" {
		base = base.Where("day >= ?", strings.TrimSpace(start))
	}
	if strings.TrimSpace(end) != "" {
		base = base.Where("day <= ?", strings.TrimSpace(end))
	}
	var rows []Daily
	if err := base.Order("day DESC, source ASC, model ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// Sum 汇总一个用量集合。
type Sum struct {
	Requests         int64 `json:"requests"`
	PromptTokens     int64 `json:"promptTokens"`
	CompletionTokens int64 `json:"completionTokens"`
	TotalTokens      int64 `json:"totalTokens"`
}

// SumRows 汇总一组用量行。
func SumRows(rows []Daily) Sum {
	var s Sum
	for i := range rows {
		s.Requests += rows[i].Requests
		s.PromptTokens += rows[i].PromptTokens
		s.CompletionTokens += rows[i].CompletionTokens
		s.TotalTokens += rows[i].TotalTokens
	}
	return s
}
