-- Migration: 000066_eval_runs (down)
DROP INDEX IF EXISTS idx_eval_case_results_run;
DROP TABLE IF EXISTS eval_case_results;
DROP INDEX IF EXISTS idx_eval_runs_running;
DROP INDEX IF EXISTS idx_eval_runs_recent;
DROP TABLE IF EXISTS eval_runs;
