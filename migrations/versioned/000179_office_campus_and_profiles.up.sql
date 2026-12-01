-- 000179_office_campus_and_profiles.up.sql (任务184/A95)
-- 阶段 7a：组织空间、岗位、品牌与 AI 工位数据底座。
-- 纯增量：所有新列都有安全默认值，历史部门/成员/智能体/自动化语义不变。

ALTER TABLE tenant_members ADD COLUMN IF NOT EXISTS job_title VARCHAR(64) NOT NULL DEFAULT '';
ALTER TABLE tenant_members ADD COLUMN IF NOT EXISTS job_category VARCHAR(32) NOT NULL DEFAULT 'general';
ALTER TABLE tenant_members ADD COLUMN IF NOT EXISTS seat_index INT NOT NULL DEFAULT 0;

ALTER TABLE tenants ADD COLUMN IF NOT EXISTS office_config JSONB;

ALTER TABLE custom_agents ADD COLUMN IF NOT EXISTS office_seat_enabled BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE automations ADD COLUMN IF NOT EXISTS office_seat_enabled BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX IF NOT EXISTS idx_tenant_members_dept_seat
    ON tenant_members (tenant_id, seat_index);
CREATE INDEX IF NOT EXISTS idx_custom_agents_office_seat
    ON custom_agents (tenant_id, office_seat_enabled);
CREATE INDEX IF NOT EXISTS idx_automations_office_seat
    ON automations (tenant_id, office_seat_enabled);

COMMENT ON COLUMN tenant_members.job_title IS '任务184/A95: 员工岗位称谓，≤64 字';
COMMENT ON COLUMN tenant_members.job_category IS '任务184/A95: engineering/product/design/ops/sales/finance_hr/executive/general';
COMMENT ON COLUMN tenant_members.seat_index IS '任务184/A95: 部门内稳定工位号，0 表示自动分配并持久化';
COMMENT ON COLUMN tenants.office_config IS '任务184/A95: 根租户公司品牌配置或部门分区空间配置（JSONB 白名单）';
COMMENT ON COLUMN custom_agents.office_seat_enabled IS '任务184/A95: 仅 visibility=department 的共享智能体可显式入驻 AI 工位';
COMMENT ON COLUMN automations.office_seat_enabled IS '任务184/A95: 部门定时自动化是否显式入驻 AI 工位';
