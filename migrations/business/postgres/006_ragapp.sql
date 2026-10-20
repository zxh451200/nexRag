-- AI 应用：应用 / 发布 / 合规标识 / 灰度实验（nexRag ragapp）。迁移里只建表，不写数据。
CREATE TABLE biz_rag_app (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  name VARCHAR(255) NOT NULL DEFAULT '',
  description TEXT,
  mode VARCHAR(16) NOT NULL DEFAULT 'simple',
  kb_ids TEXT,
  system_prompt TEXT,
  model VARCHAR(255) NOT NULL DEFAULT '',
  topk INT NOT NULL DEFAULT 0,
  workflow_id BIGINT NOT NULL DEFAULT 0,
  greeting TEXT,
  enabled BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_app_tenant ON biz_rag_app (tenant_id, enabled);

CREATE TABLE biz_rag_app_publish (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  app_id BIGINT NOT NULL,
  token VARCHAR(64) NOT NULL,
  channel VARCHAR(16) NOT NULL DEFAULT 'web',
  enabled BOOLEAN NOT NULL DEFAULT true,
  expire_at TIMESTAMP(3) NULL,
  visit_count INT NOT NULL DEFAULT 0,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE UNIQUE INDEX uniq_biz_rag_app_publish_token ON biz_rag_app_publish (token);
CREATE INDEX idx_biz_rag_app_publish_app ON biz_rag_app_publish (tenant_id, app_id);

CREATE TABLE biz_rag_compliance_profile (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  name VARCHAR(255) NOT NULL DEFAULT '',
  ai_label_enabled BOOLEAN NOT NULL DEFAULT true,
  label_text VARCHAR(255) NOT NULL DEFAULT '',
  watermark BOOLEAN NOT NULL DEFAULT false,
  enabled BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_compliance_tenant ON biz_rag_compliance_profile (tenant_id, enabled);

CREATE TABLE biz_rag_ab_test (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  name VARCHAR(255) NOT NULL DEFAULT '',
  app_id BIGINT NOT NULL DEFAULT 0,
  variant_a TEXT,
  variant_b TEXT,
  metric VARCHAR(64) NOT NULL DEFAULT '',
  status VARCHAR(16) NOT NULL DEFAULT 'draft',
  result TEXT,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_ab_test_tenant ON biz_rag_ab_test (tenant_id, status);
