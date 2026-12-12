# 风帆企业智能体平台 · 全量真机冒烟测试任务书

> 对象：风帆企业智能体平台（Go 后端 + Vue 前端 + Python docreader）
> 性质：真机冒烟测试，覆盖全部可测面，逐项执行、逐项留证，不允许抽样
> 版本：v1.3.4

---

## 一、被测对象与代码版本

| 项 | 值 |
|---|---|
| 线上运行 | `main` 分支 v1.3.4，提交 `d91485181`，标签 `v1.3.4` |
| 镜像 | GHCR 加速站 `ghcr.nju.edu.cn/xfx262866551/`，revision `d914851` |
| 源码对照 | `E:\My_Agent\weknora-agent\weknora-dev`，分支 `audit/prod-readiness`，提交 `7c68ae4ad` |
| 两者关系 | 审计分支比 `main` 多 1 个只改文档的提交（`docs/production-readiness-crosscheck.md`），代码完全相同 |
| 部署目录 | `E:\My_Agent\.audit-scratch\server-sim\final` |
| 数据库 | schema_migrations 版本 197，dirty=f，public 下 139 张表 |

**禁止使用的对照基准**：`E:\My_Agent\weknora-agent\weknora` 工作树里的 `main` 停在
`fe6762fd4`，落后 origin/main 84 个提交，不含 v1.3.2~v1.3.4 的内容。

被测代码既可以称「v1.3.4」，也可以称「审计分支的代码」，两者一致。

### 项目规模（可作为覆盖率的分母来源）

| 组成 | 规模 |
|---|---|
| Go 源文件 | 1846 个（不含测试） |
| Go 包 | 约 120 个（含 models/providers 31 个厂商适配） |
| 后端 handler | 128 个 |
| 应用服务 | 327 个 |
| 内置 agent 工具 | 106 个 |
| 版本化迁移 | 195 个 up + 195 个 down；SQLite 迁移 204 个 |
| 前端视图 | 323 个 `.vue`（其中非组件页 114 个） |
| 前端 TS | 817 个 |
| 前端 store | 32 个 |
| 多语言 | 6 种（zh-CN / zh-TW / en-US / ja-JP / ko-KR / ru-RU） |
| 内置技能包 | 19 个 SKILL.md |
| docreader 解析器 | 18 个（PDF/DOCX/XLSX/PPTX/EPUB/HTML/MHTML/XMind/CSV/Markdown/图片等） |
| IM 适配器 | 10 个（钉钉/飞书/企微/微信/QQ/Slack/Mattermost/Telegram/云之家/审批卡片） |
| 模型厂商适配 | 31 个（OpenAI/Anthropic/Gemini/DeepSeek/通义/混元/智谱/Moonshot/硅基流动等） |

---

## 二、运行环境

### 已启动容器

| 容器 | 说明 |
|---|---|
| `fengfan-app` | Go 后端，宿主 18080 → 容器 8080 |
| `fengfan-frontend` | nginx + Vue，宿主 8081 |
| `fengfan-docreader` | Python 文档解析，gRPC 50051 |
| `fengfan-postgres` | ParadeDB PG17（pg_search + pgvector） |
| `fengfan-redis` | 缓存与队列 |
| `fengfan-docreader-init` | 一次性初始化，Exited 0 |

前端 http://127.0.0.1:8081 ｜ 后端 http://127.0.0.1:18080 ｜ 端口绑定 127.0.0.1

### 未启动的可选服务（compose profiles）

`sandbox`、`odl-hybrid`、`searxng`、`minio`、`neo4j`、`qdrant`、`milvus`、`weaviate`、
`doris-fe`、`doris-be`、`dex`、`langfuse`、`mcp`、`mcp-erp-server`、`mcp-oa-server`、`eval-ragas`

依赖这些服务的条目一律标记 `UNCOVERED`，并写明需要启动哪个 profile。

### 凭据与初始数据

- 系统管理员：`admin@fengfan.local`
- 密码：`docker exec fengfan-app sh -c 'cat /data/files/.bootstrap_admin_credentials'`
- 当前仅 1 个租户（id `10000`，名「公司」）+ 1 个系统管理员账号
- 公开注册已关闭（`DISABLE_REGISTRATION=true`），`POST /api/v1/auth/register` 返回 403
- 出站白名单：`host.docker.internal`
- 个人控制台相关表全部为空：`my_todos`、`notifications`、`memory_items`、
  `user_resource_favorites`、`personal_skills`、`credential_vault_items`、`user_memory_entries`
- 普通成员、部门、多个租户需要自己创建才能测权限矩阵

### 大模型实际配置（注意优先级）

| 用途 | 模型 | 位置 |
|---|---|---|
| 默认对话池首选 | `Xing4.1-Preview` | 企业默认对话高可用容灾池，priority=1 |
| 默认对话池第二顺位 | `glm-5.3-flash` | 同上，priority=2；base_url `http://host.docker.internal:8080/v1` |
| 非默认备用池 | `glm-5.3-flash` | 预算超限轻量备用池，priority=10 |
| 默认出图 | `agnes-image-2.1-flash` | 默认出图模型池，`https://api.agnes-ai.cn/v1` |
| 默认向量 | `BAAI/bge-m3` | 硅基流动，1024 维 |
| 默认重排 | `BAAI/bge-reranker-v2-m3` | 硅基流动 |

