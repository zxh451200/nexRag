-- ragorch：定时触发器通用 cron 表达式（绝对下次触发时刻）。只增不改：给 biz_rag_trigger 增列。迁移里不写 DML。
ALTER TABLE biz_rag_trigger ADD COLUMN IF NOT EXISTS next_fire_at TIMESTAMP(3) NULL;