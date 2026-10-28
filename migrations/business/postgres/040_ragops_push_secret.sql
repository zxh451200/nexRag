-- Webhook 签名（nexRag）：给 biz_rag_push_subscription 增 secret 列（HMAC 签名密钥，仅 webhook 渠道使用）。
-- 只增不改：不写 INSERT/UPDATE/DELETE。
ALTER TABLE biz_rag_push_subscription ADD COLUMN IF NOT EXISTS secret VARCHAR(128) NOT NULL DEFAULT '';
