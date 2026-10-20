-- 站内智能问答：会话 / 消息 / 提示词模板 / 转人工工单（nexRag）。
-- 迁移里只建表，不写数据。
CREATE TABLE biz_rag_conversation (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  title VARCHAR(255) NOT NULL DEFAULT '',
  kb_ids TEXT,
  app_id BIGINT NOT NULL DEFAULT 0,
  user_id BIGINT NOT NULL DEFAULT 0,
  message_count INT NOT NULL DEFAULT 0,
  status VARCHAR(16) NOT NULL DEFAULT 'active',
  last_message_at TIMESTAMP(3) NULL,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_conversation_user ON biz_rag_conversation (tenant_id, user_id, status);

CREATE TABLE biz_rag_message (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  conversation_id BIGINT NOT NULL,
  role VARCHAR(16) NOT NULL,
  content TEXT,
  citations TEXT,
  tokens INT NOT NULL DEFAULT 0,
  latency_ms INT NOT NULL DEFAULT 0,
  feedback VARCHAR(8) NOT NULL DEFAULT '',
  guard_hit TEXT,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_message_conversation ON biz_rag_message (conversation_id);

CREATE TABLE biz_rag_prompt_template (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  name VARCHAR(255) NOT NULL,
  scene VARCHAR(64) NOT NULL DEFAULT '',
  system_prompt TEXT,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_prompt_template_tenant ON biz_rag_prompt_template (tenant_id, scene);

CREATE TABLE biz_rag_ticket (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  conversation_id BIGINT NOT NULL,
  question TEXT,
  status VARCHAR(16) NOT NULL DEFAULT 'open',
  assignee_id BIGINT NOT NULL DEFAULT 0,
  channel VARCHAR(32) NOT NULL DEFAULT 'web',
  note TEXT,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_ticket_tenant ON biz_rag_ticket (tenant_id, status);