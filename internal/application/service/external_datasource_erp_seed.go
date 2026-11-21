package service

import (
	"context"
	"database/sql"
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

// 任务134/A21,A24,A25：风帆轻量数据中台 · ERP 产供销与财务只读演练库一键装载。
//
// 对齐金蝶云星空（STK_Inventory / SAL_SaleOrder / PUR_PurchaseOrder /
// AR_receivable & AP_Payable）与用友 YonBIP 同构模型：
//   - 若当前运行在 PostgreSQL 上且未预先手工执行 scripts/seed-erp-datacenter.sql，
//     ensureERPDataCenterSchema 幂等补齐 erp_center Schema、erp_readonly 只读角色、
//     4 张 ERP 业务表与演练数据；
//   - 再编排标准数据源生命周期：查重 → Create/自愈 Update → Test（A21 只读认证）
//     → Enable → ScanSchema → 语义层白名单（4 表全开 + 中文业务字典 + A24 高敏列
//     unit_cost_yuan / contract_discount_rate 物理屏蔽）。
//
// 角色密码绝不写入 Go 源码：统一从环境变量 ERP_DEMO_READONLY_PASSWORD 读取，
// 为空时在写库前即 fail-fast 报错，避免留下半成品数据源。

const demoERPDataSourceName = "风帆 ERP 产供销与财务数据中台（只读演练库）"

// demoERPTableBusinessNames 四张 ERP 表的中文业务语义（也是允许启用的表清单）。
var demoERPTableBusinessNames = map[string]string{
	"erp_inventory":       "ERP物料即时库存与安全水位表",
	"erp_sales_orders":    "ERP销售订单交付与回款表",
	"erp_purchase_orders": "ERP采购订单与供应商履约表",
	"erp_ar_ap_ledger":    "ERP应收应付账龄与逾期台账",
}

// demoERPColumnBusinessNames 四张 ERP 表的字段中文业务字典（列名 → 业务含义）。
var demoERPColumnBusinessNames = map[string]string{
	// erp_inventory
	"material_code":    "物料编码",
	"material_name":    "物料名称",
	"category":         "物料分类",
	"warehouse_name":   "仓库名称",
	"on_hand_qty":      "账面库存数量",
	"available_qty":    "可用库存数量",
	"safety_stock_qty": "安全库存水位",
	"unit_cost_yuan":   "单位采购成本(元)",
	"updated_date":     "库存更新日期",
	// erp_sales_orders & erp_purchase_orders 公共字段（表级覆盖见下）
	"bill_no":                "单据编号",
	"order_date":             "下单日期",
	"customer_name":          "客户名称",
	"dept_name":              "所属部门",
	"salesperson":            "销售员",
	"order_amount_yuan":      "订单金额(元)",
	"received_amount_yuan":   "已回款金额(元)",
	"delivery_due_date":      "要求交货日期",
	"bill_status":            "单据状态",
	"supplier_name":          "供应商名称",
	"order_qty":              "采购数量",
	"contract_discount_rate": "合同协议折扣率",
	"expected_arrival_date":  "预计到货日期",
	// erp_ar_ap_ledger
	"ledger_no":             "往来台账单号",
	"ledger_type":           "往来类型(应收AR/应付AP)",
	"counterparty_name":     "往来单位名称",
	"due_date":              "到期日",
	"total_amount_yuan":     "应收应付总额(元)",
	"unsettled_amount_yuan": "未核销余额(元)",
	"overdue_days":          "逾期天数",
	"doc_status":            "核销状态",
}

// demoERPTableColumnBusinessNames 针对同名字段在不同表里的精细中文业务名。
var demoERPTableColumnBusinessNames = map[string]string{
	"erp_sales_orders.bill_no":              "销售订单号",
	"erp_sales_orders.dept_name":            "销售部门",
	"erp_purchase_orders.bill_no":           "采购订单号",
	"erp_purchase_orders.order_date":        "采购日期",
	"erp_purchase_orders.order_amount_yuan": "采购金额(元)",
	"erp_ar_ap_ledger.dept_name":            "责任部门",
}

// demoERPSensitiveColumns A24 高敏列集合（不进 NL2SQL prompt，SQL 出现即拦截）。
var demoERPSensitiveColumns = map[string]bool{
	"unit_cost_yuan":         true,
	"contract_discount_rate": true,
}

func resolveERPColumnBusinessName(tableName, colName string) string {
	t := strings.ToLower(strings.TrimSpace(tableName))
	c := strings.ToLower(strings.TrimSpace(colName))
	if v := demoERPTableColumnBusinessNames[t+"."+c]; v != "" {
		return v
	}
	return demoERPColumnBusinessNames[c]
}

// erpSchemaEnsurer 可在包内单测注入，避免在无 PG 环境下依赖真实数据库建表。
var erpSchemaEnsurer = ensureERPDataCenterSchemaPG

// SeedDemoERPDataCenter 一键装载 ERP 演练数据中台（任务134）。
// 仅公司根租户管理员可调（requireCompanyWrite，部门管理员返回 403）。
func (s *externalDataSourceService) SeedDemoERPDataCenter(
	ctx context.Context, tenantID uint64,
) (*types.ExternalDataSource, error) {
	if !IsDemoSeedEnabled() {
		return nil, apperrors.NewForbiddenError(ErrDemoSeedDisabled.Error())
	}
	tenantID, err := s.requireCompanyWrite(ctx, tenantID)
	if err != nil {
		return nil, err
	}

	existing := s.findDemoERPDataSource(ctx, tenantID)
	if existing != nil && existing.Enabled && existing.LastTestOK != nil && *existing.LastTestOK {
		if err := s.applyERPDemoWhitelist(ctx, tenantID, existing.ID); err != nil {
			return nil, err
		}
		return existing, nil
	}

	// 写库前先校验密码非空，避免因认证必败而在数据库留下半成品数据源行。
	demoPassword := strings.TrimSpace(os.Getenv("ERP_DEMO_READONLY_PASSWORD"))
	if demoPassword == "" {
		return nil, fmt.Errorf(
			"%w: ERP_DEMO_READONLY_PASSWORD is required "+
				"(set it to the erp_readonly role password for schema erp_center)",
			ErrExternalDSInvalid,
		)
	}

	if err := erpSchemaEnsurer(ctx, demoPassword); err != nil {
		return nil, fmt.Errorf("demo erp datasource bootstrap schema failed: %w", err)
	}

	input := CreateExternalDataSourceInput{
		Name:     demoERPDataSourceName,
		Driver:   "postgres",
		Host:     strings.TrimSpace(envOr("ERP_DEMO_DB_HOST", "127.0.0.1")),
		Port:     parseIntDefault(os.Getenv("DB_PORT"), 5432),
		Database: strings.TrimSpace(envOr("DB_NAME", "WeKnora")),
		Username: "erp_readonly",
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
			return nil, fmt.Errorf("demo erp datasource self-heal update failed: %w", updateErr)
		}
		ds = updated
	}

	// 只读认证（A21）：erp_readonly 必须非超级用户且仅具 SELECT 权限。
	if _, err := s.Test(ctx, tenantID, ds.ID); err != nil {
		return nil, fmt.Errorf("demo erp datasource readonly check failed: %w", err)
	}
	if err := s.Enable(ctx, tenantID, ds.ID); err != nil {
		return nil, err
	}
	if _, err := s.ScanSchema(ctx, tenantID, ds.ID); err != nil {
		return nil, err
	}
	if err := s.applyERPDemoWhitelist(ctx, tenantID, ds.ID); err != nil {
		return nil, err
	}
	logger.Infof(ctx, "[datasource] demo ERP datacenter seeded: tenant=%d ds=%s healed=%v",
		tenantID, ds.ID, existing != nil)
	return s.repo.Get(ctx, tenantID, ds.ID)
}

