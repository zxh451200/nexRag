-- GraphRAG 轻量版（nexRag）：知识库实体 / 关系（按 native 引擎分块启发式抽取）。
-- 只增不改：新表；不写 DML。
CREATE TABLE biz_rag_graph_entity (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  kb_id BIGINT NOT NULL,
  name VARCHAR(200) NOT NULL,
  norm VARCHAR(200) NOT NULL,
  type VARCHAR(32) NOT NULL DEFAULT 'term',
  mentions INTEGER NOT NULL DEFAULT 0,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id),
  CONSTRAINT uk_biz_rag_graph_entity UNIQUE (tenant_id, kb_id, norm)
);
CREATE INDEX idx_biz_rag_graph_entity_kb ON biz_rag_graph_entity (tenant_id, kb_id);

CREATE TABLE biz_rag_graph_relation (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  kb_id BIGINT NOT NULL,
  source_norm VARCHAR(200) NOT NULL,
  target_norm VARCHAR(200) NOT NULL,
  source_name VARCHAR(200) NOT NULL,
  target_name VARCHAR(200) NOT NULL,
  relation VARCHAR(64) NOT NULL DEFAULT 'co_occurs',
  weight INTEGER NOT NULL DEFAULT 1,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id),
  CONSTRAINT uk_biz_rag_graph_relation UNIQUE (tenant_id, kb_id, source_norm, target_norm, relation)
);
CREATE INDEX idx_biz_rag_graph_relation_kb ON biz_rag_graph_relation (tenant_id, kb_id);
