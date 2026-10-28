-- 渠道外发失败原因（nexRag）：给 biz_rag_channel_message 增 error 列，
-- 让「回复没送到」这件事在工单/工作台上能显示原因，而不是只有一句 failed。
-- 只增不改：不写 INSERT/UPDATE/DELETE。
ALTER TABLE biz_rag_channel_message ADD COLUMN IF NOT EXISTS error VARCHAR(255) NOT NULL DEFAULT '';
