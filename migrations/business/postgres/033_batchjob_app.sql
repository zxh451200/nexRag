-- ragops 批量问答：给 biz_rag_batch_job 增 app_id（可选：改为按「应用 ragapp」的检索 / 提示词 / 工作流问答；0 = 未绑定，沿用 kb_ids）。只增不改：给 biz_rag_batch_job 增列。迁移里不写 DML。
ALTER TABLE biz_rag_batch_job ADD COLUMN IF NOT EXISTS app_id BIGINT;
