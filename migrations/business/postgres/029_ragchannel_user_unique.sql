-- ragchannel 外部用户唯一化：把 biz_rag_channel_user 的 (tenant_id, channel_id, external_user_id)
-- 由普通索引升级为唯一索引。入站回调的 touchChannelUser 据此改为 ON CONFLICT DO UPDATE，
-- 并发下同一外部用户不会再产生重复行（此前是「先查后建」的尽力去重）。
-- 只增不改：本文件编号 029（008 已执行不可改）；迁移里不写 INSERT/UPDATE/DELETE。
DROP INDEX IF EXISTS idx_biz_rag_channel_user_ch;
CREATE UNIQUE INDEX IF NOT EXISTS uk_biz_rag_channel_user_ext ON biz_rag_channel_user (tenant_id, channel_id, external_user_id);