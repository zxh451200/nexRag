-- ragchat：把「该回答对应的用户问题 + 最高检索分」落到消息行，供 ragops 知识缺口分析（低分 / 未命中）。
-- 背景：ragops.AnalyzeGaps 此前查询 biz_rag_message 的 question / score 列，但该表并无这两列 → 自动缺口分析恒定拿不到数据。
-- 只增不改：给 biz_rag_message 增列。迁移里不写 DML。
ALTER TABLE biz_rag_message ADD COLUMN IF NOT EXISTS question VARCHAR(512) NOT NULL DEFAULT '';
ALTER TABLE biz_rag_message ADD COLUMN IF NOT EXISTS top_score DOUBLE PRECISION NOT NULL DEFAULT 0;