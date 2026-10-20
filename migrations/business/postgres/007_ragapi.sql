-- OpenAI 兼容对外 API 的 Key 与配额（nexRag ragapi）。用量表 biz_rag_usage_daily 由 012_ragusage 创建。
CREATE TABLE biz_rag_api_key (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  name VARCHAR(255) NOT NULL DEFAULT '',
  key_prefix VARCHAR(16) NOT NULL DEFAULT '',
  key_hash VARCHAR(64) NOT NULL,
  scopes VARCHAR(64) NOT NULL DEFAULT '',
  kb_ids TEXT,
  model VARCHAR(255) NOT NULL DEFAULT '',
  enabled BOOLEAN NOT NULL DEFAULT true,
  quota_daily INT NOT NULL DEFAULT 0,
  expire_at TIMESTAMP(3) NULL,
  last_used_at TIMESTAMP(3) NULL,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE UNIQUE INDEX uniq_biz_rag_api_key_hash ON biz_rag_api_key (key_hash);
CREATE INDEX idx_biz_rag_api_key_tenant ON biz_rag_api_key (tenant_id, enabled);

CREATE TABLE biz_rag_quota (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  scope VARCHAR(16) NOT NULL DEFAULT 'key',
  ref_id VARCHAR(64) NOT NULL DEFAULT '',
  daily_tokens BIGINT NOT NULL DEFAULT 0,
  daily_requests BIGINT NOT NULL DEFAULT 0,
  enabled BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_quota_tenant ON biz_rag_quota (tenant_id, scope, ref_id);
