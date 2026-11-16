-- 任务37/A36⑤：知识库级存储上限（MySQL 版，对应 sqlite/000061 与 versioned/000153）。
--
-- 注意：截至本迁移，DB_DRIVER=mysql 尚未接线（见 migrations/mysql/README.md），
-- 本文件不会被 initDatabase() 执行；保留它是为了让 MySQL schema 与 SQLite/
-- PostgreSQL 演进保持一致，接线时可直接纳入增量序列。
--
-- storage_quota 单位字节；NULL = 不限。本期只存不判，不参与上传拦截。
ALTER TABLE knowledge_bases
    ADD COLUMN storage_quota BIGINT NULL
    COMMENT 'Per-KB storage cap in bytes; NULL = unlimited. Stored only in stage 1b (A36⑤).';
