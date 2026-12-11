<div align="center">

# 风帆企业智能助手平台 (Fengfan Enterprise Agent Platform)

**面向组织协同、多级知识治理、可视化工作流与 AgentOps 全链路管控的企业级私有化多智能体平台**

[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?style=flat-square&logo=go&logoColor=white)](./go.mod)
[![Vue](https://img.shields.io/badge/Vue-3.5_%2B_TypeScript-4FC08D?style=flat-square&logo=vuedotjs&logoColor=white)](./frontend/package.json)
[![Three.js](https://img.shields.io/badge/3D_Office-Three.js_Isometric-1f2937?style=flat-square&logo=threedotjs&logoColor=white)](./frontend/src/components/office3d)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-pgvector_%2B_BM25-336791?style=flat-square&logo=postgresql&logoColor=white)](./docker-compose.yml)
[![Release](https://img.shields.io/github/v/release/xfx262866551/fengfan-agent?style=flat-square&color=1f6feb)](https://github.com/xfx262866551/fengfan-agent/releases)
[![GHCR](https://img.shields.io/badge/GHCR-amd64_%2B_arm64-2496ED?style=flat-square&logo=docker&logoColor=white)](https://github.com/xfx262866551/fengfan-agent/pkgs/container/fengfan-app)
[![License](https://img.shields.io/badge/License-MIT-b8863b?style=flat-square)](./LICENSE)

**简体中文** · [English](./README_EN.md) · [企业文档中心](./docs/enterprise/README.md) · [参与贡献](./CONTRIBUTING.md) · [安全策略](./SECURITY.md)

[为什么选择风帆](#为什么选择风帆) · [实机界面预览](#实机界面预览) · [核心功能全景](#核心功能全景) · [系统架构](#系统架构) · [快速部署](#快速部署) · [5 步上手](#首次登录后-5-步快速上手) · [FAQ](#常见问题-faq) · [文档中心](#文档中心导航)

<br />

![风帆等距 3D 数字办公室与 AI 数字员工协同](./docs/images/fengfan-3d-office.png)

</div>

---

## 项目简介

**风帆（Fengfan）** 是一套面向中大型团队与私有化场景的企业级多智能体协同与知识运营平台。它不是单纯的「问答外壳」或「单机工作流玩具」，而是将企业落地 AI 时最难打通的五大环节融合在同一套权限、审计与预算边界内：

1. **有组织边界的知识检索**：总公司 — 部门 — 个人三级隔离、跨部门借调审批、过期文档自动剔除、文档级 ACL 穿透检索与图谱；
2. **看得见的人机协同空间**：等距陶土风 3D 数字办公园区，AI 数字员工与真人同场入驻工位，支持不可篡改批示与本人二次确认指令；
3. **带安全红线的业务编排**：12 类节点 DAG 工作流引擎，内置独立出站 SSRF 阻断、敏感请求头脱敏与“私密数据读取 + 外部外发无审批”致命三角拦阻；
4. **可量化的上线前质量门禁**：Eval-as-a-Gate 硬门禁守卫 Prompt 版本、A/B 实验与工作流发布，安全负对照未达 `100%` 或出现用例退化直接 `409` 拦截；
5. **可控的成本与私有化运维**：6 类统一模型管理与多厂商容灾切备池、三级月度 Token 预算配额、无原文隐私排障时间线、GHCR 双架构镜像与 Kubernetes Helm Chart 开箱部署。

---

## 为什么选择风帆

| 能力维度 | 普通开源知识库 / RAG | 纯可视化编排工具 | **风帆企业智能助手平台** |
| :--- | :--- | :--- | :--- |
| **组织与知识隔离** | 多为扁平租户或单空间 | 缺少组织架构与知识借调审批 | **总公司 / 部门 / 个人三级空间**、跨部门借调审批与定时熔断、离职资产一键交接 |
| **人机协同入口** | 仅聊天框列表 | 仅画布与表单 | **等距 3D 数字办公园区**（8 套建筑风格模板 + 8 款萌宠）、AI 数字员工入驻工位、上级不可篡改批示 |
| **工作流与安全防线** | 无或简单链式调用 | 自由连线，易出现 SSRF / 越权外发 | **12 节点 DAG** + 独立 SSRF 阻断 + 请求头脱敏 + **致命三角图结构拦截** + 四眼并行审批 |
| **上线前质量治理** | 改完 Prompt 直接生效，靠人工祈祷 | 缺少基准集与回归拦截 | **Eval-as-a-Gate 硬门禁**（RAG Judge / NL2SQL / RAGAS），安全未达 100% 或退化强制 `409` 阻断 |
| **模型容灾与 FinOps** | 单模型 Key 配置，超额不可控 | 缺乏多级预算和自动降级 | **6 类统一模型管理** + 主备容灾冷却切备 + **公司/部门/个人三级预算**（预警 / 降级 / 原子硬阻断） |
| **企业办公与数据闭环** | 仅文档问答 | 需大量自建插件 | 内置 **16 套办公技能**、GB/T 9704 公文四眼审批、**只读 NL2SQL 数据中台**、三端 IM SSO 与审批卡片 |
| **生产私有化就绪度** | 偏 Demo / 单机形态 | 多组件拼装运维重 | **GHCR `amd64 + arm64` 镜像**、生产加固叠加编排、Helm 多副本迁移锁、离线/内网镜像源全参数化 |

---

## 实机界面预览

### 1. 等距 3D 数字办公室与人机同场协同
正交等距陶土风 3D 办公园区，支持 1F/2F 楼层切换、昼夜光影与实况天气、成员在线态势与 AI 数字员工工位，并提供 2D 平面图与移动端自动降级。

![风帆等距 3D 数字办公室](./docs/images/fengfan-3d-office.png)

### 2. 可视化 Agent 工作流编排器（Workflow Studio）
拖拽式 12 类节点 DAG 编排，覆盖大模型、子 Agent 协同、知识库检索、外部数据库只读问数、隔离沙箱代码、HTTP 请求、条件分支、循环与人工四眼审批门禁。

![风帆可视化工作流编排器](./docs/images/fengfan-workflow-studio.png)

### 3. AgentOps & FinOps 全链路运营治理看板
实时聚合公司与员工级 Token 消耗、缓存命中、估算费用、模型容灾自动切备次数与平均耗时，联动跨表无原文排障时间线、五类真实成果核算与知识盲区治理。

![风帆 AgentOps 与 FinOps 运营统计看板](./docs/images/fengfan-agentops.png)

---

## 核心功能全景

### 1. 等距 3D 数字办公室与人机协同
- **空间态势与多端降级**：基于 `Three.js` + `CSS2DRenderer` 渲染正交等距园区，实时同步总公司与各部门在线/忙碌状态、1F/2F 楼层切换、实况天气与昼夜氛围；低配设备或小屏自动平滑降级为 2D 平面图与移动端名册。
- **AI 数字员工与新手引导**：部门共享智能体与定时巡检任务可直接入驻部门 AI 工位，员工同屏查看脱敏运行摘要；新账号首登自动触发沉浸式交互引导与场景化对话任务。
- **不可篡改批示与本人二次确认**：上级单发/群发批示全程留痕（`下发 → 已读 → 回复 → 完结`，无修改或删除后门）；向 AI 工位下达执行指令强制要求**发起人本人在线二次确认**。

<details>
<summary><b>展开查看：8 套差异化建筑风格部门空间模板 & 8 款原创陶土萌宠形象</b></summary>

| 空间风格标识 | 场景定位 | 典型适用部门 |
| :--- | :--- | :--- |
| `executive_oak` | 总裁茶席决策厅（人字橡木地板 + 决策茶席） | 总公司管理层 / 董事会 |
| `tech_lab` | 极客双联研发舱（科技格栅地砖 + 双联研发工位） | 研发中心 / 架构组 / AI 工程 |
| `creative_terrazzo` | 天窗画架工坊（水磨石地面 + 采光画架区） | 设计中心 / 品牌创意 |
| `media_studio` | 柔光摄影新媒体舱（影棚布景 + 柔光灯具） | 市场营销 / 新媒体内容 |
| `finance_vault` | 复古银行灯法务室（沉稳木饰 + 复古台灯） | 财务部 / 法务风控 |
| `ops_command` | 弧形大屏指挥中心（环幕态势大屏 + 协同中台） | 运营部 / 客服调度 / NOC |
| `product_atelier` | 阶梯路演共创室（阶梯讨论区 + 原型共创墙） | 产品部 / 解决方案 |
| `hr_bookcafe` | 原木书吧文化室（暖色书架 + 开放卡座） | 人力资源 / 行政文化 |

> 同步内置 **8 款原创重塑陶土萌宠 `.glb` 形象**：小熊猫（`red-panda`）、垂耳兔（`lop-rabbit`）、大熊猫（`panda`）、柴犬（`shiba-inu`）、橘猫（`orange-cat`）、柯基（`corgi`）、哈士奇（`husky`）、小浣熊（`raccoon`）。

</details>

---

### 2. 三级组织架构、知识库隔离与三端 IM 集成
- **严格三级空间边界**：总公司制度库全员可读，部门专业库按成员归属物理隔离（非本部门仅见脱敏元数据，不可检索正文），个人私密库仅本人可见（支持限时只读分享）。
- **跨部门借调审批与离职交接**：员工可在线申请借调其他部门知识库，经目标部门管理者审批后授予 `1～365 天` 或永久只读权限，支持到期自动提醒与一键即时撤销熔断；人员调岗/离职支持一键冻结令牌并批量移交知识库与智能体资产。
- **三端 IM 原生打通**：支持**钉钉、飞书、企业微信**统一 OAuth2 / OIDC 单点登录、站内安全 Deep Link 回跳、组织部门岗位单向同步，以及工作流/借调审批交互卡片回调（凭证库内透明 AES-256-GCM 加密落盘）。

| 角色层级 | 公司制度库 | 本部门知识库 / 智能体 | 跨部门知识库 | 成员与审批治理 | 模型 / 系统 / 安全配置 |
| :--- | :---: | :---: | :---: | :---: | :---: |
| **系统超管（SystemAdmin）** | 读写 | 读写 | 需合规授权 | 全局组织与账号管理 | 全量配置与审计 |
| **公司总管（CompanyAdmin / Owner）** | 读写 | 读写 | 可审批与调配 | 下发公司级批示 / 离职交接 | 租户级模型池 / 预算 / 门禁 |
| **部门管理者（DeptAdmin）** | 只读 | 读写与发布 | 审批他部门借调 | 审批入部 / 借调 / 工作流审批 | 部门级预算与评测查看 |
| **部门成员（Member）** | 只读 | 读写个人 / 使用部门 | 发起借调申请 | 接收批示 / 使用 AI 工位 | 个人知识库与对话 |

---

### 3. 多模态文档解析与混合检索引擎
- **多格式深度解析**：内置独立 `docreader` 微服务（支持 PDF、DOCX/DOC、PPTX/PPT、XLSX/XLS、Markdown、HTML、EPUB、CSV、TXT、图文 OCR、扫描件与网页抓取），并可选内嵌 `anydoc` 进程内高性能解析与 LibreOffice 渲染沙箱。
- **多路混合检索与权限穿透**：融合 **BM25 全文检索（ParadeDB） + pgvector 语义向量检索 + 知识图谱关联检索 + Rerank 精排**；支持多向量库（PostgreSQL pgvector、Qdrant、Milvus、Elasticsearch、OpenSearch、Weaviate 等）与过期文档自动排除（`expiry_retrieval_policy=exclude`），且文档级 ACL 贯穿普通检索、图谱查询与 SQL 工具。

---

### 4. 可视化 Agent 工作流编排器（Workflow Studio）
- **5 种触发模式**：手动触发（`manual`）、Cron 定时调度（`scheduled`）、Webhook 回调（`webhook`）、系统事件（`event`）、被智能体作为工具调用（`agent_tool`）。
- **四重企业安全防线**：
  1. **独立出站 SSRF 阻断**：HTTP 节点自动拦截内网/环回/云元数据地址；
  2. **敏感头自动脱敏**：`Authorization`、`Cookie`、`X-Api-Key` 等敏感请求头在日志与响应中自动掩码为 `******`；
  3. **致命三角图拦截**：发布与运行前静态扫描 DAG，一旦检测到「私密数据读取 + 外部网络外发且未经人工审批」直接拦截；
  4. **四眼原则与原子汇合**：人工审批节点禁止发起人自审，并行审批波次原子汇合后自动恢复执行，并联动 IM 交互审批卡片。

<details>
<summary><b>展开查看：12 类核心工作流节点清单</b></summary>

| 节点类型 | 标识 | 核心能力 |
| :--- | :--- | :--- |
| **触发器** | `trigger` | 定义手动、Cron 定时、Webhook、事件或 Agent 工具入口与入参 Schema |
| **知识库检索** | `kb_retrieval` | 按调用方权限边界执行多路混合检索，输出带溯源引用的上下文片段 |
| **大模型推理** | `llm` | 绑定模型或容灾模型池，支持系统提示词、结构化变量模板与流式生成 |
| **条件分支** | `condition` | 基于表达式/置信度/风险阈值动态路由多条执行路径 |
| **循环迭代** | `loop` | 对批量列表数据执行受限迭代与结果归约，防止无限死循环 |
| **外部库只读问数** | `external_db` | 对接只读外部 PostgreSQL / MySQL / SQL Server，强制只读事务与高敏列拦截 |
| **隔离沙箱代码** | `code` | 在隔离沙箱内执行 Python / Bash / Node.js 数据加工与计算脚本 |
| **安全 HTTP 请求** | `http_request` | 带独立 SSRF 防护与敏感头自动脱敏的外部 API 调用 |
| **人工审批门禁** | `human_approval` | 挂起运行并推送站内/IM 审批卡片，强制四眼原则与并行波次原子汇合 |
| **子 Agent 协同** | `sub_agent` | 无人值守调用指定智能体执行复杂推理，带递归深度上限与异步流等待 |
| **变量与聚合** | `variable` | 声明、转换、合并上游多分支变量，沉淀结构化中间态 |
| **模板输出** | `output` | 渲染最终交付文本、结构化 JSON 或触发产物归档 |

</details>

---

### 5. AgentOps 上线前评测硬门禁与无原文可观测
- **Eval-as-a-Gate 发布硬门禁**：内置中文 RAG 黄金集四维 LLM-as-Judge（准确性 / 完整性 / 可溯源性 / 相关性）、NL2SQL 沙箱执行评测集，以及独立鉴权的 `eval-ragas` 深度评测侧车；`enforce` 模式下统一守卫 **Prompt 版本激活、A/B 实验转正、候选提示词审核、工作流发布** 四大入口——安全负对照未达 `100%` 或出现用例退化时强制返回 `409` 并写入审计日志。
- **Prompt 版本库与粘性 A/B 实验**：Prompt 变更采用不可变版本沉淀与一键回滚，A/B 实验支持按用户粘性分桶（灰度比例 `<= 50%`）与效果对比转正。
- **隐私安全可观测与盲区治理**：按 `request_id` 跨表串联 Agent 推理步、工作流节点、模型容灾切备与安全护栏事件（**物理不落、不返用户原始提问与回答正文**）；自动核算公文审结、工作流完结、定时自动化、人机指令、Agent 自主完结五类真实闭环产量与单任务 Token 成本，并将零命中与点踩反馈聚类为脱敏盲区一键转化 FAQ。

---

### 6. FinOps 治理、16 套内置办公技能与生态集成
- **6 类统一模型管理与容灾池**：Web 端统一接入 **Chat（对话）、Embedding（向量）、Rerank（重排）、VLM（视觉）、ASR（语音）、ImageGen（出图）** 六类模型（兼容 OpenAI、DeepSeek、通义千问、火山引擎、硅基流动、智谱、OpenRouter、LiteLLM、Ollama 等），支持按优先级/权重组建容灾池与熔断冷却自动切备，首次配置出图模型自动挂载默认出图池供画布与技能调用。
- **三级月度预算配额**：支持公司 / 部门 / 个人三级月度 Token 配额，到达阈值依次触发预警、自动切换轻量降级池或基于 Redis 原子预扣的硬阻断。
- **企业办公闭环与对外网关**：
  - **GB/T 9704 公文起草与四眼人审流**：支持公文规范排版起草、强制他人复核（禁作者自审、未审通过导出直接 `409` 拦截）。
  - **只读外部数据中台**：接入企业 ERP/业务库（PostgreSQL / MySQL / SQL Server），配中文业务语义层白名单与高敏列脱敏，自然语言直接出表与归因。
  - **OpenAI 兼容网关 & 生态接口**：签发绑定指定智能体与最小工具集的 `sk-` 密钥，提供标准 `/v1/chat/completions` 与 `/v1/models`（内置提示词注入拦截、外部 `system` 剥离与 PII 脱敏），同步提供 **MCP Server**、**CLI 工具**、**Go SDK**、`@x-agent` 跨页平台助手与 **6 语言界面**（简中 / 繁中 / 英 / 日 / 韩 / 俄）。

<details>
<summary><b>展开查看：16 套开箱即用的企业内置办公技能（Builtin Skills）</b></summary>

| 分类 | 技能标识 | 能力说明 |
| :--- | :--- | :--- |
| **公文与办公文档** | `office-gongwen` | GB/T 9704 规范公文写作（通知/通报/报告/请示/批复/函/纪要/决定/意见） |
| | `office-report` | 结论先行工作汇报与决策备忘（背景/数据/分析/建议/下一步） |
| | `office-weekly` | 基于事实数据的结构化周报 / 月报生成 |
| | `office-meeting-minutes` | 会议纪要整理，自动拆解决议与带责任人/截止时间的行动项 |
| | `office-email` | 商务邮件与内部知会起草（主题明确、语气得体） |
| | `office-ppt` | 逐页 PPT 大纲、图表建议与口播稿策划 |
| **经营与数据中台** | `erp-analysis` | 金蝶云星空 / 用友 YonBIP 产供销与财务分析、安全库存与应收逾期预警 |
| | `biz-data-briefing` | 经营 / 考勤 / ERP 异常归因简报（强制查数取证、严禁编造数字） |
| | `project-postmortem` | 项目与生产故障 5-Why 根因复盘与系统性改进项追踪 |
| **法务、财务与人力** | `legal-contract-review` | 合同 / 协议 / NDA 初审，输出红黄绿灯条款风险对照与改写建议 |
| | `doc-diff-compare` | 制度 / 合同 / SOP 双版本逐条差异比对与业务影响分析 |
| | `finance-expense-check` | 报销 / 差旅 / 采购付款对照公司制度逐项合规预审 |
| | `hr-policy-advisor` | 锚定企业知识库的 HR 制度问答与入/转/调/离清单生成 |
| **营销与自动化** | `marketing-copywriting` | 公众号 / 小红书 / 朋友圈 / 落地页多渠道文案矩阵与品牌禁忌自查 |
| | `marketing-image` | 遵循品牌规范的营销海报 / 商品图生成与自然语言二次改图 |
| | `agent-browser` | 沙箱内受控真实浏览器自动化、网页采集与表单交互 |

</details>

---

## 系统架构

```mermaid
flowchart TB
    subgraph Access["多端接入与生态集成层"]
        Web["Vue 3 工作台 + Three.js 等距 3D 数字办公室 (6 语言)"]
        IM["钉钉 / 飞书 / 企微 SSO · 目录同步 · 交互审批卡"]
        OAI["OpenAI 兼容网关 (/v1/chat/completions · /v1/models · sk- 密钥)"]
        CLI["MCP Server · CLI · Go Client SDK"]
    end

    subgraph App["企业协同与业务闭环层"]
        Org["三级组织架构 · 跨部门借调熔断 · 离职资产交接"]
        Directive["上级不可篡改批示 · AI 数字员工本人二次确认指令"]
        DocWF["GB/T 9704 公文四眼人审流 · 16 套办公技能 · Cron 巡检"]
        Assistant["@x-agent 站内统一平台助手 (操作投影 + 高危确认)"]
    end

    subgraph Engine["智能体、检索与编排引擎层"]
        RAG["多模态混合检索 (BM25 + pgvector + 知识图谱 + Rerank + ACL)"]
        ReAct["ReAct 多步推理引擎 · 隔离代码/浏览器沙箱 · Canvas 产物库"]
        DAG["Workflow Studio (12 类节点 · 5 种触发器 · SSRF/致命三角拦截)"]
        NL2SQL["只读外部数据中台 (PG / MySQL / SQL Server · 语义白名单)"]
    end

    subgraph Gov["AgentOps · FinOps · 安全治理层"]
        Gate["Eval-as-a-Gate 硬门禁 (RAG Judge / NL2SQL / RAGAS · safety=100%)"]
        PromptAB["Prompt 不可变版本库 · 粘性分桶 A/B 实验 (split <= 0.5)"]
        Ops["跨表无原文排障时间线 · 五类成果核算 · 知识盲区转 FAQ"]
        FinOps["6 类统一模型管理 · 容灾切备池 · 三级预算配额 · 输入/输出护栏"]
    end

    Access --> App
    App --> Engine
    Engine <--> Gov
```

### 技术栈总览

| 分层 | 核心技术 |
| :--- | :--- |
| **后端主服务** | Go 1.26、Gin、GORM、Uber Dig、DuckDB、SQLite FTS5 / PostgreSQL 双驱动 |
| **前端工作台** | Vue 3.5、TypeScript、Pinia、TDesign Vue Next、Three.js（等距 3D）、Vue Flow（DAG 编排） |
| **数据与检索** | PostgreSQL 17（ParadeDB `pgvector + BM25`）、Redis 7（缓存 / 分布式锁 / 原子配额）、可选 Qdrant / Milvus / ES / Neo4j |
| **文档解析与评测侧车** | Python 3.10 + gRPC（`docreader`，含 LibreOffice / OCR / ONNX）、可选 Rust `anydoc`、`services/eval-ragas` |
| **交付与运维** | Docker Multi-stage（`linux/amd64` + `linux/arm64`）、Docker Compose、Kubernetes Helm Chart、Caddy / Nginx |

### 仓库目录结构

```text
fengfan-agent/
├── cmd/                    # Go 服务端入口 (server)、桌面端 (desktop) 与离线评测 CLI (eval-runner)
├── internal/               # 核心后端业务（组织 RBAC、混合检索、Agent、工作流、评测门禁、FinOps、IM）
├── frontend/               # Vue 3 + TypeScript + TDesign + Three.js + Vue Flow 前端工程
├── migrations/             # 成对版本化数据库迁移脚本（PostgreSQL versioned/ 与 SQLite sqlite/）
├── docreader/              # 多格式文档解析独立服务（PDF / Office / EPUB / CSV / 图文 OCR）
├── services/eval-ragas/    # Python 深度评测微服务侧车（强制鉴权与零原文外发）
├── mcp-server/             # 标准 Model Context Protocol 服务端封装
├── cli/ & client/          # 命令行工具与 Go 客户端 SDK
├── deploy/ & helm/         # 生产级 Caddy / Nginx 反向代理配置与 Kubernetes Helm Chart
├── docker/                 # 多阶段容器镜像定义（app / docreader / sandbox / odl-hybrid）
├── website-docs/           # 编译期内嵌帮助文档（//go:embed）
├── scripts/                # 发布门禁 (verify-enterprise.py)、私有化镜像构建与灾备恢复脚本
└── docs/enterprise/        # 企业产品全景图、API 契约、数据模型、私有化准入清单与黄金评测集
```

---

## 快速部署

### 部署方式对比

| 部署方式 | 适用场景 | 准备耗时 | 说明 |
| :--- | :--- | :---: | :--- |
| **方式一：Docker Compose 一键部署** | 快速体验 / 团队试用 / 单机部署 | **~5 分钟** | `./scripts/deploy.sh` 自动生成密钥并从 GHCR 拉取镜像 |
| **方式二：公网生产加固** | 公网生产 / 私有化交付 | ~5–15 分钟 | 叠加 `docker-compose.prod.yml`，仅绑 `127.0.0.1` + 限额 + 日志滚动 + HTTPS 反代 |
| **方式三：Kubernetes Helm Chart** | 多副本高可用集群 | ~10 分钟 | 含 `pg_advisory_lock` 串行迁移、独立 Migration Job、`NetworkPolicy` 与 `PDB` |
| **方式四：本地源码开发** | 二次开发 / 贡献 PR | ~5 分钟 | Go 1.26（CGO）+ Node 20 + 本地 PG/Redis + `verify-enterprise.py` |

> **关于预构建镜像**：`deploy.sh` 默认从 GHCR 拉取预构建镜像
> （`ghcr.io/xfx262866551/fengfan-{ui,app,docreader}`），版本由 `.env` 里的
> `FENGFAN_VERSION` 决定（默认 `latest`，生产建议锁定为 `v1.3.4` 这样的具体 tag）。
>
> **GHCR 包当前为公开**，可直接匿名拉取，无需登录。包的可见性以 GitHub Packages 页面为准；
> 改为私有后，部署前需要登录：
>
> ```bash
> echo "$GHCR_TOKEN" | docker login ghcr.io -u <GitHub 用户名> --password-stdin
> ```
>
> `GHCR_TOKEN` 是带 `read:packages` 权限的 GitHub PAT。私有包未登录时拉取返回 **404**
> （不是 401，容易误判成镜像不存在）；脚本会自动回退到本地源码构建（20–40 分钟）。
> 若不需要远程拉取，直接用 `--build` 强制本地构建即可。


---

### 方式一：Docker Compose 一键部署（推荐）

环境要求：Docker Engine 24+、Docker Compose v2+（兼容 Linux x86_64/ARM64、macOS Intel/Apple Silicon、Windows Docker Desktop）。

```bash
git clone https://github.com/xfx262866551/fengfan-agent.git
cd fengfan-agent

# 一条命令：生成全部密钥 → 写 .env → 拉取镜像 → 启动 → 健康检查
./scripts/deploy.sh
```

首次执行约 3–5 分钟（拉取镜像 + 初始化数据库 + 跑完全部迁移）。

GHCR 包为公开，`deploy.sh` 无需登录即可拉取；仅在包被改为私有时才需要先执行 `docker login ghcr.io`。

完全离线或想改代码时用 `--build`：本地构建三个镜像，约 20–40 分钟，
需要 4 核 / 8GB 内存 / 20GB 磁盘。

登录密码在首次空库启动时由服务端 CSPRNG 生成，写入容器内 600 权限文件（**不打印到日志**）：

```bash
docker compose exec app cat /data/files/.bootstrap_admin_credentials
```

拿到后请立即登录改密，并删除该文件。

其他用法：

```bash
./scripts/deploy.sh --prepare-only          # 只生成 .env，暂不启动
./scripts/deploy.sh --admin you@corp.com    # 指定初始超管邮箱
./scripts/deploy.sh --dev                   # 开发模式（GIN_MODE=debug，开放注册）
./scripts/deploy.sh --build                 # 强制本地源码构建，不碰 GHCR
```

脚本是**幂等**的：已有 `.env` 的值一律不覆盖，可重复执行。它会自动生成 5 个密钥
（`DB_PASSWORD` / `REDIS_PASSWORD` / `JWT_SECRET` / `SYSTEM_AES_KEY` / `GRPC_AUTH_TOKEN`），
全部为 hex —— 长度确定、无特殊字符，不会在 DSN 或 shell 里被转义破坏。

升级到新版本：

```bash
git pull
./scripts/deploy.sh
```

`deploy.sh` 启动前会从镜像仓库拉取或校验三个应用镜像（`fengfan-app`、`fengfan-ui`、`fengfan-docreader`）。
`docker-compose.prod.yml` 对这三个服务设置了 `pull_policy: build`，单独执行 `docker compose pull` 会跳过它们，
镜像更新由 `deploy.sh` 完成。

> **⚠️ `SYSTEM_AES_KEY` 必须离线备份。** 数据库里所有第三方凭据（模型 API Key、
> 云存储密钥、IM Secret、用户保存的网站密码）都用它加密。丢失后无法解密，
> 备份也救不回来 —— 因为备份里存的同样是密文。脚本会在结束时提醒这一点。


> **本地源码构建 / 私有化镜像仓库说明**：
> - 想加快首次构建：`WITH_ANYDOC=0 WITH_BROWSERSKILL=0 ./scripts/deploy.sh` 可跳过 Rust 工具链（会失去进程内解析与浏览器技能）。
> - `--build` 时保持 `.env` 中的 `PIP_INDEX_URL` / `UV_INDEX_URL` / `PYPI_MIRROR` 为空：配置后 docreader 镜像构建会在 `uv sync --locked` 处失败（`docreader/uv.lock` 固定 `https://pypi.org/simple`）。
> - 私有化内网可将 `FENGFAN_IMAGE_REGISTRY=harbor.example.com/ai/` 指向自有镜像仓库，并用 `FENGFAN_VERSION=v1.3.4` 锁定版本。
> - 中国大陆网络直连 GHCR 较慢时，可在 `.env` 中设置 `FENGFAN_IMAGE_REGISTRY=ghcr.nju.edu.cn/xfx262866551/`，通过 GHCR 镜像加速站拉取；加速站属于第三方服务，可用性取决于其运营方。

---

### 方式二：公网生产加固部署

叠加 `docker-compose.prod.yml` 后，所有服务端口默认仅绑定 `127.0.0.1`（前端默认 `127.0.0.1:8081`、后端 `127.0.0.1:8080`），强制开启生产安全基线、容器内存/进程数限额与 50MB×5 日志轮转，交由宿主机 Caddy 或 Nginx 终结公网 HTTPS（示例模板见 [deploy/Caddyfile.example](./deploy/Caddyfile.example) 与 [deploy/nginx-ssl.conf.example](./deploy/nginx-ssl.conf.example)）：

```bash
# deploy.sh 默认就是生产加固模式（叠加 docker-compose.prod.yml）
./scripts/deploy.sh
```

公网访问需要在宿主机反代上终结 HTTPS，因为应用端口只监听 `127.0.0.1`。
配置示例见 `deploy/nginx-ssl.conf.example` 与 `deploy/Caddyfile.example`。

初始化完成后，用以下命令确认生产基线生效：

```bash
curl -fsS http://127.0.0.1:8081/            # 前端可访问
curl -fsS http://127.0.0.1:8080/health/ready # 期望 {"status":"ok"}
curl -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8080/swagger/index.html  # 期望 401
```

#### 可选：app ↔ docreader 之间启用 gRPC TLS / mTLS

上面这组命令下，app 与 docreader 之间的 gRPC 是**容器内网明文**，`GRPC_AUTH_TOKEN`
也随之明文传输。单机部署、或 docreader 与本服务同处可信私有网络时可以接受。

仅在 app 与 docreader 跨主机、跨信任域，或需要避免同网络内其他容器嗅探时才启用：

```bash
# 1) 生成内部 CA + 服务端/客户端证书（输出到 ./certs/grpc；*.crt / *.key 已被 .gitignore 忽略）
./scripts/gen-grpc-tls.sh --out-dir ./certs/grpc --force

# 2) 在 .env 中打开三项开关（缺一不可）
cat >> .env <<'EOF'
GRPC_TLS_ENABLED=true
GRPC_MTLS_REQUIRE_CLIENT_CERT=true
DOCREADER_REQUIRE_AUTH=true
EOF

# 3) 叠加 TLS override 启动
docker compose -f docker-compose.yml -f docker-compose.prod.yml \
  -f docker-compose.tls.override.yml up -d
```

> **为什么需要额外的 override 文件**：`GRPC_TLS_CERT` / `GRPC_TLS_KEY` 被两端共用但
> 语义相反——docreader 是服务端要 `server.crt`，app 是客户端要 `client.crt`。单靠
> `.env` 配一套会让服务端加载到仅含 clientAuth 的 client.crt，握手报
> `No match found for server name`，健康检查永远失败。`docker-compose.tls.override.yml`
> 按服务分别指定证书来解决这个问题，并额外给 docreader 的 healthcheck 提供独立的
> 客户端证书（server.crt 的 EKU 只含 serverAuth，不能当客户端证书用）。
>
> 自定义证书路径时，改该文件里的 `source: ./certs/grpc` 即可。

---

### 方式三：Kubernetes Helm 部署

```bash
helm upgrade --install fengfan ./helm \
  --namespace fengfan --create-namespace \
  -f ./helm/values.yaml
```

支持多副本 `pg_advisory_lock` 安全迁移、可选独立 `migrationJob`（开启时自动设置应用 Pod `AUTO_MIGRATE=false`）、`NetworkPolicy` 与 `PodDisruptionBudget`。详细进场流程请阅读 [私有化交付外部凭据与环境准入清单](./docs/enterprise/私有化交付外部凭据与环境准入清单.md) 与 [生产联调验收 Runbook](./docs/enterprise/阶段5-生产联调验收Runbook.md)。

---

### 方式四：本地源码开发与发布门禁验证

环境要求：Go 1.26+（开启 `CGO_ENABLED=1`）、Node.js 20+、PostgreSQL 16+（ParadeDB）、Redis 7+、Python 3.10+。

```bash
# 1. 启动本地依赖中间件
docker compose up -d postgres redis

# 2. 构建前端产物并同步至服务端静态目录 web/
cd frontend && npm ci && npm run build && cd ..

# 3. 编译并启动后端服务（自动执行版本化迁移，默认监听 http://localhost:18080）
AUTO_MIGRATE=true SERVER_PORT=18080 go run -tags "sqlite_fts5" ./cmd/server

# 4. 运行全量企业级质量与安全门禁（双模式编译 + Go 竞态测试 + 前端类型/i18n/单测 + 部署契约）
python scripts/verify-enterprise.py
```

---

## 首次登录后 5 步快速上手

1. **修改超管密码与安全策略**：登录 `http://localhost` 后在右上角个人设置修改初始密码；如需允许团队成员自助注册或邀请加入，可在「系统设置 → 注册与空间策略」调整。
2. **一站式配置模型与容灾池**：进入「系统设置 → 模型管理」，配置至少 1 个 **Chat 对话模型** 和 1 个 **Embedding 向量模型**（兼容 OpenAI / DeepSeek / 通义千问 / 火山引擎 / 硅基流动 / 本地 Ollama 等），按需补充 Rerank、VLM、ASR 与 ImageGen 出图模型并组建多厂商主备容灾池。
3. **搭建组织部门与 3D 空间**：在 3D 数字办公室或「组织管理」中创建部门，为每个部门挑选 1 套专属 3D 建筑风格模板，并邀请成员加入对应部门。
4. **构建三级知识库与 AI 数字员工**：上传公司制度 PDF/Word/PPT/Excel 建立全员知识库或部门隔离库；在「智能体」中绑定知识库与 16 套内置办公技能，勾选派驻至对应部门 3D 工位。
5. **开启工作流、评测门禁与外部集成**：进入「工作流编排」拖拽业务审批/问数流程；在「运营统计」中配置预算配额与 Eval-as-a-Gate 发布门禁；按需接入钉钉/飞书/企微 SSO 或签发 `sk-` 密钥对外提供 OpenAI 兼容接口。

---

## 关键环境变量速查

完整说明与默认值见 [.env.example](./.env.example)：

| 变量名 | 默认值 / 示例 | 说明 |
| :--- | :--- | :--- |
| `JWT_SECRET` | **必填**（`openssl rand -hex 32`） | 登录令牌签名密钥，生产模式要求 ≥16 字节且非弱口令 |
| `SYSTEM_AES_KEY` | **必填**（`openssl rand -hex 16`） | AES-256 主密钥（严格 32 字节），用于加密模型 Key 与 IM 凭证，升级不可变更 |
| `WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_EMAIL` | 如 `admin@fengfan.local` | 空库首次启动自动创建超级管理员与总公司空间 |
| `WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_PASSWORD` | 如 `ChangeMe@2026!` | 初始超管密码（留空则自动生成强密码并写入受限凭证文件） |
| `DISABLE_REGISTRATION` | `true` | 是否关闭公网自助注册（改为 `false` 可在登录页自行注册） |
| `FENGFAN_IMAGE_REGISTRY` | `ghcr.io/xfx262866551/` | 镜像前缀；设为空走本地镜像名，内网可改私有 Harbor 前缀 |
| `FENGFAN_VERSION` | `latest`（建议生产锁 `v1.3.4`） | 风帆自有镜像标签，与上游 `UPSTREAM_WEKNORA_VERSION` 独立隔离 |
| `FRONTEND_PORT` / `APP_PORT` | `80` / `8080` | Docker Compose 宿主机 Web 与 API 映射端口 |
| `DB_PASSWORD` / `REDIS_PASSWORD` | 生产请务必替换 | PostgreSQL 与 Redis 访问口令（云 RDS 同步设 `DB_SSLMODE=require`） |
| `GRPC_AUTH_TOKEN` | 生产叠加必填（`openssl rand -hex 16`） | App ↔ DocReader 共享 gRPC 鉴权令牌（≥16 字节，`docker-compose.prod.yml` 默认开启强校验） |
| `STORAGE_TYPE` | `local`（支持 `minio` / `cos` / `tos` / `s3`） | 文档与产物文件存储后端 |
| `WEKNORA_SANDBOX_DOCKER_ENABLED` | `false` | 是否启用 Docker 代码执行沙箱（默认关闭保安全） |

---

## 常见问题（FAQ）

<details>
<summary><b>1. 国内环境拉取 GHCR / Docker Hub 镜像较慢怎么办？</b></summary>

有两种方式：
- 为 Docker Daemon 配置可用的镜像加速/代理后直接 `docker compose up -d`；
- 或切换为本地源码构建：在 `.env` 中取消注释 `APK_MIRROR_ARG=mirrors.tencent.com`、设置 `FENGFAN_IMAGE_REGISTRY=` 与 `NPM_REGISTRY=https://registry.npmmirror.com`，执行 `WITH_ANYDOC=0 WITH_BROWSERSKILL=0 docker compose up -d --build`（跳过 Rust 工具链可大幅缩短本地首次构建耗时）。

</details>

<details>
<summary><b>2. 启动提示 80 或 8080 端口被占用怎么办？</b></summary>

编辑 `.env` 中的 `FRONTEND_PORT`（如改为 `18081`）和 `APP_PORT`（如改为 `18080`），重新执行 `docker compose up -d`，随后访问 `http://localhost:18081` 即可。

</details>

<details>
<summary><b>3. 容器启动立刻退出并报 <code>JWT_SECRET is required</code> 或 <code>SYSTEM_AES_KEY</code> 长度错误？</b></summary>

这是生产安全基线的 fail-closed 强校验，防止误用弱口令或空密钥上线。请按上方「方式一」执行 `openssl rand -hex 32` 和 `openssl rand -hex 16`（确保 `SYSTEM_AES_KEY` 严格等于 32 个 ASCII 字符）写入 `.env` 后重启 `docker compose up -d`。

</details>

<details>
<summary><b>4. 能否接入本地 Ollama、DeepSeek、通义千问、火山引擎或 OpenAI 兼容网关？</b></summary>

可以。登录 Web 后台进入「系统设置 → 模型管理」，所有 6 类模型均支持标准 OpenAI 兼容 API（自定义 Base URL + API Key + Model ID）以及本地 Ollama，并支持一键联通性检测与多厂商主备容灾池配置。

</details>

<details>
<summary><b>5. 想让团队成员直接在网页注册，不想只靠超管创建账号怎么办？</b></summary>

在 `.env` 中将 `DISABLE_REGISTRATION=false` 后重启 `app` 容器，或由系统超管在「系统设置 → 注册与空间策略」在线切换为自助注册 / 邀请注册模式。

</details>

<details>
<summary><b>6. 如何做生产数据库与文件备份恢复？</b></summary>

仓库已内置 [scripts/prod-backup.sh](./scripts/prod-backup.sh) 与带演练保护的 [scripts/prod-restore.sh](./scripts/prod-restore.sh)，详细备份演练与回滚步骤见 [生产联调验收 Runbook](./docs/enterprise/阶段5-生产联调验收Runbook.md)。

</details>

---

## 文档中心导航

| 文档 | 内容说明 |
| :--- | :--- |
| [docs/enterprise/README.md](./docs/enterprise/README.md) | 企业架构与交付文档总索引 |
| [docs/enterprise/产品全景图.md](./docs/enterprise/产品全景图.md) | 完整产品能力地图、角色视角与业务闭环总览 |
| [docs/enterprise/api-contract.md](./docs/enterprise/api-contract.md) | 企业级核心 REST / SSE / OpenAI 兼容接口契约 |
| [docs/enterprise/data-model.md](./docs/enterprise/data-model.md) | 多租户组织、知识库、工作流、评测与审计核心数据模型 |
| [docs/enterprise/migration-guidelines.md](./docs/enterprise/migration-guidelines.md) | PostgreSQL 与 SQLite 成对版本化迁移开发规范 |
| [docs/enterprise/技能编写与交付验证规范.md](./docs/enterprise/技能编写与交付验证规范.md) | 自定义企业 `SKILL.md` 技能编写与门禁校验指南 |
| [docs/enterprise/私有化交付外部凭据与环境准入清单.md](./docs/enterprise/私有化交付外部凭据与环境准入清单.md) | 客户私有化进场外部凭据、网络与冷启动自举清单 |
| [docs/enterprise/阶段5-生产联调验收Runbook.md](./docs/enterprise/阶段5-生产联调验收Runbook.md) | 生产部署联调、备份恢复演练与验收 Runbook |
| [docs/enterprise/沙箱镜像发布流程-LibreOffice渲染门.md](./docs/enterprise/沙箱镜像发布流程-LibreOffice渲染门.md) | 离线/受限环境沙箱镜像构建与发布流程 |
| [docs/enterprise/eval/](./docs/enterprise/eval/) | 中文 RAG 黄金集、NL2SQL 评测集与 DocReader 压测报告 |

---

## 参与贡献与安全披露

- 欢迎提交 Issue 与 Pull Request，本地开发环境与质量门禁要求请查阅 [CONTRIBUTING.md](./CONTRIBUTING.md)。
- 发现安全漏洞请勿在公开 Issue 披露细节，请按 [SECURITY.md](./SECURITY.md) 指引通过私密渠道反馈。
- 版本演进记录请查阅 [CHANGELOG.md](./CHANGELOG.md) 与 [GitHub Releases](https://github.com/xfx262866551/fengfan-agent/releases)。

---

## 致谢与开源许可

本项目采用 [MIT License](./LICENSE) 开源许可（第三方开源组件许可清单见 [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md)）。底层基础文档解析与混合检索引擎派生自开源项目 [Tencent/WeKnora](https://github.com/Tencent/WeKnora)，在此基础上独立设计与构建了企业三级组织架构、等距 3D 数字办公园区、AI 数字员工协同指令、12 节点可视化工作流编排与安全防线、AgentOps 发布硬门禁及 FinOps 全链路运营治理体系。
