-- 回滚：移除 oa_center 演练业务表（任务124）。Schema 与角色由 000160 回滚处理。
DROP TABLE IF EXISTS oa_center.oa_employees CASCADE;
DROP TABLE IF EXISTS oa_center.oa_expense_claims CASCADE;
DROP TABLE IF EXISTS oa_center.oa_attendance_records CASCADE;
DROP TABLE IF EXISTS oa_center.oa_departments_view CASCADE;
