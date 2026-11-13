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
| 回答架构、现状问题之前 | 先读活文档地图 `docs/README.md`（没有就先建） |

## 路径指路表

| 路径 | 约定 |
|---|---|
| `docs/rules/**` | 规则文件真源；增删先过三道门槛（见 `docs/rules/README.md`） |
| `upstream/tierspec/**` | 方法论原文只读参照，不改；升级流程见 `upstream/LOCK` |
| `.zcode/**`、`.githooks/**`、部署脚本、`scripts/**` | 门槛与护栏；改动属中风险工程任务，先报推荐等人点头，改完负对照验证 |

## 认识诚实底线

没有可信依据时不产出：数据类结论查线上，查不到就说查不到，不编。全文：`python scripts/read-rules.py honesty`

## 方法论深读

`upstream/tierspec/chapters/`（13 章，CC BY 4.0，改编自 TierSpec）。流程问题先看第 5 章（定档）。