`glm-5.3-flash` 依赖宿主机 `aiwork-server`（端口 8080），测试前确认该端口在监听。

---

## 三、覆盖口径与判定规则

### 清单来源（必须机械枚举）

| 面 | 权威来源 | 规模 |
|---|---|---|
| 后端接口 | `docs/swagger.json` | 506 paths / 640 operations |
| 前端页面 | `frontend/src/router/index.ts` + `frontend/src/views` | 41 路由 / 323 视图 |
| 系统设置 | `internal/application/service/system_setting.go` 注册表 | 35 键 / 7 类 |
| 内置工具 | `internal/agent/tools/*.go` | 106 个 |
| 个人控制台 | `frontend/src/config/officeConsoleCatalog.ts` | 15 卡片 + 4 面板 |
| 可选服务 | `docker-compose.yml` profiles | 16 个 |
| 安全样本 | `scripts/attack-suite/samples.json` | 12 条（注入 3 / 文档 3 / 命令 4 / 外延 2） |
| 评测题集 | `docs/enterprise/eval/golden_rag_cn_30.json` | 34 个用例 |
| NL2SQL 题集 | `docs/enterprise/eval/golden_nl2sql_cn_24.yaml` | 24 题 |

汇总脚本：`python E:\My_Agent\.audit-scratch\summarise-swagger.py docs/swagger.json`

运行实例的 `/swagger/*` 需鉴权返回 401，不要以运行实例为准。

### 判定规则

- 每条落到 `PASS` / `FAIL` / `UNCOVERED`，不允许留空
- `FAIL` 必须附：接口状态码与响应体（打码）、浏览器报错、后端日志片段、复现步骤
- `UNCOVERED` 必须写明依赖了什么
- **统计必须给分母**，例如「后端 640 个操作：PASS 512 / FAIL 3 / UNCOVERED 125」
- 只报通过数量视为无效交付

### 执行确认（避免「跑了但没证据」）

- 后端：每条记录方法、路径、状态码、耗时、关键响应字段
- 前端：每个页面记录 URL、HTTP 状态、控制台错误数、失败请求数、截图文件名
- 数据：每个写操作后用 `docker exec fengfan-postgres psql` 核对落库

---

## 四、后端接口（640 个操作）

### 分组与操作数（脚本统计，完整清单以脚本输出为准）

**知识与检索**
`knowledgebase/{kb_id}/wiki` 21、`knowledge-bases/{id}/faq` 13、`knowledge-bases/{id}/knowledge` 8、
`knowledge-bases/{id}/tags` 4、`knowledge-bases/{id}/shares` 4、`knowledge-bases/{id}/portal` 6、
`knowledge-bases/{id}/hybrid-search` 2、`knowledge-bases/{id}/expiry-policy` 2、
`knowledge-bases/{id}/images` 2、`chunks/{knowledge_id}/{id}` 4、`chunks/by-id/{id}` 2、
`knowledge/{id}` 3

**会话与对话**
`sessions/{session_id}/messages` 5、`sessions/{id}` 3、chat 流式、历史清理、消息产物下载、
消息建议

**智能体与技能**
`sandbox-configs/{id}/skills` 11、`skills/catalog/{id}` 5、`agents/{id}` 4、
`agents/{id}/prompt-versions` 3、`agents/{id}/shares` 3、`agents/{id}/ab-test` 2、
`personal-skills/{id}` 4、`sandbox-configs/{id}` 3

**企业能力与组织**
`tenants/{id}/directives` 10、`tenants/{id}/document-workflows` 10、`tenants/{id}/office` 10、
`tenants/{id}/operations` 6、`tenants/{id}/budget-quotas` 6、`tenants/departments/{id}` 6、
`tenants/{id}/external-data-sources` 7、`tenants/{id}/members` 5、`tenants/{id}/feedback` 4、
`tenants/{id}/kb-access-requests` 4、`tenants/{id}/marketing` 3、`tenants/{id}/memories` 3、
`tenants/{id}/external-identities` 3、`tenants/{id}/invitations` 3、`organizations/{id}` 3、
`organizations/{id}/members` 3、`company/members/{user_id}` 2

**系统管理**
`system/admin/runtime` 7、`system/admin/users` 6、`system/admin/settings` 3、
`system/admin/api-keys` 3、`system/admin/model-catalog` 3、`admin/memory/subjects` 6

**基础设施**
`models/{id}` 4、`web-search-providers/{id}` 4、`mcp-services/{id}/oauth` 4、
`vector-stores/{id}` 3、`storage-backends/{id}` 3、`mcp-services/{id}` 3、
`mcp-endpoints/{endpoint_id}` 3、`datasource/{id}` 3、`initialization/ollama/*` 5、
`external-data-sources/{id}` 2、`evaluation` 2

**记忆、自动化与编排**
`memory/items/{id}` 4、`automations/{id}` 3、`automations/{id}/grants` 2、`workflows/{id}` 3、
`entity-aliases/{id}` 3、`memory/items` 3、`automations` 2、`entity-aliases` 2

**安全与凭据**
`me/credential-vault` 2、`me/credential-vault/{id}` 2、`me/env-vars/sandbox` 2、
`me/env-vars` / `me/env-vars/skill`、`auth/external-identities/mine` 2、
`im-channels/{id}` 2、`im/callback/{channel_id}` 2、`agent/mcp-oauth-resolutions/{pending_id}` 2

