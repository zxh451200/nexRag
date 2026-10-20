// Package ragdoclive 判定「业务文档当前是否仍然有效」，供各条检索链路统一过滤：
// 文档一旦设了 expire_at 且已过期，就不应再被检索命中。
//
// 背景：expire_at 此前只在列表查询里按 expired 过滤，检索（页面检索 / 问答流水线 / 工作流
// 知识检索节点）仍会返回过期文档的内容，属「文档生命周期」未闭环。本包把该过滤下沉到检索出口，
// 三处调用点（ragkb.Retrieve、ragpipeline.retrieveFused、ragorch knowledge-retrieval）
// 共用同一实现，行为一致。
//
// 只依赖 gorm 与业务表名，不 import 具体模块，避免 ragkb / ragpipeline / ragorch 互相耦合。
package ragdoclive

import (
	"context"
	"time"

	"gorm.io/gorm"

	"nextrag--git/internal/ragengine"
)

// ExpiredEngineDocIDs 返回给定「引擎文档 id」中已过期的集合：
// 出现在 biz_rag_document 且 expire_at 非空且早于 now 的引擎文档 id（该表为硬删除，无 deleted_at 列）。
//
// 未出现在业务文档表里的 id 不视为过期（引擎直连文档、或已由引擎侧清理的文档不误伤）。
func ExpiredEngineDocIDs(ctx context.Context, db *gorm.DB, engineDocIDs []string) (map[string]struct{}, error) {
	out := make(map[string]struct{})
	if db == nil {
		return out, nil
	}
	ids := make([]string, 0, len(engineDocIDs))
	seen := make(map[string]struct{}, len(engineDocIDs))
	for _, id := range engineDocIDs {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct {
		EngineDocID string `gorm:"column:engine_doc_id"`
	}
	if err := db.WithContext(ctx).
		Table("biz_rag_document").
		Select("engine_doc_id").
		Where("engine_doc_id IN ? AND expire_at IS NOT NULL AND expire_at < ?", ids, time.Now()).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r.EngineDocID != "" {
			out[r.EngineDocID] = struct{}{}
		}
	}
	return out, nil
}

// FilterChunks 返回剔除「过期文档」命中后的分块（保持原有顺序）。
func FilterChunks(ctx context.Context, db *gorm.DB, chunks []ragengine.Chunk) ([]ragengine.Chunk, error) {
	if len(chunks) == 0 {
		return chunks, nil
	}
	ids := make([]string, 0, len(chunks))
	for _, c := range chunks {
		ids = append(ids, c.DocumentID)
	}
	expired, err := ExpiredEngineDocIDs(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	if len(expired) == 0 {
		return chunks, nil
	}
	out := make([]ragengine.Chunk, 0, len(chunks))
	for _, c := range chunks {
		if _, bad := expired[c.DocumentID]; bad {
			continue
		}
		out = append(out, c)
	}
	return out, nil
}
