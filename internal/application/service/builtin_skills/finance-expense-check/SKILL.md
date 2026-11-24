---
name: finance-expense-check
description: Use when pre-checking a travel reimbursement, expense claim, or purchase payment against company policy (报销预审/差旅合规/采购付款检查). Produces a per-item pass/fail table with the violated rule quoted, the reimbursable amount, and missing documents. Ground every judgment in company policy; never approve amounts the policy does not cover.
---

# 报销 / 差旅 / 采购付款合规预审

## 三个前置问题

金额与结论强相关，缺一项就问，不要按最宽松的口径假设：

1. **费用类型**：差旅 / 业务招待 / 办公采购 / 培训 / 其他。
2. **是否有事先审批**（很多制度规定超标未经审批不予报销）。
3. **发票是否合规**（抬头、税号、项目、金额与清单是否一致）。

## 检查顺序（按这个顺序过，不要跳）

1. **制度依据**：先 `search_knowledge` 查费用报销制度、差旅标准、采购管理办法。
2. **标准对照**：城市等级 / 职级 / 住宿标准 / 餐补 / 交通舱位，逐项比对限额。
3. **凭证完整性**：发票、行程单、审批单、参会证明、清单。
4. **时效性**：报销期限（常见 30/60/90 天），超期需说明。
5. **红线项**：个人消费混入、虚开发票、拆分报销规避审批、超标未审批。

## 输出格式

先给结论：`全部合规` / `部分合规（可报 X 元，核减 Y 元）` / `不予报销`。

再给逐项表格：

| 序号 | 费用项 | 金额 | 制度限额 | 判定 | 依据条款 | 需补材料 |
|---|---|---|---|---|---|---|

判定只用：`合规` / `超标` / `缺凭证` / `不予报销`。

表后列：
- **需补材料清单**（可直接发给报销人）
- **必须说明的例外**（超标原因、超期原因）

## 红线

- 不替用户编造发票号、金额、审批单号；缺失就进「需补材料」。
- 不做税务判断；发票真伪要求走税务平台查验。
- 不直接批准付款，只出预审意见，最终由财务复核。
- 制度未覆盖的费用类型，写「制度未明确规定，需财务确认」，不要套用相近条款。
