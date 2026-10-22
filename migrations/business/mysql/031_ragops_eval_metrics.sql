-- ragops：离线评测质量指标（RAGAS 风格，自包含）。只增不改：给 biz_rag_eval_run 增 4 列。迁移里不写 DML。
ALTER TABLE biz_rag_eval_run
  ADD COLUMN avg_faithfulness DOUBLE NOT NULL DEFAULT 0,
  ADD COLUMN avg_context_recall DOUBLE NOT NULL DEFAULT 0,
  ADD COLUMN avg_context_precision DOUBLE NOT NULL DEFAULT 0,
  ADD COLUMN avg_answer_relevancy DOUBLE NOT NULL DEFAULT 0;