# 企业平台 REST API 响应壳与契约规范（#17）

> 适用范围：风帆企业版 `/api/v1/*` 全部 HTTP 端点（阶段 1–8 已交付接口与后续新增接口）。

## 1. 两类既有响应壳约定

当前 v1 API 存在两套经前端与 `@x-agent` 目录验证锁定的响应壳，**v1 周期内保持向后兼容，不得擅自破坏既有前端消费**：

| 模式 | 典型形状 | 适用域 |
| :--- | :--- | :--- |
| **标准信封模式（推荐，新接口一律采用）** | `{"success": true, "data": ...}` | 知识库、文档工作流、对话/消息、预算配额、数字办公室态势、上级/AI 指令、通知、运营统计等绝大多数端点 |
| **顶层业务键模式（历史多租户组织/借调域）** | `{"departments": [...]}`, `{"members": [...]}`, `{"requests": [...]}`, `{"grants": [...]}`, `{"ok": true}` | 组织架构部门与入部审批（`/tenants/departments*`, `/tenants/company-members`, `/tenants/join-requests*`）及知识库借调授权（`/kb-borrow/*`） |

> 另：`GET /api/v1/tenants/:id/operations/departments` 使用同级 `{"success": true, "report": {...}}`，`GET /health` 与 `GET /health/ready` 为无鉴权探针返回 `{"status": "ok"|"unavailable", "checks": {...}}`（严禁在公开探针中暴露底层错误原文）。

## 2. 错误响应与状态码

- 统一使用 `apperrors.AppError` 经 `middleware.ErrorHandler()` 输出：
  `{"success": false, "error": {"code": <int>, "message": "<readable>", "details": ...}}`
- 关键语义状态码：
  - `400` 参数/格式非法；`401` 未认证或令牌已吊销；`403` 越权或跨租户拒绝（同步写 `rbac.access_denied` 审计）；
  - `404` 资源不存在（跨租户资源隔离按需返回 `403` 或 `404`）；
  - `409` 状态冲突（如 AI 指令离线确认、并发双确认、重复提交）；
  - `413` 请求体或上传文件超限；
  - `429` 限流、预算 `block` 策略或租户公平调度 `ErrTenantRateLimited`（附 `Retry-After` 或 `X-Budget-*` 响应头）；
  - `503` 就绪探针或下游依赖不可用。

## 3. Swagger 与 `@x-agent` 同步纪律

1. 任何新增或修改的 `@x-agent` 操作必须通过 `bash scripts/gen-docs.sh` 重新生成 `docs/swagger.json` / `docs/docs.go`，严禁手改生成产物；
2. 响应结构体声明必须与 handler 真实回包逐层一致，由 `internal/router/operations_roundtrip_test.go` 做 `Build`/`Project` 真样本回归守护；
3. **v2 统一路线**：若未来升级 `/api/v2/`，再将组织/借调域统一收敛为标准 `{"success": true, "data": ...}` 并同步升级前端客户端与目录契约。

## 4. 租户路径契约（v1.3.4 R05）

以下路径均以 `/api/v1` 为前缀，`id` 表示当前空间，必须通过认证和路径租户匹配守卫；跨租户请求返回 `403`。

| 方法 | 路径 | 权限与行为 |
| :--- | :--- | :--- |
| GET | `/tenants/{id}/external-data-sources/{ds_id}/columns` | 公司管理员查看数据源列元信息 |
| PUT | `/tenants/{id}/external-data-sources/{ds_id}` | 公司管理员更新数据源 |
| POST | `/tenants/{id}/external-data-sources/{ds_id}/disable` | 公司管理员停用数据源 |
| GET | `/tenants/{id}/sessions/{session_id}/export` | 仅会话 owner 可导出，支持 `format=json`（默认）或 `markdown` |
| GET | `/tenants/{id}/wiki-portals` | 登录成员查看本人可管理的门户；逐门户经过 `authorizePublish` 写门，无写权限项被过滤 |

数据源同组创建、删除、测试、启用、表开关和列元信息更新也使用 `/tenants/{id}/external-data-sources` 前缀，资源参数统一为 `ds_id`。
