-- 000175_kb_entity_aliases.up.sql (任务176/A87: 企业实体别名归一词表)
--
-- 不引入 JitKnow 独立实例（PRD 7.2-64）：别名归一与图谱混合检索原生落在
-- 风帆现有 knowledge_bases / SearchTargets 之上，只增加一张词表。
--
-- 作用域语义：
--   scope_type = 'company'    公司级词表（tenant_id = 公司根租户），全公司检索可用
--   scope_type = 'department' 部门级词表（tenant_id = 部门租户），仅该部门内检索可用
--   scope_type = 'kb'         库级词表（kb_id 非空），仅该库检索可用
--
-- 权限不在这张表里表达：增删改一律走既有层级写门 CheckWritableForKB
-- （公司库仅公司管理员、部门库仅该部门管理员、个人库仅本人），因此词表
-- 不会成为绕过库权限的侧信道；读取端同样只加载 SearchTargets 交集内的词条。

CREATE TABLE IF NOT EXISTS kb_entity_aliases (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    kb_id VARCHAR(36) NOT NULL DEFAULT '',
    scope_type VARCHAR(16) NOT NULL,
    canonical_name VARCHAR(128) NOT NULL,
    alias_name VARCHAR(128) NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_by VARCHAR(36) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMPTZ
);

-- 同一作用域内同一别名只允许绑定一个标准实体（软删后可复用）。
-- tenant_id + kb_id + alias_name 覆盖三种 scope：company/department 的 kb_id 为空串。
CREATE UNIQUE INDEX IF NOT EXISTS uq_kb_entity_aliases_scope_alias
    ON kb_entity_aliases (tenant_id, kb_id, alias_name)
    WHERE deleted_at IS NULL;

-- 检索期按 SearchTargets 的 kb_id 集合 + 租户批量取生效词条。
CREATE INDEX IF NOT EXISTS idx_kb_entity_aliases_tenant_enabled
    ON kb_entity_aliases (tenant_id, enabled);

CREATE INDEX IF NOT EXISTS idx_kb_entity_aliases_kb_enabled
    ON kb_entity_aliases (kb_id, enabled);

-- 反查标准实体下的全部别名（归一化扩展与词表管理列表都用它）。
CREATE INDEX IF NOT EXISTS idx_kb_entity_aliases_canonical
    ON kb_entity_aliases (tenant_id, canonical_name);

COMMENT ON TABLE kb_entity_aliases IS '任务176/A87：企业实体别名归一词表，读端仅加载 SearchTargets 交集内词条，写端复用层级写门';
