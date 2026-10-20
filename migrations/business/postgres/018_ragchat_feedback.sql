-- ragchat：消息反馈备注。只增不改：给 biz_rag_message 增列。迁移里不写 DML。
ALTER TABLE biz_rag_message ADD COLUMN IF NOT EXISTS feedback_comment VARCHAR(500) NOT NULL DEFAULT '';