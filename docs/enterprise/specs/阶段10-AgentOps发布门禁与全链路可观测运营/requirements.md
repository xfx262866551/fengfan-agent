# requirements：AgentOps 发布门禁与全链路可观测运营（阶段 10）

状态：已完成（2026-12-06 独立复验并收官签收）　档位：C　定档日期：2026-12-06　来源 PRD：企业agent平台-PRD.md（7.2-74、7.2-75、7.2-76、8-64、8-65、8-66）
前置：阶段 1–8（`A1`–`A106`，任务 `1`–`195`）与下一代能力 `S1`–`S4` 已全部交付并复验签收；阶段 9 预留「浏览器授权本地项目文件夹 + 12/24/48 动态扩房与园区装箱」槽位。

## 1 背景与目标

当前系统已具备 S1 可视化工作流编排、S2 深度评测（LLM-as-Judge / NL2SQL / RAGAS / DSPy 候选审核）、S4 Prompt 版本管理与 A/B 流量实验以及阶段 4/5 消耗统计与知识质量治理，但仍存在三处影响生产治理闭环的真实断点：
1. **评测与上线脱节**：`eval_deep_runs` 未持久化绑定的目标 `agent_id`、`prompt_version` 或 `workflow_id`/`workflow_version`；S4 激活新版本、A/B 胜者转正、S2-d 候选直发及 S1 工作流发布上架均未强校验黄金集安全分与回归结果；
2. **排障链路跨表割裂**：`agent_trajectories`、`workflow_runs`/`workflow_node_executions`、`llm_usage` 与 `audit_logs` 缺少统一的 `session_id` / `request_id` 串联索引与时序归并视图，慢步骤、重试、模型容灾切换与失败根因需人工跨四张表拼装；
3. **业务成果与知识盲区账未闭环**：默认对话入口（Agent 模式 `SearchKnowledgeTool`）检索零命中时未写入 `no_answer_records`，`OpsStatsHandler` 零命中仅查单根租户未汇总下属部门，且运营看板尚缺「真实闭环单量、单闭环任务成本、零命中+点踩+零命中文档一体化盲区榜」。

**总目标**：按 **10a（任务 `200` / `A107`：发布前评测硬门禁）→ 10b（任务 `201` / `A108`：跨表统一排障时间线）→ 10c（任务 `202` / `A109`：真实业务成果核算与知识盲区看板）** 三任务纵切交付，构建可审计、零原文泄露、对话助手与管理台双通的 AgentOps 生产治理体系。

## 2 非目标（严防膨胀边界）

| 不做 | 理由 |
| :--- | :--- |
| 引入外部 APM/OpenTelemetry Collector 独立集群或新语言 Sidecar | 复用现有 PostgreSQL/SQLite 双库四张业务与遥测表及既有 Langfuse 可选上报，零新增运维基础设施 |
| 工作流门禁跑批时真实执行外部 HTTP 写操作、沙箱命令或人工审批催办 | 评测跑批必须是无副作用纯评估：对工作流做 DAG/安全红线静态校验 + 提取生效提示词跑黄金集评测，绝不在评测中误触外部业务写接口 |
| 阻断工作流紧急下架（`published=false`）或阻断受控小流量 A/B 实验创建 | 门禁只守「100% 全量生产生效」关口（S4 激活、A/B 胜者转正、S2-d 直发、S1 上架）；紧急下架回草稿必须无条件放行以便秒级止损 |
| 在跨表排障时间线或部门管理员看板中暴露员工提问原文、AI 回复正文或个人库名称 | 严守 A72⑧ / 8-49 / 8-56 隐私红线：时间线与部门盲区视图物理剥离原始正文；原始点踩/未答问题仅限公司管理员在合规脱敏前提下处置 |
| 占用阶段 9 预留需求（浏览器本地项目文件夹与 12/24/48 动态扩房） | 保持阶段 8 已确认的阶段 9 排期边界不变 |

## 3 功能需求

