# 阶段 15：2026-12-07 全项目深度审计 57 项问题清零收口 — 需求与验收标准

> 对应 PRD 定案：`7.2-94`～`7.2-101`（定案速查 `8-84`～`8-91`）。

## 1. 背景与目标

基于《全项目全需求与前后端交互流程深度审核总报告（2026-12-07）》（覆盖阶段 A/B/C、全量 PRD `7.2-1`～`7.2-93`、前后端双向契约、双库迁移、8 角色真机 API 与 `bsk` Chrome 全页面走查），共检出 **57 项问题（14 P0 + 26 P1 + 17 P2）**。阶段 15 目标是在零回归前提下，按 7 个可独立验证与交付的任务（`221`–`227` / `A127`–`A133`）将 57 项问题 100% 清零闭环。

## 2. 功能与安全需求

### R1（任务 221）：数据库双库迁移 `v191/v95`、SQLite 26 处 `Scan` 与仓储方言修复（`P0-10`, `P0-11`, `P1-20`, `P2-04`, `P2-07`）
- 统一提供 `asJSONBytes(value any)` 同时支持 `[]byte` 与 `string`，替换 `internal/types/` 全部 26 处自定义 JSON `Scan` 方法，消除 SQLite 模式下 `TenantAPIKey.AgentIDs` 等字段静默清空退化为全放行的漏洞（`P0-10`）。
- `ModelPool.DeletedAt` 改为 `gorm.DeletedAt`；`ModelPoolRepository.Delete` 先校验 `id = ? AND tenant_id = ?` 主表归属并软删（`RowsAffected == 0` 即回滚返 `ErrNotFound`），通过后再清理池成员（`P0-11`）。
- 成对新增 PG `000191_audit_20261207_schema_hardening` 与 SQLite `000095_audit_20261207_schema_hardening`（`expectedSQLiteMigrationVersion = 95`）：`wiki_portals.tenant_id` 升 `BIGINT`、`kb_document_acl_rules` 补 `ON DELETE CASCADE` 外键、SQLite 清理重复 `running` 评测锁并补局部唯一索引、修正历史 `.down.sql`、移除 5 处 GORM `default:true` 零值覆盖陷阱、补齐 `CloudKnowledgeConnector`/`KBDocumentACLRule` `BeforeCreate` UUID 与 `AgentPromptVersion` 列宽标签（`P1-20`, `P2-07`）。
- 修复 `organization.go`、`chunk_image_assets.go`、`wiki_page.go` 等 4 处仓储残留的 PG 专属 `ILIKE` / `::text` / `::jsonb` / `@>` 语法，按驱动分流兼容 SQLite（`P2-04`）。

### R2（任务 222）：Go 安全护栏、文档级 ACL 闭环、多租户生命周期与配额收口（`P0-04`, `P0-06`, `P0-07`, `P0-13`, `P1-11`, `P1-14`～`P1-19`, `P2-01`～`P2-03`, `P2-05`）
- `confirmed_tool.go` 对 `t.category != ""` 敏感写工具强制设置 `action.Always = true`，确保自定义智能体默认 `auto_write` 下仍弹出人工二次确认（`P0-07`）。
- 安全护栏在布尔开关启用但未显式传 `_MODE` 时默认生效 `mask`/`enforce`（拒绝默认降级 `record`），并为主对话 SSE（`qa.go`/`stream.go`）及 `/v1/chat/completions` `delta.tool_calls` 增加尾部滑窗缓冲实时脱敏与终态替换帧（`P0-13`, `P2-05`）。
- 知识库克隆前置调用者文档级 ACL 过滤并同步拷贝受限规则，文档跨库移动同步更新 `kb_document_acl_rules.knowledge_base_id`，`wikiPageService` 接入 `DocumentACLChecker`（`P0-04`）；`CloudConnectorService` 首步委托 `CheckWritableForKB` 严禁管理员越权读写他人 `personal` 库连接器与 ACL，移除源端 `restricted` 文档的超管无条件豁免（`P0-06`）。
- 调岗/离职事务同步迁移 `agent_prompt_versions.tenant_id`、吊销 `tenant_id IS NULL` 平台级 API Key、迁移个人库附属表 `chunk_image_assets`/`cloud_knowledge_connectors`/`kb_document_acl_rules`（`P1-17`）；停用部门冻结覆盖 `EmbedAuth`、共享智能体、`/r/:token` 与 `/files`，鉴权 `/files` 改为 `Cache-Control: private, no-store`（`P1-18`）。
- `/v1/chat/completions` 历史含 `tool_calls`/`role:"tool"` 时在 `tool_choice:"none"` 或省略 `tools` 下仍保留工具消息并接入 S4 Prompt A/B（`P1-11`, `P2-03`）；`HybridSearchWithRerank` 接入 `ExecuteCorrectiveSearch`（`P1-14`）；`CreateMCPService` 补调 `ValidateGovernanceConfig` 且 CORS `AllowHeaders` 补 `X-Portal-Token`/`X-Workflow-Secret`（`P1-15`）；`RecordUsageDelta(<=0)` 与 `qa.go`/`GetChatModel` 早退分支幂等释放 `inflight`（`P1-16`）；`DocumentWorkflowService.Submit` 走 `loadLatestInScopes` 且 `generateDraft` 接入输入/输出护栏（`P1-19`）；消除 `EvalHandler.RunnerFactory` 数据竞态、容灾池 `singleflight` 探活解绑首个调用方取消、跨部门 DSPy 候选补查子部门租户（`P2-01`～`P2-03`）。

