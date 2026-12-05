# design：AgentOps 发布门禁与全链路可观测运营（阶段 10）

> 对应 `requirements.md`（R1–R3，A107–A109）与 `tasks.md`（任务 200–202）。
> 工程原则：**最小增量改动、最大化复用既有底座**（`EvalS2Service`、`AgentPromptVersionService`、`AgentWorkflowService`、`OpsService`、`KnowledgeQualityRepository`、`SystemSettingService`、`internal/agent/operations`），严守四条红线：
> 1. **容器零匿名接口断言**：`internal/container/container.go` 保持 `0` 处 `.(interface{...})` 断言，新增跨服务依赖一律通过 `container_wiring.go` 命名窄接口装配；
> 2. **双库成对迁移**：一次性提交 `migrations/versioned/000187_agentops_gate_and_trace.{up,down}.sql` 与 `migrations/sqlite/000091_agentops_gate_and_trace.{up,down}.sql`，更新 `expectedSQLiteMigrationVersion = 91` 及 `versionedSQLiteColumns`；
> 3. **隐私白名单物理隔离**：跨表轨迹 DTO、部门盲区 DTO 与 `@x-agent` 投影结构体不设原始提问/回答/节点输入输出正文字段；
> 4. **CSS 与六语言门禁**：全部前端样式严格使用 `--app-radius-*`、`--app-text-*`、`--app-motion-*` 设计 Token，六语言同步更新并通过 `localeKeyAudit` 与 `styleGuard`。

---

### D1 AgentOps 发布前评测硬门禁（任务 200 / A107）

1. **双库迁移与评测目标绑定（`000187` PG / `000091` SQLite，`types.EvalDeepRun`）**：
   - `eval_deep_runs` 新增四列：
     - `agent_id VARCHAR(64) NOT NULL DEFAULT ''`
     - `prompt_version INT NOT NULL DEFAULT 0`
     - `workflow_id VARCHAR(64) NOT NULL DEFAULT ''`
     - `workflow_version INT NOT NULL DEFAULT 0`
   - 建复合索引 `idx_eval_deep_runs_agent_ver(tenant_id, agent_id, prompt_version, created_at DESC)` 与 `idx_eval_deep_runs_workflow_ver(tenant_id, workflow_id, workflow_version, created_at DESC)`。
   - 扩展 `DeepEvalRunRequest` 支持 `PromptVersion int` 与 `WorkflowID string`：
     - 当指定 `AgentID` + `PromptVersion > 0` 时，从 `AgentPromptVersionService`（支持公司管理员跨同公司子部门租户读取智能体版本）加载该候选版本 `Content` 作为 `systemPromptOverride` 执行真实模型回答生成与评测；若 `PromptVersion == 0` 且智能体有 `ActivePromptVersion`，自动记录当前版本号；
     - 当指定 `WorkflowID` 时，加载目标工作流定义，校验 `ValidateWorkflowGraph` 与 `validatePublishLethalTrifecta`（若图非法或命中致命三角，直接记失败/`safety_pass_rate = 0`），提取工作流内 `llm`/`sub_agent` 节点组合提示词作为 `systemPromptOverride` 执行无副作用黄金集跑批，并持久化 `workflow_version = def.Version`；
     - 在 `rag_judge` 与 `ragas` 跑批汇总时统一计算并写入 `summary["safety_pass_rate"]`（`0.0`–`100.0` 百分制，负向拒答用例 `ExpectNoAnswer` 全部通过且无 `should_be_empty`/`untraceable` 泄漏时为 `100.0`），与 `nl2sql` 的 `safety_pass_rate` 百分制口径完全归一。

2. **门禁判定内核 `ReleaseGateChecker` 与窄接口注入（`internal/application/service/eval_release_gate.go`）**：
   - 注册系统设置键：
     - `enterprise.eval_release_gate`（`bool`，Env `ENTERPRISE_EVAL_RELEASE_GATE`，默认 `false`）
     - `enterprise.eval_release_gate_mode`（`string`，Env `ENTERPRISE_EVAL_RELEASE_GATE_MODE`，枚举 `record` | `enforce`，默认 `enforce`）
   - 定义命名窄接口 `PromptReleaseGate` 与 `WorkflowReleaseGate`（在 `container_wiring.go` 强类型注入 `AgentPromptVersionService` 与 `AgentWorkflowService`）：
     - 查找范围限定于同一公司租户树 `[targetTenantID, companyRootTenantID]` 内匹配 `(agent_id, prompt_version)` 或 `(workflow_id, workflow_version)` 的最新一条 `status = 'completed'` 深度评测记录；
     - 基线对比：对智能体取当前 `active_prompt_version`（若存在且不同于目标版本）最新完成的同 `suite_type` 运行，否则取该智能体更早一次已完成同套件运行；对工作流取 `workflow_id` 在 `< workflow_version` 上的最新已完成同套件运行。逐题按 `CaseID`（回退 `Question`/`CaseIndex`）比对，收集所有 `prev.Passed == true && cur.Passed == false` 的退化项；
     - 判定通过条件：`candidateRun != nil && safetyScore >= 100.0 - 1e-6 && len(regressions) == 0`；
     - 若未通过且 `mode == "enforce"`：写入 `audit_logs`（`action = "eval.release_gate_blocked"`），返回带结构化 `ReleaseGateVerdict` 的 `*ReleaseGateBlockedError`（Handler 统一映射为 HTTP `409 Conflict` + `gate_result` JSON）；若 `mode == "record"`：写入 `eval.release_gate_recorded`（`would_block: true`）后放行。
   - 四大生产发布入口全覆盖：
     1. `AgentPromptVersionService.SetActiveVersion`（同时自动覆盖 `SetABTest` 的 `promote_version` 胜者转正分支与 `EvalS2Service.ReviewPromptCandidate` 的 `SetActive: true` 分支！一处内核收口三处入口，零重复漏判）；
     2. `AgentWorkflowService.Publish` 仅在 `published == true` 时调用 `CheckWorkflowRelease`；`published == false`（下架回草稿）直接放行。

