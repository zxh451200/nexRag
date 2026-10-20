-- ragchat 归档：会话 / 消息分区归档（nexRag）。
-- 只增不改、无 DML：新增归档表，并给会话/消息表加 archived_at 标记列。
CREATE TABLE biz_rag_message_archive (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  conversation_id BIGINT NOT NULL,
  role VARCHAR(16) NOT NULL,
  content TEXT,
  citations TEXT,
  tokens INT NOT NULL DEFAULT 0,
  latency_ms INT NOT NULL DEFAULT 0,
  feedback VARCHAR(8) NOT NULL,
  feedback_comment VARCHAR(500) NOT NULL,
  guard_hit TEXT,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  archived_at TIMESTAMP(3) NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_message_archive_tenant ON biz_rag_message_archive (tenant_id, archived_at);
ALTER TABLE biz_rag_conversation ADD COLUMN IF NOT EXISTS archived_at TIMESTAMP(3) NULL;
ALTER TABLE biz_rag_message ADD COLUMN IF NOT EXISTS archived_at TIMESTAMP(3) NULL;