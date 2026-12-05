# tasks：AgentOps 发布门禁与全链路可观测运营（阶段 10）

> 配套 `requirements.md`（R1–R3，A107–A109）与 `design.md`（D1–D3）。C 档 spec。
> **当前状态**：已完成（2026-12-06 全部交付并独立复验签收）。
> **执行纪律**：按 **任务 `200`（`A107`）→ 任务 `201`（`A108`）→ 任务 `202`（`A109`）** 纵切推进；保持容器 `0` 匿名接口断言、双库迁移成对一致、6 语言与 `styleGuard` 全绿，最终通过全量 `verify-enterprise.py`、`:18080` 真机多角色 `bsk` 复验及两路独立审查后签收。

## 每任务的强制门禁（缺一不可）

1. Windows 构建环境 `source scripts/dev-env.sh` 下双端 Go 构建（`sqlite_fts5` 与 `sqlite_fts5,desktop`）+ 新增/受影响包 `-race` 测试；数据库迁移成对提交 PG `000187` 与 SQLite `000091`，更新 `expectedSQLiteMigrationVersion = 91` 及 `versionedSQLiteColumns`
2. 严守容器装配契约：`internal/container/container.go` 保持 `0` 处匿名接口断言，所有新增跨模块注入全部经 `container_wiring.go` 命名窄接口装配
3. `@x-agent` 操作变更后运行 `scripts/gen-docs.sh` 重新生成 `docs/`，并通过 `internal/router` 下全部 `operations_*_test.go` 契约单测
4. 前端 `npm run type-check`、`npm run check-i18n`（6 语言齐备且新增/改动 Vue 纳入 `localeKeyAudit.test.ts` 全绿）、`styleGuard.test.mjs`、`assert-three-lazy.mjs` 与受影响前端单测全绿
5. 构建前端并执行 `python scripts/sync-dist-to-web.py` 同步 `web/`，跑通 `python scripts/verify-enterprise.py`（全 PASS，0 FAIL）与 `python scripts/test_verify_enterprise.py`
6. 重启本地 `:18080` 服务，完成多角色 API 正负对照与 `bsk`（`1440×900` / `1280×720` / `390×844`）真机走查截图（零生肉 Key、零横向溢出、控制台 `0` 报错）
7. `python scripts/check-trace.py` 退出码 `0`，经独立审查子代理复核无遗留缺陷后更新 `验收自查表.md` 与 `需求追踪矩阵.md`

## 阶段 10 任务清单

| # | 任务 | 验证 | 覆盖 | 阶段 |
| :-- | :-- | :--- | :--- | :--- |
| 200 | **AgentOps 发布前评测硬门禁（Eval-as-a-Gate）**。①成对提交 PG `000187` 与 SQLite `000091` 迁移（`expectedSQLiteMigrationVersion=91`），扩展 `eval_deep_runs` 绑定 `agent_id`/`prompt_version`/`workflow_id`/`workflow_version` 及跨表关联列；②扩展 `EvalS2Service` 支持按指定智能体候选版本或工作流定义执行无副作用黄金集评测，三类套件统一输出 `safety_pass_rate`；③注册 `enterprise.eval_release_gate` 与 `enterprise.eval_release_gate_mode`（`record`/`enforce`）及策略读写接口 `GET/PUT /api/v1/eval/release-gate/policy`，实现 `ReleaseGateChecker` 并经命名窄接口接入 S4 版本激活、A/B 胜者转正、S2-d 候选直发与 S1 工作流上架（`published=false` 下架豁免），强校安全分 `=100` 且零 `pass->fail` 退化，不达标返回 `409` 含退化清单并落审；④提供 `/agents/:id/release-gate` 与 `/workflows/:id/release-gate` 预检接口，打通 `EvalPanel.vue`、`AgentPromptVersionPanel.vue`、`WorkflowOrchestratorView.vue` 门禁状态徽章、开关与退化明细展示 | 双库迁移测试（0→91）；无评测/安全分<100/用例退化三类 `409` 拦截 + 达标 `200` + 工作流升版失效 + 下架豁免 + `record` 模式放行 `-race` 单测；容器 0 匿名断言；前端门禁交互校验 | A107 | 10a |
| 201 | **跨表统一排障轨迹时间线（Unified Trace Timeline）**。①在 `AgentTrajectoryRecorder`、`chat_pipeline/recording.go`、`poolUsageRecorder`、`AgentWorkflowService.StartRun`/`RunWorkflowForTool` 全链路贯通落库 `session_id` 与 `request_id`；②在 `OpsRepository` / `OpsService` / `OpsHandler` 实现 `GET /api/v1/tenants/:id/operations/traces`（异常/慢请求/容灾切换筛选）与 `GET /api/v1/tenants/:id/operations/traces/timeline`（按 `session_id`/`request_id`/`workflow_run_id` 时序归并 `agent_trajectories`、`workflow_node_executions`、`llm_usage`、`audit_logs`，自动诊断耗时瓶颈与重试/容灾摘要）；③严格走 `OpsService.ResolveScope` 权限门并物理剥离原始提问/回答/节点输入输出正文与个人库名；④为两接口补 `@x-agent` 只读注解（`ops.traces`、`ops.trace_timeline`）并刷新 `docs/` | 跨 4 表时序归并、瓶颈计算、普通员工与跨部门管理员 `403` 负对照、响应 JSON 零敏感原文断言 `-race` 测试；`@x-agent` 路由与投影契约单测 | A108 | 10b |
| 202 | **真实业务成果核算、单任务成本与知识库盲区治理看板**。①为 `SearchKnowledgeTool` 注入窄接口 `ZeroHitRecorder` 修复 Agent 模式检索零命中漏记 `no_answer_records`（区分 `no_results`/`low_confidence`、窗口去重、跳过评测督导流量），并修复 `OpsStatsHandler` 按 `OpsScope.TenantIDs` 汇总下属部门；②新增 `GET /api/v1/tenants/:id/operations/outcomes` 真实聚合公文审结/发布、工作流完结、自动化成功、人机协同指令结案、Agent 自主完结率及单闭环任务平均 Token 与微元成本；③新增 `GET /api/v1/tenants/:id/operations/blind-spots` 整合零命中原因、点踩分类与非个人库零命中文档（公司管理员含脱敏高频未答聚合，部门管理员物理清空提问原文列表）；④注册 `ops.outcomes` 与 `ops.blind_spots` 至 `@x-agent` 目录，升级 `OperationsDashboard.vue`/`OperationsStats.vue` 落地三大新看板视图与排障时间线抽屉，补齐 6 语言、跑通全量 `verify-enterprise.py` 并完成 `:18080` 三分辨率 `bsk` 真机与两路独立审查终验 | Agent 模式零命中落库与去重单测；成果核算/单任务成本/部门管理员零提问原文泄露/普通员工 `403` `-race` 单测；`verify-enterprise.py` 全绿；`:18080` 真机正负对照与 `bsk` 三分辨率终验 | A109 | 10c |
