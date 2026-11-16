-- Migration: 000061_kb_storage_quota
-- Description: 知识库级存储上限（SQLite 版，对应 versioned/000153）
-- storage_quota 单位字节；NULL = 不限。本期只存不判（A36⑤），不参与上传拦截。
ALTER TABLE knowledge_bases ADD COLUMN storage_quota INTEGER NULL;
