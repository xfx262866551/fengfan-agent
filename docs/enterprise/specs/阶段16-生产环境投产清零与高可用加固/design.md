# 阶段 16：生产环境投产前 45 项全栈清零与高可用加固 — 技术设计决策

## 架构设计原则

1. **生产环境零假设原则**：绝不假设单副本内存、绝不假设无前置网关长追踪头、绝不假设外部 IM 部门整数 ID 与本地 `tenants.id` 同空间、绝不假设首次上线开放公开注册。
2. **契约红线严守**：`internal/container/container.go` 保持 `0` 处匿名接口类型断言（新增装配窄接口统一定义在 `internal/application/service/container_wiring.go`）；前端新增/修改样式全部采用 `var(--app-text-*)` 与 `var(--app-radius-*)` 设计令牌，严守 `styleGuard.test.mjs` 基线。

### D1 PostgreSQL 生产字段扩容、多副本协调与 LIFO 优雅停机底座
- **成对双库迁移 `000192` / `000096`**：在 PostgreSQL 侧用 `ALTER TABLE ... ALTER COLUMN ... TYPE VARCHAR(...)` 扩容 `llm_usage.user_id`（`64`）、`no_answer_records.user_id`（`64`）与 5 张业务表的 `request_id`（`128`）；在 SQLite 侧幂等清理可能冲突的软删行后补齐 `idx_organizations_invite_code`、`idx_kb_shares_kb_org`、`idx_agent_shares_agent_org` 局部唯一索引，同步更新 `expectedSQLiteMigrationVersion = 96`。
- **请求头净化与合成身份完备识别**：`middleware.RequestID()` 对入站 `X-Request-ID` 执行正则 `^[A-Za-z0-9._:-]{1,128}$` 校验，不合法则重签 UUID；`types.IsSyntheticUserID` 统一覆盖 `system-`、`apikey:`、`api_platform:`、`embed-`、`mcp-`；`ChatRecordingService` 与 `poolUsageRecorder` 无论 DB 计量行是否写入成功，均独立保障 `BudgetQuotaService.RecordUsageDelta` 执行。
- **两阶段 LIFO 优雅停机与 SSE 秒级通知**：利用 `ResourceCleaner` LIFO 特性，在基础连接（DB/Redis/gRPC）与核心缓冲器（`PoolUsageRecorder`/`BudgetQuotaService`/`MCPManager`/`AntsPool`）注册之后，最后注册 `Asynq` 6 组 Server（改 `srv.Start` + `srv.Shutdown`）、`SyncTaskExecutor.Shutdown` 与 `AutomationService.Stop`，确保停机时最先排空后台任务；同时通过全局 `shutdownNotify` channel 唤醒全部长连接 SSE Handler 立即刷新退出，避免卡满 `http.Server.Shutdown`。
- **多副本去脑裂**：`stream.NewStreamManager` 与 `newBackgroundNoticeInbox` 在 `STREAM_MANAGER_TYPE == ""` 且 `REDIS_ADDR != ""` 时自动切换至 Redis 实现；Stage-1 `EvalRunRepository.StartRun` 与 Stage-2 `RecoverInterruptedRuns` 统一基于 `staleCutoff` 回收超时僵尸评测，避免新扩容副本误杀兄弟副本活跃评测；`IMDirectorySync`、`KnowledgeExpiryRunner`（外包 `defer recover()`）与 `KBAccessReminderRunner` 引入 Redis `SetNX` 租约锁或 DB 原子 CAS 抢占，`datasource.Scheduler` 每 60s 对账 DB `SyncSchedule` 变更。

### D2 单文档 ACL 命名空间对齐、全入口封堵与服务层统一安全护栏
- **云连接器外部部门命名空间解耦**：在 `CloudConnectorService` 提供基于 `external_org_nodes` 的 `(providerSource, externalDeptID) -> localTenantID` 批量解析器；仅已映射的本地部门 ID 可进入 `AllowedDeptIDs`，未映射部门一律降级写入带渠道命名空间的 `AllowedExternalIDs`（如 `feishu_dept:<id>`），从根源切断整数空间碰撞。
- **失败闭锁同步与全工具 ACL 穿透防护**：受限文档同步若 `UpsertDocumentACLRule` 失败则立即删除刚创建的 `Knowledge` 文档；若旧文档原为 `inherit` 而远端已收紧为 `restricted` 但重解析失败，立即原地将旧规则更新为 `restricted` 且拒绝推进 `SyncCursor`；为 `DatabaseQueryTool` 与 `graphSearchService` 注入 `DocumentACLChecker` 与 `ExpiryPolicyExclude` 过滤。
- **全渠道护栏服务层下沉与 IM 凭据加密**：在 `SessionService.AgentQA`、`SessionService.KnowledgeQA`、`AutomationService` 与 `RealDirectiveAIExecutor` 内部统一植入输入防注入校验与 32-`[]rune` 流式输出脱敏（通过 `context` 幂等键防止 Web HTTP Handler 重复扫描）；飞书开启 `encryptKey` 时强制密文签名，IM 渠道 `Credentials` 在持久化层接入 `datasource.EncryptCredentials` 并在读取时自动兼容历史明文 JSON。

