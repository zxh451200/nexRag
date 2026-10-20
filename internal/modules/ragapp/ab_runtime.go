package ragapp

import (
	"context"
	"encoding/json"
	"math/rand"
	"strconv"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"nextrag--git/pkg/idgen"
)

// abSelection 是一次灰度命中：TestID=0 表示应用当前没有运行中的实验。
type abSelection struct {
	TestID  idgen.ID
	Variant string // "a" / "b"，无实验时为空
	Config  map[string]any
}

// chooseVariant 返回该应用当前「运行中」的灰度实验与本次命中的变体；没有则返回零值。
// 变体按 50/50 随机命中（公开问答无稳定用户标识，故用随机分流）。
func (s *Service) chooseVariant(ctx context.Context, appID idgen.ID) abSelection {
	if appID == 0 {
		return abSelection{}
	}
	var t ABTest
	err := s.db.WithContext(ctx).
		Where("app_id = ? AND status = ?", int64(appID), ABStatusRunning).
		Order("id DESC").First(&t).Error
	if err != nil {
		return abSelection{}
	}
	variant := "a"
	if rand.Intn(2) == 1 {
		variant = "b"
	}
	raw := t.VariantA
	if variant == "b" {
		raw = t.VariantB
	}
	return abSelection{TestID: t.ID, Variant: variant, Config: parseVariant(raw)}
}

// parseVariant 解析变体 JSON；空或非法返回 nil（视为「无覆盖」）。
func parseVariant(raw string) map[string]any {
	raw = strings.TrimSpace(raw)
	if raw == "" || !json.Valid([]byte(raw)) {
		return nil
	}
	var m map[string]any
	if json.Unmarshal([]byte(raw), &m) != nil {
		return nil
	}
	return m
}

// abApply 把变体配置覆盖到应用默认参数上（systemPrompt / topk / workflowId）。
// 图版本灰度：变体里的 workflowId 非空且合法时替换本次运行的工作流。
func abApply(cfg map[string]any, systemPrompt string, topk int, wfID idgen.ID) (string, int, idgen.ID) {
	if cfg == nil {
		return systemPrompt, topk, wfID
	}
	if v, ok := cfg["systemPrompt"].(string); ok && strings.TrimSpace(v) != "" {
		systemPrompt = v
	}
	if n, ok := numOf(cfg["topk"]); ok && n > 0 {
		topk = n
	}
	if v, ok := cfg["workflowId"].(string); ok && strings.TrimSpace(v) != "" {
		if id, err := idgen.Parse(strings.TrimSpace(v)); err == nil && id != 0 {
			wfID = id
		}
	}
	return systemPrompt, topk, wfID
}

// numOf 把 JSON 里的数值（float64 / json.Number / string）转成 int。
func numOf(v any) (int, bool) {
	switch t := v.(type) {
	case float64:
		return int(t), true
	case int:
		return t, true
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return int(i), true
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(t)); err == nil {
			return n, true
		}
	}
	return 0, false
}

// abBucket 是单个变体的累计指标（存于 ab_test.result 的 JSON）。
type abBucket struct {
	Count     int64 `json:"count"`
	TotalLen  int64 `json:"totalLen"`
	TotalCite int64 `json:"totalCite"`
	Refusals  int64 `json:"refusals"`
}

// recordAB 累加一次命中到 ab_test.result（形如 {"a":{...},"b":{...}}）。
// 并发下用行锁读改写，失败静默（不影响问答主流程）。
func (s *Service) recordAB(ctx context.Context, testID idgen.ID, variant string, ansRunes, citeCount int, refused bool) {
	if testID == 0 || variant == "" {
		return
	}
	_ = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var t ABTest
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&t, "id = ?", int64(testID)).Error; err != nil {
			return err
		}
		buckets := map[string]*abBucket{}
		if raw := strings.TrimSpace(t.Result); raw != "" && json.Valid([]byte(raw)) {
			_ = json.Unmarshal([]byte(raw), &buckets)
		}
		b := buckets[variant]
		if b == nil {
			b = &abBucket{}
			buckets[variant] = b
		}
		b.Count++
		b.TotalLen += int64(ansRunes)
		b.TotalCite += int64(citeCount)
		if refused {
			b.Refusals++
		}
		out, err := json.Marshal(buckets)
		if err != nil {
			return err
		}
		return tx.Model(&ABTest{}).Where("id = ?", int64(testID)).Update("result", string(out)).Error
	})
}