### R3（任务 223）：前端阻断异常清零、跨空间租户状态与全站交互体验打磨（`P0-01`～`P0-03`, `P1-02`～`P1-10`, `P2-09`～`P2-17`）
- 清零 3 项前端 P0：`OfficeCollaborationView.vue` 将 `watch(..., { immediate: true })` 移至 `isUnassigned` 声明之后消除 TDZ（`P0-01`）；`Departments.vue` 按 `isCompanyAdmin` 隔离 `listPendingJoinRequests` 与公司级按钮（`P0-02`）；`BudgetQuotaPanel.vue` 修复 `departments`/`members` 顶层响应解包（`P0-03`）。
- 清零 9 项前端 P1：画布修订持久化 `PUT /document-workflows/:wf_id/draft` 并保留 `workflowId`（`P1-02`）；待入部员工 `isTenantOptionalAPI` 放行只读白名单、修复负缓存与双空态叠压（`P1-03`）；控制台「组织架构」跳往部门管理（`P1-04`）；跨空间统一读 `effectiveTenantId`（`P1-05`）；`Settings.vue` 未知 `section` 自动兜底且修复 `ModelSettings.vue` 模型池高度挤压（`P1-06`）；`DepartmentCatalogPanel.vue` 修复个人库分享显隐与 `ownDepartmentIds` 置灰（`P1-07`）；工作流拦截未保存运行/发布旧图（`P1-08`）；内嵌面板 `?highlight` 定位、`DocumentWorkflows` 对 `Viewer` 禁写、`WorkspaceOnboarding` 登出兜底（`P1-09`）；`@` 本地文件提及支持 `/` 子目录与多文件删词同步、实体别名忽略大小写搜索（`P1-10`）。
- 清零 9 项前端 P2：`.office-char-pop` 动态底距、`WorkflowNodeInspector` 试运行权限与脏保存、`CompanyAdmin` 审计入口、受邀链接登录页加载三端扫码、借调二次分配按钮与 `datacenter.ts`/`agent_share` 对齐、扩展页与 IM 抽屉只读门控、控制台工具箱开放本地浏览器并统一 `skills` 判定、门户一键复制与数据中台统计卡联动刷新、6 语种同步 14 条控制台提示词并清零硬编码中文与 `credentialvault` 漏项（`P2-09`～`P2-17`）。

