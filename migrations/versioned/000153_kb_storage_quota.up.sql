-- Migration: 000153_kb_storage_quota
-- Description: 知识库级存储上限（A36⑤，只存不判）
--
-- 背景：A36 要求存储额度三层粒度。部门级沿用 tenants.storage_*，个人级
-- 已在 000152 落地；库级本迁移只加字段并允许管理端保存/回显。
--
-- storage_quota 单位字节；NULL = 不限。本期不做上传拦截，拦截逻辑属二期，
-- 因此该列不参与任何现有额度判定。
DO $$ BEGIN RAISE NOTICE '[Migration 000153] Adding knowledge_bases.storage_quota...'; END $$;

ALTER TABLE knowledge_bases
    ADD COLUMN IF NOT EXISTS storage_quota BIGINT NULL;

COMMENT ON COLUMN knowledge_bases.storage_quota IS
    'Per-KB storage cap in bytes; NULL = unlimited. Stored only in stage 1b (A36⑤); enforcement is phase 2.';

DO $$ BEGIN RAISE NOTICE '[Migration 000153] knowledge_bases.storage_quota ready.'; END $$;