func (s *externalDataSourceService) findDemoERPDataSource(
	ctx context.Context, tenantID uint64,
) *types.ExternalDataSource {
	rows, err := s.repo.List(ctx, tenantID)
	if err != nil {
		return nil
	}
	for _, ds := range rows {
		if ds != nil && ds.Name == demoERPDataSourceName {
			return ds
		}
	}
	return nil
}

func (s *externalDataSourceService) applyERPDemoWhitelist(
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
		if _, allowed := demoERPTableBusinessNames[strings.ToLower(t.Name)]; !allowed {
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
		business := resolveERPColumnBusinessName(c.Table, c.ColumnName)
		sensitive := demoERPSensitiveColumns[strings.ToLower(c.ColumnName)]
		if business == "" && !sensitive {
			continue
		}
		if err := s.UpdateColumnMeta(ctx, tenantID, dsID, c.Table, c.ColumnName,
			business, sensitive); err != nil {
			return err
		}
	}
	return nil
}

// ensureERPDataCenterSchemaPG 在本地 PostgreSQL 演练库中幂等补齐 erp_center
// Schema、erp_readonly 只读角色及 4 张 ERP 演示表。非 PG 环境直接跳过。
func ensureERPDataCenterSchemaPG(ctx context.Context, demoPassword string) error {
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
		runCtx, "SELECT set_config('app.erp_readonly_password', $1, true)", demoPassword,
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(runCtx, erpDataCenterBootstrapSQL); err != nil {
		// 若 DBA 已预先用超级用户手工执行 scripts/seed-erp-datacenter.sql，
		// 普通应用账号可能没有 CREATEROLE 权限，此时若 4 张表已就绪则允许继续。
		_ = tx.Rollback()
		var cnt int
		checkErr := db.QueryRowContext(runCtx, `
			SELECT COUNT(*)
			FROM information_schema.tables
			WHERE table_schema = 'erp_center'
			  AND table_name IN ('erp_inventory','erp_sales_orders','erp_purchase_orders','erp_ar_ap_ledger')
		`).Scan(&cnt)
		if checkErr == nil && cnt == 4 {
			logger.Warnf(ctx, "[datasource] erp_center DDL skipped (already provisioned externally): %v", err)
			return nil
		}
		return err
	}
	return tx.Commit()
}

