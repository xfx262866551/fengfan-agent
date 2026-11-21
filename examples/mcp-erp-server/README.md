# WeKnora 标准 ERP MCP Server（金蝶云星空 / 用友 YonBIP & U8+ / Mock）

面向企业 ERP 集成的双模式标准 MCP Server，通过 `ERP_ADAPTER` 环境变量即可在 **开箱即用 Mock 演练** 与 **真实金蝶 / 用友 OpenAPI** 之间无缝切换，WeKnora 后端零侵入。

## 提供的 6 个 MCP 工具

| 工具 | 作用 |
| --- | --- |
| `erp_adapter_status()` | 检查当前适配器模式（`mock`/`kingdee`/`yonyou`）及连通状态 |
| `erp_query_inventory(keyword, warehouse, low_stock_only)` | 查询物料即时库存、可用量与低库存预警 |
| `erp_query_sales_orders(status, customer, overdue_only)` | 查询销售订单、交期及逾期交付风险 |
| `erp_query_purchase_orders(status, supplier)` | 查询采购订单及供应商履约状态 |
| `erp_query_ar_ap_summary(kind, counterparty)` | 查询应收/应付账款汇总、未核销余额及逾期账龄 |
| `erp_create_purchase_requisition(material_code, qty, need_date, reason, requester)` | 创建采购申请**草稿**（绝不自动审核，需人工在 ERP 内确认） |

## 与数据中台 `query_external_db` 的双轨配合

- **实时单据查询 & 草稿创建**：走本 ERP MCP Server（`erp_*` 工具），调用企业侧 WebAPI/OpenAPI，保留审批与业务校验边界；
- **多维聚合分析 & 逾期台账透视**：走 WeKnora 内置 `query_external_db` 直连 `erp_center` 只读中台库（含 A24 敏感列 `unit_cost_yuan`、`contract_discount_rate` 物理屏蔽与画布透视表展示）。

## 1. 本地 Mock 演练启动

```bash
cd examples/mcp-erp-server
chmod +x start.sh
./start.sh
```

默认监听 `http://127.0.0.1:8021/mcp`，适配器为 `ERP_ADAPTER=mock`，Bearer 令牌由 `MCP_SERVER_AUTH_TOKEN` 指定（`start.sh` 默认 `erp-demo-token`）。

运行单元测试（无需启动外部服务）：

```bash
python test_tools.py
```

## 2. 对接真实金蝶云星空（K3Cloud WebAPI）

```bash
export ERP_ADAPTER=kingdee
export KINGDEE_BASE_URL=https://k3cloud.example.com/k3cloud
export KINGDEE_ACCT_ID=your_acct_id
export KINGDEE_USERNAME=your_api_user
export KINGDEE_APP_ID=your_app_id
export KINGDEE_APP_SECRET=your_app_secret
export KINGDEE_LCID=2052
export MCP_SERVER_AUTH_TOKEN=your-strong-bearer-token
python server.py
```

对接表单：`STK_Inventory`、`SAL_SaleOrder`、`PUR_PurchaseOrder`、`AR_receivable`、`AP_Payable`、`PUR_Requisition`（`IsAutoSubmitAndAudit: false`）。

## 3. 对接真实用友 YonBIP / U8+ OpenAPI

```bash
export ERP_ADAPTER=yonyou
export YONYOU_BASE_URL=https://api.yonyoucloud.com
export YONYOU_APP_KEY=your_app_key
export YONYOU_APP_SECRET=your_app_secret
export YONYOU_DATA_CENTER=your_data_center
export MCP_SERVER_AUTH_TOKEN=your-strong-bearer-token
python server.py
```

使用用友标准 `selfAppAuth` HMAC-SHA256 签名换取并缓存 `access_token`。

## 4. 在 WeKnora 中接入

1. 打开 **设置 → MCP 服务 → 新建**
2. 传输选 **HTTP Streamable**，URL 填 `http://127.0.0.1:8021/mcp`，认证选 **Bearer**，令牌与 `MCP_SERVER_AUTH_TOKEN` 一致；
3. 点 **测试连接** 应发现 6 个 `erp_*` 工具；
4. 在智能体工具配置中启用该 MCP 服务及内置 `erp-analysis` 技能（写操作 `erp_create_purchase_requisition` 建议开启人工确认）。
