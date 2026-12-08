<div align="center">

# 风帆企业智能助手平台 (Fengfan Enterprise Agent Platform)

**面向组织协同、多级知识治理、可视化工作流与 AgentOps 全链路管控的企业级多智能体平台**

[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?style=flat-square&logo=go&logoColor=white)](./go.mod)
[![Vue](https://img.shields.io/badge/Vue-3.5_%2B_TypeScript-4FC08D?style=flat-square&logo=vuedotjs&logoColor=white)](./frontend/package.json)
[![Three.js](https://img.shields.io/badge/3D_Office-Three.js_Isometric-1f2937?style=flat-square&logo=threedotjs&logoColor=white)](./frontend/src/components/office3d)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-pgvector_%2B_BM25-336791?style=flat-square&logo=postgresql&logoColor=white)](./docker-compose.yml)
[![Release](https://img.shields.io/github/v/release/xfx262866551/fengfan-agent?style=flat-square&color=1f6feb)](https://github.com/xfx262866551/fengfan-agent/releases)
[![License](https://img.shields.io/badge/License-MIT-b8863b?style=flat-square)](./LICENSE)

**简体中文** · [English](./README_EN.md) · [企业架构与运维文档](./docs/enterprise/README.md) · [参与贡献](./CONTRIBUTING.md) · [安全策略](./SECURITY.md)

<br />

![风帆等距 3D 数字办公室与 AI 数字员工协同](./docs/images/fengfan-3d-office.png)

</div>

---

## 项目简介

**风帆（Fengfan）** 是一套支持私有化部署的企业级智能体协同与知识运营平台。平台将 **三级组织架构下的多模态混合检索（RAG）**、**等距 3D 数字办公园区与 AI 数字员工协同**、**12 节点可视化 DAG 工作流编排**、**Prompt 版本与 A/B 实验** 以及 **上线前评测硬门禁（Eval-as-a-Gate）与 FinOps/AgentOps 治理** 融合在同一套权限与审计体系内，让企业 AI 不仅能“查得准”，还能在安全可控的前提下真正跑通业务闭环。

---

## 核心特性

### 1. 等距 3D 数字办公室与人机同场协同
- **多模态空间态势与定制模板**：默认首页提供正交等距陶土风 3D 数字办公园区（内置 **8 套差异化建筑风格部门空间模板**、**9 款原创重塑治愈系萌宠形象**、昼夜光影与实况天气氛围，支持 3D 沙盘、2D 楼层平面图、移动端名册自动降级），实时映射总公司与各部门成员在线/忙碌态势。
- **AI 数字员工入驻工位与新手交互引导**：部门共享智能体与定时自动化任务可直接入驻部门 AI 工位，同屏查看脱敏运行摘要；新账号首次登录提供沉浸式交互引导与场景化对话任务。
- **不可篡改批示与本人确认闭环**：支持上级批示单发/群发（下发 → 已读 → 回复 → 完结全链路留痕，无修改/删除后门）；员工向 AI 工位下发指令强制要求**发起人本人在线二次确认**后方可执行。

### 2. 企业级多租户组织架构与知识库隔离
- **总公司 — 部门 — 个人三级空间**：公司全员制度库全员可读，部门专业库物理隔离，个人私密库仅本人可见。
- **跨部门借调与即时熔断**：支持跨部门知识库借调申请与部门管理者审批（支持 1～365 天或永久只读授权、到期自动结算通知、一键即时撤销熔断），人员离职/调岗支持一键冻结令牌并完成知识库与智能体资产交接。
- **三端 IM 单点登录与目录同步**：原生支持钉钉、飞书、企业微信统一 OAuth2/OIDC SSO 登录、站内安全 Deep Link 回跳及组织部门岗位单向同步。

### 3. 可视化 Agent 工作流编排器（Workflow Studio）
- **12 类核心节点 DAG 引擎**：支持触发器（手动 / Cron 定时 / Webhook）、知识库检索、LLM 生成、条件分支、Loop 循环、外部数据库只读查询、隔离沙箱代码执行（Python / Bash / Node.js）、HTTP 请求、人工审批（禁发起人自审，支持并行审批波次原子汇合）、子 Agent 调用、变量聚合与模板输出。
- **纵深安全防线**：工作流出站 HTTP 独立强制执行内网/侧车 SSRF 阻断，敏感请求头响应自动掩码为 `******`，并在发布与运行入口自动拦截“私密数据读取 + 外部网络外发且无人工审批”的致命三角图结构。

### 4. AgentOps 上线前评测硬门禁与全链路可观测
- **Eval-as-a-Gate 硬门禁**：内置中文 RAG 黄金集四维 LLM-as-Judge（准确性 / 完整性 / 可溯源性 / 相关性）、NL2SQL 沙箱执行评测与 `eval-ragas` 深度评测侧车；`enforce` 模式下统一守卫 **Prompt 版本激活、A/B 测试转正、候选提示词审核与工作流发布**，安全负对照未达 `100%` 或出现用例退化时强制返回 `409` 拦截并写入审计日志。
- **隐私安全的跨表排障时间线**：按 `request_id` 一键串联 Agent 推理步、工作流节点、模型容灾切备与安全护栏事件，自动高亮最大耗时瓶颈（**物理不落、不返用户原始提问与回答正文**）。
- **真实业务成果与盲区治理**：自动核算公文审结、工作流完结、自动化跑批、人机指令结案、Agent 自主完结五类真实闭环产量与单任务平均 Token 成本；自动采集检索零命中与点踩反馈形成脱敏盲区聚类并一键转化 FAQ。

### 5. FinOps 模型治理、办公闭环与对外网关
- **六类统一模型管理、容灾模型池与三级预算配额**：在 Web 端一站式管理**对话（Chat）、向量（Embedding）、重排（Rerank）、视觉（VLM）、语音（ASR）与出图（ImageGen）**六类模型及多厂商主备优先级/权重容灾池（故障自动熔断冷却切备，首次配置出图模型自动挂载默认出图池供技能与画布解耦调用）；支持公司 / 部门 / 个人三级月度预算配额，达阈值自动预警、切换轻量降级池或硬阻断（Redis 原子预扣防并发超支）。
- **公文人审流、定时自动化与只读数据中台**：内置 GB/T 9704 公文起草与四眼审批（禁作者自审、未审 `409` 禁导出）；支持 Cron 定时巡检；外部数据源（PostgreSQL / MySQL / SQL Server）强制只读事务校验、中文业务语义层白名单与高敏列拦截。
- **OpenAI 兼容网关与 `@x-agent` 统一助手**：支持签发绑定指定智能体与最小能力集的 `sk-` 密钥，通过 `/v1/chat/completions` 对外提供服务（内置提示词注入阻断、外部 `system` 剥离与敏感输出脱敏）；站内风帆助手支持跨页面自然语言运维与六语言界面（简中 / 繁中 / 英 / 日 / 韩 / 俄）。

---

## 系统架构

```mermaid
flowchart TB
    subgraph Access["多端接入与对外集成层"]
        Web["Vue 3 工作台 + Three.js 3D 数字办公室"]
        IM["钉钉 / 飞书 / 企微 SSO 与交互审批卡"]
        OAI["OpenAI 兼容网关 (/v1/chat/completions · sk- 密钥)"]
        CLI["CLI / Go SDK / MCP Server"]
    end

    subgraph App["企业协同与业务应用层"]
        Org["三级组织架构 · 跨部门借调 · 离职交接"]
        Directive["上级不可篡改批示 · AI 数字员工本人确认指令"]
        DocWF["公文起草与四眼人审流 · 定时自动化巡检"]
        Assistant["@x-agent 统一平台助手 (操作目录投影 + 二次确认)"]
    end

    subgraph Engine["智能体、检索与编排引擎层"]
        RAG["多模态混合检索 (BM25 + pgvector + Rerank + 知识图谱)"]
        ReAct["ReAct 多步推理引擎 · 16 套内置办公技能 · 隔离沙箱"]
        DAG["S1 可视化工作流引擎 (12 类节点 · 图快照 · SSRF/致命三角拦截)"]
        NL2SQL["外部只读数据中台 · 语义层白名单 · NL2SQL 引擎"]
    end

    subgraph Gov["AgentOps · FinOps · 安全治理层"]
        Gate["上线前评测硬门禁 (RAG Judge / NL2SQL / RAGAS · safety=100%)"]
        PromptAB["Prompt 不可变版本库 · 粘性分桶 A/B 实验 (split <= 0.5)"]
        Ops["跨表无原文排障时间线 · 五类成果核算 · 知识盲区看板"]
        FinOps["高可用容灾模型池 · 三级月度预算配额 · 输入/输出安全护栏"]
    end

    Access --> App
    App --> Engine
    Engine <--> Gov
```

---

## 仓库目录结构

```text
fengfan-agent/
├── cmd/                    # Go 服务端主入口 (server)、桌面端 (desktop) 与离线评测命令行 (eval-runner)
├── internal/               # 核心后端业务逻辑（多租户 RBAC、检索流水线、Agent 引擎、工作流、评测门禁、运营统计）
├── frontend/               # Vue 3 + TypeScript + TDesign + Three.js + Vue Flow 前端工程
├── migrations/             # 成对版本化数据库迁移脚本（PostgreSQL versioned/ 与 SQLite sqlite/）
├── docreader/              # 多格式文档解析独立服务（PDF / Office / EPUB / CSV / 图文 OCR）
├── services/eval-ragas/    # Python 深度评测微服务侧车（强制鉴权与零原文外发）
├── mcp-server/             # 标准 Model Context Protocol 服务端封装
├── cli/ & client/          # 命令行工具与 Go 语言客户端 SDK
├── deploy/ & helm/         # 生产级反向代理配置与 Kubernetes Helm Chart
├── docker/                 # 多阶段生产容器镜像构建定义
├── website-docs/           # 服务端编译期内嵌帮助文档页（embed.go）
├── scripts/                # 企业级发布门禁 (verify-enterprise.py)、私有化镜像构建与 DSPy 提示词优化工具
└── docs/enterprise/        # 企业架构说明、API/数据模型、生产部署 Runbook 与黄金评测集
```

---

## 快速开始

### 方式一：Docker Compose 一键启动（推荐 · 自动拉取 GHCR 预构建镜像）

环境要求：Docker Engine 24+、Docker Compose v2+。

```bash
git clone https://github.com/xfx262866551/fengfan-agent.git
cd fengfan-agent
cp .env.example .env

# ⚠️ 必填 1：生产模式（GIN_MODE=release）启动期会强制校验两项安全密钥，留空将拒绝启动
# 一键生成并写入随机强密钥（JWT_SECRET ≥16 字节，SYSTEM_AES_KEY 严格 32 字节）：
JWT=$(openssl rand -hex 32)
AES=$(openssl rand -hex 16)
sed -i.bak "s/^JWT_SECRET=.*/JWT_SECRET=${JWT}/; s/^SYSTEM_AES_KEY=.*/SYSTEM_AES_KEY=${AES}/" .env && rm -f .env.bak

# ⚠️ 必填 2：默认关闭公开注册（DISABLE_REGISTRATION=true），首次空库请配置初始超管账号
# （如希望在页面自行注册，也可将 .env 中的 DISABLE_REGISTRATION 改为 false）
cat >> .env <<'EOF'
WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_EMAIL=admin@fengfan.local
WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_PASSWORD=ChangeMe@2026!
EOF

# 默认直接从 GHCR 拉取公开多架构镜像（ghcr.io/xfx262866551/fengfan-{ui,app,docreader}:latest）
docker compose up -d
```

服务启动后访问：
- **Web 工作台与 3D 数字办公室**：`http://localhost`（使用上方配置的初始超管邮箱与密码登录，建议首次登录后立即修改密码；默认 `FRONTEND_PORT=80`）
- **后端 API 健康检查**：`http://localhost:8080/health` 与 `http://localhost:8080/health/ready`（默认 `APP_PORT=8080`）

> **本地源码构建 / 私有化内网说明**：
> - 如需直接从本地源码构建镜像，可在 `.env` 中设置 `FENGFAN_IMAGE_REGISTRY=` 后运行 `docker compose up -d --build`；首次本地构建如希望跳过 Rust 工具链加快速度，可附加 `WITH_ANYDOC=0 WITH_BROWSERSKILL=0`。
> - 私有化生产公网部署请叠加生产加固编排（默认仅绑定 `127.0.0.1`，交由宿主机 Caddy / Nginx 终结 HTTPS）：`docker compose -f docker-compose.yml -f docker-compose.prod.yml up -d --build`。

使用初始超管账号登录后，可在「系统设置 → 模型管理」一站式配置企业对话、Embedding、Rerank、视觉、语音与出图（ImageGen）模型，并创建部门与容灾模型池。客户试点或私有化生产进场所需的外部凭据准备与两段式冷启动建管流程详见 [私有化交付外部凭据与环境准入清单](docs/enterprise/私有化交付外部凭据与环境准入清单.md) 与 [生产联调验收 Runbook](docs/enterprise/阶段5-生产联调验收Runbook.md)。

### 方式二：本地源码开发与发布门禁验证

环境要求：Go 1.26+（CGO 开启以支持 `sqlite_fts5`）、Node.js 20+、PostgreSQL 16+（带 pgvector / ParadeDB）、Redis 7+、Python 3.10+。

```bash
# 1. 构建前端产物并同步至服务端静态目录 web/
cd frontend
npm ci
npm run build
cd ..

# 2. 编译并启动后端服务（自动执行版本化迁移，默认监听 http://localhost:18080）
AUTO_MIGRATE=true SERVER_PORT=18080 go run -tags "sqlite_fts5" ./cmd/server

# 3. 运行全量企业级质量与安全门禁（双模式编译 + Go 竞态测试 + 前端类型/i18n/单测 + 部署契约）
python scripts/verify-enterprise.py
```

---

## 参与贡献与安全披露

- 欢迎提交 Issue 与 Pull Request，开发流程与代码门禁规范详见 [CONTRIBUTING.md](./CONTRIBUTING.md)。
- 发现安全漏洞请勿在公开 Issue 披露，请按 [SECURITY.md](./SECURITY.md) 指引私密报告。

---

## 致谢与开源许可

本项目采用 [MIT License](./LICENSE) 开源许可。底层基础文档解析与混合检索引擎派生自开源项目 [Tencent/WeKnora](https://github.com/Tencent/WeKnora)，在此基础上独立设计与构建了企业三级组织架构、等距 3D 数字办公园区、AI 数字员工协同指令、S1–S4 智能体工程化套件及阶段 10 AgentOps 发布硬门禁与全链路运营治理体系。