// erpDataCenterBootstrapSQL 与 scripts/seed-erp-datacenter.sql 保持同源结构与演示数据。
const erpDataCenterBootstrapSQL = `
CREATE SCHEMA IF NOT EXISTS erp_center;

DO $$
DECLARE
  pw text := NULLIF(current_setting('app.erp_readonly_password', true), '');
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'erp_readonly') THEN
    IF pw IS NOT NULL THEN
      EXECUTE format(
        'CREATE ROLE erp_readonly LOGIN PASSWORD %L NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT',
        pw
      );
    ELSE
      CREATE ROLE erp_readonly LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT;
    END IF;
  ELSIF pw IS NOT NULL THEN
    EXECUTE format('ALTER ROLE erp_readonly WITH LOGIN PASSWORD %L', pw);
  END IF;
END $$;

REVOKE ALL ON SCHEMA public FROM erp_readonly;
REVOKE ALL ON SCHEMA erp_center FROM erp_readonly;
GRANT USAGE ON SCHEMA erp_center TO erp_readonly;
ALTER ROLE erp_readonly SET search_path TO erp_center;

CREATE TABLE IF NOT EXISTS erp_center.erp_inventory (
  material_code    VARCHAR(32) PRIMARY KEY,
  material_name    VARCHAR(128) NOT NULL,
  category         VARCHAR(64) NOT NULL,
  warehouse_name   VARCHAR(64) NOT NULL,
  on_hand_qty      NUMERIC(14,2) NOT NULL,
  available_qty    NUMERIC(14,2) NOT NULL,
  safety_stock_qty NUMERIC(14,2) NOT NULL,
  unit_cost_yuan   NUMERIC(14,2) NOT NULL,
  updated_date     DATE NOT NULL
);
COMMENT ON TABLE erp_center.erp_inventory IS 'ERP物料即时库存与安全水位表';
COMMENT ON COLUMN erp_center.erp_inventory.material_code IS '物料编码';
COMMENT ON COLUMN erp_center.erp_inventory.material_name IS '物料名称';
COMMENT ON COLUMN erp_center.erp_inventory.category IS '物料分类';
COMMENT ON COLUMN erp_center.erp_inventory.warehouse_name IS '仓库名称';
COMMENT ON COLUMN erp_center.erp_inventory.on_hand_qty IS '账面库存数量';
COMMENT ON COLUMN erp_center.erp_inventory.available_qty IS '可用库存数量';
COMMENT ON COLUMN erp_center.erp_inventory.safety_stock_qty IS '安全库存水位';
COMMENT ON COLUMN erp_center.erp_inventory.unit_cost_yuan IS '单位采购成本(元)-高敏A24';
COMMENT ON COLUMN erp_center.erp_inventory.updated_date IS '库存更新日期';

INSERT INTO erp_center.erp_inventory
  (material_code, material_name, category, warehouse_name,
   on_hand_qty, available_qty, safety_stock_qty, unit_cost_yuan, updated_date)
VALUES
  ('MAT-1001', '工业伺服电机 400W',       '核心动力件', '成品总仓',   42.00,   36.00,   50.00, 1280.00, '2026-11-21'),
  ('MAT-1002', 'PLC 控制主板 V3',         '电控模组',   '电子料仓',   18.00,   12.00,   30.00,  860.00, '2026-11-21'),
  ('MAT-1003', '高精度滚珠丝杠 1605',     '传动部件',   '五金配件仓', 125.00, 110.00,   60.00,  340.00, '2026-11-21'),
  ('MAT-1004', '不锈钢法兰盘 DN50',       '结构件',     '五金配件仓', 380.00, 350.00,  150.00,   48.50, '2026-11-21'),
  ('MAT-1005', '光电接近传感器 NPN',      '传感元件',   '电子料仓',   24.00,   20.00,   80.00,   65.00, '2026-11-21'),
  ('MAT-1006', '防静电铝箔包装袋 500mm',  '包装耗材',   '包材原料仓', 2400.00, 2200.00, 1000.00, 2.40, '2026-11-21'),
  ('MAT-1007', '步进驱动器 DM542',        '电控模组',   '电子料仓',   95.00,   85.00,   40.00,  195.00, '2026-11-21'),
  ('MAT-1008', '铝合金型材 4040 (6米)',   '结构件',     '五金配件仓', 32.00,   28.00,   50.00,  142.00, '2026-11-21'),
  ('MAT-1009', '工业触摸屏 10.1寸',       '人机交互',   '成品总仓',   64.00,   60.00,   30.00,  920.00, '2026-11-21'),
  ('MAT-1010', '耐高温氟橡胶密封圈',      '标准辅料',   '包材原料仓', 680.00, 650.00,  300.00,    6.80, '2026-11-21')
ON CONFLICT (material_code) DO NOTHING;

CREATE TABLE IF NOT EXISTS erp_center.erp_sales_orders (
  bill_no              VARCHAR(32) PRIMARY KEY,
  order_date           DATE NOT NULL,
  customer_name        VARCHAR(128) NOT NULL,
  dept_name            VARCHAR(64) NOT NULL,
  salesperson          VARCHAR(32) NOT NULL,
  material_name        VARCHAR(128) NOT NULL,
  order_amount_yuan    NUMERIC(14,2) NOT NULL,
  received_amount_yuan NUMERIC(14,2) NOT NULL,
  delivery_due_date    DATE NOT NULL,
  bill_status          VARCHAR(24) NOT NULL
);
COMMENT ON TABLE erp_center.erp_sales_orders IS 'ERP销售订单交付与回款表';
COMMENT ON COLUMN erp_center.erp_sales_orders.bill_no IS '销售订单号';
COMMENT ON COLUMN erp_center.erp_sales_orders.order_date IS '下单日期';
COMMENT ON COLUMN erp_center.erp_sales_orders.customer_name IS '客户名称';
COMMENT ON COLUMN erp_center.erp_sales_orders.dept_name IS '销售部门';
COMMENT ON COLUMN erp_center.erp_sales_orders.salesperson IS '销售员';
COMMENT ON COLUMN erp_center.erp_sales_orders.material_name IS '物料名称';
COMMENT ON COLUMN erp_center.erp_sales_orders.order_amount_yuan IS '订单金额(元)';
COMMENT ON COLUMN erp_center.erp_sales_orders.received_amount_yuan IS '已回款金额(元)';
COMMENT ON COLUMN erp_center.erp_sales_orders.delivery_due_date IS '要求交货日期';
COMMENT ON COLUMN erp_center.erp_sales_orders.bill_status IS '单据状态';

INSERT INTO erp_center.erp_sales_orders
  (bill_no, order_date, customer_name, dept_name, salesperson,
   material_name, order_amount_yuan, received_amount_yuan, delivery_due_date, bill_status)
VALUES
  ('SO-202610-001', '2026-10-12', '华东精密机电有限公司', '大客户一部', '陈峰', '工业伺服电机 400W',   128000.00, 128000.00, '2026-10-28', '已关闭'),
  ('SO-202610-002', '2026-10-20', '苏州智联自动化科技',   '大客户一部', '陈峰', 'PLC 控制主板 V3',      86000.00,  43000.00, '2026-11-10', '部分发货'),
  ('SO-202611-001', '2026-11-02', '宁波海通装备制造',     '华东销售部', '林敏', '高精度滚珠丝杠 1605',  64500.00,  32250.00, '2026-11-15', '已审核'),
  ('SO-202611-002', '2026-11-05', '深圳新锐机器人股份',   '华南销售部', '周凯', '工业触摸屏 10.1寸',   145000.00,  72500.00, '2026-11-18', '生产中'),
  ('SO-202611-003', '2026-11-08', '杭州恒达智能产线',     '华东销售部', '林敏', '工业伺服电机 400W',    96000.00,  28800.00, '2026-11-25', '已审核'),
  ('SO-202611-004', '2026-11-11', '无锡鼎盛新能源',       '大客户一部', '陈峰', '步进驱动器 DM542',     54000.00,  54000.00, '2026-11-19', '已关闭'),
  ('SO-202611-005', '2026-11-14', '广州科越医疗器械',     '华南销售部', '周凯', '光电接近传感器 NPN',   38000.00,  11400.00, '2026-11-28', '待发货'),
  ('SO-202611-006', '2026-11-16', '北京航天机电研究所',   '华北销售部', '赵磊', 'PLC 控制主板 V3',     112000.00,      0.00, '2026-12-05', '待审核'),
  ('SO-202611-007', '2026-11-19', '成都精工机床厂',       '西南销售部', '刘洋', '铝合金型材 4040 (6米)', 47500.00, 14250.00, '2026-12-08', '已审核')
ON CONFLICT (bill_no) DO NOTHING;

CREATE TABLE IF NOT EXISTS erp_center.erp_purchase_orders (
  bill_no                VARCHAR(32) PRIMARY KEY,
  order_date             DATE NOT NULL,
  supplier_name          VARCHAR(128) NOT NULL,
  material_name          VARCHAR(128) NOT NULL,
  order_qty              NUMERIC(14,2) NOT NULL,
  order_amount_yuan      NUMERIC(14,2) NOT NULL,
  contract_discount_rate NUMERIC(6,4) NOT NULL,
  expected_arrival_date  DATE NOT NULL,
  bill_status            VARCHAR(24) NOT NULL
);
COMMENT ON TABLE erp_center.erp_purchase_orders IS 'ERP采购订单与供应商履约表';
COMMENT ON COLUMN erp_center.erp_purchase_orders.bill_no IS '采购订单号';
COMMENT ON COLUMN erp_center.erp_purchase_orders.order_date IS '采购日期';
COMMENT ON COLUMN erp_center.erp_purchase_orders.supplier_name IS '供应商名称';
COMMENT ON COLUMN erp_center.erp_purchase_orders.material_name IS '物料名称';
COMMENT ON COLUMN erp_center.erp_purchase_orders.order_qty IS '采购数量';
COMMENT ON COLUMN erp_center.erp_purchase_orders.order_amount_yuan IS '采购金额(元)';
COMMENT ON COLUMN erp_center.erp_purchase_orders.contract_discount_rate IS '合同协议折扣率-高敏A24';
COMMENT ON COLUMN erp_center.erp_purchase_orders.expected_arrival_date IS '预计到货日期';
COMMENT ON COLUMN erp_center.erp_purchase_orders.bill_status IS '单据状态';

INSERT INTO erp_center.erp_purchase_orders
  (bill_no, order_date, supplier_name, material_name, order_qty,
   order_amount_yuan, contract_discount_rate, expected_arrival_date, bill_status)
VALUES
  ('PO-202610-001', '2026-10-15', '汇川工业控制有限公司', '工业伺服电机 400W',     60.00,   76800.00, 0.8800, '2026-10-30', '已入库'),
  ('PO-202610-002', '2026-10-25', '研华嵌入式科技',       'PLC 控制主板 V3',       50.00,   43000.00, 0.9000, '2026-11-12', '已入库'),
  ('PO-202611-001', '2026-11-04', '汇川工业控制有限公司', '工业伺服电机 400W',     40.00,   51200.00, 0.8750, '2026-11-24', '已审核'),
  ('PO-202611-002', '2026-11-07', '欧姆龙传感技术',       '光电接近传感器 NPN',   120.00,    7800.00, 0.9200, '2026-11-19', '部分收货'),
  ('PO-202611-003', '2026-11-10', '台湾上银精密传动',     '高精度滚珠丝杠 1605',   80.00,   27200.00, 0.8600, '2026-11-27', '在途'),
  ('PO-202611-004', '2026-11-13', '华东特铝材料集团',     '铝合金型材 4040 (6米)', 100.00,  14200.00, 0.8500, '2026-11-26', '已审核'),
  ('PO-202611-005', '2026-11-16', '威纶通人机科技',       '工业触摸屏 10.1寸',     30.00,   27600.00, 0.9100, '2026-12-02', '待审核'),
  ('PO-202611-006', '2026-11-18', '中航特种橡胶制品',     '耐高温氟橡胶密封圈', 1000.00,    6800.00, 0.9300, '2026-11-29', '已审核')
ON CONFLICT (bill_no) DO NOTHING;

CREATE TABLE IF NOT EXISTS erp_center.erp_ar_ap_ledger (
  ledger_no             VARCHAR(32) PRIMARY KEY,
  ledger_type           VARCHAR(16) NOT NULL,
  counterparty_name     VARCHAR(128) NOT NULL,
  dept_name             VARCHAR(64) NOT NULL,
  due_date              DATE NOT NULL,
  total_amount_yuan     NUMERIC(14,2) NOT NULL,
  unsettled_amount_yuan NUMERIC(14,2) NOT NULL,
  overdue_days          INT NOT NULL,
  doc_status            VARCHAR(24) NOT NULL
);
COMMENT ON TABLE erp_center.erp_ar_ap_ledger IS 'ERP应收应付账龄与逾期台账';
COMMENT ON COLUMN erp_center.erp_ar_ap_ledger.ledger_no IS '往来台账单号';
COMMENT ON COLUMN erp_center.erp_ar_ap_ledger.ledger_type IS '往来类型(应收AR/应付AP)';
COMMENT ON COLUMN erp_center.erp_ar_ap_ledger.counterparty_name IS '往来单位名称';
COMMENT ON COLUMN erp_center.erp_ar_ap_ledger.dept_name IS '责任部门';
COMMENT ON COLUMN erp_center.erp_ar_ap_ledger.due_date IS '到期日';
COMMENT ON COLUMN erp_center.erp_ar_ap_ledger.total_amount_yuan IS '应收应付总额(元)';
COMMENT ON COLUMN erp_center.erp_ar_ap_ledger.unsettled_amount_yuan IS '未核销余额(元)';
COMMENT ON COLUMN erp_center.erp_ar_ap_ledger.overdue_days IS '逾期天数';
COMMENT ON COLUMN erp_center.erp_ar_ap_ledger.doc_status IS '核销状态';

INSERT INTO erp_center.erp_ar_ap_ledger
  (ledger_no, ledger_type, counterparty_name, dept_name,
   due_date, total_amount_yuan, unsettled_amount_yuan, overdue_days, doc_status)
VALUES
  ('AR-202609-001', '应收AR', '苏州智联自动化科技',   '大客户一部', '2026-10-15',  95000.00, 45000.00, 37, '已审核'),
  ('AR-202610-002', '应收AR', '宁波海通装备制造',     '华东销售部', '2026-10-30',  64500.00, 32250.00, 22, '已审核'),
  ('AR-202610-003', '应收AR', '深圳新锐机器人股份',   '华南销售部', '2026-11-05', 145000.00, 72500.00, 16, '已审核'),
  ('AR-202610-004', '应收AR', '华东精密机电有限公司', '大客户一部', '2026-11-01', 128000.00,     0.00,  0, '已核销'),
  ('AR-202611-005', '应收AR', '杭州恒达智能产线',     '华东销售部', '2026-11-28',  96000.00, 67200.00,  0, '已审核'),
  ('AR-202611-006', '应收AR', '成都精工机床厂',       '西南销售部', '2026-12-10',  47500.00, 33250.00,  0, '已审核'),
  ('AP-202610-001', '应付AP', '汇川工业控制有限公司', '采购中心',   '2026-11-12',  76800.00, 26800.00,  9, '已审核'),
  ('AP-202610-002', '应付AP', '研华嵌入式科技',       '采购中心',   '2026-11-08',  43000.00,     0.00,  0, '已核销'),
  ('AP-202611-003', '应付AP', '台湾上银精密传动',     '采购中心',   '2026-12-01',  27200.00, 27200.00,  0, '已审核'),
  ('AP-202611-004', '应付AP', '欧姆龙传感技术',       '采购中心',   '2026-11-25',   7800.00,  7800.00,  0, '已审核')
ON CONFLICT (ledger_no) DO NOTHING;

REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON ALL TABLES IN SCHEMA erp_center FROM erp_readonly;
GRANT SELECT ON ALL TABLES IN SCHEMA erp_center TO erp_readonly;
`
