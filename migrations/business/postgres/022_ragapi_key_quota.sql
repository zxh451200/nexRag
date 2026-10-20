-- ragapi 单 key 每日配额计数：给 biz_rag_api_key 增加「当日已用」列（跨天自动重置）。
-- 背景：biz_rag_usage_daily 只按「天 + 来源 + 模型」聚合，没有 key 维度；此前 key.QuotaDaily
-- 拿租户汇总比对，导致新建 key 被历史租户用量误伤。这里把计数落在 key 行上，使配额语义真正落到单 key。
ALTER TABLE biz_rag_api_key ADD COLUMN IF NOT EXISTS used_day VARCHAR(10) NOT NULL DEFAULT '';
ALTER TABLE biz_rag_api_key ADD COLUMN IF NOT EXISTS used_requests BIGINT NOT NULL DEFAULT 0;
ALTER TABLE biz_rag_api_key ADD COLUMN IF NOT EXISTS used_tokens BIGINT NOT NULL DEFAULT 0;