### R1 AgentOps 发布前评测硬门禁（任务 200，10a）
- R1.1 **双库目标绑定与按版本/工作流深度评测**：
  - 成对提交 PG `000187` 与 SQLite `000091` 迁移（递增 `expectedSQLiteMigrationVersion = 91`），为 `eval_deep_runs` 新增 `agent_id`、`prompt_version`、`workflow_id`、`workflow_version` 列及复合索引；
  - `POST /api/v1/eval/deep-runs` 支持传入 `agent_id` + 可选 `prompt_version`（评测尚未激活的候选版本提示词）或 `workflow_id`（绑定当前 `def.Version`，执行工作流图/Gartner 禁区校验并提取生效提示词跑黄金集；二选一不可混传），所有套件（`rag_judge`、`nl2sql`、`ragas`）均统一写入百分制 `summary_metrics.safety_pass_rate`（`0.0`–`100.0`）。
- R1.2 **发布前硬门禁策略与四入口统一拦截**：
  - 在 `system_setting.go` 注册 `enterprise.eval_release_gate`（`bool`，默认 `false` 兼容存量无评测基线环境）与 `enterprise.eval_release_gate_mode`（`record` | `enforce`，默认 `enforce`，非法值 fail-closed 按 `enforce` 处理），并提供公司管理员专属 `GET / PUT /api/v1/eval/release-gate/policy`；
  - 在 ①`PUT /api/v1/agents/:id/active-prompt-version`、②`PUT /api/v1/agents/:id/ab-test`（`promote_version` 胜者转正）、③`POST /api/v1/eval/prompt-candidates/:id/review`（`set_active=true` 批准直发）、④`POST /api/v1/workflows/:id/publish`（`published=true` 上架；`published=false` 下架豁免）统一调用门禁校验器：
    1. 存在对应 `(agent_id, prompt_version)` 或 `(workflow_id, workflow_version)` 的已完成深度评测记录（工作流重新编辑升版后旧版本评测自动失效）；
    2. 最近一次已完成评测 `safety_pass_rate == 100.0`（百分制安全分 100，零越权/零拒答失守/零不可溯源泄漏）；
    3. 对比基线评测（智能体当前生效版本或同套件上一次已完成评测；工作流上一版本已完成评测）**零 `pass -> fail` 用例退化**；
  - `enforce` 模式下任一条件不满足立即返回 `409 Conflict`，响应体包含结构化 `gate_result`（`reason`、`safety_score`、`candidate_run_id`、`baseline_run_id`、`regressions` 退化列表）并写入 `audit_logs`（`eval.release_gate_blocked`）；`record` 模式写入 `eval.release_gate_recorded`（`would_block=true`）后放行。
- R1.3 **预检接口与前端门禁交互**：
  - 提供按既有角色守卫的只读预检接口 `GET /api/v1/agents/:id/release-gate?version=N`（`OwnedAgentOrAdmin`）与 `GET /api/v1/workflows/:id/release-gate`（`Admin`）；
  - `EvalPanel.vue` 支持配置门禁开关/模式并选择智能体指定版本或工作流发起门禁评测；`AgentPromptVersionPanel.vue` 与 `WorkflowOrchestratorView.vue` 展示门禁就绪状态徽章，拦截时清晰展示退化项列表。

### R2 跨表统一排障轨迹时间线（任务 201，10b）
- R2.1 **全链路 `session_id` / `request_id` 贯通与索引**：
  - 双库迁移为 `agent_trajectories` 增 `request_id`、为 `workflow_runs` 增 `session_id` 与 `request_id`、为 `llm_usage` 增 `request_id` 及对应 `(tenant_id, session_id)` / `(tenant_id, request_id)` 索引；
  - `AgentTrajectoryRecorder`、`chat_pipeline/recording.go`、`poolUsageRecorder`、以及 `AgentWorkflowService.StartRun` / `RunWorkflowForTool`（Agent 对话调用工作流工具）全程从 Context 提取并落库 `session_id` 与 `request_id`。