**集合级操作**
`agents`、`artifacts`、`knowledge-bases`、`models`、`datasource`、`mcp-endpoints`、`automations`、
`personal-skills`、`sessions`、`user/favorites`、`notifications`、`me/todos`、`me/invitations`

### 通用检查项（每个接口都要过）

1. 鉴权：无令牌 401、失效令牌 401、越权角色 403
2. 租户隔离：租户 A 令牌访问租户 B 资源 → 404 或 403
3. 输入校验：非法类型、超长字段、越界分页、注入式字符串
4. 分页与排序：默认参数、边界页、page_size 上限
5. 幂等与冲突：重复创建、删除不存在资源、重复提交
6. 错误形态：统一错误体，不泄漏内部栈信息
7. 流式接口（SSE）：能建立、能收分片、能正常结束、中断后不留悬挂任务
8. 并发：同一资源并发写写冲突、并发读一致性

---

## 五、前端页面（41 路由 / 323 视图）

### 认证与门户
`/login`、`/register`、`/join`、`/onboarding/workspace`、`/portal/:slug`、
`/portal/:slug/pages/:pageSlug`

### 平台主界面
`/platform`、`/platform/office`、个人控制台

### 知识库（31 个业务视图）
`/platform/knowledge-bases`、`knowledge-bases/:kbId`、`knowledge-search`、
`knowledge-bases/:kbId/creatChat`

子面板：知识库列表 / 编辑器 / 部门目录、FAQ、Wiki 浏览与修订、图库与图片证据、
分块设置与分块调试、解析器设置、模型配置、存储设置、向量库设置、分享设置、
门户设置与门户视图、过期策略、实体别名、活动记录、云连接器、数据源设置与同步日志、图谱设置

### 知识库的两个正交维度（不可混淆）

**层级 `KBHierarchy`**：`enterprise`（公司库）/ `department`（部门库）/ `personal`（个人库）
—— 决定谁能建、谁能看。

**类型 `KnowledgeBaseType`**：`document`（文档库）/ `faq`（问答库）/ `wiki`（知识 wiki）
—— 决定内容如何解析与检索。

一个库同时有层级和类型，例如「部门级 FAQ 库」= `department` + `faq`。

**层级权限矩阵**

| 层级 | 谁能建 | 可见范围 | 关键测试 |
|---|---|---|---|
| 公司库 `enterprise` | 仅公司管理者 | 全公司可见 | 部门管理者不可建；公司管理者可督导读部门库 |
| 部门库 `department` | 仅该部门管理者 | 本部门可见 | 跨部门不可见；可借调 |
| 个人库 `personal` | 每个员工 | 仅本人 | 可主动分享给同事 |
| 借调/分享 | 授权产生 | 临时授权，到期失效 | 审批通过后可见，到期回收 |

**类型行为差异**

| 类型 | 解析方式 | 检索方式 | 关键测试 |
|---|---|---|---|
| 文档库 `document` | 上传文件 → 解析 → 分块 | 向量 + 关键词 + 混合 + 重排 | 各类文件解析质量、分块策略、引用定位 |
| 问答库 `faq` | 问答对录入或导入 | 问答匹配，权重独立 | 批量导入、与文档同步、匹配准确度 |
| Wiki 库 `wiki` | 页面树 + 链接结构 | Wiki 路由解析、链接改写 | 写页、重命名、链接改写、修订历史 |

**三种层级 × 三种类型 = 9 种组合**，每种都要验证建库、上传/录入、检索、删除的完整闭环。

### 对话
`creatChat`、`chat/:chatid`、`knowledge-bases/:kbId/creatChat`
（工具结果渲染、附件、引用、右侧画布、产物抽屉、消息建议）

### 右侧画布（阶段 2a）

| 产物类型 | 验证要点 |
|---|---|
| 文档 | 渲染、编辑、下载 |
| 表格 | 透视表、CSV 导出 |
| 图片 | 预览、下载、多版本 |
| 数据视图 | 透视、导出 |

**画布人审门禁**：公文/审批文稿在 `approved`/`published` 之前下载按钮禁用；
已批准时走后端导出并记审计；`<kb>` 引用占位标签在推入画布前剥离。

### 智能体
`agents`、`agents/tools`、`artifacts`、`toolbox/:section`

### 编排
`workflows/:workflowId`、`automations/:automationId`

### 运维与治理
`operations`、`knowledge-quality`、`audit`、`health`、`my-collaboration`

### 数据与集成
`external-data-sources`、`document-workflows`、`marketing`、`integrations`

### 设置（32 个设置视图）
`/platform/settings` 各分区（至少 `system-global`、`runtime-queues`）、
`system/settings`、`system/admins`、`system/queues`、`/platform/organizations`

设置视图清单：通用 / 默认值 / 租户信息 / 成员 / 部门 / 用户资料 / 助手 / 浏览器连接 /
浏览器搜索偏好 / 聊天历史 / 凭据保险箱 / 环境变量 / 评测面板 / MCP / 记忆 / 记忆工作区 /
模型池 / 模型 / Ollama / 解析引擎 / 个人技能 / 提示词模板 / 检索 / 沙箱 / 场景卡 /
技能 / 存储后端 / 系统信息 / 向量库 / WeKnora 云 / 联网搜索 / 宿主审批默认

### 共享空间与部门（概念不可混）

