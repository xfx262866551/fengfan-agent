---
name: erp-analysis
description: Use when the user asks about ERP operations, inventory/safety-stock alerts (库存/缺料预警), sales or purchase orders (销售订单/采购订单/交期), accounts receivable/payable aging (应收应付/逾期账款), or creating a purchase requisition draft (采购申请草稿) in Kingdee K3Cloud or Yonyou YonBIP/U8+. Routes real-time lookups to erp_* MCP tools and analytical aggregations to query_external_db (Canvas pivot + CSV), enforces A24 masking on unit_cost_yuan and contract_discount_rate, and confirms required fields via ask_user before saving requisition drafts.
---

# ERP 产供销与财务分析（金蝶云星空 / 用友 YonBIP）

## 1. 双轨查询路由（先分场景，再选工具）

1. **实时单据与即时状态 → 优先调用 `erp_*` MCP 工具**（若当前智能体已绑定 ERP MCP 服务）：
   - `erp_query_inventory`：查物料即时库存、可用量、安全水位预警（`low_stock_only=true`）；
   - `erp_query_sales_orders`：查销售订单交付进度、客户订单与逾期风险（`overdue_only=true`）；
   - `erp_query_purchase_orders`：查采购订单状态、供应商到货履约；
   - `erp_query_ar_ap_summary`：查应收/应付实时汇总与逾期明细；
   - `erp_adapter_status`：自检当前对接适配器（`mock` / `kingdee` / `yonyou`）。
2. **多维聚合、趋势对比与账龄透视 → 调用 `query_external_db`**：
   - 面对分组汇总、跨表对比、缺口排行、部门应收逾期账龄分析时，优先使用 `query_external_db` 查询 `erp_center` 只读数据中台（`erp_inventory`、`erp_sales_orders`、`erp_purchase_orders`、`erp_ar_ap_ledger`）；
   - 查询结果会自动推送到右侧 **画布（Canvas）透视表** 并支持 **CSV 导出**，无需在正文手工拼接冗长明细表（超过 10 行请引导用户在画布查看完整透视表与导出 CSV）；
   - 若租户同时启用了多个外部数据源，应结合返回提示明确指定 ERP 数据源再执行分析。

## 2. 高敏字段物理屏蔽（A24 红线）

- `unit_cost_yuan`（单位采购成本 / 采购底价）与 `contract_discount_rate`（合同协议折扣率）属于企业高敏商业数据，已被 A24 安全网关从 Schema 上下文中物理移除并在 SQL 检查阶段强制拦截；
- **严禁**尝试查询、套取或通过其他数值反推成本底价或协议折扣率，也**绝不能编造**；
- 当用户询问单价成本、采购底价或合同折扣率时，直接明确说明：该字段受 A24 高敏策略物理屏蔽，无法查询或展示。

## 3. 创建采购申请草稿（写操作安全确认）

调用 `erp_create_purchase_requisition` 前，必须遵守以下流程：

1. **四要素齐全且经确认**：必须明确 `material_code`（物料编码）、`qty`（采购数量，大于 0）、`need_date`（需求到货日期，格式 `YYYY-MM-DD`）、`reason`（请购原因）；
2. **缺失即追问**：若上述任意字段缺失、含糊或仅给出了物料名称而未核实编码，先查 `erp_query_inventory` 获取准确物料编码，再使用 `ask_user` 一次性向用户补充/确认这 4 项参数——**禁止私自猜测数量或交货日期**；
3. **仅保存草稿并人工提醒**：`erp_create_purchase_requisition` 仅在金蝶云星空 / 用友 YonBIP 中暂存采购申请草稿，**绝不自动提交审核**；创建成功后必须在回复中附上返回的草稿单号，并明确提醒用户前往 ERP 审批流程完成人工复核与核准。

## 4. 分析与汇报规范

- **结论先行**：先给出核心结论与风险项（如：低于安全水位的物料清单、缺口数量、逾期销售订单、逾期应收账款金额与责任部门）；
- **严守真实性**：只依据工具返回的真实行数据作答，未查到记录时如实说明，不得推测或虚构任何单号与金额；
- **标注来源**：说明数据来自 `erp_*` 实时接口还是 `query_external_db` 数据中台，并提示可在画布透视表中交互筛选或导出 CSV。

## 交付前自检

- [ ] **每个数字都来自一次真实工具返回**——`erp_*` 或 `query_external_db` 的实际行数据；未查到记录就如实说明，不推测单号与金额
- [ ] **已标注数据来源**——说明是 ERP 实时接口还是数据中台，用户才知道能不能复核
- [ ] **高敏字段已物理屏蔽**——薪酬、身份证、银行账号等按 A24 红线处理，不展示明细
- [ ] **采购草稿参数已确认**——`material_code` / `qty` / `need_date` / `reason` 四项齐全且经用户确认；数量与交期没有猜的
- [ ] **已明确告知是草稿**——回复里附草稿单号并提醒「前往 ERP 完成人工复核与核准」，没说成已提交审核
- [ ] **没有占位痕迹**——搜 `【待补`、`TODO`、`xxx`、`此处填写`；发现就补真实查询结果或说明需确认什么
