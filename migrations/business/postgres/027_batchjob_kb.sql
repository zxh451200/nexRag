-- ragops 批量问答：给 biz_rag_batch_job 增 kb_ids（该任务检索的目标知识库，JSON 数组文本；空 = 不限）。
-- 背景：批量问答此前不携带知识库，恒走「无依据」兜底；补列后 RunBatchJob 会按 kbIds 检索。
-- 只增不改：给 biz_rag_batch_job 增列。迁移里不写 DML。
ALTER TABLE biz_rag_batch_job ADD COLUMN IF NOT EXISTS kb_ids TEXT;