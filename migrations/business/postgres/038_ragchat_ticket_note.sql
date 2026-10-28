-- 人工坐席内部备注 / 评论协作（nexRag）：工单维度的内部备注（终端用户不可见，独立于会话消息）。
-- 只增不改：新表；不写 INSERT/UPDATE/DELETE。
CREATE TABLE biz_rag_ticket_note (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  ticket_id BIGINT NOT NULL,
  author_id BIGINT NOT NULL DEFAULT 0,
  author_name VARCHAR(128) NOT NULL DEFAULT '',
  content VARCHAR(2000) NOT NULL,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_ticket_note_ticket ON biz_rag_ticket_note (tenant_id, ticket_id);
