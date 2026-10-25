-- 文档正文留存 + OCR 校对（nexRag）：给 biz_rag_document 增 content_text（抽取/OCR 文本）、
-- text_chars（字符数，列表展示用）与 text_source（file / ocr / manual）。
-- 只增不改：不写 INSERT/UPDATE/DELETE。
ALTER TABLE biz_rag_document ADD COLUMN content_text LONGTEXT NULL;
ALTER TABLE biz_rag_document ADD COLUMN text_chars INT NOT NULL DEFAULT 0;
ALTER TABLE biz_rag_document ADD COLUMN text_source VARCHAR(16) NOT NULL DEFAULT '';
