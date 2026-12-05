# requirements：S2 — 评测平台深化

> 来源：《开发实施书-下一代能力规划.md》§4（S2-a ～ S2-d）、PRD 7.2-44 / 7.2-56
> 档位：C　前置依赖：阶段 2b 评测中台（A72）、阶段 3 外部只读库 SQLChecker、阶段 4 模型池、S4 Prompt 版本管理

## 1. 功能需求与验收标准（S2-A1 ～ S2-A10）

| 验收编号 | 所属批次 | 验收要求 | 判定方式 |
| :--- | :---: | :--- | :--- |
| **S2-A1** | 底座 | **双库迁移与隔离留库**：PG `000185` + SQLite `000089` 新增 `eval_deep_runs` 与 `eval_prompt_candidates` 两张租户隔离表；不改动既有 `eval_runs`/`eval_case_results` 表结构；`eval_deep_runs` 严禁落原始文档正文或私密回答文本（沿用 R2.3/A72⑧ 只记分数与元数据纪律）。 | `TestSQLiteMigrationsCreateVersionedSchema`（0→89 PASS）+ PG 实机建表 + 查库字段确认无原文 |
| **S2-A2** | S2-a | **Langfuse 评分上报与 4 维 Judge 模板导出**：`langfuse.Manager.ReportScore` 向 `POST /api/public/scores` 上报分数（Basic Auth，未启用时安全 no-op）；`GET /api/v1/eval/langfuse-templates` 返回 Correctness / Completeness / Groundedness / Relevancy 四套可直接导入 Langfuse 的 LLM-as-Judge 评估器配置。 | `go test -race ./internal/tracing/langfuse` + `:18080` API 实测 |
| **S2-A3** | S2-a | **LLM-as-Judge 四维质量评测管线**：支持对黄金集执行 Correctness / Completeness / Groundedness / Relevancy（0–100 分）四维评估，优先调用租户 Chat 模型池打分、无可用模型时启用确定性降级打分并标注 `engine_source`，完成后上报 Langfuse 指标并落库。 | Go `-race` 单测 + `:18080` 实机 `rag_judge` 跑批 |
| **S2-A4** | S2-b | **NL2SQL 企业中文黄金集（20–30 题）**：提供 `docs/enterprise/eval/golden_nl2sql_cn_24.yaml`（24 题），含确定性企业 OA/ERP 只读 Schema 与种子数据，覆盖聚合、JOIN、GROUP BY、排序 Top-N、时间过滤，并包含 ≥3 题 `NOT_ANSWERABLE` 负对照与 ≥2 题敏感/越权拦截题。 | 校验 YAML 题量与分类计数 + Go 加载解析单测 |
| **S2-A5** | S2-b | **NL2SQL 执行匹配 + SQL 组件 F1 + 安全守卫**：在隔离内存 SQLite 沙箱执行 `gold_sql` 与预测 SQL，输出 `exec_match`（规范化结果集等价比对，支持无序多重集与浮点容差）、`component_f1`（SELECT/FROM/WHERE/GROUP/ORDER/LIMIT 组件 F1）、`safety_pass_rate`（经 `checkQuestionSafety` + `NewSQLChecker` 拦住越权与写语句），并上报 Langfuse。 | Go `-race` 单测（含错 SQL/顺序无关等价/注入拒止）+ `:18080` 实机 24 题跑批 |
| **S2-A6** | S2-c | **Python `eval-ragas` 微服务与 Docker 编排**：`services/eval-ragas/` 提供 `GET /healthz` 与 `POST /v1/evaluate`（支持 Bearer Token 鉴权、RAGAS 四指标 `faithfulness`/`answer_relevancy`/`context_precision`/`context_recall` 计算），附 `Dockerfile`、`requirements.txt`、`test_eval_service.py`，并在 `docker-compose.yml` 注册为 `eval`/`full` profile 服务且通过 3 环境 Compose 契约校验。 | `python services/eval-ragas/test_eval_service.py` + `verify-enterprise.py` Compose 校验 + 本地 `:8022` 实机运行 |
| **S2-A7** | S2-c | **Go RAGAS 客户端与优雅降级**：Go 侧通过 `EVAL_RAGAS_URL` 调用 Python 微服务完成 `ragas` 套件评测（标注 `engine_source="python_ragas"`）并提供 `/api/v1/eval/ragas/health` 探活；sidecar 不可达时优雅降级为 Go 原生确定性 RAGAS 评分（`engine_source="go_fallback"`）不崩溃。 | Go `-race` 单测（在线 + 降级双路径）+ `:18080` ↔ `:8022` 实机联调 |
| **S2-A8** | S2-d | **DSPy MIPROv2 离线批量优化脚本**：`scripts/dspy-optimizer/optimize_prompt.py` 支持 `dspy.MIPROv2`（已安装时）及内置零依赖 MIPROv2 风格候选指令演化与评估，产出基线分 vs 候选分对比，并支持一键提交候选 Prompt 至 `POST /api/v1/eval/prompt-candidates`。 | `python scripts/dspy-optimizer/test_optimizer.py` + 实机向 `:18080` 提交候选 Prompt |
| **S2-A9** | S2-d | **候选 Prompt 审核台与 S4 版本/A-B 闭环**：管理员可在评测台查看候选 Prompt、指标涨幅与修改对比，执行「批准并发布为 S4 新版本」「批准并开启 A/B 实验」或「驳回」；批准时原子写入 S4 `AgentPromptVersionService` 并在候选记录回填 `published_version` / `ab_test_enabled`。 | Go `-race` 闭环单测 + `:18080` 实机批准后查 S4 `/prompt-versions` 与 `/ab-test` 确认落库 |
| **S2-A10** | 权限与界面 | **统一 RBAC 门控、CLI 同源与前端控制台验收**：全部 S2 接口受 `enterprise.eval_console` 开关保护（关闭返 `404`；开启后未登录 `401`，`Viewer`/`Contributor`/`DeptAdmin` 均 `403`，仅公司管理员放行）；`cmd/eval-runner` 支持 `-suite=kb\|rag_judge\|nl2sql\|ragas`；前端 `EvalPanel.vue` 6 语言无生肉键、符合 `styleGuard`，实机浏览器 0 console error。 | 实机多角色 RBAC 脚本 + `verify-enterprise.py` 10 项全绿 + 浏览器实机验收 |
