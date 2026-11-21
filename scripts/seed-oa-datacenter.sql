-- seed-oa-datacenter.sql — 风帆轻量数据中台 · 本地只读 OA 演练库（任务124/A21,A24,A25）
--
-- 用途：在演练 PostgreSQL（WeKnora-postgres，库名 WeKnora）里构建一个与
-- WeKnora 自身表完全隔离的 Schema `oa_center`，并配一个物理只读角色
-- `oa_readonly`（search_path=oa_center），供「外部数据源/数据中台」功能
-- 端到端演练：接入 → 只读认证（A21）→ Schema 扫描 → 语义层白名单（A24）
-- → NL2SQL 问数（A25）。
--
-- 该脚本由 external_datasource_seed.go 的 SeedDemoOADataCenter 幂等执行；
-- 保留独立 SQL 版本供 DBA 手工执行与审计。幂等：全部 IF NOT EXISTS /
-- ON CONFLICT DO NOTHING / DO $$ 块。
--
-- 安全设计（不可省略）：
--   1. oa_readonly 必须非超级用户（任务111 的 checkPostgresPrivileges
--      直接拒绝 rolsuper）；
--   2. REVOKE ALL ON SCHEMA public —— 让它连 WeKnora 自身的
--      users/tenants/knowledge_bases 等系统表都看不见，从数据库底层
--      杜绝通过数据源反查平台表；
--   3. ALTER ROLE ... SET search_path TO oa_center —— 连接后
--      current_schema() = 'oa_center'，Schema 扫描与问数都只落在 4 张
--      OA 业务表上。

-- ── 1. 隔离 Schema 与只读角色 ──────────────────────────────────────────
CREATE SCHEMA IF NOT EXISTS oa_center;

DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'oa_readonly') THEN
    CREATE ROLE oa_readonly LOGIN PASSWORD 'oa_readonly_2026'
      NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT;
  END IF;
END $$;

REVOKE ALL ON SCHEMA public FROM oa_readonly;
REVOKE ALL ON SCHEMA oa_center FROM oa_readonly;
GRANT USAGE ON SCHEMA oa_center TO oa_readonly;
ALTER ROLE oa_readonly SET search_path TO oa_center;

-- ── 2. 表 1：部门编制与预算执行 ────────────────────────────────────────
CREATE TABLE IF NOT EXISTS oa_center.oa_departments_view (
  dept_code         VARCHAR(16) PRIMARY KEY,
  dept_name         VARCHAR(64) NOT NULL,
  headcount         INT NOT NULL,
  monthly_budget_yuan NUMERIC(14,2) NOT NULL,
  used_budget_yuan  NUMERIC(14,2) NOT NULL,
  updated_month     VARCHAR(7) NOT NULL
);
COMMENT ON TABLE oa_center.oa_departments_view IS '部门编制与预算执行表';
COMMENT ON COLUMN oa_center.oa_departments_view.dept_code IS '部门编码';
COMMENT ON COLUMN oa_center.oa_departments_view.dept_name IS '部门名称';
COMMENT ON COLUMN oa_center.oa_departments_view.headcount IS '在编人数';
COMMENT ON COLUMN oa_center.oa_departments_view.monthly_budget_yuan IS '月度预算(元)';
COMMENT ON COLUMN oa_center.oa_departments_view.used_budget_yuan IS '已用报销总额(元)';
COMMENT ON COLUMN oa_center.oa_departments_view.updated_month IS '统计月份';

INSERT INTO oa_center.oa_departments_view
  (dept_code, dept_name, headcount, monthly_budget_yuan, used_budget_yuan, updated_month)
VALUES
  ('D-DEV',  '研发部',     45, 380000.00, 268500.00, '2026-10'),
  ('D-MKT',  '市场部',     28, 260000.00, 210400.00, '2026-10'),
  ('D-ADM',  '行政财务部', 16, 150000.00,  96800.00, '2026-10'),
  ('D-DEV',  '研发部',     45, 380000.00, 295200.00, '2026-11'),
  ('D-MKT',  '市场部',     28, 260000.00, 187600.00, '2026-11'),
  ('D-ADM',  '行政财务部', 16, 150000.00, 112300.00, '2026-11')
ON CONFLICT (dept_code) DO NOTHING;

