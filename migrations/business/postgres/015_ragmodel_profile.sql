-- Embedding 接入配置：biz_rag_embedding_profile（ragmodel）。api_key 加密存储（enc:v1:）。迁移里只建表，不写数据。
CREATE TABLE biz_rag_embedding_profile (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  name VARCHAR(128) NOT NULL DEFAULT '',
  provider VARCHAR(32) NOT NULL DEFAULT '',
  model VARCHAR(128) NOT NULL DEFAULT '',
  dimension INT NOT NULL DEFAULT 0,
  base_url VARCHAR(255) NOT NULL DEFAULT '',
  api_key TEXT NOT NULL,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_embedding_profile_tenant ON biz_rag_embedding_profile (tenant_id, enabled);