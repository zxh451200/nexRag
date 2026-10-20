-- 本地引擎（native）存储：biz_rag_engine_dataset / _document / _chunk（nexRag 无 Docker 起步路径）。
-- 这是「引擎侧基础设施表」：主键为应用侧雪花 ID，按全局唯一 dataset_id 隔离，不带 tenant_id
-- （租户边界由控制面 biz_rag_kb 保证），故定时任务 / 公开接口等无租户上下文的链路也能读写。
-- 只增不改、无 DML。
CREATE TABLE biz_rag_engine_dataset (
  id BIGINT NOT NULL,
  name VARCHAR(255) NOT NULL DEFAULT '',
  description TEXT,
  chunk_method VARCHAR(64) NOT NULL DEFAULT '',
  chunk_token_num INT NOT NULL DEFAULT 0,
  similarity DOUBLE PRECISION NOT NULL DEFAULT 0,
  vector_weight DOUBLE PRECISION NOT NULL DEFAULT 0,
  embedding_model VARCHAR(255) NOT NULL DEFAULT '',
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);

CREATE TABLE biz_rag_engine_document (
  id BIGINT NOT NULL,
  dataset_id BIGINT NOT NULL,
  biz_doc_id VARCHAR(64) NOT NULL DEFAULT '',
  name VARCHAR(500) NOT NULL DEFAULT '',
  filename VARCHAR(500) NOT NULL DEFAULT '',
  content_type VARCHAR(150) NOT NULL DEFAULT '',
  status VARCHAR(16) NOT NULL DEFAULT 'pending',
  progress DOUBLE PRECISION NOT NULL DEFAULT 0,
  chunk_count INT NOT NULL DEFAULT 0,
  last_error VARCHAR(500) NOT NULL DEFAULT '',
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_engine_document_dataset ON biz_rag_engine_document (dataset_id);

CREATE TABLE biz_rag_engine_chunk (
  id BIGINT NOT NULL,
  dataset_id BIGINT NOT NULL,
  document_id BIGINT NOT NULL,
  idx INT NOT NULL DEFAULT 0,
  content TEXT,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_engine_chunk_dataset ON biz_rag_engine_chunk (dataset_id);
CREATE INDEX idx_biz_rag_engine_chunk_document ON biz_rag_engine_chunk (document_id);