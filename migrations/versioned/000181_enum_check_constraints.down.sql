ALTER TABLE knowledges DROP CONSTRAINT IF EXISTS chk_knowledges_parse_status;
ALTER TABLE knowledges DROP CONSTRAINT IF EXISTS chk_knowledges_summary_status;
ALTER TABLE budget_quotas DROP CONSTRAINT IF EXISTS chk_budget_quotas_over_limit_action;
