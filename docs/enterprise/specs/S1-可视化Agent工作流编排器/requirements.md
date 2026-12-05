# S1 — 可视化 Agent 工作流编排器：需求与验收标准（requirements.md）

> 对应规划：《开发实施书：下一代能力规划》§三（S1）与 §八（S6 合并）
> 档位：Tier C（C 档完整需求规格）

---

## 1. 业务背景与范围

### 1.1 要解决的问题
企业用户需要把「知识库检索 → 外部数据库查数 → 大模型分析总结 → 条件分流 → 人工复核把关 → 调用其他岗位 Agent / 外部 Webhook 通知」串成可视化、可复用、可审计的自动化工作流，而不再依赖研发逐条硬编码。

### 1.2 本期范围（In Scope）
1. **工作流定义全生命周期**：创建、编辑（含版本号递增）、保存草稿、发布/取消发布、克隆/内置模板初始化、软删除、图结构合法性校验。
2. **12 类标准节点**：`trigger`、`llm`、`kb_retrieval`、`external_db`、`code`、`http_request`、`condition`、`loop`、`human_approval`、`sub_agent`（S6）、`variable`、`output`。
3. **Go DAG 编排执行引擎**：拓扑排序、成环拦截、同层无依赖节点并发执行、条件分支未命中路径自动跳过（`skipped`）、受控循环上限、人工审批断点持久化暂停与批准后继续执行、运行取消。
4. **多触发入口**：手动测试运行、Webhook 令牌触发、Cron 定时触发（复用 `internal/automation/trigger.go` 校验）、Agent 对话内通过内置 Tool `run_agent_workflow` 调用。
5. **Vue Flow 可视化工作室**：独立路由 `/platform/workflows`（含 `/platform/workflows/:workflowId`），提供节点面板拖拽、连线成环拦截、自动排版、撤销/重做、节点配置抽屉、实时运行状态高亮与人工审批操作抽屉。
6. **多租户隔离、RBAC 与安全基线**：严格租户隔离、角色权限控制、SSRF 防护、沙箱边界、操作审计。

### 1.3 不在本期范围（Out of Scope）
- 跨日/跨周 Temporal 独立集群调度（JSON 图格式预留字段兼容，暂不引入外部集群）
- 移动端拖拽编排（遵循规划原则 #4，仅桌面端完整支持）
- 多租户跨公司共享工作流市场

---

## 2. 角色与权限矩阵

| 操作 | Viewer（只读成员） | Contributor（普通成员） | Admin / Owner（部门/公司管理员） | 外部调用方（Webhook） |
| :--- | :---: | :---: | :---: | :---: |
| 查看本租户工作流列表与画布详情 | ✅ | ✅ | ✅ | ❌ |
| 校验工作流图 / 查看运行历史与节点详情 | ✅ | ✅ | ✅ | ❌ |
| 创建 / 编辑工作流草稿 | ❌（403） | ✅ | ✅ | ❌ |
| 手动运行工作流 / 取消本人触发的运行 | ❌（403） | ✅ | ✅ | ❌ |
| 审批或驳回 `human_approval` 节点 | ❌（403） | ✅（限指定审批人或同租户成员） | ✅ | ❌ |
| 发布 / 取消发布工作流 / 删除工作流 | ❌（403） | ❌（403） | ✅ | ❌ |
| 调用 `/workflows/:id/webhook` | — | — | — | ✅（仅已发布 + 校验 `X-Workflow-Secret`） |

> 跨租户访问任意工作流定义、运行记录或审批节点一律拒绝（403/404），绝不泄露其他租户的存在性或执行结果。

---

## 3. 验收标准清单（S1-A1 ～ S1-A18）

