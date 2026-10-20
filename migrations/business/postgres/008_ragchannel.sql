-- IM 渠道接入（nexRag）：渠道配置 biz_rag_channel（secret 加密存储 enc:v1:）、渠道绑定
-- biz_rag_channel_binding、外部用户 biz_rag_channel_user、消息流水 biz_rag_channel_message。
-- 迁移只建表，不写数据。
CREATE TABLE biz_rag_channel (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  name VARCHAR(255) NOT NULL DEFAULT '',
  provider VARCHAR(32) NOT NULL DEFAULT '',
  app_id VARCHAR(128) NOT NULL DEFAULT '',
  agent_id VARCHAR(128) NOT NULL DEFAULT '',
  secret TEXT,
  token VARCHAR(128) NOT NULL DEFAULT '',
  aes_key TEXT,
  encoding_aes_key VARCHAR(128) NOT NULL DEFAULT '',
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  config TEXT,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_channel_provider ON biz_rag_channel (tenant_id, provider, enabled);

CREATE TABLE biz_rag_channel_binding (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  channel_id BIGINT NOT NULL,
  app_id BIGINT NOT NULL DEFAULT 0,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_channel_binding_ch ON biz_rag_channel_binding (tenant_id, channel_id, enabled);

CREATE TABLE biz_rag_channel_user (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  channel_id BIGINT NOT NULL,
  external_user_id VARCHAR(128) NOT NULL DEFAULT '',
  nickname VARCHAR(128) NOT NULL DEFAULT '',
  bound_user_id BIGINT NOT NULL DEFAULT 0,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_channel_user_ch ON biz_rag_channel_user (tenant_id, channel_id, external_user_id);

CREATE TABLE biz_rag_channel_message (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  channel_id BIGINT NOT NULL,
  external_user_id VARCHAR(128) NOT NULL DEFAULT '',
  direction VARCHAR(8) NOT NULL DEFAULT '',
  content TEXT,
  msg_id VARCHAR(128) NOT NULL DEFAULT '',
  status VARCHAR(16) NOT NULL DEFAULT '',
  reply TEXT,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_channel_message_ch ON biz_rag_channel_message (tenant_id, channel_id, direction);
CREATE INDEX idx_biz_rag_channel_message_msg ON biz_rag_channel_message (tenant_id, msg_id);