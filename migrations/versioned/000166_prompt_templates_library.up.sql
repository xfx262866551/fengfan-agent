-- 任务154（PRD 7.2-61 / 8-51 / A80）：三级提示词模板库 + 部门可配首页场景卡。
--
-- 两个问题一起解决：
--   1. PromptTemplateSelector 只对创建智能体的管理员开放，普通员工在对话框里
--      调不到部门和公司沉淀的提示词；
--   2. 新建对话首页的 4 张场景卡硬编码在前端 i18n 里，部门不能自己配。
--
-- 三级作用域口径（与组织架构一致）：
--   company    归属公司根租户，全公司人员可见；
--   department 归属部门子租户（department_tenant_id），仅本部门人员可见；
--   personal   归属创建者本人，仅自己可见。
--
-- 为什么 scope 与 owner/department 分成三列而不是合成一个 "audience" 字符串：
-- 查询「我可见的模板」是发消息前的热路径，需要能按 (scope, department_tenant_id)
-- 建索引直接过滤，合成字符串会让每次查询退化成全表扫描 + 应用层过滤。

CREATE TABLE IF NOT EXISTS prompt_templates_library (
    id                    VARCHAR(36)  PRIMARY KEY,
    -- 模板归属的租户：company=根租户，department=部门子租户，personal=创建者所在租户。
    tenant_id             BIGINT       NOT NULL,
    -- company / department / personal
    scope                 VARCHAR(16)  NOT NULL,
    -- department 作用域时必填；其余作用域为 NULL。
    department_tenant_id  BIGINT,
    -- personal 作用域时为创建者 user_id；company/department 为 NULL。
    owner_user_id         VARCHAR(36),
    -- 展示用标题（选模板时看到的那一行）。
    title                 VARCHAR(128) NOT NULL,
    -- 分组：让同一部门的模板在面板里成组展示（如「合同类」「汇报类」）。可空。
    group_name            VARCHAR(64),
    -- 模板正文，允许 {{变量}} 占位符，由前端解析成填空小窗。
    body                  TEXT         NOT NULL,
    -- 从 body 里抽出的变量名列表（JSON 数组），落库时算好避免每次读取都解析。
    variables             TEXT         NOT NULL DEFAULT '[]',
    -- 排序权重，值小的排前面；同权重按 created_at。
    sort_order            INT          NOT NULL DEFAULT 100,
    enabled               BOOLEAN      NOT NULL DEFAULT TRUE,
    created_by_user_id    VARCHAR(36)  NOT NULL DEFAULT '',
    created_at            TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at            TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    deleted_at            TIMESTAMPTZ
);

-- 同一作用域内标题不重复（软删不占位），避免员工在 / 面板里看到两个同名模板。
-- COALESCE 把 NULL 折成 0/''，否则唯一索引对 NULL 不去重。
CREATE UNIQUE INDEX IF NOT EXISTS uq_prompt_templates_library_title
    ON prompt_templates_library (
        scope,
        COALESCE(department_tenant_id, 0),
        COALESCE(owner_user_id, ''),
        lower(title)
    )
    WHERE deleted_at IS NULL;

-- 热路径：按作用域取可见模板。
CREATE INDEX IF NOT EXISTS idx_prompt_templates_library_visible
    ON prompt_templates_library (tenant_id, scope, department_tenant_id, sort_order)
    WHERE deleted_at IS NULL;

-- 个人模板按人查。
CREATE INDEX IF NOT EXISTS idx_prompt_templates_library_owner
    ON prompt_templates_library (owner_user_id)
    WHERE deleted_at IS NULL AND owner_user_id IS NOT NULL;

-- 部门可配的首页场景卡。未配时前端回退 enterpriseOverrides.ts 的默认 4 卡，
-- 所以这张表允许为空——空表不是错误状态。
CREATE TABLE IF NOT EXISTS workspace_scenario_cards (
    id           VARCHAR(36)  PRIMARY KEY,
    -- 卡片生效的租户：根租户=全公司，部门子租户=仅该部门。
    tenant_id    BIGINT       NOT NULL,
    -- 点击卡片后填入输入框的提示词（可含 {{变量}}）。
    prompt       TEXT         NOT NULL,
    -- 图标：单 emoji 或图标名，前端按需渲染。
    emoji        VARCHAR(32)  NOT NULL DEFAULT '',
    title        VARCHAR(64)  NOT NULL,
    description  VARCHAR(255) NOT NULL DEFAULT '',
    sort_order   INT          NOT NULL DEFAULT 100,
    enabled      BOOLEAN      NOT NULL DEFAULT TRUE,
    created_by_user_id VARCHAR(36) NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    deleted_at   TIMESTAMPTZ
);

-- 同一租户内卡片标题唯一（软删不占位）。
CREATE UNIQUE INDEX IF NOT EXISTS uq_workspace_scenario_cards_title
    ON workspace_scenario_cards (tenant_id, lower(title))
    WHERE deleted_at IS NULL;

-- 首页加载：按租户取启用中的卡片，按顺序排。
CREATE INDEX IF NOT EXISTS idx_workspace_scenario_cards_tenant
    ON workspace_scenario_cards (tenant_id, sort_order)
    WHERE deleted_at IS NULL;