### R4（任务 224）：阶段 C 全栈真闭环（云连接器真协议 + 四大缺失 UI + 3D 轻协同完备，`P0-05`, `P1-01`, `P1-12`）
- `CloudConnectorService` 桥接复用 `internal/datasource/connector/{feishu,dingtalk,confluence}` 成熟协议引擎，新增真实企业微信微盘 `wecom_drive` Adapter、定时同步调度器与 `PUT /api/v1/cloud-connectors/:id`，将远端文档权限同步至 `kb_document_acl_rules`（`P0-05`）。
- 补齐 Stage C 四套前端界面与 API 封装（`P1-01`）：①知识库云文档连接器管理与同步面板；②知识库文档列表 `restricted` 锁标与单文档级 ACL 配置弹窗；③智能体/知识库 `enable_agentic_rag` 开关与对话检索子查询/1-Hop 补搜可视化；④MCP 服务治理策略表单与一键 Pin Schema SHA-256 指纹按钮。
- 3D 办公室空间轻协同补齐 `PUT /api/v1/office/focus`、快照毫秒级/`event_seq` 序号防同秒敲门漏推、敲门弹窗可搜索授权知识文档选择器、AI 员工真实运行进度百分比与脱敏产出摘要字段（`P1-12`）。

### R5（任务 225）：DocReader 深度解析管线统一、并发 OCR 与沙箱加固（`P0-08`, `P0-09`, `P1-13`, `P1-21`, `P1-22`, `P2-06`）
- `PDFParser` 在 `pdf_force_scanned=true` 时统一路由至 `_prepare_routed_pdf` 跑本地隔离进程 RapidOCR、红章抑制、XY-Cut 与表格重建（`P0-08`）；禁止请求级覆盖 `odl_hybrid_url`，`SandboxExecutor` 固定死胡同代理并无条件清空 `no_proxy/NO_PROXY`（`P0-09`）。
- `heading_splitter.go` 在 `#` 标题下继续维护中文第 3～5 级制度栈，扫描页跨页续表表头传播移至 OCR 重建后，补齐 `pdf_chart_figure` 候选图表打标闭环（`P1-13`）。
- `ReadStream` 分批释放 `pdf_render` 信号量并发 OCR、Unary `Read` 流式聚合去双倍内存、`_resolve_images` `pop` 释放 base64（`P1-21`）；`ScannedOCRRunner` 拆分排队与推理超时、修复 `DocxParser` `fork`、修复 `TempFileContext` Windows 句柄未关与 `/tmp` 硬编码、`.epub/.xmind` 接入 `validate_ooxml_zip_safety`（`P1-22`）；`WebParser` 浏览器并发限制与 `finally` 关闭、`table_structure.py` 异构列数双表切分（`P2-06`）。

### R6（任务 226）：容器、Helm、反代、离线构建与运维脚本收口（`P0-12`, `P0-14`, `P1-23`～`P1-25`, `P2-08`）
- `Makefile build-prod` 默认含 `sqlite_fts5`，对齐 `weknora-lite.service` 为 `fengfan-lite`（`P0-12`）；Helm Chart 全面对齐企业镜像、`paradedb`、`DISABLE_REGISTRATION=true`、`ENTERPRISE_*`、Ingress `proxy-buffering: "off"` 与拦截 `/api/v1/local-browser/internal`（`P0-14`）。
- 默认开启 `ENTERPRISE_GRAPH_HYBRID_RETRIEVAL` 与 `ENTERPRISE_EVAL_CONSOLE`，对齐 Nginx/Caddy `3600s` 超时、路由级 `256m` 与 `/v1/chat/completions` `: ping` 心跳（`P1-23`）；透传离线构建参数与 `DOCREADER_*` 环境变量（`P1-24`）；加固 `migrate.sh`（删密码回显、安全解析、保 `DB_SSLMODE`）、`prod-healthcheck.sh`（探 `/health/ready`）、`prod-backup.sh`/`prod-restore.sh` 文件卷备份与 JSON 转义（`P1-25`, `P2-08`）。

### R7（任务 227）：验证门禁与 CI 合一、本机容器重建与 8 角色真机终验封版（`P1-26` + 总收口）
- 升级 `verify-enterprise.py` 与 `.github/workflows/app.yml` 补齐全部漏跑 Stage A/B/C Go/Python 单测、`desktop` 标签、Helm 契约与路径触发器（`P1-26`）；重建本机 `:50051` `docreader` 容器与同步 `web/`，跑通 SQLite 冷启动、全量门禁、`:18080` 8 角色 `bsk` 真机复验与独立子代理 `/tierspec-review` 盲审 `0 P0 / 0 P1 / 0 P2`。

