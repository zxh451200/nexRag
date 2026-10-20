-- ragapi 用户维度每日配额：biz_rag_user_usage 按「天 + user_ref」聚合某 user 的对外调用次数 / token。
-- 背景：biz_rag_quota 支持 scope=user，但此前 checkQuota 里 user 维度未实现（静默跳过）。
-- 本表为 scope=user 提供「当日已用」；跨天靠 day 自然分离，上限仍读 biz_rag_quota。
CREATE TABLE biz_rag_user_usage (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  day VARCHAR(10) NOT NULL,
  user_ref VARCHAR(191) NOT NULL DEFAULT '',
  requests BIGINT NOT NULL DEFAULT 0,
  tokens BIGINT NOT NULL DEFAULT 0,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE UNIQUE INDEX uk_biz_rag_user_usage ON biz_rag_user_usage (tenant_id, day, user_ref);
