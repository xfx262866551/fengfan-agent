-- 任务155 down：撤除 FinOps 预算配额与月度预警去重表（保留 llm_usage 既有索引）。
DROP INDEX IF EXISTS idx_budget_alert_events_root_month;
DROP INDEX IF EXISTS uq_budget_alert_events_once_per_month;
DROP TABLE IF EXISTS budget_alert_events;

DROP INDEX IF EXISTS idx_budget_quotas_root_dept;
DROP INDEX IF EXISTS uq_budget_quotas_scope;
DROP TABLE IF EXISTS budget_quotas;
