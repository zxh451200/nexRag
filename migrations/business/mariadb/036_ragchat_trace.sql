-- 回答级链路 trace（nexRag）：给 biz_rag_message 增 trace（查询理解/检索命中/生成阶段/耗时的 JSON）。
-- 只增不改：不写 INSERT/UPDATE/DELETE。
ALTER TABLE biz_rag_message ADD COLUMN trace LONGTEXT NULL;