### R8（任务 228）：全仓前后端交叉契约审查 31 项（5 P0 + 17 P1 + 9 P2）清零收口
- **5 项 P0 止血**：①IM 机器人渠道编辑未改动凭据时不回传空 `{}`、后端对空凭据保留既有配置且创建/更新回包统一脱敏（`X-P0-01`）；②工作流 `http_request` 节点停止持久化 `config.header_rows` 并在后端读写/脱敏出口统一剥离或掩码 `header_rows`（`X-P0-02`）；③知识库 `DuplicateKnowledgeBase`/`CopyKnowledgeBase` 统一接入 `enforceKBHierarchyWhitelist`（非管理员强制收窄为 `personal`）且前端对非管理员隐藏部门库/公司库复制菜单（`X-P0-03`）；④新员工入部申请 `createJoinRequestRequest.Reason` 移除 `binding:"required"` 对齐前端可选备注（`X-P0-04`）；⑤`AutomationService.ListPendingRunsForUser` 将不存在的 `created_by` 修正为 `owner_user_id` 恢复 `/api/v1/me/todos` 正常查询（`X-P0-05`）。
- **17 项 P1 + 9 项 P2 全栈对齐**：统一 `authStore.currentTenantId` 至 `effectiveTenantId` 与 `localProject` 空间句柄隔离；公司级配置/模型/模型池/IM 同步/外部数据源 `Disable`/知识质量/运营/预算统一识别根空间 `CompanyAdmin`（及 `IsSystemAdmin`）并自动归一 `root.ID`；补齐 `auditor: 15` 角色等级与 `@x-agent` `audit.list`、三端扫码回调 `PUBLIC_AUTH_PATHS` 与离职 `reason`、未入部 `userprofile` 绑定放行、跨空间共享知识库 6 项批量写接口、`secure_form` 挂起卡恢复、只读查看智能体零 `403`、文档 `expiry` 筛选透传、门户未登录 `401` 刷新与 `[c001]`/`[[slug]]`/存储图片代理、沙箱技能安装流 `401` 刷新、待办/工作流深链与 `Contributor` 审批人读运行权、`loop` `while` 条件表单、评测台 `NL2SQL` 去目标绑定与全公司跨部门目标目录、办公室「批示记录」角色门与台账全量 snake_case 导出，以及全部 9 项 P2 只读按钮隐藏与天气接口复用。

## 3. 可判定验收标准

