-- cleanup-orphan-channel-rows.postgres.sql —— 同上，PostgreSQL 版本。
-- 只跑 SELECT；确认后取消 DELETE 注释再执行。

SELECT 'message_orphan' AS metric, COUNT(*) AS n
FROM biz_rag_channel_message m
WHERE NOT EXISTS (SELECT 1 FROM biz_rag_channel c WHERE c.id = m.channel_id)
UNION ALL
SELECT 'message_total', COUNT(*) FROM biz_rag_channel_message
UNION ALL
SELECT 'user_orphan', COUNT(*)
FROM biz_rag_channel_user u
WHERE NOT EXISTS (SELECT 1 FROM biz_rag_channel c WHERE c.id = u.channel_id)
UNION ALL
SELECT 'user_total', COUNT(*) FROM biz_rag_channel_user;

-- DELETE FROM biz_rag_channel_message m
-- WHERE NOT EXISTS (SELECT 1 FROM biz_rag_channel c WHERE c.id = m.channel_id);
-- DELETE FROM biz_rag_channel_user u
-- WHERE NOT EXISTS (SELECT 1 FROM biz_rag_channel c WHERE c.id = u.channel_id);

SELECT 'message_orphan_after' AS metric, COUNT(*) AS n
FROM biz_rag_channel_message m
WHERE NOT EXISTS (SELECT 1 FROM biz_rag_channel c WHERE c.id = m.channel_id)
UNION ALL
SELECT 'user_orphan_after', COUNT(*)
FROM biz_rag_channel_user u
WHERE NOT EXISTS (SELECT 1 FROM biz_rag_channel c WHERE c.id = u.channel_id);