| 编号 | 类别 | 验收标准（可验证、可复核） |
| :--- | :--- | :--- |
| **S1-A1** | 数据模型 | 提供 PostgreSQL（`000184`）与 SQLite（`000087`）双套迁移脚本，落库 `workflow_definitions`、`workflow_runs`、`workflow_node_executions` 三张表及索引，软删除与租户字段完备 |
| **S1-A2** | 定义 CRUD | `GET/POST/PUT/DELETE /api/v1/workflows` 完整闭环；更新图定义时自动递增 `version`；提供 `POST /api/v1/workflows/:id/publish`（发布/下线）与内置起步模板列表 `GET /api/v1/workflows/templates` |
| **S1-A3** | DAG 校验 | `POST /api/v1/workflows/validate` 及保存/运行前校验均能精准拦截：环路（Kahn 拓扑排序）、缺失/多于 1 个 `trigger` 节点、悬空边、未知节点类型、超限节点数（>100） |
| **S1-A4** | 基础执行 | `trigger` → `variable` → `llm` → `output` 链路可端到端执行；支持 `{{input.xxx}}` 与 `{{node_id.field}}` 模板插值，节点入参/出参/耗时（`duration_ms`）全部落库 |
| **S1-A5** | 并行与分支 | 同层独立节点并发执行（受并发上限保护）；`condition` 节点支持 `if/else` 与 `switch` 及常用比较算子，未命中分支的独占下游节点自动标记为 `skipped` 而不阻塞汇合节点 |
| **S1-A6** | 循环安全 | `loop` 节点支持 `for_each`（遍历数组变量）与 `while`（条件循环），强制执行迭代硬上限（`max_iterations <= 50`），防止死循环耗尽资源 |
| **S1-A7** | 知识库与外部库 | `kb_retrieval` 节点复用本租户权限裁剪的 `HybridSearch` 返回片段与来源；`external_db` 节点复用 `ExternalDBQueryService` 只读白名单 NL2SQL，未配置时返回清晰可操作错误 |
| **S1-A8** | HTTP SSRF 防护 | `http_request` 节点强制使用 `utils.NewSSRFSafeHTTPClient`，拦截 `127.0.0.1` / 内网私有 IP / 云元数据地址，强制超时 ≤30s 与响应体 ≤1MB |
| **S1-A9** | 代码沙箱安全 | `code` 节点仅在沙箱执行器可用时执行受控脚本；未配置沙箱时显式返回安全拒绝提示，严禁在宿主机进程直接 `exec.Command` |
| **S1-A10** | 人工审批断点 | 运行到达 `human_approval` 节点时，节点与运行状态持久化为 `waiting_approval`（保存完整变量快照）；通过 `POST /api/v1/workflow-runs/:id/nodes/:node_id/approve` 批准后自动从断点继续执行下游直至 `completed`，`reject` 则中止并标记失败/驳回 |
| **S1-A11** | 子 Agent（S6） | `sub_agent` 节点支持选择本租户内目标 Agent 并映射输入参数执行，拒绝跨租户 Agent ID，返回子 Agent 回答文本与结构化元数据供下游消费 |
| **S1-A12** | 触发与调度 | 支持手动触发、Webhook 触发（`POST /api/v1/workflows/:id/webhook`，仅已发布且为 `webhook` 类型工作流放行，恒定时间比对 `X-Workflow-Secret`）与 Cron 定时触发（复用 `internal/automation/trigger.go` 校验最小间隔与表达式） |
| **S1-A13** | 实时观测与取消 | 提供 `GET /api/v1/workflow-runs/:id/stream` SSE 实时进度流及 `POST /api/v1/workflow-runs/:id/cancel` 取消接口，支持查询单工作流运行历史与单次运行全部节点明细 |
| **S1-A14** | 能力接入三分法 | 注册内置 Agent Tool `run_agent_workflow` 并在主要读/写端点添加 `@x-agent` 注解，使风帆助手可在对话中列举并触发本租户已发布的工作流 |
| **S1-A15** | Vue Flow 画布 | `/platform/workflows` 路由懒加载 Vue Flow（不污染主入口与 `vendor-three` 分包），支持 12 类自定义节点卡片、节点面板拖拽/点击添加、连线即时防环、自动布局、撤销/重做、小地图与缩放控制 |
| **S1-A16** | 配置与联调体验 | 点击画布节点打开右侧属性检查器（覆盖 12 类节点独立配置表单与变量插入提示）；点击「试运行」打开运行抽屉，支持填写输入参数、画布节点实时状态点亮、人工审批在线批准/驳回与节点 I/O 检视 |
| **S1-A17** | 平台融合与规范 | 接入个人控制台、顶栏/命令面板入口与返回数字办公室悬浮窗；全量文案走 i18n（过 `check-i18n`），样式 100% 使用设计令牌（过 `styleGuard`），支持日/夜模式无违和 |
| **S1-A18** | 质量门禁 | 后端 Go 单测（含 `-race` 与双库编译）、前端类型检查与单测、生产构建、`web/` 同步、全量 `verify-enterprise.py` 及浏览器实机验证全部通过 |
