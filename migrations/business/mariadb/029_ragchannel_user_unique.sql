-- ragchannel 外部用户唯一化：把 biz_rag_channel_user 的 (tenant_id, channel_id, external_user_id)
-- 由普通索引升级为唯一索引。入站回调的 touchChannelUser 据此改为 INSERT ... ON DUPLICATE KEY UPDATE，
-- 并发下同一外部用户不会再产生重复行（此前是「先查后建」的尽力去重）。
-- 只增不改：本文件编号 029（008 已执行不可改）；迁移里不写 INSERT/UPDATE/DELETE。
-- 前置校验：执行前若已有重复行会失败，故先确认表内无重复（当前 nexrag 库 0 重复）。
ALTER TABLE biz_rag_channel_user DROP INDEX idx_biz_rag_channel_user_ch, ADD UNIQUE INDEX uk_biz_rag_channel_user_ext (tenant_id, channel_id, external_user_id);