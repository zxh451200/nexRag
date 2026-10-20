-- 文档扩展（nexRag）：文档标签 / QA 对 / 标注 / 数据源，以及文档有效期列。仅建表与加列。
CREATE TABLE biz_rag_document_tag (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  document_id BIGINT NOT NULL,
  tag VARCHAR(64) NOT NULL,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_document_tag_doc ON biz_rag_document_tag (tenant_id, document_id);
CREATE INDEX idx_biz_rag_document_tag_tag ON biz_rag_document_tag (tenant_id, tag);
CREATE UNIQUE INDEX uk_biz_rag_document_tag ON biz_rag_document_tag (document_id, tag);
CREATE TABLE biz_rag_qa_pair (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  kb_id BIGINT NOT NULL,
  question VARCHAR(1024) NOT NULL,
  answer TEXT,
  source_doc_id BIGINT NOT NULL DEFAULT 0,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_qa_pair_kb ON biz_rag_qa_pair (tenant_id, kb_id);
CREATE TABLE biz_rag_annotation (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  message_id BIGINT NOT NULL DEFAULT 0,
  question VARCHAR(1024) NOT NULL,
  answer TEXT,
  corrected TEXT,
  status VARCHAR(16) NOT NULL DEFAULT 'pending',
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE TABLE biz_rag_sync_source (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  kb_id BIGINT NOT NULL,
  kind VARCHAR(32) NOT NULL,
  name VARCHAR(128) NOT NULL,
  config TEXT,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  status VARCHAR(16) NOT NULL DEFAULT 'idle',
  last_sync_at TIMESTAMP(3) NULL,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_sync_source_kb ON biz_rag_sync_source (tenant_id, kb_id);
ALTER TABLE biz_rag_document ADD COLUMN IF NOT EXISTS expire_at TIMESTAMP(3);