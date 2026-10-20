-- 知识库跨租户共享：biz_rag_kb_share。
-- tenant_id 为「提供方租户」（库的所属租户）；target_tenant_id 为被授权租户；permission 本期仅 read。
-- 只增不改、无 DML。同一库对同一目标租户唯一（uk_biz_rag_kb_share），重复共享走更新。
CREATE TABLE biz_rag_kb_share (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  kb_id BIGINT NOT NULL,
  target_tenant_id BIGINT NOT NULL,
  permission VARCHAR(16) NOT NULL,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  remark VARCHAR(255),
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE UNIQUE INDEX uk_biz_rag_kb_share ON biz_rag_kb_share (kb_id, target_tenant_id);
CREATE INDEX idx_biz_rag_kb_share_kb ON biz_rag_kb_share (kb_id);
CREATE INDEX idx_biz_rag_kb_share_target ON biz_rag_kb_share (target_tenant_id);