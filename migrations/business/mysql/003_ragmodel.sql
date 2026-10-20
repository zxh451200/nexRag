-- 模型与引擎接入配置：biz_rag_model（nexRag M0）。api_key 加密存储（enc:v1:）。
CREATE TABLE biz_rag_model (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  kind VARCHAR(32) NOT NULL,
  name VARCHAR(255) NOT NULL,
  provider VARCHAR(64) NOT NULL DEFAULT '',
  base_url VARCHAR(500) NOT NULL DEFAULT '',
  model VARCHAR(255) NOT NULL DEFAULT '',
  api_key VARCHAR(2000) NOT NULL DEFAULT '',
  dimension INT NOT NULL DEFAULT 0,
  enabled TINYINT(1) NOT NULL DEFAULT 1,
  is_default TINYINT(1) NOT NULL DEFAULT 0,
  created_at DATETIME(3) NOT NULL,
  updated_at DATETIME(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_model_kind ON biz_rag_model (tenant_id, kind, enabled);