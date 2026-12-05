# design：S2 — 评测平台深化

> 对应需求：[requirements.md](requirements.md)（S2-A1 ～ S2-A10）

## 1. 架构分层与数据流

```
[EvalPanel.vue (设置→评测 4 页签)]   [cmd/eval-runner -suite=kb|rag_judge|nl2sql|ragas]   [scripts/dspy-optimizer/optimize_prompt.py]
                 │                                       │                                              │
                 └───────────────────────┬───────────────┴──────────────────────────────────────────────┘
                                         ▼
              [EvalHandler (enterprise.eval_console=false → 404; CompanyAdmin only → 403)]
                                         │
                                         ▼
              [EvalS2Service (internal/application/service/eval_s2_service.go)]
                ├── S2-a: EvalLLMJudge (4D: correctness/completeness/groundedness/relevancy) ──▶ Langfuse POST /api/public/scores
                ├── S2-b: EvalNL2SQL (SQLite 内存沙箱 + NewSQLChecker + ExecMatch + ComponentF1) ─▶ Langfuse POST /api/public/scores
                ├── S2-c: RAGASClient ──▶ Python services/eval-ragas (:8022 POST /v1/evaluate) [离线自动降级 go_fallback]
                └── S2-d: ReviewPromptCandidate ──▶ S4 AgentPromptVersionService (CreateVersion / SetActive / SetABTest)
                                         │
                                         ▼
               [PostgreSQL 000185 / SQLite 000089: eval_deep_runs, eval_prompt_candidates]
```

## 2. 关键设计决策

- **D1 独立 S2 数据表（不动 A72 旧表）**：新增 `eval_deep_runs` 与 `eval_prompt_candidates`，不改 `eval_runs` / `eval_case_results`，避免影响阶段 2b 既有测试与 A72⑧ 字段检查。`eval_deep_runs` 严格只存数值指标、耗时、失败分类、SQL 组件结构统计与 `trace_id`，绝不存原始文档块或用户私密回答文本。
- **D2 NL2SQL 确定性内存沙箱 + 安全守卫复用**：黄金集 `docs/enterprise/eval/golden_nl2sql_cn_24.yaml` 内嵌企业 OA/ERP 只读表结构与脱敏模拟业务数据；评测时在独立 SQLite `:memory:` 实例重建，复验 `checkQuestionSafety`（拦凭据/邮箱/租户 ID 探查）与 `NewSQLChecker()`（AST 级只读 SELECT 与表/列白名单），同时计算结果集等价率 `exec_match` 与结构化子句组件 `component_f1`。
- **D3 Python `eval-ragas` 微服务双模实现**：`services/eval-ragas/app.py` 在 Docker 生产环境可运行 FastAPI + Uvicorn + RAGAS/OpenAI 兼容模型，在无外网/轻量环境亦可用标准库多线程 HTTP 服务与确定性声明拆解/排序加权 `Precision@K` 算法零报错运行，确保开发、CI、生产三端稳定一致。
- **D4 DSPy ↔ S4 闭环审核**：`eval_prompt_candidates` 状态机强制 `pending -> approved | rejected` 原子流转（禁止重复批准），批准时通过编译期强类型注入的 `*AgentPromptVersionService` 直接落盘不可变版本并可选开启 A/B 分流，杜绝匿名接口类型断言。
- **D5 统一 RBAC 门控**：全部 8 个新增 S2 路由挂在 `RegisterEvalConsoleRoutes` 下，统一先过 `EvalHandler.guard(c)`（`eval_console=false` 返回 `404`；非公司管理员返回 `403`）。

## 3. 新增 HTTP 接口清单（前缀 `/api/v1/eval`）

| 方法 | 路径 | 用途 | 权限 |
| :--- | :--- | :--- | :--- |
| `GET` | `/langfuse-templates` | 获取 4 维 Langfuse LLM-as-Judge 评估器配置模板与 Langfuse 连接态 | 开关开启 + 公司管理员 |
| `GET` | `/ragas/health` | 探测 Python `eval-ragas` 微服务在线状态与引擎模式 | 开关开启 + 公司管理员 |
| `POST` | `/deep-runs` | 发起 S2 深度评测（`suite_type`: `rag_judge` \| `nl2sql` \| `ragas`） | 开关开启 + 公司管理员 |
| `GET` | `/deep-runs` | 分页/按套件查询 S2 历史深度评测列表 | 开关开启 + 公司管理员 |
| `GET` | `/deep-runs/:id` | 查看某次 S2 深度评测汇总指标与逐题分项明细 | 开关开启 + 公司管理员 |
| `GET` | `/prompt-candidates` | 列出 DSPy 候选 Prompt 审核列表（可按 `status` / `agent_id` 筛选） | 开关开启 + 公司管理员 |
| `POST` | `/prompt-candidates` | 提交一条 DSPy/离线优化产出的候选 Prompt（待审核） | 开关开启 + 公司管理员 |
| `POST` | `/prompt-candidates/:id/review` | 审核候选 Prompt（批准并发布为 S4 新版本 / 开启 A/B / 驳回） | 开关开启 + 公司管理员 |

## 4. 回滚策略

- 迁移提供完整 `.down.sql`（PG `000185` 与 SQLite `000089`），删除两张 S2 新表不影响任何既有核心业务表；
- 关闭 `enterprise.eval_console=false` 即可瞬间下线全部评测 HTTP 面（返回 `404`）；
- `eval-ragas` 位于独立 Compose profile `eval`，不影响基础部署启动。
