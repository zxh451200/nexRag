-- ragops：评测 / 用量 / 告警 / 知识缺口 / 批量问答 / 护栏。业务表 biz_rag_*。
CREATE TABLE biz_rag_eval_set (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  name VARCHAR(255) NOT NULL DEFAULT '',
  description TEXT,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_eval_set_tenant ON biz_rag_eval_set (tenant_id);

CREATE TABLE biz_rag_eval_case (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  set_id BIGINT NOT NULL,
  question TEXT,
  expected TEXT,
  kb_ids TEXT,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_eval_case_set ON biz_rag_eval_case (tenant_id, set_id);

CREATE TABLE biz_rag_eval_run (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  set_id BIGINT NOT NULL,
  status VARCHAR(16) NOT NULL DEFAULT 'pending',
  score DOUBLE PRECISION NOT NULL DEFAULT 0,
  total INT NOT NULL DEFAULT 0,
  passed INT NOT NULL DEFAULT 0,
  detail TEXT,
  started_at TIMESTAMP(3) NULL,
  finished_at TIMESTAMP(3) NULL,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_eval_run_set ON biz_rag_eval_run (tenant_id, set_id);

CREATE TABLE biz_rag_alert_rule (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  name VARCHAR(255) NOT NULL DEFAULT '',
  metric VARCHAR(64) NOT NULL DEFAULT '',
  threshold DOUBLE PRECISION NOT NULL DEFAULT 0,
  "window" VARCHAR(16) NOT NULL DEFAULT '1d',
  level VARCHAR(16) NOT NULL DEFAULT 'warning',
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_alert_rule_tenant ON biz_rag_alert_rule (tenant_id);

CREATE TABLE biz_rag_alert_event (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  rule_id BIGINT NOT NULL,
  level VARCHAR(16) NOT NULL DEFAULT 'warning',
  message TEXT,
  value DOUBLE PRECISION NOT NULL DEFAULT 0,
  status VARCHAR(16) NOT NULL DEFAULT 'open',
  triggered_at TIMESTAMP(3) NULL,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_alert_event_rule ON biz_rag_alert_event (tenant_id, rule_id);

CREATE TABLE biz_rag_batch_job (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  name VARCHAR(255) NOT NULL DEFAULT '',
  status VARCHAR(16) NOT NULL DEFAULT 'pending',
  total INT NOT NULL DEFAULT 0,
  done INT NOT NULL DEFAULT 0,
  result_file VARCHAR(255) NOT NULL DEFAULT '',
  error TEXT,
  started_at TIMESTAMP(3) NULL,
  finished_at TIMESTAMP(3) NULL,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_batch_job_tenant ON biz_rag_batch_job (tenant_id, status);

CREATE TABLE biz_rag_batch_item (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  job_id BIGINT NOT NULL,
  question TEXT,
  answer TEXT,
  citations TEXT,
  score DOUBLE PRECISION NOT NULL DEFAULT 0,
  status VARCHAR(16) NOT NULL DEFAULT 'pending',
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_batch_item_job ON biz_rag_batch_item (tenant_id, job_id);

CREATE TABLE biz_rag_gap_analysis (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  day VARCHAR(10) NOT NULL DEFAULT '',
  question TEXT,
  hits INT NOT NULL DEFAULT 0,
  top_score DOUBLE PRECISION NOT NULL DEFAULT 0,
  cluster VARCHAR(64) NOT NULL DEFAULT '',
  status VARCHAR(16) NOT NULL DEFAULT 'open',
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_gap_day ON biz_rag_gap_analysis (tenant_id, day, status);

CREATE TABLE biz_rag_guard_policy (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  name VARCHAR(255) NOT NULL DEFAULT '',
  sensitive_words TEXT,
  mask_pii BOOLEAN NOT NULL DEFAULT TRUE,
  injection BOOLEAN NOT NULL DEFAULT TRUE,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_guard_policy_tenant ON biz_rag_guard_policy (tenant_id);