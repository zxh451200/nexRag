-- 知识库成员（ACL）：biz_rag_kb_member。主体可为用户 / 角色 / 部门，角色分 owner / editor / viewer。
CREATE TABLE biz_rag_kb_member (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  kb_id BIGINT NOT NULL,
  subject_type VARCHAR(16) NOT NULL,
  subject_id BIGINT NOT NULL,
  role VARCHAR(16) NOT NULL,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE UNIQUE INDEX uk_biz_rag_kb_member ON biz_rag_kb_member (kb_id, subject_type, subject_id);
CREATE INDEX idx_biz_rag_kb_member_kb ON biz_rag_kb_member (kb_id);

-- 知识库 / 文档审批：biz_rag_approval。动作 publish / offline / delete，状态 pending / approved / rejected。
CREATE TABLE biz_rag_approval (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  kb_id BIGINT NOT NULL,
  doc_id BIGINT NOT NULL DEFAULT 0,
  action VARCHAR(32) NOT NULL,
  status VARCHAR(16) NOT NULL,
  applicant_id BIGINT NOT NULL,
  approver_id BIGINT NOT NULL DEFAULT 0,
  reason VARCHAR(512),
  note VARCHAR(512),
  decided_at TIMESTAMP(3) NULL,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_approval_kb ON biz_rag_approval (kb_id);
CREATE INDEX idx_biz_rag_approval_status ON biz_rag_approval (status);