-- 备注可见性（nexRag）：内部备注分「团队可见（默认）」与「仅作者可见」两档。
-- 只增不改：不写 INSERT/UPDATE/DELETE。
ALTER TABLE biz_rag_ticket_note ADD COLUMN IF NOT EXISTS visibility VARCHAR(16) NOT NULL DEFAULT 'team';
