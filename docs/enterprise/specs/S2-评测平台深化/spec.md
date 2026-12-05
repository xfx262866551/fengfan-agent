# S2 — 评测平台深化（LLM-as-Judge + NL2SQL + RAGAS + DSPy 闭环）

> 阶段：下一代能力 · S2（对应 PRD 7.2-44 / 7.2-56 及《开发实施书-下一代能力规划》§4）
> 类型：Tier C（完整架构、需求与验收规格套件）
> 状态：实施中（2026-12-05 文档先行立项）
> 配套文档：[requirements.md](requirements.md) ｜ [design.md](design.md) ｜ [tasks.md](tasks.md) ｜ [验收自查表.md](验收自查表.md)

---

## 1. 目标与背景

阶段 2b 评测中台已建成 34 题中文黄金集检索回归、三维评分（完成度/安全性/鲁棒性）与 Agent 轨迹审计。**S2** 在不破坏既有 `eval_runs` / `eval_case_results` 与 A72 隐私红线（不落原始文档与问答正文）的基础上，沿四个层次将评测平台升级为生产级 AI 质量闭环体系：

1. **S2-a（Tier 1 · LLM-as-Judge + Langfuse 评分上报）**：提供 Langfuse 四维 LLM-as-Judge（Correctness / Completeness / Groundedness / Relevancy）配置模板导出与 `POST /api/public/scores` 原生上报客户端，同时内置 Go 侧四维 Judge 评分管线。
2. **S2-b（Tier 2 · NL2SQL 黄金集与 Go 执行/组件匹配评分）**：沉淀 24 题企业 OA/ERP 中文问数黄金集（覆盖聚合、多表 JOIN、分组过滤、排序 Top-N、不可回答负对照与越权/敏感列拒止），内置独立内存 SQLite 沙箱完成 `Execution Match` 执行结果集比对 + SQL AST `Component F1` 结构匹配，并同步上报 Langfuse。
3. **S2-c（Tier 3 · Python `eval-ragas` 微服务 + Docker 部署 + Go 调用）**：在 `services/eval-ragas/` 提供独立 FastAPI/HTTP 评测微服务（Bearer 鉴权、`GET /healthz`、`POST /v1/evaluate`），支持 RAGAS 四项核心指标（Faithfulness / Answer Relevancy / Context Precision / Context Recall），纳入 `docker-compose.yml`（`--profile eval`/`full`），Go 侧自动探活调用并在 sidecar 离线时优雅降级。
4. **S2-d（Tier 4 · DSPy MIPROv2 离线批量优化 + 候选 Prompt 审核闭环）**：在 `scripts/dspy-optimizer/` 提供 DSPy MIPROv2 离线优化 CLI，可将高于基线的候选 Prompt 推送至平台候选审核队列；公司管理员在前端评测控制台一键审核通过，原生联动 **S4 `AgentPromptVersionService`** 发布不可变新版本或自动开启 A/B 流量分割实验。

## 2. 能力接入三分法声明

- 评测运行、指标探活与候选 Prompt 审核属于**公司管理员运维与质量治理面**（同阶段 2b `enterprise.eval_console` 开关保护，默认关闭返回 `404`，非公司管理员返回 `403`）；
- 核心评分逻辑下沉至 Go `service` 层，**网页控制台（HTTP API）与命令行（`cmd/eval-runner -suite=...`）共用同一套执行内核**；
- 候选 Prompt 审核通过后直接写入 **S4 Prompt 版本体系**，生效于全部 Agent 对话、S1 子 Agent 节点及 S3 对外发布 API。
