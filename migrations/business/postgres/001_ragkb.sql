-- 知识库：biz_rag_kb（nexRag M1）。每个知识库在引擎侧对应一个 dataset。
CREATE TABLE biz_rag_kb (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  name VARCHAR(255) NOT NULL,
  description TEXT,
  engine_dataset_id VARCHAR(128) NOT NULL DEFAULT '',
  embedding_model VARCHAR(255) NOT NULL DEFAULT '',
  chunk_method VARCHAR(64) NOT NULL DEFAULT '',
  chunk_token_num INT NOT NULL DEFAULT 0,
  similarity DOUBLE PRECISION NOT NULL DEFAULT 0,
  vector_weight DOUBLE PRECISION NOT NULL DEFAULT 0,
  doc_count INT NOT NULL DEFAULT 0,
  status VARCHAR(16) NOT NULL DEFAULT 'pending',
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_kb_tenant ON biz_rag_kb (tenant_id, status);