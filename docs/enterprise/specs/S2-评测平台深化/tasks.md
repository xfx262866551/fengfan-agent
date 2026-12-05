# tasks：S2 — 评测平台深化

> 对应需求：[requirements.md](requirements.md) ｜ 设计：[design.md](design.md)

| 任务号 | 验收映射 | 任务内容 |
| :--- | :--- | :--- |
| S2-0 | 文档先行 | 创建 S2 规格五件套并登记至 `specs/README.md` 与 `需求追踪矩阵.md`，过 `check-trace.py` |
| S2-1 | S2-A1 | 编写 PG `000185` + SQLite `000089` 双库迁移与 `migration_sqlite_versioned_schema_test.go`（`0 -> 89`） |
| S2-2 | S2-A2 | 实现 `internal/tracing/langfuse/scores.go`（`ReportScore` + 4 维 Judge 模板）与单测 |
| S2-3 | S2-A3 | 实现 S2 类型/仓储（`eval_s2.go`）与 Go 四维 LLM-as-Judge 评分引擎（`eval_llm_judge.go`） |
| S2-4 | S2-A4, S2-A5 | 编写 24 题企业 NL2SQL 黄金集 `golden_nl2sql_cn_24.yaml` 与 Go 执行匹配/组件 F1 评测器（`eval_nl2sql.go`） |
| S2-5 | S2-A6 | 构建 Python `services/eval-ragas/`（`app.py`, `Dockerfile`, `requirements.txt`, `test_eval_service.py`）并接入 `docker-compose.yml` |
| S2-6 | S2-A7 | 实现 Go `eval_ragas_client.go`（在线调用 + 离线优雅降级）与 `eval_s2_service.go` 统一编排 |
| S2-7 | S2-A8, S2-A9 | 编写 `scripts/dspy-optimizer/optimize_prompt.py` + 单测，完成候选 Prompt 审核与 S4 `AgentPromptVersionService` 发布/A-B 闭环 |
| S2-8 | S2-A10 | 挂载 `/api/v1/eval/*` S2 路由、容器零断言接线、`cmd/eval-runner -suite` 扩展与后端 `-race` 单测 |
| S2-9 | S2-A10 | 升级前端 `EvalPanel.vue`（4 页签 + 6 语言同步 + `styleGuard`）、全量编译部署、10 项门禁、多角色实机审核与 GitHub 推送 |