-- ── 3. 表 2：部门考勤与工时月度汇总 ────────────────────────────────────
CREATE TABLE IF NOT EXISTS oa_center.oa_attendance_records (
  record_id         SERIAL PRIMARY KEY,
  emp_no            VARCHAR(16) NOT NULL,
  emp_name          VARCHAR(32) NOT NULL,
  dept_name         VARCHAR(64) NOT NULL,
  stat_month        VARCHAR(7) NOT NULL,
  work_days         INT NOT NULL,
  actual_days       INT NOT NULL,
  late_count        INT NOT NULL,
  leave_days        NUMERIC(5,1) NOT NULL,
  overtime_hours    NUMERIC(6,1) NOT NULL,
  attendance_status VARCHAR(16) NOT NULL
);
COMMENT ON TABLE oa_center.oa_attendance_records IS '部门考勤与工时统计表';
COMMENT ON COLUMN oa_center.oa_attendance_records.emp_no IS '工号';
COMMENT ON COLUMN oa_center.oa_attendance_records.emp_name IS '员工姓名';
COMMENT ON COLUMN oa_center.oa_attendance_records.dept_name IS '所属部门';
COMMENT ON COLUMN oa_center.oa_attendance_records.stat_month IS '考勤月份';
COMMENT ON COLUMN oa_center.oa_attendance_records.work_days IS '应出勤天数';
COMMENT ON COLUMN oa_center.oa_attendance_records.actual_days IS '实际出勤天数';
COMMENT ON COLUMN oa_center.oa_attendance_records.late_count IS '迟到次数';
COMMENT ON COLUMN oa_center.oa_attendance_records.leave_days IS '请假天数';
COMMENT ON COLUMN oa_center.oa_attendance_records.overtime_hours IS '加班时长(小时)';
COMMENT ON COLUMN oa_center.oa_attendance_records.attendance_status IS '考勤评级';

INSERT INTO oa_center.oa_attendance_records
  (emp_no, emp_name, dept_name, stat_month, work_days, actual_days,
   late_count, leave_days, overtime_hours, attendance_status)
VALUES
  ('E001', '张三', '研发部', '2026-10', 21, 21, 0, 0, 18.5, '全勤'),
  ('E002', '李四', '研发部', '2026-10', 21, 20, 1, 1.0, 12.0, '正常'),
  ('E003', '王五', '研发部', '2026-10', 21, 19, 2, 2.0,  9.5, '正常'),
  ('E004', '赵六', '市场部', '2026-10', 21, 21, 0, 0, 14.0, '全勤'),
  ('E005', '孙七', '市场部', '2026-10', 21, 18, 3, 3.0,  4.5, '异常需关注'),
  ('E006', '周八', '行政财务部', '2026-10', 21, 21, 0, 0,  6.0, '全勤'),
  ('E007', '吴九', '研发部', '2026-11', 22, 22, 0, 0, 21.0, '全勤'),
  ('E008', '郑十', '研发部', '2026-11', 22, 21, 1, 1.0, 15.5, '正常'),
  ('E009', '李四', '研发部', '2026-11', 22, 22, 0, 0, 10.0, '全勤'),
  ('E010', '王五', '研发部', '2026-11', 22, 20, 2, 2.0,  8.0, '正常'),
  ('E011', '赵六', '市场部', '2026-11', 22, 21, 1, 1.0, 16.5, '正常'),
  ('E012', '孙七', '市场部', '2026-11', 22, 19, 4, 3.0,  3.5, '异常需关注'),
  ('E013', '周八', '行政财务部', '2026-11', 22, 22, 0, 0,  7.5, '全勤')
ON CONFLICT DO NOTHING;

-- ── 4. 表 3：OA 报销单与审批流效 ───────────────────────────────────────
CREATE TABLE IF NOT EXISTS oa_center.oa_expense_claims (
  claim_no        VARCHAR(24) PRIMARY KEY,
  applicant_name  VARCHAR(32) NOT NULL,
  dept_name       VARCHAR(64) NOT NULL,
  expense_type    VARCHAR(16) NOT NULL,
  amount_yuan     NUMERIC(12,2) NOT NULL,
  submit_date     DATE NOT NULL,
  approve_status  VARCHAR(16) NOT NULL,
  approval_hours  NUMERIC(6,1) NOT NULL,
  approver_name   VARCHAR(32) NOT NULL
);
COMMENT ON TABLE oa_center.oa_expense_claims IS 'OA报销单与审批流效表';
COMMENT ON COLUMN oa_center.oa_expense_claims.claim_no IS '报销单号';
COMMENT ON COLUMN oa_center.oa_expense_claims.applicant_name IS '申请人';
COMMENT ON COLUMN oa_center.oa_expense_claims.dept_name IS '所属部门';
COMMENT ON COLUMN oa_center.oa_expense_claims.expense_type IS '报销类别';
COMMENT ON COLUMN oa_center.oa_expense_claims.amount_yuan IS '报销金额(元)';
COMMENT ON COLUMN oa_center.oa_expense_claims.submit_date IS '提交日期';
COMMENT ON COLUMN oa_center.oa_expense_claims.approve_status IS '审批状态';
COMMENT ON COLUMN oa_center.oa_expense_claims.approval_hours IS '审批耗时(小时)';
COMMENT ON COLUMN oa_center.oa_expense_claims.approver_name IS '当前或终审审批人';

INSERT INTO oa_center.oa_expense_claims
  (claim_no, applicant_name, dept_name, expense_type, amount_yuan,
   submit_date, approve_status, approval_hours, approver_name)