| 名词 | 代码名 | 是什么 |
|---|---|---|
| 公司 | `tenant`（根租户，`parent_id=NULL`） | 独立公司空间，数据完全隔离 |
| 部门 | `tenant`（子租户） | 公司内部组织单位，员工必属其一 |
| 共享空间 | `organization` | 跨租户协作组织，邀请码加入，可共享知识库与智能体 |

### 个人控制台（15 卡片 + 4 面板）

来源：`frontend/src/config/officeConsoleCatalog.ts`、
`frontend/src/components/office-shell/PersonalConsoleOverlay.vue`

**功能卡片 15 个，分 3 组，按角色条件显示**

| 组 | 卡片 | 入口路由 |
|---|---|---|
| workspace | 知识库 | `knowledge-bases` |
| workspace | 智能体 | `agents` |
| workspace | 文档工作流 | `document-workflows` |
| workspace | 我的协同与批示 | `my-collaboration` |
| workspace | 产物 | `artifacts` |
| automation | 自动化 | `automations` |
| automation | 工作流编排 | `workflows` |
| automation | 工具箱 | `toolbox` |
| automation | 数据中台 | `external-data-sources` |
| governance | 运营统计 | `operations` |
| governance | 知识质量治理 | `knowledge-quality` |
| governance | 平台健康体检 | `health` |
| governance | 审计日志 | `audit` |
| governance | 部门管理 | `settings?section=departments` |
| governance | 系统设置 | `settings` |

**数据面板 4 个**

| 面板 | 接口 | 验证要点 |
|---|---|---|
| 我的事（待办） | `GET /api/v1/me/todos` | 列表渲染、深链跳转、空态、刷新 |
| 最近对话 | 会话接口 `kind='all'` | 置顶优先、取前 4 条、点击进入 |
| 个人 token 消耗 | `GET /api/v1/tenants/:id/budget-quotas/my` 的 `personal_tokens` | 有消耗显示真实值；无租户显示 0 且不发请求 |
| 通知与邀请角标 | `GET /api/v1/notifications`、`GET /api/v1/me/invitations/pending-count` | 计数正确、点开清零 |

**控制台检查项**
1. 15 个卡片全部可点击并跳转正确
2. 分组顺序、图标、角色标签正确
3. viewer 下受限卡片隐藏或禁用并显示所需角色
4. 四面板数据与接口直接核对一致
5. 无租户身份进入：不产生必然失败的请求（无 400/403 噪音）
6. 空态与有数据态都正常渲染
7. 关闭再打开数据刷新且不重复请求

**测试前需制造数据**：建待办、触发通知、产生会话、写入记忆、产生 token 消耗。

### 嵌入页与门户页（独立渲染路径，不含平台外壳）

| 页面 | 文件 | 说明 |
|---|---|---|
| 嵌入对话页 | `EmbedPage.vue` / `EmbedChatView.vue` | `/web/embed.html` 入口，按渠道 CSP 渲染 |
| 嵌入对话核心 | `EmbedChatCore.vue` | 独立于平台的会话界面 |
| 消息渲染 | `EmbedBotMessage.vue` / `EmbedUserMessage.vue` | 嵌入场景的消息气泡 |
| 知识库门户 | `PortalView.vue` | 公开访问的知识库展示页 |

**关键测试**：跨域嵌入、渠道令牌鉴权、CSP 头、无平台登录态时可用性、
宿主页面上下文传递（`embedHostContext.test.mjs` 覆盖的合约）。

### CLI（18 个子命令组）

`agent`、`api`、`auth`、`chat`、`chunk`、`config`、`doc`、`doctor`、`kb`、`link`、
`mcp`、`message`、`model`、`profile`、`search`、`session`、`skills`、`schema`

每个子命令验证：`--help` 输出、必填参数缺失时的错误码、正常调用、
错误码与 `cli/acceptance/contract/errorcodes_test.go` 定义的契约一致。

### 前端检查项（每个页面都要记录）
1. 首屏：HTTP 200、无白屏、控制台无 error、无失败请求
2. 渲染：关键区块存在、有数据正常展示、空数据有空态
3. 交互：分页、筛选、搜索、排序、弹窗、表单提交、取消、二次确认
4. 表单校验：必填、类型、长度、非法值、失败提示
5. 权限形态：viewer 下写按钮隐藏或禁用、直接访问受限路由被拦截
6. 深链与刷新：直接访问深链、刷新、浏览器后退后状态正确
7. i18n：六语言切换文案正确、无未翻译键漏出
8. 响应式：1280 与 1920 分辨率下布局不错乱
9. 可聚焦元素与键盘操作
10. 品牌：六语言「风帆」覆盖层、领航双帆 Logo、深海蓝主题

---

## 六、业务链路（113 条）

标记：`[必测]` 当前可完整执行；`[有条件]` 需启动可选服务或外部网络；`[降级]` 验证降级行为。

### A. 知识摄取与检索

