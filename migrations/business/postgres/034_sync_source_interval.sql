-- biz_rag_sync_source interval_sec (nexRag)：为数据源单独配置同步间隔（秒），默认 86400。
-- 只增不改：不写 INSERT/UPDATE/DELETE，仅 ALTER TABLE ADD COLUMN。

ALTER TABLE biz_rag_sync_source ADD COLUMN interval_sec INTEGER NOT NULL DEFAULT 86400;
