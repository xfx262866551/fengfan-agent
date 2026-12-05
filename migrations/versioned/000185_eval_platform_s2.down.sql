-- Migration: 000185_eval_platform_s2 (down, PostgreSQL)
DROP INDEX IF EXISTS idx_eval_prompt_candidates_tenant_status;
DROP TABLE IF EXISTS eval_prompt_candidates;
DROP INDEX IF EXISTS idx_eval_deep_runs_status;
DROP INDEX IF EXISTS idx_eval_deep_runs_tenant_created;
DROP TABLE IF EXISTS eval_deep_runs;