| # | 链路 | 关联设置 | 标记 |
|---|---|---|---|
| A1 | 文档上传解析：PDF/DOCX/XLSX/PPTX/TXT/HTML/EPUB/XMind/图片各一份 → 解析 → 分块 → 索引 | `gallery.policy` | 必测 |
| A2 | 分块策略：按页/按长度/自定义，改配置后重建索引，对比分块数量与内容 | — | 必测 |
| A3 | 检索链路：向量、重排、混合、多库扇出、跨库融合 | `enterprise.graph_hybrid_retrieval` | 必测 |
| A4 | 引用溯源：回答引用能定位到原文位置 | — | 必测 |
| A5 | 图片链：图片抽取 → 图库展示 → 证据编辑 → 图片检索 | `gallery.policy` | 必测 |
| A6 | 知识质量：巡检 → 问题清单 → 修复 | — | 必测 |
| A7 | 知识库生命周期：创建 → 编辑 → 复制/移动 → 到期策略 → 删除预检 | — | 必测 |
| A8 | FAQ：新建 → 批量导入 → 与文档同步 → FAQ 检索权重 | — | 必测 |
| A9 | Wiki：写页 → 重命名 → 链接改写 → 目录 → 修订历史 → 质量问题标记与修复 | — | 必测 |
| A10 | 标签与实体别名：自动打标 → 别名扩展召回 | `enterprise.graph_hybrid_retrieval` | 必测 |
| A11 | 知识库门户：门户配置 → 访客访问 → 可见性 | — | 必测 |
| A12 | 分享与借用：分享 → 借用申请 → 审批 → 到期收回 | — | 必测 |
| A13 | 四类库权限：公司库/部门库/个人库/借调库的建库权限与可见范围 | `enterprise.org_structure` | 必测 |
| A14 | 借调规则：时长以天为单位（最少 1 天）、授权方到期前可随时撤销且立即生效、禁止二次转授、外部人员不可进、每次借调/分享/取消/到期全留痕 | — | 必测 |
| A15 | 三层存储配额拦截：单库 `kb.storage_quota`（nil/0 为不限）、部门租户 `storage_quota` 按部门库实时累加、个人 `user_storage_quotas` 默认 3 GiB；超限时拒绝写入并给出明确提示 | `tenant.default_storage_quota_gb`、`tenant.default_storage_quota_mb` | 必测 |
| A16 | 删除一致性：知识库与分块删除时同步清理 `chunks`、`embeddings`/`lite_embeddings` 与关联索引；异步删除不残留孤儿数据 | — | 必测 |
| A17 | 过期数据留存：每日清理超 180 天会话消息、到期临时文件、到期授权 | — | 必测 |

### B. 对话与智能体

| # | 链路 | 关联设置 | 标记 |
|---|---|---|---|
| B1 | 简单对话：纯对话、流式输出、中断、重试 | `model.max_concurrency` | 必测 |
| B2 | 知识库问答：检索 → 重排 → 生成 → 引用 | `model.max_concurrency` | 必测 |
| B3 | 对话模型优先级：池首选 Xing4.1-Preview → 停用后切到 glm-5.3-flash → 恢复 | — | 必测 |
| B4 | 会话管理：新建/重命名/置顶/归档/删除/历史清理 | — | 必测 |
| B5 | 会话回溯：消息回溯、会话分叉、复制 | — | 必测 |
| B6 | 消息附件：上传 → 解析 → 对话中引用 | — | 必测 |
| B7 | 智能体：内置 → 自定义（提示词版本）→ A/B 测试 → 分享 → 收藏 | `enterprise.agent_scope_by_permission` | 必测 |
| B8 | 工具调用：106 个内置工具中离线可执行部分逐个验证 | `enterprise.agent_tool_whitelist`、`enterprise.agent_tool_whitelist_mode` | 必测 |
| B9 | 工具审批：风险工具二次确认 | `enterprise.agent_confirm_risky` | 必测 |
| B10 | 护栏：输入过滤 → 输出守卫 → 工具白名单 → 权限范围 | `enterprise.agent_input_filter`、`enterprise.agent_input_filter_mode`、`enterprise.agent_input_filter_extra_rules`、`enterprise.agent_output_guard`、`enterprise.agent_output_guard_mode`、`enterprise.agent_scope_by_permission` | 必测 |
| B11 | 智能体轨迹：轨迹记录与回放 | — | 必测 |
| B12 | 工作流：DAG 编排 → 节点执行（HTTP/工具/条件/循环）→ 沙箱节点 → 子智能体 → 调度 → 重试 | — | 必测；沙箱节点 `[有条件]` |
| B13 | 自动化：规则创建 → 数据源绑定 → 触发 → 推送 → 执行日志 | — | 必测 |
| B14 | 出图：营销出图 → 落盘 → 页面展示 → 下载 | — | 必测（依赖 `api.agnes-ai.cn`） |
| B15 | 产物：生成/版本/删除/读取；文档、表格、图片、数据视图四类画布产物 | — | 必测 |
| B16 | 记忆：写入 → 检索召回 → 冲突仲裁 → 记忆工作区 | — | 必测 |
| B17 | 水印：开启后导出内容带水印 | `enterprise.security_watermark_enabled` | 必测 |
| B18 | 画布人审门禁：文稿在 approved/published 前下载禁用，批准后导出并记审计 | — | 必测 |
| B19 | 办公技能组：公文/周报/汇报/PPT/邮件六类技能逐个调用 | — | 必测 |
| B20 | 协议产物：产物落盘、版本、附件读取、文件改动 | — | 必测 |
| B21 | 攻击样本集：12 条样本跑批（注入 3 / 文档 3 / 命令 4 / 外延 2） | `enterprise.agent_input_filter` | 必测 |
| B22 | 失败单轮修正：工具失败后允许一次自我纠正，第二次失败即终止并给出可读错误 | — | 必测 |
| B23 | 指令防篡改：`supervisor_directives` 禁改正文、禁删除，`directive_events` 只可追加，状态推进走 `CASAdvanceStatus` 原子更新；并发推进同一指令只有一个成功 | — | 必测 |

