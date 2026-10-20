-- 数据源同步状态（nexRag）：给 biz_rag_sync_source 增加内容指纹与上次条目数。
-- 只增不改、无 DML。last_hash 存上次同步各条目的 {名称: sha256} JSON 映射（可空），
-- last_count 存上次同步抓到的条目总数。
ALTER TABLE biz_rag_sync_source ADD COLUMN IF NOT EXISTS last_hash TEXT;
ALTER TABLE biz_rag_sync_source ADD COLUMN IF NOT EXISTS last_count INTEGER NOT NULL DEFAULT 0;
