-- AI 用量日表：biz_rag_usage_daily（ragusage 共享包）。按“天 + 来源 + 模型”聚合，供 ragapi / ragops 读取。
CREATE TABLE biz_rag_usage_daily (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  day VARCHAR(10) NOT NULL,
  source VARCHAR(32) NOT NULL DEFAULT '',
  model VARCHAR(255) NOT NULL DEFAULT '',
  requests BIGINT NOT NULL DEFAULT 0,
  prompt_tokens BIGINT NOT NULL DEFAULT 0,
  completion_tokens BIGINT NOT NULL DEFAULT 0,
  total_tokens BIGINT NOT NULL DEFAULT 0,
  created_at DATETIME(3) NOT NULL,
  updated_at DATETIME(3) NOT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_biz_rag_usage_daily (tenant_id, day, source, model)
);