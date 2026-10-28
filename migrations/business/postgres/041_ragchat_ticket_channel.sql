-- 渠道转人工闭环（nexRag）：给 biz_rag_ticket 增来源渠道 id、外部用户标识、回推目标三列，
-- 让坐席回复能原路发回渠道。存量工单（站内 web）留默认值即可。
-- 只增不改：不写 INSERT/UPDATE/DELETE。
ALTER TABLE biz_rag_ticket ADD COLUMN IF NOT EXISTS channel_id BIGINT NOT NULL DEFAULT 0;
ALTER TABLE biz_rag_ticket ADD COLUMN IF NOT EXISTS external_user VARCHAR(128) NOT NULL DEFAULT '';
ALTER TABLE biz_rag_ticket ADD COLUMN IF NOT EXISTS reply_target VARCHAR(128) NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_biz_rag_ticket_channel ON biz_rag_ticket (tenant_id, channel_id);