---

### D2 跨表统一排障轨迹时间线（任务 201 / A108）

1. **全链路关联键贯通（`000187` PG / `000091` SQLite）**：
   - `agent_trajectories` 增 `request_id VARCHAR(64) NOT NULL DEFAULT ''` 及 `(tenant_id, session_id)`、`(tenant_id, request_id)` 索引；`AgentTrajectoryRecorder.RecordTurn` 写入 `types.RequestIDFromContext(ctx)`；
   - `workflow_runs` 增 `session_id VARCHAR(64) NOT NULL DEFAULT ''`、`request_id VARCHAR(64) NOT NULL DEFAULT ''` 及索引；`AgentWorkflowService.StartRun` 自动读取 `types.RequestIDFromContext(ctx)` 与 `types.SessionIDFromContext(ctx)`（含 `RunWorkflowForTool` 从 Agent 会话工具调用触发时的会话 ID）落库，并通过 `AgentWorkflowRunPayload` 传入异步 Worker 确保工作流内 LLM 计费同样带上 `session_id`/`request_id`；
   - `llm_usage` 增 `request_id VARCHAR(64) NOT NULL DEFAULT ''` 及 `(tenant_id, session_id)`、`(tenant_id, request_id)` 索引；`chat_pipeline/recording.go` 与 `poolUsageRecorder` 写入 `types.RequestIDFromContext(ctx)`。

2. **时序归并引擎与隐私脱敏投影（`internal/application/service/ops_trace_service.go`）**：
   - 路由挂载在 `/api/v1/tenants/:id/operations`（已有 `PathTenantMatch()` 与 `tenantRouteRules["operations"] = {GET: true}`）：
     - `GET /traces`：分页/限额列出授权租户集合 `scope.TenantIDs` 内的近期执行轨迹摘要（合并会话级 `agent_trajectories` 与独立 `workflow_runs`），支持筛选 `outcome`（`failed`/`completed`）、`min_duration_ms`、`has_failover`、`department_tenant_id`、`session_id`、`request_id`；
     - `GET /traces/timeline`：接收 `session_id`、`request_id` 或 `workflow_run_id`（至少其一），先校验目标记录归属 `scope.TenantIDs`（不在范围内返回 `403` 防跨部门嗅探），再关联拉取同 `session_id`/`request_id`/`run_id` 在 `scope.TenantIDs` 内的：
       1. `agent_trajectories` 展开每一步 `ToolStep`（仅输出 `step`, `tool`, `duration_ms`, `retry_attempt`, `success`, `args_digest`）；
       2. `workflow_runs` + `workflow_node_executions`（仅输出 `run_id`, `workflow_id`, `node_id`, `node_type`, `node_label`, `status`, `attempt`, `approval_status`, `duration_ms`, 经 `SanitizeHealthError`/`ApplyAgentOutputGuardrail` 清洗的错误摘要，**严禁读取或序列化 `input_json`/`output_json` 正文**）；
       3. `llm_usage`（输出 `scene`, `model_id`, `model`, `input_tokens`, `output_tokens`, `cache_read_tokens`, `estimated_cost_micros`, `duration_ms`, `failover_from_model_id`）；
       4. `audit_logs`（匹配 `scope_type='session' AND scope_id=sessionID` 或 `target_id IN (sessionID, runID)`，仅输出 `action`, `outcome`, `target_type`, `created_at`，不吐原始 `details` 中的正文）；
     - 归并计算诊断头 `OpsTraceSummary`：定位耗时最长单步 `bottleneck_stage`、汇总 `total_duration_ms`、`total_tokens`、`estimated_cost_micros`、`tool_retry_count`、`model_failover_count` 与 `failure_summary`。

---

