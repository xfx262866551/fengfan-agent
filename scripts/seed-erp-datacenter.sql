-- seed-erp-datacenter.sql — 风帆轻量数据中台 · ERP 产供销与财务只读演练库（任务134/A21,A24,A25）
--
-- 用途：在本地 PostgreSQL（库名 WeKnora）中构建与平台业务表隔离的 Schema `erp_center`，
-- 并配物理只读角色 `erp_readonly`（search_path=erp_center），供「外部数据源/数据中台」
-- 接入金蝶云星空 / 用友 YonBIP 同构模型，验证只读认证（A21）→ Schema 扫描 →
-- 语义层白名单 & 高敏列屏蔽（A24）→ NL2SQL 问数与画布透视（A25）。
--
-- 密码处理（零硬编码凭据）：
--   - 由 external_datasource_erp_seed.go 调用时通过 `set_config('app.erp_readonly_password', ...)`
--     安全传入 `ERP_DEMO_READONLY_PASSWORD`；
--   - 若 DBA 手工用 psql 执行，可通过 PGOPTIONS 传入：
--       PGOPTIONS="-c app.erp_readonly_password=$ERP_DEMO_READONLY_PASSWORD" \
--         psql -U postgres -d WeKnora -f scripts/seed-erp-datacenter.sql
--     或执行后手工 `ALTER ROLE erp_readonly WITH LOGIN PASSWORD '<password>';`。
--
-- 安全设计：
--   1. erp_readonly 严格 NOSUPERUSER / NOCREATEDB / NOCREATEROLE / NOINHERIT；
--   2. REVOKE ALL ON SCHEMA public —— 平台系统表（users/tenants 等）对它不可见；
--   3. ALTER ROLE erp_readonly SET search_path TO erp_center —— Schema 扫描聚焦 4 张 ERP 表；
--   4. erp_inventory.unit_cost_yuan 与 erp_purchase_orders.contract_discount_rate
--      在语义层标记为 IsSensitive=true（A24 物理屏蔽）。

-- ── 1. 隔离 Schema 与物理只读角色 ────────────────────────────────────────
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

-- ── 2. 表 1：物料即时库存与安全水位表（对应金蝶 STK_Inventory / 用友 currentstock）──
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

-- ── 3. 表 2：ERP 销售订单交付与回款表（对应金蝶 SAL_SaleOrder / 用友 voucherorder）──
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

-- ── 4. 表 3：ERP 采购订单与供应商履约表（对应金蝶 PUR_PurchaseOrder / 用友 pureq）──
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

-- ── 5. 表 4：ERP 应收应付账龄与逾期台账（对应金蝶 AR_receivable/AP_Payable / 用友 arap）──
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

-- ── 6. 物理只读授权（先收紧写权限再显式授 SELECT）──────────────────────────
REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON ALL TABLES IN SCHEMA erp_center FROM erp_readonly;
GRANT SELECT ON ALL TABLES IN SCHEMA erp_center TO erp_readonly;
