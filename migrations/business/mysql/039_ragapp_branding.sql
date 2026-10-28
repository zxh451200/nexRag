-- 白标 / 应用级品牌覆盖（nexRag）：给 biz_rag_app 增品牌色、logo、隐藏提供方署名三列。
-- 只增不改：不写 INSERT/UPDATE/DELETE。
ALTER TABLE biz_rag_app ADD COLUMN brand_color VARCHAR(16) NOT NULL DEFAULT '';
ALTER TABLE biz_rag_app ADD COLUMN brand_logo_url VARCHAR(512) NOT NULL DEFAULT '';
ALTER TABLE biz_rag_app ADD COLUMN hide_branding TINYINT(1) NOT NULL DEFAULT 0;