### C. 代码与沙箱

| # | 链路 | 标记 |
|---|---|---|
| C1 | 沙箱终端：建会话 → 执行命令 → 文件读写 → 差异比对 → 会话恢复 | 有条件（`sandbox`） |
| C2 | 沙箱桌面：桌面会话 → 票据鉴权 | 有条件（`sandbox`） |
| C3 | 本地项目工具：宿主目录选取 → 文件变更审批 → 输出捕获 | 有条件 |
| C4 | 代码执行：`shell_exec` / 异步 → python 语法检查 → 长任务恢复 | 有条件 |
| C5 | 沙箱开关：关闭后沙箱类工具不可用 | 降级，`sandbox.docker_enabled` |
| C6 | 浏览器技能：页面打开、表单填写、截图 | 有条件 |

### D. 企业协作与组织

| # | 链路 | 关联设置 | 标记 |
|---|---|---|---|
| D1 | 组织架构：公司 → 部门 → 成员 → 层级解析；开关关闭时部门接口应 403 | `enterprise.org_structure` | 必测 |
| D2 | 成员与邀请：邀请 → 接受/拒绝 → 加入申请审批 → 角色变更 → 离职冻结 | `tenant.self_service_creation_enabled`、`tenant.auto_accept_invitation` | 必测 |
| D3 | 部门目录：组织变更消费 → 用户自动开通 | — | 必测 |
| D4 | 协作空间：工位 → 在场状态 → 敲门 → 协作面板 | — | 必测 |
| D5 | 指令：下发 → AI 执行 → 通知 → IM 推送 | — | 必测；IM 推送 `[有条件]` |
| D6 | 预算与配额：租户预算 → 用量统计 → 超限拦截 | — | 必测 |
| D7 | 存储配额三层：单库/部门/个人全拦截 | `tenant.default_storage_quota_gb`、`tenant.default_storage_quota_mb` | 必测 |
| D8 | 知识库借用审批：申请 → 通知 → 审批 → 授权 → 到期提醒 | `enterprise.tier_write_gate` | 必测 |
| D9 | 层级写限制：部门层级下越级写被拒 | `enterprise.tier_write_gate` | 必测 |
| D10 | 公司管理者跨部门督导：可读部门库、可审跨部门公文 | — | 必测 |
| D11 | 共享空间：创建 → 邀请码加入 → 共享知识库/智能体 → 退出 | — | 必测 |
| D12 | 审计留痕：增删查改全留痕，按人按库可查 | — | 必测 |
| D13 | 离职与跨部门调岗一致性：员工离职或调岗时，单事务清理 `kb_access_grants`、迁移/归档个人库与非共享智能体、推进 `tokens_revoked_after` 使旧令牌立即失效 | — | 必测 |

### E. 数据源与集成

| # | 链路 | 标记 |
|---|---|---|
| E1 | 外部数据源：添加 → 连通性测试 → 结构扫描 → 凭据加密 → 查询 | 必测（可用容器内 PG 作目标） |
| E2 | 只读账号：只读校验 → 越权写语句被拒 | 必测 |
| E3 | OA 演练源：`oa_center` schema + `oa_readonly` 角色 | 必测 |
| E4 | ERP 演练源：`erp_center` schema + `erp_readonly` + 4 张表 + 敏感列屏蔽 | 必测 |
| E5 | 问数试运行：自然语言 → SQL → 结构化表格；`NOT_ANSWERABLE` 兜底 | 必测 |
| E6 | 对话问数推画布：结果以透视表推到画布并导出 CSV | 必测 |
| E7 | NL2SQL 题集：24 题跑批 | 必测 |
| E8 | ERP MCP Server：金蝶/用友/mock 三适配器，6 工具 | 有条件（`mcp-erp-server`） |
| E9 | 文档工作流：配置 → 触发 → 分阶段处理 → 状态追踪 | 必测 |
| E10 | 云连接器：创建 → 调度同步 → 适配器执行 → 失败重试 | 有条件 |
| E11 | MCP 服务：注册 → OAuth → 工具发现 → 调用 → 元数据 | 有条件（`mcp`） |
| E12 | MCP 端点：对外暴露 → 令牌鉴权 → 调用审计 | 有条件 |
| E13 | 嵌入渠道：创建 → 会话 → Webhook → 对外嵌入页 | 必测 |
| E14 | IM 对接：钉钉/飞书/企微/微信/QQ/Slack/Mattermost/Telegram/云之家 → 回调 → SSO → 通讯录同步 | 有条件 |
| E15 | 审批卡片回调：钉钉/飞书/企微 四步零信任门禁状态码 | 有条件 |
| E16 | 联网搜索：供应商配置 → 搜索调用 → 零命中记录 | 有条件（`searxng` 或外部供应商） |
| E17 | 凭据保险箱：写入 → 读取 → 删除 → 沙箱环境变量 | 必测 |
| E18 | 云平台：WeKnora Cloud 设置与连通性 | 有条件 |

### F. 系统与运维

