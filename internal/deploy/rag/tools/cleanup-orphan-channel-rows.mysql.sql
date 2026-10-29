-- cleanup-orphan-channel-rows.mysql.sql —— 清理「渠道已删除、流水/外部用户仍留着」的历史孤儿行。
--
-- 什么时候需要：2026-10 的 r13 之前，删除渠道只删绑定与渠道本身，进出站流水
-- （biz_rag_channel_message）与外部用户（biz_rag_channel_user）会留在库里。
-- 之后的删除逻辑已级联清理，这份脚本只用于清理**历史残留**。
--
-- 用法（先看数，再删；删除不可逆，先备份）：
--   mysql -u root -p nexrag < cleanup-orphan-channel-rows.mysql.sql
-- 脚本默认只跑 SELECT；确认数量后把 DELETE 两段的注释去掉再执行一次。
-- MariaDB 同样适用。

-- ① 先看有多少（孤儿 / 总数）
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

-- ② 清理（确认后再取消注释）
-- DELETE m FROM biz_rag_channel_message m
-- WHERE NOT EXISTS (SELECT 1 FROM biz_rag_channel c WHERE c.id = m.channel_id);
-- DELETE u FROM biz_rag_channel_user u
-- WHERE NOT EXISTS (SELECT 1 FROM biz_rag_channel c WHERE c.id = u.channel_id);

-- ③ 删完复查：两条 orphan 计数都应为 0；total 只少了孤儿那些行
SELECT 'message_orphan_after' AS metric, COUNT(*) AS n
FROM biz_rag_channel_message m
WHERE NOT EXISTS (SELECT 1 FROM biz_rag_channel c WHERE c.id = m.channel_id)
UNION ALL
SELECT 'user_orphan_after', COUNT(*)
FROM biz_rag_channel_user u
WHERE NOT EXISTS (SELECT 1 FROM biz_rag_channel c WHERE c.id = u.channel_id);
