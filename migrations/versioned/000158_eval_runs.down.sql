-- 回滚：评测中台两张表（任务92）。
-- 先删子表再删父表（外键依赖）。
DROP TABLE IF EXISTS eval_case_results;
DROP TABLE IF EXISTS eval_runs;
