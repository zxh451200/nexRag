-- ragdoc 对象存储：给 biz_rag_document 增 storage_key（原文在对象存储里的键；空 = 未落盘 / 降级）。
-- 背景：大文件走对象存储 + 分片上传后，文档正文不再仅存于引擎；本列记录原文对象键，供 /download 预签名或 /blob 回源。
-- 只增不改：给 biz_rag_document 增列。迁移里不写 DML。
ALTER TABLE biz_rag_document ADD COLUMN IF NOT EXISTS storage_key varchar(512) NOT NULL DEFAULT '';
