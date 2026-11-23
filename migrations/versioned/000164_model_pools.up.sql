-- 任务148（PRD 7.2-59 / 8-49 / A74）：同类型多供应商容灾模型池。
--
-- 设计意图（设计方案 §4.2）：
--   model_pools          逻辑池：一个池 = 一个「用途槽位」（如企业默认对话池），
--                        隶属公司根租户，同类型可标记为默认池；
--   model_pool_members   池成员：把若干具体 models 行按 priority/weight 编进池。
--
-- 为什么不在 models 表里加「主备」列：主备是池的编排关系，不是模型自身的属性。
-- 一行模型可以同时在多个池里（不同用途），也可以不进任何池（直连单模型）。
--
-- 为什么要有 upstream_model（同一任务）：000157 迁移强制
-- (tenant_id, type, lower(name)) 唯一，同一上游模型无法以同名注册多条渠道。
-- 渠道名留在 models.name，厂商真实型号放 parameters.upstream_model，
-- 由 types.Model.EffectiveUpstreamModel() 统一取值。

CREATE TABLE IF NOT EXISTS model_pools (
    id                VARCHAR(36) PRIMARY KEY,
    -- 池归属：始终是公司根租户（与模型配置同一归属口径，任务72/A64）。
    tenant_id         BIGINT      NOT NULL,
    name              VARCHAR(128) NOT NULL,
    -- KnowledgeQA / Embedding / Rerank / VLLM / ASR / ImageGen
    model_type        VARCHAR(24) NOT NULL,
    -- 同类型是否作为全公司默认池（每个类型最多一个，由服务层保证）。
    is_default        BOOLEAN     NOT NULL DEFAULT FALSE,
    -- 默认池的用途槽位（与 models.default_for 同一套字符串，如 KnowledgeQA/Utility）。
    default_for       VARCHAR(64),
    -- 目前只实现 priority_weighted；留字段以便将来扩展而不改表。
    strategy          VARCHAR(32) NOT NULL DEFAULT 'priority_weighted',
    -- 连续失败到多少次进入冷却（默认 2 次），以及基础冷却秒数（默认 60s）。
    failure_threshold INT         NOT NULL DEFAULT 2,
    cooldown_seconds  INT         NOT NULL DEFAULT 60,
    enabled           BOOLEAN     NOT NULL DEFAULT TRUE,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at        TIMESTAMPTZ
);

-- 同一公司同一类型下池名唯一（软删不占位），避免管理员建出两个「企业默认对话池」。
CREATE UNIQUE INDEX IF NOT EXISTS uq_model_pools_name
    ON model_pools (tenant_id, model_type, lower(name))
    WHERE deleted_at IS NULL;

-- 默认池解析是发消息热路径：按 (tenant_id, model_type) 取 is_default 的那一个。
CREATE INDEX IF NOT EXISTS idx_model_pools_default
    ON model_pools (tenant_id, model_type, is_default)
    WHERE deleted_at IS NULL;

COMMENT ON TABLE model_pools IS '同类型多供应商容灾模型池（逻辑池，隶属公司根租户）';
COMMENT ON COLUMN model_pools.strategy IS '选路策略，当前仅 priority_weighted';
COMMENT ON COLUMN model_pools.cooldown_seconds IS '失败冷却基础秒数（429 短冷却 / 5xx 退避 / 401·402 长冷却由服务层放大）';

CREATE TABLE IF NOT EXISTS model_pool_members (
    id         VARCHAR(36) PRIMARY KEY,
    pool_id    VARCHAR(36) NOT NULL,
    model_id   VARCHAR(64) NOT NULL,
    -- 降序分组：10 = 主力渠道组，1 = 备用渠道组。同组内按 weight 加权。
    priority   INT         NOT NULL DEFAULT 10,
    weight     INT         NOT NULL DEFAULT 1,
    enabled    BOOLEAN     NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ
);

-- 同一池内同一模型只能出现一次（软删不占位）。
CREATE UNIQUE INDEX IF NOT EXISTS uq_model_pool_members_model
    ON model_pool_members (pool_id, model_id)
    WHERE deleted_at IS NULL;

-- 选路按池取全部启用成员，再在内存里按 priority 分组。
CREATE INDEX IF NOT EXISTS idx_model_pool_members_pool
    ON model_pool_members (pool_id, priority DESC, weight DESC)
    WHERE deleted_at IS NULL;

COMMENT ON TABLE model_pool_members IS '池成员：模型在池内的优先级与权重';
COMMENT ON COLUMN model_pool_members.priority IS '降序分组，10=主力 / 1=备用';
COMMENT ON COLUMN model_pool_members.weight IS '同 priority 组内加权（按比例分摊负载）';
