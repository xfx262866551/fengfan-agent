package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// 任务124/A21,A24,A25：风帆轻量数据中台 · 本地只读 OA 演练库一键装载。
//
// 分层（零 SQL 的纯编排）：
//   - Schema 与物理只读角色由迁移 000160 一次性供给（角色对 public 全
//     REVOKE：WeKnora 自身系统表对它不可见）；
//   - 4 张 OA 业务表与演练数据由迁移 000161 一次性供给（服务启动即就绪）；
//   - 本方法只编排数据源生命周期：查重 → Create → Test（A21 只读认证）→
//     Enable → ScanSchema → 语义层（表白名单全开 + 中文业务字典 + 高敏列
//     IsSensitive，声明式可重放）。
//
// 角色密码不经过 Go 源码：与迁移 000160 一致，由环境变量
// OA_DEMO_READONLY_PASSWORD 提供（.env 演练默认值见 .env.example）。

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

// SeedDemoOADataCenter 一键装载 OA 演练数据中台（任务124）。仅公司根租户可调
// （requireCompanyWrite，与数据源写路径同一道闸）。返回就绪的数据源。
func (s *externalDataSourceService) SeedDemoOADataCenter(
	ctx context.Context, tenantID uint64,
) (*types.ExternalDataSource, error) {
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

	// Host/密码都可配（任务124 返工 P1-4）：
	//   - Host 默认 127.0.0.1——SSRF 白名单放行的是这串字面量，DB_HOST 常写
	//     localhost 会被受限端口 5432 拦截（白名单不按 DNS 豁免主机名）。
	//     但 Docker Compose 部署下 PG 容器名是 postgres，同机回环反而连不通，
	//     所以允许 OA_DEMO_DB_HOST 覆盖。
	//   - 密码只从环境变量读（与迁移 000160 建角色同源），不在源码里固化。
	//     **写库前**就校验非空：空密码会让 Test 认证失败并留下一条半成品行，
	//     这正是审计抓到的「一键装载永久死锁」的诱因之一。
	demoPassword := strings.TrimSpace(os.Getenv("OA_DEMO_READONLY_PASSWORD"))
	if demoPassword == "" {
		return nil, errors.New(
			"demo datasource: OA_DEMO_READONLY_PASSWORD is required " +
				"(set it to the oa_readonly role password created by migration 000160)")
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
		// 半成品自愈：同步连接参数（Update 会因连接参数变化清掉旧的
		// Enabled/LastTestOK，随后 Test → Enable 重建结论）。
		updated, updateErr := s.Update(ctx, tenantID, ds.ID, input)
		if updateErr != nil {
			return nil, fmt.Errorf("demo datasource self-heal update failed: %w", updateErr)
		}
		ds = updated
	}

	// 只读认证（A21）：该角色（迁移 000160 建立）非 rolsuper、public 全
	// REVOKE、oa_center 仅 SELECT —— 必须通过才可启用。
	if _, err := s.Test(ctx, tenantID, ds.ID); err != nil {
		return nil, fmt.Errorf("demo datasource readonly check failed: %w", err)
	}
	if err := s.Enable(ctx, tenantID, ds.ID); err != nil {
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