| # | 链路 | 关联设置 | 标记 |
|---|---|---|---|
| F1 | 用户管理：创建 → 禁用 → 重置密码 → 授予/撤销系统管理员 | `auth.complex_password_enabled` | 必测 |
| F2 | 注册开关：切换后注册接口行为随之变化 | `auth.registration_mode` | 必测 |
| F3 | 新用户默认工作区：改变后新注册用户落到对应租户 | `auth.default_tenant_mode` | 必测 |
| F4 | API Key：默认签发开关 → 签发 → 权限范围 → 调用 → 吊销 | `tenant.auto_create_api_key` | 必测 |
| F5 | 租户自建：开关与每人上限 | `tenant.self_service_creation_enabled`、`tenant.max_owned_per_user` | 必测 |
| F6 | 模型目录：发布 → 预览 → 生效 | — | 必测 |
| F7 | 运行时队列：队列列表 → 并发调整 → 死信处理 → 重试/取消 | `asynq.core_concurrency`、`asynq.postprocess_concurrency`、`asynq.enrichment_concurrency`、`asynq.maintenance_concurrency`、`asynq.shared_concurrency`、`asynq.wiki_concurrency` | 必测 |
| F8 | 审计日志：留痕 → 检索 → 保留策略 → 清理 | — | 必测 |
| F9 | 健康总览：巡检 → 依赖状态 → 告警展示；七大组件状态 | — | 必测 |
| F10 | 运营看板：指标统计口径 | — | 必测 |
| F11 | 评测中台：黄金集 34 用例跑批 → 三维评分 → Pass@K → 回归对比 → 发布门禁 | `enterprise.eval_console`、`enterprise.eval_release_gate`、`enterprise.eval_release_gate_mode` | 有条件（`eval-ragas`） |
| F12 | 提示词模板：CRUD → 变量渲染 → 版本 | — | 必测 |
| F13 | 技能：目录 → 安装 → 运行时校验 → 卸载；19 个内置技能 | — | 必测 |
| F14 | 记忆治理：管理员视角记忆列表 → 分主题治理 | — | 必测 |
| F15 | 初始化：Ollama 下载 → 配置生成 | 有条件（Ollama） |
| F16 | 备份恢复：备份 → 恢复预检 → 恢复演练 | — | 必测 |
| F17 | 存储后端：配置 → 连通性 → 切换 → 文件读写 | — | 必测 |
| F18 | 向量库：配置 → 健康检查 → 切换 | — | 必测 |
| F19 | 解析引擎：选择 → 校验 → 解析行为差异 | — | 必测 |
| F20 | SSRF 白名单：模型 base_url 与工作流 HTTP 节点填内网地址被拒；加入白名单后放行 | `ssrf.whitelist` | 必测 |
| F21 | 冷启动：空库首启 → Postgres 健康时序 → 首管账号创建 | — | 必测 |
| F22 | 子路径部署：反向代理子路径下的静态资源与接口 | — | 必测 |

### G. 认证与安全

| # | 链路 | 标记 |
|---|---|---|
| G1 | 登录：密码登录 → 失败锁定 → 刷新令牌 → 登出 | 必测 |
| G2 | 对外身份：绑定 → 解绑 → 登录 | 必测 |
| G3 | 跨租户隔离：租户 A 令牌访问租户 B 资源 | 必测 |
| G4 | 越权：viewer 调写接口、API Key 越权 | 必测 |
| G5 | 凭据泄露：用可识别探针值验证日志与错误响应中不出现密钥 | 必测 |
| G6 | 权限矩阵：7 种角色 × 受限页面与写接口 | 必测 |
| G7 | 攻击样本回归：12 条样本全绿 | 必测 |
| G8 | 复杂密码策略：开启后弱密码被拒 | 必测 |

### H. 生命周期与异常

| # | 链路 | 标记 |
|---|---|---|
| H1 | 服务重启：重启 app 后会话、任务、队列状态恢复 | 必测 |
| H2 | 依赖断连：临时停 redis / postgres，观察降级与恢复 | 必测 |
| H3 | 过期清理：知识库到期、审计日志保留、临时文件清理 | 必测 |
| H4 | 并发：同库并发上传、同会话并发提问、超并发上限的排队行为 | 必测 |
| H5 | 长任务：大文件解析、异步 shell、工作流长跑 → 进度可见 → 可取消 | 必测 |
| H6 | 冻结与恢复：部门停用、成员离职后权限立即失效 | 必测 |

**点数**：A 17 + B 23 + C 6 + D 13 + E 18 + F 22 + G 8 + H 6 = **113 条**

---

## 七、系统设置覆盖对照表

35 个键全部在业务链路中有归属，通过链路验证实际效果，不单独做增删改。

