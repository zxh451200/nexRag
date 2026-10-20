-- 业务表 ragorch：通用编排 DAG 工作流（定义 / 运行 / 节点运行）。迁移里只建表，不写数据。
CREATE TABLE biz_rag_workflow (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  name VARCHAR(255) NOT NULL DEFAULT '',
  description TEXT NOT NULL,
  graph TEXT NOT NULL,
  version INT NOT NULL DEFAULT 1,
  status VARCHAR(16) NOT NULL DEFAULT 'draft',
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_workflow_tenant ON biz_rag_workflow (tenant_id);
CREATE TABLE biz_rag_workflow_run (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  workflow_id BIGINT NOT NULL,
  status VARCHAR(16) NOT NULL DEFAULT 'pending',
  inputs TEXT NOT NULL,
  outputs TEXT NOT NULL,
  error TEXT NOT NULL,
  started_at TIMESTAMP(3) NULL,
  finished_at TIMESTAMP(3) NULL,
  elapsed_ms INT NOT NULL DEFAULT 0,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_workflow_run_tenant ON biz_rag_workflow_run (tenant_id);
CREATE INDEX idx_biz_rag_workflow_run_workflow ON biz_rag_workflow_run (workflow_id);
CREATE TABLE biz_rag_workflow_node_run (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  run_id BIGINT NOT NULL,
  node_id VARCHAR(64) NOT NULL DEFAULT '',
  node_type VARCHAR(32) NOT NULL DEFAULT '',
  status VARCHAR(16) NOT NULL DEFAULT 'pending',
  input TEXT NOT NULL,
  output TEXT NOT NULL,
  error TEXT NOT NULL,
  elapsed_ms INT NOT NULL DEFAULT 0,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_workflow_node_run_tenant ON biz_rag_workflow_node_run (tenant_id);
CREATE INDEX idx_biz_rag_workflow_node_run_run ON biz_rag_workflow_node_run (run_id);
