-- ragorch 触发器：定时 / Webhook / 事件触发工作流（nexRag）。
-- 只增不改、无 DML：新增触发器与触发记录表。
CREATE TABLE biz_rag_trigger (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  name VARCHAR(255) NOT NULL,
  kind VARCHAR(16) NOT NULL,
  cron VARCHAR(64) NOT NULL,
  interval_sec INT NOT NULL DEFAULT 0,
  event VARCHAR(64) NOT NULL,
  target BIGINT NOT NULL DEFAULT 0,
  question TEXT,
  secret VARCHAR(128) NOT NULL,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  last_fired_at TIMESTAMP(3) NULL,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_trigger_tenant ON biz_rag_trigger (tenant_id, kind, enabled);

CREATE TABLE biz_rag_trigger_log (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  trigger_id BIGINT NOT NULL,
  kind VARCHAR(16) NOT NULL,
  source VARCHAR(32) NOT NULL,
  status VARCHAR(16) NOT NULL,
  message TEXT,
  fired_at TIMESTAMP(3) NULL,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_trigger_log_trigger ON biz_rag_trigger_log (trigger_id);