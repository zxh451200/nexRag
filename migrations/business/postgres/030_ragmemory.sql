-- 长期记忆：biz_rag_memory 存「跨会话的用户背景」（会话记忆之外的长期记忆）。
-- 去重键 = (tenant_id, user_ref, content_hash)：同一用户重复「记住」同一内容幂等；
-- 召回按相关性（ragtext.Relevance）在控制面侧排序，无需额外向量库。
-- 仅建表，不含 DML（migrations 约定）。
CREATE TABLE biz_rag_memory (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  user_ref VARCHAR(128) NOT NULL DEFAULT '',
  content TEXT,
  content_hash VARCHAR(64) NOT NULL DEFAULT '',
  tags VARCHAR(255) NOT NULL DEFAULT '',
  source VARCHAR(64) NOT NULL DEFAULT '',
  hit_count INTEGER NOT NULL DEFAULT 0,
  expire_at TIMESTAMP(3) NULL,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE UNIQUE INDEX uk_biz_rag_memory ON biz_rag_memory (tenant_id, user_ref, content_hash);
CREATE INDEX idx_biz_rag_memory_user ON biz_rag_memory (tenant_id, user_ref);