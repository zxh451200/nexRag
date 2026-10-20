-- ragagent：Agent 与工具（含 MCP）。业务表 biz_rag_agent / biz_rag_tool。
CREATE TABLE biz_rag_agent (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  name VARCHAR(255) NOT NULL DEFAULT '',
  description TEXT,
  kind VARCHAR(16) NOT NULL DEFAULT 'tool',
  model VARCHAR(255) NOT NULL DEFAULT '',
  kb_ids TEXT,
  system_prompt TEXT,
  tools TEXT,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_agent_tenant ON biz_rag_agent (tenant_id);
CREATE TABLE biz_rag_tool (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  name VARCHAR(255) NOT NULL DEFAULT '',
  type VARCHAR(8) NOT NULL DEFAULT 'http',
  description TEXT,
  config TEXT,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_tool_tenant ON biz_rag_tool (tenant_id);