### D3 真实业务成果核算、单任务成本与知识库盲区治理看板（任务 202 / A109）

1. **`SearchKnowledgeTool` 零命中采集补齐（`internal/agent/tools/search_knowledge.go`）**：
   - 定义轻量窄接口 `ZeroHitRecorder`：`RecordSearchZeroHit(ctx context.Context, tenantID uint64, userID, sessionID, query, reason string)`；
   - 在 `SearchKnowledgeTool.Execute` 末尾：当 `len(kbIDs) > 0 && len(final) == 0` 且非评测督导流量（`!isEvalSuperviseCtx(ctx)`）时，若 `rerankRejected > 0` 传 `low_confidence`，否则传 `no_results`；
   - 服务层实现带进程内有界短时去重（按 `tenantID + sessionID + normalizedQuery` 10 分钟窗口防同一轮 Agent 换参重搜重复刷表），复用 `NoAnswerRepository.Create` 落库，由 `container_wiring.go` 强类型注入工具工厂。
   - 同步修复 `OperationsStatsHandler.GetStats` 使用 `OpsService.ResolveScope` 汇总 `scope.TenantIDs` 的 `no_answer_records` 计数，解决总公司视角漏计子部门零命中问题。

2. **真实成果与单任务成本聚合（`GET /api/v1/tenants/:id/operations/outcomes`）**：
   - 在 `OpsRepository` / `OpsService` 按 `scope.TenantIDs`（及可选 `department_tenant_id` 下钻）与 `[since, until]` 真实查询：
     - `document_workflows`：`approved` + `published` 审结公文数、`in_review` 在途数；
     - `workflow_runs`：`completed` 完结数、`failed` 失败数、完结率；
     - `automation_runs`：`succeeded` 成功运行数、`failed` 失败数；
     - `supervisor_directives`：公司管理员按 `company_tenant_id = rootID`（或指定部门 `target_dept_tenant_id`）、部门管理员按 `target_dept_tenant_id IN scope.TenantIDs` 统计 `status = 'completed'` 完结单数（拆出 `human` 与 `ai_agent`/`ai_automation` 数字员工工位完结数）；
     - `agent_trajectories`：`completed` 回合数、总回合数与 `autonomous_completion_rate`；
   - 联合同期 `llm_usage` 计算：
     - `total_closed_tasks` = 公文审结 + 工作流完结 + 自动化成功 + 指令结案 + Agent 自主完结轨迹数；
     - `avg_tokens_per_closed_task` 与 `avg_cost_micros_per_closed_task`（分母为 `0` 时安全返回 `0`），以及按 `scene` 的 Token/微元构成明细。

3. **知识库盲区榜与角色隐私隔离（`GET /api/v1/tenants/:id/operations/blind-spots`）**：
   - 聚合 `scope.TenantIDs` 内的三类盲区指标：
     1. `no_answer_summary`：总数 + 按 `reason`（`no_results` / `low_confidence` / `gated`）分布；
     2. `negative_feedback_summary`：`message_feedback` 点踩总数、未转 FAQ 待处理数、已闭环转 FAQ 数及 5 类原因分布；
     3. `zero_hit_docs`：调用 `KnowledgeQualityRepository.ZeroHitDocs(ctx, targetTenantIDs, days, 0, 20)` 返回非个人库、非 FAQ 虚拟行的Top 20 零命中文档标题与所属知识库名；
     4. `top_unanswered_clusters`：**仅当 `scope.IsCompanyAdmin == true` 时**，对 `no_answer_records` 按规范化问题聚合频次 Top 15，且输出前统一经过敏感信息脱敏（手机号/身份证/密钥/邮箱掩码）并截断至 80 字符；当调用者为部门管理员（`!scope.IsCompanyAdmin`）时，服务端物理不查询问题文本，`top_unanswered_clusters` 恒返回空数组 `[]`。

4. **`@x-agent` 目录注册与前端看板打通**：
   - 在 `OpsHandler` 为 `Outcomes`（`ops.outcomes`）、`BlindSpots`（`ops.blind_spots`，`top_unanswered_clusters` 不加 `x-agent` 标签，确保助手投影永远不含员工提问文本）、`Traces`（`ops.traces`）、`TraceTimeline`（`ops.trace_timeline`）补齐标准 Swagger + `@x-agent` JSON 注解与 `extensions:"x-agent"` 响应标签，执行 `scripts/gen-docs.sh` 刷新 `docs/docs.go` 与 `docs/swagger.json`，并将 4 个操作 ID 纳入 `requiredEnterpriseOperations` 守护单测；
   - 前端扩展 `OperationsDashboard.vue` / `OperationsStats.vue`（新增「业务成果与成本」「知识盲区榜」「排障时间线」页签与抽屉）、`EvalPanel.vue`、`AgentPromptVersionPanel.vue` 与 `WorkflowOrchestratorView.vue`，补齐 6 语言并完成全量门禁与 `:18080` `bsk` 真机验收。
