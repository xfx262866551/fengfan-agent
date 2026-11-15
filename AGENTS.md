# AGENTS.md — 入口地图

本文件只做地图，不写规则正文（唯一真源在第 4 章）。每类动作之前先读什么，见触发表。

## 规则送达的通道（本仓库的落点）

| 通道 | 什么时候进上下文 | 落点 |
|---|---|---|
| 开场常驻 | 每个会话（本文件） | 本文件 + 指路 |
| 按需读规则 | 动作前 / 按需 | `python scripts/read-rules.py <topic>`（topic：git / prod-data / honesty） |
| 先读后做门槛 | 第一次提交/推送/合并、第一次查线上数据前自动拦 | `.zcode/config.json` 的 hooks + `scripts/hooks/read-gate.py` |
| 多步流程技能 | agent 判断需要或人点名 | `.zcode/skills/`：tierspec（定档）、tierspec-spec、tierspec-prd、tierspec-review |
| 硬门槛 | 任何工具的提交/推送 | `.githooks/`（pre-push 拦强推/删远端 main） |

注：ZCode 没有「按路径自动送达」机制；路径相关约定走下面的指路表 + 按需读。

## 动手前先取：动作触发点

| 要做的事 | 先做 |
|---|---|
| 改代码、规则、脚本的行为之前 | `/tierspec`：只读调研 → 报四行 → 推荐档位（A 且风险小可直接做） |
| 本会话第一次提交 / 推送 / 合并 | `python scripts/read-rules.py git`（没读过会被 read-gate 拦下） |
| 查线上数据做结论 / 写线上数据 | `python scripts/read-rules.py prod-data`；只读入口 `scripts/prod-readonly.sh`（没搭好前数据结论标「需查线上」，不编） |
| C 档产品需求（用户看得到的行为要变） | `/tierspec-prd`：先 PRD + 原型，定案后 `/tierspec-spec` 转 spec |
| 定档 B / C 要写 spec | `/tierspec-spec`（模板在 `templates/tierspec/`） |
| 人说 Review / 完工验收 | `/tierspec-review`（审查子代理 `.zcode/agents/reviewer.md`） |
| 回答本项目架构、现状问题之前 | 先读 `docs/enterprise/README.md`（企业平台文档入口） |
| **要改本项目任何功能之前** | 先读 `docs/enterprise/specs/README.md` 找到对应 spec，再读该阶段的 `requirements.md` 验收条；查牵连任务看 `docs/enterprise/需求追踪矩阵.md` |
| **不知道某个功能做没做 / 做到哪** | 读 `docs/enterprise/需求追踪矩阵.md`（唯一进度口径） |
| **要加需求或改需求** | 走 `/tierspec` 定档；C 档先 `/tierspec-prd` 更新 `docs/enterprise/prd/` 再 `/tierspec-spec`；**新需求必须先在追踪矩阵加一行** |
| **改完任何文档** | 跑 `python scripts/check-trace.py`，退出码必须为 0 |

## 路径指路表

| 路径 | 约定 |
|---|---|
| `docs/enterprise/**` | **本项目 PRD 与 spec 真源**；改企业平台功能前必读。入口见 `docs/enterprise/README.md` |
| `docs/rules/**` | 规则文件真源；增删先过三道门槛（见 `docs/rules/README.md`） |
| `upstream/tierspec/**` | 方法论原文只读参照，不改；升级流程见 `upstream/LOCK` |
| `.zcode/**`、`.githooks/**`、部署脚本、`scripts/**` | 门槛与护栏；改动属中风险工程任务，先报推荐等人点头，改完负对照验证 |
| `docs/**`（其余）、`website-docs/**` | 上游 WeKnora 原有文档；讲的是上游产品，不是本项目二开 |

## 文档同步规矩

改企业平台功能时，**提交前必须同步文档**，否则视为未完工：

1. 行为有变 → 更新 `docs/enterprise/specs/<阶段>/requirements.md` 的验收条；
2. 方案有变 → 更新同目录 `design.md` 的决策条目；
3. 任务状态有变 → 更新 `docs/enterprise/需求追踪矩阵.md` 的状态列 + 同目录 `验收自查表.md`；
4. 需求本身有变（不是实现方式）→ 先改 `docs/enterprise/prd/` 的定案事项，再回落到 spec。

PRD 与 spec 冲突时以 **PRD 定案速查**为准，并在同一次提交内修好 spec。

## 开工前必须走的三步（防止无 spec 开发）

**这条是 2026-11-15 补的，起因是一次真实事故**：阶段 2 没有 spec，但开发按 PRD 一句话直接实现了 4375 行（文档工作流 2772 + 营销工具组 1149 + 办公技能组 454），事后审计才发现。**没有验收标准，就等于写了也不知道对不对。**

任何新功能开工前：

1. **查矩阵**：`docs/enterprise/需求追踪矩阵.md` 里有没有这块需求？
   - **有** → 读该行的验收编号，再读对应 spec 的 requirements 与 tasks；按任务做。
   - **没有** → **停下来，先补文档**。顺序是：PRD 加定案 → 矩阵加行 → requirements 加验收 → design 加决策（如需）→ tasks 加任务。**不许先写代码再补文档。**
2. **报四行**：按 `/tierspec` 只读调研，写「根因/影响面/同类/改法」，定档后再动手。
3. **提交带任务号**：提交信息必须写 `任务<N>`（如 `feat(m1): 个人库自动创建（任务31/A30）`）。
   - 跨多个任务写 `任务31-33`。
   - **无任务号的提交视为未登记开发**，审计时会被挑出来。

**为什么这三步不能省**：代码写错可以改，但「不知道自己在做什么」无法验收。阶段 2 那 4375 行现在只能事后反写 spec，成本比事前写高得多。

## 认识诚实底线

没有可信依据时不产出：数据类结论查线上，查不到就说查不到，不编。全文：`python scripts/read-rules.py honesty`

## 方法论深读

`upstream/tierspec/chapters/`（13 章，CC BY 4.0，改编自 TierSpec）。流程问题先看第 5 章（定档）。
