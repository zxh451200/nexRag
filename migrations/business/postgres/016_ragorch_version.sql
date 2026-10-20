-- 工作流版本快照：biz_rag_workflow_version（ragorch）。迁移里只建表，不写数据。
CREATE TABLE biz_rag_workflow_version (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  workflow_id BIGINT NOT NULL,
  version INT NOT NULL DEFAULT 0,
  graph TEXT NOT NULL,
  note VARCHAR(512) NOT NULL DEFAULT '',
  status VARCHAR(16) NOT NULL DEFAULT 'draft',
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE UNIQUE INDEX uk_biz_rag_workflow_version ON biz_rag_workflow_version (workflow_id, version);
CREATE INDEX idx_biz_rag_workflow_version_workflow ON biz_rag_workflow_version (workflow_id);