| 编号 | 验收条款 | 判定方法 |
| :--- | :--- | :--- |
| A127 | **双库迁移 `v191/v95`、SQLite 26 处 `Scan` 与仓储方言修复**：①SQLite 下 `TenantAPIKey.AgentIDs` 等 26 处 JSON 类型传入 `string` 反序列化完整保留；②`ModelPoolRepository.Delete` 跨租户拒绝 `ErrNotFound` 不误删成员且主表为 `gorm.DeletedAt` 软删；③PG `000191` 与 SQLite `000095` 正反向迁移、GORM `Enabled: false` 持久化与 4 仓储 SQLite 查询单测全绿 | Go `-race -tags sqlite_fts5` 双库迁移与仓储单测 |
| A128 | **Go 安全护栏、文档级 ACL 闭环、多租户生命周期与配额收口**：①自定义智能体 `auto_write` 下敏感写工具必触发二次确认，主对话与 `/v1/chat/completions` 流式跨分片敏感词实时脱敏且默认模式为 `mask`/`enforce`；②克隆/移动/Wiki 严守文档级 ACL，管理员访问他人 `personal` 库连接器/ACL 返 `403`；③调岗/离职后新建 Prompt 版本零 `409`、平台 Key 吊销、停用部门边缘通道 `403`、`inflight` 零泄漏、多轮 `tool_choice:"none"` 保工具结果、Rerank 触发 Agentic RAG、MCP 创建校验与公文跨部提审单测全绿 | Go `-race` 安全与隔离正负对照单测 |
| A129 | **前端阻断异常清零、跨空间租户状态与全站交互打磨**：①`/platform/office` 挂载 `0` TDZ 报错、`rd_admin` 打开部门管理 `0×403`、预算面板下拉正常加载可提交、`newbie` 首屏 `0×409` 且无双空态叠压；②画布修订刷新保留且不造孤儿单、跨空间统一 `effectiveTenantId`、工作流脏态拦截、`@src/` 子目录提及与 6 语言 `check-i18n`/Vitest 全绿 | 前端 `type-check` + `check-i18n` + Vitest 单测 |
| A130 | **阶段 C 全栈真闭环（云连接器真协议 + 四大缺失 UI + 3D 轻协同完备）**：①飞书/钉钉/企微微盘/Confluence 真实协议 Adapter、定时同步与 SSRF 防护单测通过；②知识库云连接器面板、文档受限 ACL 弹窗、Agentic RAG 开关/步骤卡、MCP 治理锁定表单全部可用；③`PUT /office/focus`、同秒多次敲门 `event_seq` 不漏推、敲门授权文档搜索选择与 AI 真实进度摘要全通 | Go `-race` + 前端单测 + `:18080` 真机交互验证 |
| A131 | **DocReader 管线统一、并发 OCR 与沙箱加固**：①`pdf_force_scanned=true` 走本地 RapidOCR 与表格重建；②禁止请求覆盖 `odl_hybrid_url`，`SandboxExecutor` 阻断外部代理与 `NO_PROXY`；③`#` 标题文档完整保留五级中文制度面包屑、扫描页跨页表头传播与 `pdf_chart_figure` 打标生效；④流式分批释放信号量、排队/推理超时解耦、Windows 临时文件句柄释放与 `.epub/.xmind` ZIP 守卫全绿 | `pytest docreader/tests/` + Go `chunker` `-race` |
| A132 | **容器、Helm、反代、离线构建与运维脚本收口**：①`build-prod` 含 `sqlite_fts5` 且 Lite 服务名对齐；②`helm template` 渲染企业镜像、禁开放注册、`ENTERPRISE_*`、Ingress 禁缓冲与屏蔽内部浏览器 RPC；③默认开启图谱混合检索与评测台、Nginx/Caddy 超时/体积/SSE 心跳对齐、离线构建参数透传、`migrate.sh` 零密码泄漏与备份脚本卷覆盖校验通过 | 部署与 Helm 契约单测 + Shell 语法/负对照校验 |
| A133 | **验证门禁与 CI 合一、容器重建与 8 角色真机终验封版**：①`verify-enterprise.py` 与 `app.yml` 覆盖全部 Stage A/B/C/15 测试且 `test_verify_enterprise.py` 全绿；②本机 `:50051` `docreader` 重建就绪、`web/` SHA256 同步、SQLite 冷启动通过；③`verify-enterprise.py` `0 FAIL`、`check-trace.py` `0`、`e2e-bsk-smoke.py` 及 8 角色 `bsk` 真机复验零报错，独立子代理盲审 `0 P0 / 0 P1 / 0 P2` | 全量门禁 + 8 角色 `bsk` 真机截图/API 实证 + 独立盲审 |
| A134 | **全仓前后端交叉契约审查 31 项清零收口**：①5 项 P0（IM 渠道编辑保密、工作流 `header_rows` 脱敏/剥离、知识库复制层级门、入部空备注 `200/201`、`/me/todos` `owner_user_id` `degraded:false`）正负对照单测与真机 API 全绿；②跨空间 `X-Tenant-ID` 与根空间 `CompanyAdmin` 切入子部门访问模型/模型池/运营/预算/IM 同步/外部数据源/知识质量零 `403`；③`auditor`、`secure_form` 恢复、智能体只读零 `403`、文档 `expiry` 筛选、门户 `401`/图片/内链/`[c001]`、待办/工作流深链与 `Contributor` 审批读权、`loop` `while`、评测台跨部门目标、批示台账全量 snake_case 导出及 9 项 P2 单测全绿，独立盲审 `0 P0 / 0 P1 / 0 P2` 且 `verify-enterprise.py` 14/14 PASS | Go `-race` + 前端单测 + `:18080` API 联验 + 独立盲审 |
