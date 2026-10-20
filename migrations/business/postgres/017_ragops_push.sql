-- ragops：主动推送订阅（Webhook / IM / 邮件 / 短信）。业务表 biz_rag_push_subscription。
CREATE TABLE biz_rag_push_subscription (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  app_id BIGINT NOT NULL DEFAULT 0,
  channel VARCHAR(32) NOT NULL DEFAULT 'webhook',
  name VARCHAR(128) NOT NULL DEFAULT '',
  target VARCHAR(512) NOT NULL DEFAULT '',
  event VARCHAR(32) NOT NULL DEFAULT 'answer',
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_push_sub_tenant ON biz_rag_push_subscription (tenant_id);
CREATE INDEX idx_biz_rag_push_sub_app ON biz_rag_push_subscription (tenant_id, app_id);
CREATE INDEX idx_biz_rag_push_sub_event ON biz_rag_push_subscription (tenant_id, event);