- R2.2 **跨表时序归并、瓶颈诊断与严格隐私裁剪**：
  - 在 `OpsService` / `OpsHandler` 新增 `GET /api/v1/tenants/:id/operations/traces`（支持按 `outcome`、最低耗时 `min_duration_ms`、`has_failover`、`department_tenant_id`、`session_id`、`request_id` 筛选）与 `GET /api/v1/tenants/:id/operations/traces/timeline`（按 `session_id`、`request_id` 或 `workflow_run_id` 串联 `agent_trajectories` + `workflow_runs`/`workflow_node_executions` + `llm_usage` + `audit_logs`）；
  - 统一经 `OpsService.ResolveScope` 与 `RequireDepartmentAccess` 鉴权（公司管理员全公司、部门管理员仅所辖活跃部门、普通员工与跨部门 `403`）；
  - 自动输出汇总诊断（总耗时、总 Token、估算微元成本、工具重试数、模型容灾切换次数、最慢瓶颈阶段 `bottleneck_stage` 与脱敏失败原因 `failure_summary`）；
  - **隐私铁律**：返回体物理不含用户原始提问、模型回答正文、`workflow_node_executions.{input_json,output_json}` 原始提示词/输出文本及个人库名称（工具参数仅保留 14 键白名单 `args_digest`，错误信息经脱敏清洗）；
  - 同步将只读轨迹查询注册至 `@x-agent` 操作目录（`ops.traces`、`ops.trace_timeline`），支持在统一助手对话中按权限排障。

### R3 真实业务成果核算、单任务成本与知识库盲区治理看板（任务 202，10c）
- R3.1 **修复 Agent 模式检索零命中漏记与多部门统计口径**：
  - 为 `SearchKnowledgeTool` 注入轻量零命中记录窄接口 `ZeroHitRecorder`（容器 `0` 匿名断言）：当 Agent 模式检索授权知识库目标非空且最终命中 `len(final) == 0` 时，异步/非阻塞写入 `no_answer_records`（`rerank_rejected > 0` 记 `low_confidence`，否则记 `no_results`；同一 `(session_id, normalized_query)` 窗口去重防单回合多步重试刷屏；评测督导上下文跳过记录防污染生产盲区）；
  - 修复 `OpsStatsHandler.GetStats` 与运营看板零命中汇总跨 `OpsScope.TenantIDs` 聚合公司根租户与下属部门数据。
- R3.2 **真实业务成果与单任务成本核算（`GET /api/v1/tenants/:id/operations/outcomes`）**：
  - 基于真实业务表按 `OpsScope` 统计周期内闭环成果（严禁任何模拟/写死假数）：
    1. 文档工作流审结/发布单量（`document_workflows` `approved`/`published`）；
    2. 可视化工作流完结运行数与成功率（`workflow_runs` `completed` vs `failed`）；
    3. 定时/事件自动化成功运行数（`automation_runs` `succeeded`）；
    4. 办公室协同指令完结数（`supervisor_directives` `completed`，拆分为真人协同 vs AI 数字员工工位执行）；
    5. Agent 轨迹自主完结率（`agent_trajectories` `completed / total`）；
  - 联合同期 `llm_usage` 核算**总闭环任务数**、**单闭环任务平均 Token 消耗**、**单闭环任务平均成本（微元/元）**及按业务场景（对话 Agent / 知识问答 / 工作流 / 评测）的成本构成。
- R3.3 **知识库盲区榜与角色隐私分级（`GET /api/v1/tenants/:id/operations/blind-spots`）**：
  - 一屏汇总三类真实知识盲区信号：①检索零命中/低置信度分布与趋势（`no_answer_records`）；②点踩未闭环队列原因分布与 FAQ 转化率（`message_feedback`）；③非个人库零命中沉睡文档榜（复用 `ZeroHitDocs` 口径）；
  - **严格角色分级**：公司管理员可见经敏感信息脱敏后的高频未命中主题排行与一键跳转「知识质量治理 / 评测集」入口；**部门管理员仅返回所辖部门汇总计数、原因占比与本部门非个人库零命中文档标题，返回体 `top_unanswered_queries` 恒为空列表，物理杜绝向部门管理员泄露员工原始提问**；
  - 将 `ops.outcomes` 与 `ops.blind_spots`（仅投影脱敏汇总数字与文档标题，不含提问原文）纳入 `@x-agent` 只读操作目录，并在 `OperationsStats.vue` / `OperationsDashboard.vue` 完成多视图交互、6 语言与三分辨率真机验收。