### D3 核心业务闭环、真实沙箱工作流评测与知识图谱/借调收口
- **工作流审批与子智能体闭环**：在 `AgentWorkflowService` 单节点波次执行入口预生成唯一 `execID`，贯穿 `running` 与 `waiting_approval` 两次 `UpsertNodeExecution`，保证库内主键与 IM 卡片 `BusinessID` 100% 一致；`ListPendingWorkflowApprovalsForUser` 读取真实 `run.TriggerType`；`execSubAgentNode` 通过具名窄接口调用 `AgentService` 无人值守执行并支持已授权 `AgentShare`；拒绝新建未接线的 `'event'` 空壳触发器。
- **发布硬门禁全覆盖与工作流沙箱真跑评测**：`CustomAgentService.UpdateAgent` 在 `enforce` 门禁下禁止绕过 S4 版本直接篡改线上 `SystemPrompt`，`SetABTest` 对实验组与对照组版本强制执行 `EnforceAgentPromptRelease`；`EvalS2Service` 评测工作流目标时注入 `types.WithWorkflowEvalDryRun(ctx)` 调用 `AgentWorkflowService.StartRun(..., sync=true)` 真实跑通 DAG（`human_approval` 自动走通过分支，非 `GET/HEAD` `http_request` 返回沙箱 dry-run 响应并收集 `kb_retrieval` 证据分块评分）。
- **跨空间自动化、停用部门、借调与图谱召回闭环**：`AutomationService.validate` 解析根租户 `root.ID` 校验数据源；`AutomationService`、`CloudConnectorService`、`DataSourceService` 后台运行前统一拦截 `DepartmentStatusDisabled` 且离职/调岗级联停用/移交 `automations`；借调申请补主管专属 `target` 与总公司管理员审批权，站内通知统一按收件人归属空间落 `TenantID`；`expansionTargets` 传真实 `kb.TenantID + root.ID` 并在混合检索授权后注入 `KBGrantsContextKey` 激活图谱子图召回；`marketingService.GenerateImage` 接入 `BudgetQuotaService.Evaluate`；新增 `GET /v1/models`。

### D4 前端受保护文件代理统一化、登出缓存清扫与交互状态隔离
- 在 `protectedFileAccess.ts` 统一拼接 `getApiBaseUrl()` 并提供 `fetchProtectedFileWithRefresh()`（`401` 自动触发 `refreshAccessTokenShared()` 单飞重试）；将 `security.ts`、`protectedImageLoader.ts`、`sandboxArtifactRefs.ts` 的 `blob:` 缓存键全部冠以 `${userId}:${tenantId}:` 作用域，并在 `authStore.logout()` / `clearAuth()` 统一调用 `clearAllProtectedFileCaches()` 执行 `URL.revokeObjectURL`。
- 修复 `DocumentWorkflows.vue` `versions?.[0]`、`Departments.vue` `saveSpace` 统一走 `PATCH /departments/:deptId`、持久化部门 `description`、`WorkflowRunDrawer` `sync=false` + SSE 续订与 `Contributor+` 审批人过滤、`chat/index.vue` 真实 `session_id`、会话重载水合最新公文状态、`localProject` 敏感文件写确认、空间切换清空审计抽屉与 `SystemSettings.vue` 企业设置分组。

### D5 生产首管理员安全自举、反代 `X-Forwarded-Proto` 透传、容器/Helm/DocReader 与灾备收口
- **空库安全自举**：`cmd/server/bootstrap.go` 在 `users` 总数为 `0` 且设置 `WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_EMAIL` 时，读取 `WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_PASSWORD`（未设则生成 20 位 CSPRNG 密码以 `0600` 写入受控凭据文件，仅输出文件路径日志）创建首管理员与总公司根空间。
- **反代与编排生产收紧**：前端 Nginx 通过 `map $http_x_forwarded_proto $forwarded_proto` 保留上游 `https` 协议头，Caddy/Nginx 统一 `51MiB/257MiB` 二进制体积上限；`docker-compose.prod.yml` 收口全部中间件 `0.0.0.0` 端口、移除 `*-demo-token` 弱默认值并配齐日志轮转与内存上限；`Dockerfile.app` 修复 `.duckdb` 属主且 `NewDuckDB` 先离线 `LOAD`；Helm 透传 `.Values.app.env` / `.Values.docreader.env` 并加固 Redis 探针与阻塞式迁移锁；DocReader 修复 `odl-hybrid` SSRF 白名单、TLS 探针、`docx_parser.py` `try...finally` 临时文件清理与 `pptx_media.py` 沙箱执行；`prod-restore.sh` 过滤 RDS 扩展注释并恢复 `1000:1000` 目录属主，`start_all.sh`/`check-env.sh`/`Makefile` 全面对齐 `fengfan-*` 与安全 `.env` 加载。
