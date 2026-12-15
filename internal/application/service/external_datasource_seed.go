package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/lib/pq"
)

// ErrDemoSeedDisabled 在生产环境未显式开启 ENABLE_DEMO_SEED=true 时拒绝装载演练数据。
var ErrDemoSeedDisabled = errors.New("生产环境已禁用演练数据装载，如需开启请设置 ENABLE_DEMO_SEED=true")

// IsDemoSeedEnabled 判断当前环境是否允许「一键装载 OA 演练 / ERP 演练」。
// 规则（任务137/#6）：
//   - 若显式配置了 ENABLE_DEMO_SEED，按布尔值解析（true/1/yes/on 开启，其余关闭）；
//   - 若未配置 ENABLE_DEMO_SEED：当 GIN_MODE=release 时默认关闭（false），
//     非 release 开发/测试模式下默认允许（true）。
func IsDemoSeedEnabled() bool {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv("ENABLE_DEMO_SEED")))
	switch raw {
	case "true", "1", "yes", "on":
		return true
	case "false", "0", "no", "off":
		return false
	}
	return !strings.EqualFold(strings.TrimSpace(os.Getenv("GIN_MODE")), "release")
}

// 任务124/137/A21,A24,A25：风帆轻量数据中台 · 本地只读 OA 演练库一键装载。
//
// 分层（云 RDS 兼容）：
//   - 000160/000161 主迁移链已改为无害空迁移（避免云托管 RDS 因无 CREATEROLE 权限启动卡死）；
//   - 管理员在允许演练的环境（ENABLE_DEMO_SEED=true 或非 release 开发模式）点击「一键装载」时，
//     ensureOADataCenterSchemaPG 按需幂等执行 scripts/seed-oa-datacenter.sql 同源 SQL
//     补齐 oa_center Schema、oa_readonly 只读角色及 4 张 OA 业务表（若无 CREATEROLE 权限且
//     DBA 已预先手工执行 scripts/seed-oa-datacenter.sql 则优雅复用）；
//   - 再编排数据源生命周期：查重 → Create/Update → Test（A21 只读认证）→
//     Enable → ScanSchema → 语义层（表白名单全开 + 中文业务字典 + 高敏列 IsSensitive）。

// demoOADataSourceName 是演练数据源的固定名称（幂等键）。
const demoOADataSourceName = "风帆 OA 与考勤报销数据中台（只读演练库）"

// demoOATableBusinessNames 四张表的中文语义。
var demoOATableBusinessNames = map[string]string{
	"oa_departments_view":   "部门编制与预算执行表",
	"oa_attendance_records": "部门考勤与工时统计表",
	"oa_expense_claims":     "OA报销单与审批流效表",
	"oa_employees":          "企业员工花名册",
}

// demoOAColumnBusinessNames 字段中文业务字典（缩写 → 业务含义）。
var demoOAColumnBusinessNames = map[string]string{
	"dept_code":           "部门编码",
	"dept_name":           "部门名称",
	"headcount":           "在编人数",
	"monthly_budget_yuan": "月度预算(元)",
	"used_budget_yuan":    "已用报销总额(元)",
	"updated_month":       "统计月份",
	"emp_no":              "工号",
	"emp_name":            "员工姓名",
	"stat_month":          "考勤月份",
	"work_days":           "应出勤天数",
	"actual_days":         "实际出勤天数",
	"late_count":          "迟到次数",
	"leave_days":          "请假天数",
	"overtime_hours":      "加班时长(小时)",
	"attendance_status":   "考勤评级",
	"claim_no":            "报销单号",
	"applicant_name":      "申请人",
	"expense_type":        "报销类别",
	"amount_yuan":         "报销金额(元)",
	"submit_date":         "提交日期",
	"approve_status":      "审批状态",
	"approval_hours":      "审批耗时(小时)",
	"approver_name":       "当前或终审审批人",
	"job_title":           "岗位名称",
	"join_date":           "入职日期",
	"employment_status":   "在职状态",
	"base_salary":         "基本月薪(元)",
	"id_card_no":          "身份证号",
	"bank_account":        "工资卡号",
}

