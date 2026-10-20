-- 知识库文档：biz_rag_document（nexRag M1）。上传后送引擎解析，追踪解析进度。
CREATE TABLE biz_rag_document (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  kb_id BIGINT NOT NULL,
  title VARCHAR(500) NOT NULL,
  filename VARCHAR(500) NOT NULL DEFAULT '',
  content_type VARCHAR(150) NOT NULL DEFAULT '',
  size BIGINT NOT NULL DEFAULT 0,
  content_hash VARCHAR(64) NOT NULL DEFAULT '',
  version INT NOT NULL DEFAULT 1,
  engine_doc_id VARCHAR(128) NOT NULL DEFAULT '',
  status VARCHAR(16) NOT NULL DEFAULT 'pending',
  progress DOUBLE PRECISION NOT NULL DEFAULT 0,
  chunk_count INT NOT NULL DEFAULT 0,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  last_error VARCHAR(500) NOT NULL DEFAULT '',
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_document_kb ON biz_rag_document (tenant_id, kb_id);
CREATE INDEX idx_biz_rag_document_status ON biz_rag_document (tenant_id, status);
CREATE INDEX idx_biz_rag_document_hash ON biz_rag_document (tenant_id, content_hash);