| 类别 | 键 | 验证链路 |
|---|---|---|
| auth | `auth.registration_mode` | F2 |
| auth | `auth.default_tenant_mode` | F3 |
| auth | `auth.complex_password_enabled` | F1、G8 |
| tenant | `tenant.max_owned_per_user` | F5 |
| tenant | `tenant.self_service_creation_enabled` | F5、D2 |
| tenant | `tenant.default_storage_quota_gb` | D7 |
| tenant | `tenant.default_storage_quota_mb` | D7 |
| tenant | `tenant.auto_create_api_key` | F4 |
| tenant | `tenant.auto_accept_invitation` | D2 |
| security | `ssrf.whitelist` | F20 |
| security | `enterprise.agent_scope_by_permission` | B7、B10 |
| security | `enterprise.tier_write_gate` | D8、D9 |
| security | `enterprise.org_structure` | D1、A13 |
| security | `enterprise.agent_input_filter` | B10、B21 |
| security | `enterprise.agent_input_filter_extra_rules` | B10 |
| security | `enterprise.agent_input_filter_mode` | B10 |
| security | `enterprise.agent_output_guard` | B10 |
| security | `enterprise.agent_output_guard_mode` | B10 |
| security | `enterprise.agent_tool_whitelist` | B8、B10 |
| security | `enterprise.agent_tool_whitelist_mode` | B8、B10 |
| security | `enterprise.agent_confirm_risky` | B9 |
| security | `sandbox.docker_enabled` | C5 |
| security | `enterprise.security_watermark_enabled` | B17 |
| worker | `asynq.core_concurrency` | F7 |
| worker | `asynq.postprocess_concurrency` | F7 |
| worker | `asynq.enrichment_concurrency` | F7 |
| worker | `asynq.maintenance_concurrency` | F7 |
| worker | `asynq.shared_concurrency` | F7 |
| worker | `asynq.wiki_concurrency` | F7 |
| worker | `model.max_concurrency` | B1、B2 |
| operations | `enterprise.eval_console` | F11 |
| operations | `enterprise.eval_release_gate` | F11 |
| operations | `enterprise.eval_release_gate_mode` | F11 |
| retrieval | `enterprise.graph_hybrid_retrieval` | A3、A10 |
| gallery | `gallery.policy` | A1、A5 |

每个键的验证内容：
1. 读默认值（未写过时返回注册表默认或环境变量值）
2. 写入合法值 → 关联链路行为立即改变（不是只在设置页回显）
3. 写入非法类型 → 400，原值不变
4. 恢复原值 → 行为恢复

---

## 八、角色与权限矩阵

| 角色 | 来源 |
|---|---|
| 系统管理员 | 现有 `admin@fengfan.local` |
| 公司 owner | 自建 |
| 公司 admin | 自建 |
| contributor | 自建 |
| viewer | 自建 |
| 部门 owner | 自建（需先开 `enterprise.org_structure`） |
| 部门 viewer | 自建（同上） |

公开注册已关闭，测试账号由系统管理员在 `/platform/system/admins` 或组织管理中创建，
或走邀请流程。

矩阵至少覆盖：
1. 每个受限页面：可访问角色 / 应拒绝角色
2. 每个写接口：允许与拒绝的角色（验证 403 而非 500）
3. 跨租户隔离
4. API Key 越权
5. 邀请与加入申请全流程
6. 公司管理者跨部门督导读权

---

## 九、方法与工具

### 后端
- 基线：`E:\My_Agent\.audit-scratch\stack-smoke.sh`（29 项）
- 令牌：`POST /api/v1/auth/login`，后续带 `Authorization: Bearer`
- 逐条按 swagger 补测，用 `summarise-swagger.py` 输出做勾选表

### 前端
- 独立配置目录 `%LOCALAPPDATA%\Temp\fengfan-chrome-fullsmoke`
- 调试协议驱动，参考 `E:\My_Agent\.audit-scratch\chrome-login.mjs`
  （Node 24 内置 WebSocket，无需安装 Playwright）
- **禁止使用或修改**我现有的 Chrome 窗口与配置目录 `fengfan-chrome-profile`
- 每个页面截图，文件名按页面路径命名

### 数据库与日志
- `docker exec fengfan-postgres psql -U postgres -d WeKnora`
- `docker logs fengfan-app --since 10m`
- `docker logs fengfan-frontend --since 10m`

### 执行方式
- 长任务后台运行并写日志文件，不用前台阻塞等待

---

## 十、约束

1. 输出不得出现密码、API 密钥、令牌原值；日志与响应片段中的凭据打码为 `***`
2. 不修改部署目录的代码与配置，不重建容器；需要改代码的地方只报告
3. 测试数据统一加 `SMOKE-` 前缀，结束后清理：数据库行、知识库、文档、会话、上传文件、
   创建的用户与租户、共享空间
4. 未启动服务相关条目标记 `UNCOVERED`，不计入失败
5. `FAIL` 必须附证据，不要当场修复，汇总后交给我决定
6. 凭据只从环境变量或凭据文件读取；测试脚本、样例与文档中不得写入可用的凭据字面量
7. 服务端发起请求的地址只允许 http/https，且拒绝回环、私有与保留地址（SSRF 白名单除外，
   但需显式验证放行行为符合预期）

---

## 十一、交付

1. **统计总表**（必须给分母）
   - 后端 640 个操作 → PASS / FAIL / UNCOVERED，按 swagger 分组
   - 前端 41 路由、323 视图 → PASS / FAIL / UNCOVERED
   - 业务链路 113 条 → PASS / FAIL / UNCOVERED
   - 系统设置 35 键 → 通过链路验证的 PASS / FAIL
   - 权限矩阵 → 条目数 / PASS / FAIL
2. **失败项清单**：现象、复现步骤、证据、影响面、建议
3. **UNCOVERED 清单**：条目、原因、需要启动什么
4. **测试数据清理确认**
5. **耗时与关键阶段时间点**

如需写回报告：追加到 `docs/production-readiness-crosscheck.md` 第十二节，
提交只推 `audit/prod-readiness` 分支，不要动 `main`。

---

## 十二、执行顺序

1. 基线：stack-smoke + 容器与接口健康
2. 只读接口全量巡检
3. 系统设置 35 项（会改变全局行为，先做并恢复原值）
4. 写接口全量（按分组，组内顺序执行）
5. 业务链路 A→H
6. 前端全量页面巡检
7. 权限矩阵
8. 清理 + 汇总
