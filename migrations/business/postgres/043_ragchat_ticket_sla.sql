-- 工单首响 SLA（nexRag）：记录应首次回复的截止时间、实际首响/关闭时间、超时提醒发出时间。
-- 只增不改：不写 INSERT/UPDATE/DELETE。
ALTER TABLE biz_rag_ticket ADD COLUMN IF NOT EXISTS sla_due_at TIMESTAMP(3) NULL;
ALTER TABLE biz_rag_ticket ADD COLUMN IF NOT EXISTS first_reply_at TIMESTAMP(3) NULL;
ALTER TABLE biz_rag_ticket ADD COLUMN IF NOT EXISTS closed_at TIMESTAMP(3) NULL;
ALTER TABLE biz_rag_ticket ADD COLUMN IF NOT EXISTS sla_notified_at TIMESTAMP(3) NULL;
CREATE INDEX IF NOT EXISTS idx_biz_rag_ticket_sla ON biz_rag_ticket (tenant_id, first_reply_at, sla_due_at);
