-- 渠道媒体消息（nexRag）：记录进站图片/文件/语音的元数据与对象存储键。
-- 只增不改：不写 INSERT/UPDATE/DELETE。
ALTER TABLE biz_rag_channel_message ADD COLUMN IF NOT EXISTS media_kind VARCHAR(16) NOT NULL DEFAULT '';
ALTER TABLE biz_rag_channel_message ADD COLUMN IF NOT EXISTS media_name VARCHAR(255) NOT NULL DEFAULT '';
ALTER TABLE biz_rag_channel_message ADD COLUMN IF NOT EXISTS media_key VARCHAR(512) NOT NULL DEFAULT '';
ALTER TABLE biz_rag_channel_message ADD COLUMN IF NOT EXISTS media_size BIGINT NOT NULL DEFAULT 0;