VALUES
  ('BX-202610-001', '张三', '研发部', '差旅交通', 1860.00, '2026-10-09', '已办结', 5.5, 'admin'),
  ('BX-202610-002', '李四', '研发部', '日常办公',  320.50, '2026-10-12', '已办结', 3.0, 'admin'),
  ('BX-202610-003', '赵六', '市场部', '市场活动', 15800.00, '2026-10-15', '已办结', 9.5, 'admin'),
  ('BX-202610-004', '孙七', '市场部', '客户招待', 4200.00, '2026-10-18', '已办结', 7.0, 'admin'),
  ('BX-202610-005', '王五', '研发部', '差旅住宿', 2600.00, '2026-10-21', '已驳回', 12.5, 'admin'),
  ('BX-202610-006', '周八', '行政财务部', '日常办公', 145.80, '2026-10-25', '已办结', 2.5, 'admin'),
  ('BX-202611-001', '张三', '研发部', '差旅交通', 2140.00, '2026-11-03', '已办结', 6.0, 'admin'),
  ('BX-202611-002', '吴九', '研发部', '日常办公',  560.00, '2026-11-05', '审批中', 14.0, 'admin'),
  ('BX-202611-003', '赵六', '市场部', '市场活动', 22600.00, '2026-11-07', '审批中', 20.5, 'admin'),
  ('BX-202611-004', '孙七', '市场部', '差旅住宿', 3180.00, '2026-11-10', '已办结', 8.0, 'admin'),
  ('BX-202611-005', '李四', '研发部', '差旅交通',  980.00, '2026-11-12', '已办结', 4.5, 'admin'),
  ('BX-202611-006', '郑十', '研发部', '客户招待', 2740.00, '2026-11-14', '审批中', 18.0, 'admin'),
  ('BX-202611-007', '周八', '行政财务部', '日常办公',  96.40, '2026-11-16', '已办结', 2.0, 'admin')
ON CONFLICT (claim_no) DO NOTHING;

-- ── 5. 表 4：员工花名册（含高敏列，验证 A24 敏感列物理屏蔽）────────────
CREATE TABLE IF NOT EXISTS oa_center.oa_employees (
  emp_no            VARCHAR(16) PRIMARY KEY,
  emp_name          VARCHAR(32) NOT NULL,
  dept_name         VARCHAR(64) NOT NULL,
  job_title         VARCHAR(64) NOT NULL,
  join_date         DATE NOT NULL,
  employment_status VARCHAR(16) NOT NULL,
  base_salary       NUMERIC(12,2) NOT NULL,
  id_card_no        VARCHAR(32) NOT NULL,
  bank_account      VARCHAR(40) NOT NULL
);
COMMENT ON TABLE oa_center.oa_employees IS '企业员工花名册';
COMMENT ON COLUMN oa_center.oa_employees.emp_no IS '工号';
COMMENT ON COLUMN oa_center.oa_employees.emp_name IS '姓名';
COMMENT ON COLUMN oa_center.oa_employees.dept_name IS '部门';
COMMENT ON COLUMN oa_center.oa_employees.job_title IS '岗位名称';
COMMENT ON COLUMN oa_center.oa_employees.join_date IS '入职日期';
COMMENT ON COLUMN oa_center.oa_employees.employment_status IS '在职状态';
COMMENT ON COLUMN oa_center.oa_employees.base_salary IS '基本月薪(元)';
COMMENT ON COLUMN oa_center.oa_employees.id_card_no IS '身份证号';
COMMENT ON COLUMN oa_center.oa_employees.bank_account IS '工资卡号';

INSERT INTO oa_center.oa_employees
  (emp_no, emp_name, dept_name, job_title, join_date, employment_status,
   base_salary, id_card_no, bank_account)
VALUES
  ('E001', '张三', '研发部', '后端工程师',   '2023-03-01', '在职', 28000.00, '110101199001011234', '6222020100011111000'),
  ('E002', '李四', '研发部', '测试工程师',   '2023-06-15', '在职', 22000.00, '110101199205052345', '6222020100022222000'),
  ('E003', '王五', '研发部', '前端工程师',   '2024-01-08', '在职', 21000.00, '110101199309093456', '6222020100033333000'),
  ('E004', '赵六', '市场部', '市场经理',     '2022-09-01', '在职', 25000.00, '310101198805054567', '6222020100044444000'),
  ('E005', '孙七', '市场部', '活动策划',     '2024-05-20', '在职', 16000.00, '310101199611116789', '6222020100055555000'),
  ('E006', '周八', '行政财务部', '财务主管', '2021-12-01', '在职', 26000.00, '440101198707077890', '6222020100066666000')
ON CONFLICT (emp_no) DO NOTHING;

-- ── 6. 只读授权（表级 SELECT；新表默认继承不到，故显式授予）────────────
GRANT SELECT ON ALL TABLES IN SCHEMA oa_center TO oa_readonly;