// demoOASensitiveColumns 高敏列集合（A24：语义层强制 IsSensitive）。
var demoOASensitiveColumns = map[string]bool{
	"base_salary":  true,
	"id_card_no":   true,
	"bank_account": true,
}

// oaSchemaEnsurer 可在包内单测注入，避免在无 PG 环境下依赖真实数据库建表。
var oaSchemaEnsurer = ensureOADataCenterSchemaPG

// SeedDemoOADataCenter 一键装载 OA 演练数据中台（任务124/137）。仅公司根租户可调
// （requireCompanyWrite，与数据源写路径同一道闸）。返回就绪的数据源。
func (s *externalDataSourceService) SeedDemoOADataCenter(
	ctx context.Context, tenantID uint64,
) (*types.ExternalDataSource, error) {
	if !IsDemoSeedEnabled() {
		return nil, apperrors.NewForbiddenError(ErrDemoSeedDisabled.Error())
	}

	// 数据源与语义层是公司级资产：与 Create/Update 同一道公司写闸。
	tenantID, err := s.requireCompanyWrite(ctx, tenantID)
	if err != nil {
		return nil, err
	}

	// 幂等 + 自愈（任务124 返工 P1-4）：只有「已启用且上次只读校验通过」的
	// 同名单才算就绪；半成品行（首次装载中途失败、密码/主机变了、被停用）
	// 必须原地补跑 Update → Test → Enable → ScanSchema → 白名单，否则管理员
	// 再点「一键装载」永远拿不到能用的数据源。
	existing := s.findDemoDataSource(ctx, tenantID)
	if existing != nil && existing.Enabled && existing.LastTestOK != nil && *existing.LastTestOK {
		if err := s.applyDemoWhitelist(ctx, tenantID, existing.ID); err != nil {
			return nil, err
		}
		return existing, nil
	}

	demoPassword := strings.TrimSpace(os.Getenv("OA_DEMO_READONLY_PASSWORD"))
	if demoPassword == "" {
		return nil, errors.New(
			"demo datasource: OA_DEMO_READONLY_PASSWORD is required " +
				"(set it to the oa_readonly role password for scripts/seed-oa-datacenter.sql)")
	}

	if err := oaSchemaEnsurer(ctx, demoPassword); err != nil {
		return nil, fmt.Errorf(
			"demo oa datasource bootstrap schema failed (run scripts/seed-oa-datacenter.sql manually if using cloud RDS without CREATEROLE): %w",
			err,
		)
	}

	input := CreateExternalDataSourceInput{
		Name:     demoOADataSourceName,
		Driver:   "postgres",
		Host:     strings.TrimSpace(envOr("OA_DEMO_DB_HOST", "127.0.0.1")),
		Port:     parseIntDefault(os.Getenv("DB_PORT"), 5432),
		Database: strings.TrimSpace(envOr("DB_NAME", "WeKnora")),
		Username: "oa_readonly",
		Password: demoPassword,
	}

	ds := existing
	if ds == nil {
		ds, err = s.Create(ctx, tenantID, input)
		if err != nil {
			return nil, err
		}
	} else {
		updated, updateErr := s.Update(ctx, tenantID, ds.ID, input)
		if updateErr != nil {
			return nil, fmt.Errorf("demo datasource self-heal update failed: %w", updateErr)
		}
		ds = updated
	}

	// 只读认证（A21）：该角色非 rolsuper、public 全 REVOKE、oa_center 仅 SELECT —— 必须通过才可启用。
	if err := s.enableVerifiedDemo(ctx, tenantID, ds.ID); err != nil {
		return nil, err
	}
	if _, err := s.ScanSchema(ctx, tenantID, ds.ID); err != nil {
		return nil, err
	}
	if err := s.applyDemoWhitelist(ctx, tenantID, ds.ID); err != nil {
		return nil, err
	}
	logger.Infof(ctx, "[datasource] demo OA datacenter seeded: tenant=%d ds=%s healed=%v",
		tenantID, ds.ID, existing != nil)
	return s.repo.Get(ctx, tenantID, ds.ID)
}

