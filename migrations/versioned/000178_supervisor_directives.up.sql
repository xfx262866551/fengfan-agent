-- 000178_supervisor_directives.up.sql (任务181/A92: 上级交互指令与只追加追溯)
--
-- 两张表，语义严格分离：
--   supervisor_directives  指令主体（可更新状态与回复摘要，**正文不可改**）
--   directive_events       只追加的事件流水（服务层不提供 Update/Delete）
--
-- 「不可篡改」是靠**服务层不提供方法** + 表上不建 update/delete 路径实现的，
-- 不是靠数据库权限（单租户应用里那层挡不住）。任何正文修改都必须绕过服务层，
-- 而这在 code review 里一眼可见。

CREATE TABLE IF NOT EXISTS supervisor_directives (
    id                     VARCHAR(36) PRIMARY KEY,
    -- company_tenant_id 是公司根租户：跨部门台账检索以它为主维度。
    company_tenant_id      BIGINT NOT NULL,
    sender_user_id         VARCHAR(36) NOT NULL,
    sender_role            VARCHAR(20) NOT NULL,
    target_user_id         VARCHAR(36) NOT NULL,
    -- target_dept_tenant_id 是收件人所在部门（部门管理员只能看本部门）。
    target_dept_tenant_id  BIGINT NOT NULL DEFAULT 0,
    -- directive_type 四值枚举：instruct(批示) / urge(催办) / assign(交办) / feedback(审批反馈)
    directive_type         VARCHAR(24) NOT NULL DEFAULT 'instruct',
    title                  VARCHAR(512) NOT NULL DEFAULT '',
    content                TEXT NOT NULL DEFAULT '',
    related_entity_type    VARCHAR(32) NOT NULL DEFAULT '',
    related_entity_id      VARCHAR(64) NOT NULL DEFAULT '',
    -- batch_id 把一次群发产生的多条指令串起来（群发撤回/统计用）。
    batch_id               VARCHAR(36) NOT NULL DEFAULT '',
    -- status 五态：sent / delivered / read / replied / completed
    status                 VARCHAR(16) NOT NULL DEFAULT 'sent',
    reply_summary          TEXT NOT NULL DEFAULT '',
    sent_at                TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    delivered_at           TIMESTAMPTZ NULL,
    read_at                TIMESTAMPTZ NULL,
    replied_at             TIMESTAMPTZ NULL,
    completed_at           TIMESTAMPTZ NULL,
    created_at             TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at             TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 台账主查询路径：公司 + 部门 + 时间倒序。
CREATE INDEX IF NOT EXISTS idx_supervisor_directives_company_dept_sent
    ON supervisor_directives (company_tenant_id, target_dept_tenant_id, sent_at DESC);
-- 员工「我的待办」路径：按收件人 + 状态。
CREATE INDEX IF NOT EXISTS idx_supervisor_directives_target_status
    ON supervisor_directives (target_user_id, status);
-- 群发批次查询。
CREATE INDEX IF NOT EXISTS idx_supervisor_directives_batch
    ON supervisor_directives (batch_id);

COMMENT ON COLUMN supervisor_directives.content IS
  '任务181/A92: 指令正文。服务层不提供修改方法——已发出的指令正文不可篡改';
COMMENT ON COLUMN supervisor_directives.status IS
  '任务181/A92: sent|delivered|read|replied|completed，只能单向推进';

-- 只追加事件流水。服务层只有 AppendDirectiveEvent，没有 Update/Delete。
CREATE TABLE IF NOT EXISTS directive_events (
    id             VARCHAR(36) PRIMARY KEY,
    directive_id   VARCHAR(36) NOT NULL,
    actor_user_id  VARCHAR(36) NOT NULL DEFAULT '',
    -- event_type: sent / delivered / read / replied / completed
    event_type     VARCHAR(16) NOT NULL,
    -- channel: web_sse / dingtalk / feishu / wecom
    channel        VARCHAR(16) NOT NULL DEFAULT 'web_sse',
    note           TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_directive_events_directive_created
    ON directive_events (directive_id, created_at);

COMMENT ON TABLE directive_events IS
  '任务181/A92: 只追加事件流水。服务层不提供 Update/Delete，已记录事件不可篡改';