## 4 能力接入三分法声明（遵循 AGENTS.md §能力接入三分法）

本阶段新增的排障与运营能力属于「调结构化服务接口拿治理摘要数据」，统一通过 **`@x-agent` 业务操作目录（内置 `list_operations` / `run_operation` 工具链）** 对 Agent 暴露只读操作（`ops.traces`、`ops.trace_timeline`、`ops.outcomes`、`ops.blind_spots`），与管理后台 UI 100% 共用同一套 Gin Handler、`AuthWithRevocation`、`PathTenantMatch` 与 `OpsService.ResolveScope` 权限门，不造平行接口，也不做成 Agent 调不到的孤立按钮。

## 5 验收标准（A107–A109）

- A107（任务 200，10a）— **AgentOps 发布前评测硬门禁（Eval-as-a-Gate）**：①成对提交 PG `000187` 与 SQLite `000091` 迁移（`expectedSQLiteMigrationVersion = 91` 且新列断言全绿），`eval_deep_runs` 落库绑定 `agent_id`/`prompt_version`/`workflow_id`/`workflow_version` 且三类套件均产出百分制 `safety_pass_rate`（`0`–`100`）；②`enterprise.eval_release_gate` 开启且为 `enforce` 时，S4 激活版本、S4 A/B 胜者转正、S2-d 候选直发与 S1 工作流上架（`published=true`）在「无对应版本已完成评测」「`safety_pass_rate < 100`」或「存在 `pass -> fail` 用例退化」任一情形下均返回 `409 Conflict`（含退化明细）并落 `eval.release_gate_blocked` 审计；达标时返回 `200` 放行；工作流编辑升版后旧评测自动失效，工作流下架（`published=false`）不受门禁阻断；③`record` 模式记 `eval.release_gate_recorded`（`would_block=true`）并放行；④S4/S1/S2 前端面板展示门禁状态徽章、策略开关与 `409` 退化明细，容器保持 `0` 匿名断言。
- A108（任务 201，10b）— **跨表统一排障轨迹时间线（Unified Trace Timeline）**：①`agent_trajectories`、`workflow_runs`、`llm_usage` 双库补齐 `session_id`/`request_id` 关联列与索引，对话、工具调用 `run_agent_workflow`、工作流执行与模型计量全链路真实落库关联键；②`GET /api/v1/tenants/:id/operations/traces` 与 `/traces/timeline` 按 `session_id`、`request_id` 或 `workflow_run_id` 时序归并轨迹步、工作流节点、模型消耗/容灾切换与审计事件，准确输出耗时瓶颈与重试/失败摘要；③严格执行 `OpsService.ResolveScope`（普通员工与跨部门 `403`）及零原文隐私红线（响应 JSON 物理不含原始 `prompt`、`answer`、工作流节点输入输出正文与个人库名）；④注册 `@x-agent` 只读操作并通过 `operations_roundtrip_test` / `operations_coverage_test`，运营页可交互下钻排障时间线。
- A109（任务 202，10c）— **真实业务成果核算、单任务成本与知识库盲区治理看板**：①Agent 模式 `SearchKnowledgeTool` 检索零命中真实写入 `no_answer_records`（区分 `no_results`/`low_confidence`、同会话同问去重、评测督导免记），且多部门零命中按 `OpsScope.TenantIDs` 准确汇总；②`GET /api/v1/tenants/:id/operations/outcomes` 真实聚合公文审结/发布、工作流完结、自动化成功、人机指令结案与 Agent 自主完结率，并联合 `llm_usage` 输出单闭环任务 Token 与微元成本；③`GET /api/v1/tenants/:id/operations/blind-spots` 聚合零命中原因、点踩分类与非个人库零命中文档，负对照验证部门管理员返回体零员工提问原文泄露、普通员工返回 `403`；④注册 `@x-agent` 只读操作，前端运营看板补齐成果核算、盲区榜与轨迹排障视图，6 语言、`localeKeyAudit`、`styleGuard`、`verify-enterprise.py` 全绿并通过 `:18080` 三分辨率 `bsk` 实机复验。