// ensureOADataCenterSchemaPG 在本地 PostgreSQL 演练库中按需幂等补齐 oa_center
// Schema、oa_readonly 只读角色及 4 张 OA 演示表（与 scripts/seed-oa-datacenter.sql 同源）。
func ensureOADataCenterSchemaPG(ctx context.Context, demoPassword string) error {
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("DB_DRIVER")), "postgres") {
		return nil
	}
	host := strings.TrimSpace(os.Getenv("DB_HOST"))
	user := strings.TrimSpace(os.Getenv("DB_USER"))
	if host == "" || user == "" {
		return nil
	}
	port := parseIntDefault(os.Getenv("DB_PORT"), 5432)
	dbName := strings.TrimSpace(envOr("DB_NAME", "WeKnora"))
	dbPass := os.Getenv("DB_PASSWORD")
	sslMode := strings.TrimSpace(envOr("DB_SSLMODE", "disable"))

	u := &url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(user, dbPass),
		Host:   net.JoinHostPort(host, strconv.Itoa(port)),
		Path:   "/" + dbName,
	}
	q := url.Values{}
	q.Set("connect_timeout", "8")
	q.Set("sslmode", sslMode)
	u.RawQuery = q.Encode()

	connector, err := pq.NewConnector(u.String())
	if err != nil {
		return err
	}
	db := sql.OpenDB(connector)
	defer db.Close()
	db.SetMaxOpenConns(1)

	runCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	if err := db.PingContext(runCtx); err != nil {
		return err
	}

	tx, err := db.BeginTx(runCtx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(
		runCtx, "SELECT set_config('app.oa_readonly_password', $1, true)", demoPassword,
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(runCtx, oaDataCenterBootstrapSQL); err != nil {
		// 若 DBA 已预先用高权限账号手工执行 scripts/seed-oa-datacenter.sql，
		// 普通应用账号无 CREATEROLE 权限时，只要 4 张表已就绪即允许继续。
		_ = tx.Rollback()
		var cnt int
		checkErr := db.QueryRowContext(runCtx, `
			SELECT COUNT(*)
			FROM information_schema.tables
			WHERE table_schema = 'oa_center'
			  AND table_name IN ('oa_departments_view','oa_attendance_records','oa_expense_claims','oa_employees')
		`).Scan(&cnt)
		if checkErr == nil && cnt == 4 {
			logger.Warnf(ctx, "[datasource] oa_center DDL skipped (already provisioned externally via scripts/seed-oa-datacenter.sql): %v", err)
			return nil
		}
		return err
	}
	return tx.Commit()
}

// oaDataCenterBootstrapSQL 与 scripts/seed-oa-datacenter.sql 同源。
const oaDataCenterBootstrapSQL = `
CREATE SCHEMA IF NOT EXISTS oa_center;

DO $$
DECLARE
  pw text := NULLIF(current_setting('app.oa_readonly_password', true), '');
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'oa_readonly') THEN
    IF pw IS NOT NULL THEN
      EXECUTE format(
        'CREATE ROLE oa_readonly LOGIN PASSWORD %L NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT',
        pw
      );
    ELSE
      CREATE ROLE oa_readonly LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT;
    END IF;
  ELSIF pw IS NOT NULL THEN
    EXECUTE format('ALTER ROLE oa_readonly WITH LOGIN PASSWORD %L', pw);
  END IF;
END $$;

REVOKE ALL ON SCHEMA public FROM oa_readonly;
REVOKE ALL ON SCHEMA oa_center FROM oa_readonly;
GRANT USAGE ON SCHEMA oa_center TO oa_readonly;
ALTER ROLE oa_readonly SET search_path TO oa_center;

CREATE TABLE IF NOT EXISTS oa_center.oa_departments_view (
  dept_code           VARCHAR(16) PRIMARY KEY,
  dept_name           VARCHAR(64) NOT NULL,
  headcount           INT NOT NULL,
  monthly_budget_yuan NUMERIC(14,2) NOT NULL,
  used_budget_yuan    NUMERIC(14,2) NOT NULL,
  updated_month       VARCHAR(7) NOT NULL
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
  ('D-DEV', '研发部',     45, 380000.00, 268500.00, '2026-10'),
  ('D-MKT', '市场部',     28, 260000.00, 210400.00, '2026-10'),
  ('D-ADM', '行政财务部', 16, 150000.00,  96800.00, '2026-10'),
  ('D-DEV', '研发部',     45, 380000.00, 295200.00, '2026-11'),
  ('D-MKT', '市场部',     28, 260000.00, 187600.00, '2026-11'),
  ('D-ADM', '行政财务部', 16, 150000.00, 112300.00, '2026-11')
ON CONFLICT (dept_code) DO NOTHING;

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
  ('E001', '张三', '研发部',     '2026-10', 21, 21, 0, 0,   18.5, '全勤'),
  ('E002', '李四', '研发部',     '2026-10', 21, 20, 1, 1.0, 12.0, '正常'),
  ('E003', '王五', '研发部',     '2026-10', 21, 19, 2, 2.0,  9.5, '正常'),
  ('E004', '赵六', '市场部',     '2026-10', 21, 21, 0, 0,   14.0, '全勤'),
  ('E005', '孙七', '市场部',     '2026-10', 21, 18, 3, 3.0,  4.5, '异常需关注'),
  ('E006', '周八', '行政财务部', '2026-10', 21, 21, 0, 0,    6.0, '全勤'),
  ('E007', '吴九', '研发部',     '2026-11', 22, 22, 0, 0,   21.0, '全勤'),
  ('E008', '郑十', '研发部',     '2026-11', 22, 21, 1, 1.0, 15.5, '正常'),
  ('E009', '李四', '研发部',     '2026-11', 22, 22, 0, 0,   10.0, '全勤'),
  ('E010', '王五', '研发部',     '2026-11', 22, 20, 2, 2.0,  8.0, '正常'),
  ('E011', '赵六', '市场部',     '2026-11', 22, 21, 1, 1.0, 16.5, '正常'),
  ('E012', '孙七', '市场部',     '2026-11', 22, 19, 4, 3.0,  3.5, '异常需关注'),
  ('E013', '周八', '行政财务部', '2026-11', 22, 22, 0, 0,    7.5, '全勤')
ON CONFLICT DO NOTHING;

CREATE TABLE IF NOT EXISTS oa_center.oa_expense_claims (
  claim_no       VARCHAR(24) PRIMARY KEY,
  applicant_name VARCHAR(32) NOT NULL,
  dept_name      VARCHAR(64) NOT NULL,
  expense_type   VARCHAR(16) NOT NULL,
  amount_yuan    NUMERIC(12,2) NOT NULL,
  submit_date    DATE NOT NULL,
  approve_status VARCHAR(16) NOT NULL,
  approval_hours NUMERIC(6,1) NOT NULL,
  approver_name  VARCHAR(32) NOT NULL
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
  ('BX-202610-001', '张三', '研发部',     '差旅交通',  1860.00, '2026-10-09', '已办结',  5.5, 'admin'),
  ('BX-202610-002', '李四', '研发部',     '日常办公',   320.50, '2026-10-12', '已办结',  3.0, 'admin'),
  ('BX-202610-003', '赵六', '市场部',     '市场活动', 15800.00, '2026-10-15', '已办结',  9.5, 'admin'),
  ('BX-202610-004', '孙七', '市场部',     '客户招待',  4200.00, '2026-10-18', '已办结',  7.0, 'admin'),
  ('BX-202610-005', '王五', '研发部',     '差旅住宿',  2600.00, '2026-10-21', '已驳回', 12.5, 'admin'),
  ('BX-202610-006', '周八', '行政财务部', '日常办公',   145.80, '2026-10-25', '已办结',  2.5, 'admin'),
  ('BX-202611-001', '张三', '研发部',     '差旅交通',  2140.00, '2026-11-03', '已办结',  6.0, 'admin'),
  ('BX-202611-002', '吴九', '研发部',     '日常办公',   560.00, '2026-11-05', '审批中', 14.0, 'admin'),
  ('BX-202611-003', '赵六', '市场部',     '市场活动', 22600.00, '2026-11-07', '审批中', 20.5, 'admin'),
  ('BX-202611-004', '孙七', '市场部',     '差旅住宿',  3180.00, '2026-11-10', '已办结',  8.0, 'admin'),
  ('BX-202611-005', '李四', '研发部',     '差旅交通',   980.00, '2026-11-12', '已办结',  4.5, 'admin'),
  ('BX-202611-006', '郑十', '研发部',     '客户招待',  2740.00, '2026-11-14', '审批中', 18.0, 'admin'),
  ('BX-202611-007', '周八', '行政财务部', '日常办公',    96.40, '2026-11-16', '已办结',  2.0, 'admin')
ON CONFLICT (claim_no) DO NOTHING;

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
  ('E001', '张三', '研发部',     '后端工程师', '2023-03-01', '在职', 28000.00, '110101199001011234', '6222020100011111000'),
  ('E002', '李四', '研发部',     '测试工程师', '2023-06-15', '在职', 22000.00, '110101199205052345', '6222020100022222000'),
  ('E003', '王五', '研发部',     '前端工程师', '2024-01-08', '在职', 21000.00, '110101199309093456', '6222020100033333000'),
  ('E004', '赵六', '市场部',     '市场经理',   '2022-09-01', '在职', 25000.00, '310101198805054567', '6222020100044444000'),
  ('E005', '孙七', '市场部',     '活动策划',   '2024-05-20', '在职', 16000.00, '310101199611116789', '6222020100055555000'),
  ('E006', '周八', '行政财务部', '财务主管',   '2021-12-01', '在职', 26000.00, '440101198707077890', '6222020100066666000')
ON CONFLICT (emp_no) DO NOTHING;

GRANT SELECT ON ALL TABLES IN SCHEMA oa_center TO oa_readonly;
`

// findDemoDataSource 按固定名称找演练数据源。
func (s *externalDataSourceService) findDemoDataSource(
	ctx context.Context, tenantID uint64,
) *types.ExternalDataSource {
	rows, err := s.repo.List(ctx, tenantID)
	if err != nil {
		return nil
	}
	for _, ds := range rows {
		if ds != nil && ds.Name == demoOADataSourceName {
			return ds
		}
	}
	return nil
}

// applyDemoWhitelist 声明式重放语义层：4 张表白名单全开 + 中文业务字典 +
// 高敏列 IsSensitive。按真实扫描结果逐项配置，避免与表结构漂移。
func (s *externalDataSourceService) applyDemoWhitelist(
	ctx context.Context, tenantID uint64, dsID string,
) error {
	tables, err := s.ListTables(ctx, tenantID, dsID)
	if err != nil {
		return err
	}
	columns, err := s.ListColumns(ctx, tenantID, dsID)
	if err != nil {
		return err
	}
	for _, t := range tables {
		if t == nil {
			continue
		}
		if err := s.SetTableEnabled(ctx, tenantID, dsID, t.Name, true); err != nil {
			return err
		}
	}
	for _, c := range columns {
		if c == nil {
			continue
		}
		business := demoOAColumnBusinessNames[strings.ToLower(c.ColumnName)]
		sensitive := demoOASensitiveColumns[strings.ToLower(c.ColumnName)]
		if business == "" && !sensitive {
			continue // 扫描出的无关列保持默认
		}
		if err := s.UpdateColumnMeta(ctx, tenantID, dsID, c.Table, c.ColumnName,
			business, sensitive); err != nil {
			return err
		}
	}
	return nil
}

// envOr 返回环境变量值，未设置或为空时回退默认。
func envOr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

// parseIntDefault 解析整数，非法/非正值回退默认。
func parseIntDefault(raw string, def int) int {
	raw = strings.TrimSpace(raw)
	n := 0
	for _, ch := range raw {
		if ch < '0' || ch > '9' {
			return def
		}
		n = n*10 + int(ch-'0')
	}
	if n <= 0 {
		return def
	}
	return n
}

// Test reports a rejected credential as a successful probe with ReadOnly=false.
func (s *externalDataSourceService) enableVerifiedDemo(ctx context.Context, tenantID uint64, id string) error {
	result, err := s.Test(ctx, tenantID, id)
	if err != nil {
		return fmt.Errorf("demo datasource readonly check failed: %w", err)
	}
	if !result.ReadOnly {
		return fmt.Errorf("%w: %s", ErrExternalDBNotReadOnly, result.Reason)
	}
	return s.Enable(ctx, tenantID, id)
}
