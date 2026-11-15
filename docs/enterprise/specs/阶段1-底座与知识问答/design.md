# design：底座与知识问答（阶段 1）

状态：草稿　前置：requirements 已通过（2026-11-14 人确认「继续」）

## 4 现状与方案

### 4.1 现状（每条标来源与日期；均为〔读代码 E:\My_Agent\weknora-agent\weknora @ cbdceba 2026-11-14〕）

| # | 现状 | 对本设计的意义 |
|:-- |:---- |:-------------- |
| S1 | 权限包已存在：`internal/application/access/`（kb_shares.go / kb_search.go / context.go / files.go）。kb_shares.go 实现按租户（tenantID）+ 组织角色（`types.OrgMemberRole`）的 KB 共享授权缓存，入口 `CheckTenantKBPermission(kbID, tenantID, role)`，权限缓存为**请求级**（不复用、不残留） | 三层库鉴权的扩展点已就位：层级化与可见不可读在此包上扩展，不另起炉灶 |
| S2 | 认证与 RBAC：`internal/middleware/auth.go`、`rbac.go`、`api_key_gate.go`；用户结构体 `internal/types/user.go:109` | SSO 与角色扩展的挂点 |
| S3 | 渠道：`internal/im/` 含 dingtalk/ feishu/ wecom/ wechat/ qqbot/ slack/ telegram/ mattermost/ yunzhijia/ 九渠道，带 channel_security.go（钉钉强制 Stream 模式）、resource_access.go、渠道-KB 绑定测试 | 四渠道接入是「完善+对接」而非新建 |
| S4 | 任务队列：`internal/application/repository/task_queue.go`（DB 队列，含 knowledge claim 语义）；docreader 为独立 gRPC 解析服务（`docreader/`，Python，preprocess_worker.py，MinIO 存取） | worker 扩缩的两个现成范式：DB 队列 + 独立服务副本 |
| S5 | 审计：`internal/application/service/audit_log_retention.go` 已有审计日志与留存机制 | 计量与审计扩展的挂点 |
| S6 | 记忆：`internal/background/memory_inbox.go`、`memory_registry.go` + `internal/agent/engine_memory_test.go`（agent 层记忆） | 冲突仲裁加在收发两端 |
| S7 | LLM 层：`internal/models/`（providers/ api/ chat/ embedding/ rerank/ imageprep/ vlm/ asr/）；agent 层 `internal/agent/`（engine/think/observe），已有 web_search 工具（agent/tools/web_search.go）与 token 估算器 | 分级路由与计量挂在模型调用与工具注册处 |
| S8 | 部署：docker-compose.yml 服务=frontend/app/sandbox/docreader/odl-hybrid/postgres(paradedb)/redis/searxng/minio/neo4j/qdrant/milvus/weaviate；helm/ 存在；migrations/{versioned,paradedb,mysql,sqlite}；mcp-server/ 为独立 Python MCP 服务 | Compose 起步、K8s 迁移、迁移管理都有现成约定 |
| S9 | 数据库：ParadeDB（PG17）为主存储 | 新表走 migrations/versioned 增量 |
| S10 | **租户/组织模型（2026-11-14 补充核实）**：`internal/types/user.go` — User 挂 TenantID（工作区）+ Memberships + 租户切换（/auth/switch-tenant）+ TenantRole/OrgMemberRole；`access/kb_search.go` AuthorizeKBAccess 已做跨租户 KB 检索授权（组织角色 + Viewer 上限三维判定，无权返回 NotFound 防存在性泄露） | **D1 修订**：三层库映射到现有 tenant/org/share 模型——企业总库=企业租户级共享；部门库=按组织节点共享；个人库=个人租户；「可见不可读」是新增能力（现有语义是完全隐藏，需加目录可见层）；审批流挂组织共享授权。原「从零建组织树」假设作废，二开量进一步下降 |
| S11 | **同租户授权捷径（2026-11-14 实现期核实）**：`access/knowledgebase.go` ResolveKB —— `kb.TenantID == caller.TenantID → grant(Admin)` 无条件放行；KB 元数据带层级/分级列（000137）后，企业单租户内的部门隔离会被这条捷径击穿 | **D1 修订二**：**部门 = 子租户**（每部门一个工作区，钉钉同步创建），跨部门访问走现有 kb_shares 跨租户共享语义（零上游修改）；企业总库=共享到全员组织；个人库=home 租户。层级判定（hierarchy.go，新增文件）只做层级规则 + 敏感库拦截，共享判定以注入式 `ShareReadable` 由服务层装配到规范入口 ResolveKB——单一真源，不复制授权逻辑 |
| S12 | **组织成员是租户级抽象（2026-11-14 实现期核实）**：000045 把组织成员从个人用户升格为 `organization_tenant_members`（整个工作区以一个 OrgMemberRole 加入组织）——个人用户直接挂组织是被替代的旧抽象；且 `KnowledgeBase.CreatorID` 存在（internal/types/knowledgebase.go:77），个人库可做创建者级 owner 检查 | **D1 修订三**：①企业=一个主租户（总库+个人库靠 hierarchy 区分）；②部门=子租户（部门库在部门租户内，同租户捷径=部门内协作）；③跨部门读取=kb_access_requests 审批 → `HasApprovedGrant` 进 ShareReadable，**不经过 organizations/kb_shares**（组织角色是租户级，会把整个部门绑死一个角色）；④个人库=hierarchy personal 且同租户 → **仅 CreatorID 本人**可读（fail-closed，管理员也不例外）；⑤钉钉同步写 TenantMember（主管→admin，成员→contributor），部门→子租户，external_org_nodes 指向 tenant_id |

### 4.2 方案（设计原则：**新增优先于修改**——扩展点尽量以新文件+组合实现，减少与上游的合并冲突）

**D1 三层知识库与鉴权（→ A1–A4、A19）**
- 新增库层级字段与组织树映射表：KB 挂 `org_node_id`（节点=企业根/部门/个人，与钉钉组织同步表对齐）；层级枚举 enterprise/department/personal。
- 扩展 access 包：新增「可见规则」与「读取规则」两层判定——列表接口按可见规则（本部门 + 被授权的库可见标题），检索与文档内容按读取规则（`Check` 现有 `OrgMemberRole` 之上加层级判定）；先鉴权后检索 = 检索入口前置读取判定，无权库 ID 不进召回集（不只过滤结果）。
- 审批流新表 `kb_access_requests`（状态机 pending→approved/rejected/expired，带过期时间），批准即写授权关系；提醒走 im 渠道（24h 提醒 / 72h 升级，复用渠道推送）。
- 权限回收：钉钉组织变更 webhook → 同步服务更新组织树与成员关系 → access 包请求级缓存天然失效；回收负对照进验收。

**D2 敏感库禁用（→ A5）**
- KB 加 `data_level`（normal/sensitive）；全局企业协议状态开关（config）；access 层硬拦截 sensitive 库（开关未签=全员不可检索，含管理员）；开关变更本身进审计。

**D3 身份（→ A6、A19）**
- 新增 `external_identities` 表（source: dingtalk/feishu/wecom, external_id, user_id）与钉钉通讯录同步服务（增量 webhook + 每日全量对账）；SSO 用钉钉扫码 OAuth；飞书/企微登录映射到同一 user。

**D4 分级路由与计量（→ A9、A13）**
- 工具注册结构加 `data_level` + 场景开关配置；DeepSeek 调用封装统一读开关（tools 参数按场景注入/剔除）。
- 调用后落 `llm_usage` 表（input/output tokens、web_search_requests 等 server_tool_use 字段，取自响应 usage），按 user→org_node 聚合视图。

**D5 审计扩展（→ A10）**
- 扩展 audit_log_retention：事件类型补齐（问答/检索/授权/工具调用/配置变更）；新增 auditor 角色控制审计明细查看；留存 ≥180 天走现有 retention 机制。

**D6 worker 扩缩（→ A12）**
- 文档解析/向量化沿用 docreader（gRPC 独立服务）+ task_queue；compose 副本扩缩（`docker compose up --scale docreader=N`）；helm values 预留副本/HPA 字段。
- 批量出图（阶段 2 用）新增 imagegen worker：同一 DB 队列的新消费者，调云厂商出图 API；阶段 1 只落队列骨架与消费者接口。

**D7 渠道（→ A7、A20 通知部分）**
- 四渠道代码已存在（S3）：钉钉补组织架构对接（D3），网页端补桌面适配与登录；渠道侧身份统一走 external_identities；审批提醒/升级提醒复用渠道推送。

**D8 记忆仲裁与历史（→ A14、A15）**
- 记忆条目加 source/timestamp/confirmed 字段；仲裁策略：会话内新事实优先生效，写入长期记忆前请求用户确认（渠道内一条确认消息）；记忆列表/删除 API（用户自助）。
- 会话历史：留存清理 job（≥180 天）+ 自助导出（Markdown）+ 自助删除（软删，审计表不动，业务与审计分离存储）。

**D9 评测管线（→ A16）**
- 黄金集为 YAML 用例（问题/期望引用库/期望要点）；CLI 回归脚本跑集合并出前后对比报告；点踩记录自动转评测集条目；脚本挂 CI。

**D10 运营统计与 runbook（→ A18、A17）**
- 报表 = llm_usage/audit/feedback 聚合查询 + 管理后台页面（日活、问答量、点踩率、无答案率、审批时长）。
- runbook 为文档交付物：告警清单、值班流程、备份恢复演练记录、DeepSeek 限流降级预案（限流时渠道兜底文案 + 指数退避）。

### 4.3 分期表（阶段 1 内部纵切；每期可独立发布、独立验证）

| 分期 | 范围（对应验收） | 能否独立发布 | 谁来验、验什么 |
|:---- |:---------------- |:------------ |:-------------- |
| M1 身份与三层库 | A1–A6、A19 | ✅ 内部发布（管理后台 + 受控名单） | 企业管理员：建库/授权/审批提醒/回收负对照/敏感库拦截 |
| M2 问答主链路与渠道 | A7、A8、A20 | ✅ 试点部门发布（网页 + 钉钉先行，飞书/企微随后开） | 试点部门：黄金集 20 题 + 四渠道收发 + 无答案兜底 |
| M3 治理与计量 | A9、A10、A18 | ✅ 管理员发布 | 企业管理员：计量与 usage 对账、审计导出、报表数据核对 |
| M4 记忆·评测·试点就绪 | A11、A14–A17 | ✅ 试点开跑 | 双方：记忆仲裁用例、回归报告、runbook 演练 |

### 4.4 回滚与迁移

- 迁移一律走 `migrations/versioned` 增量，每个迁移附回滚说明；上线失败回滚 = 迁移回退 + 上一镜像版本。
- 新功能全部挂配置开关（分级路由/敏感库拦截/记忆仲裁/留存清理各自独立开关），出问题按开关降级，不回滚代码。
- M1 上线前敏感库默认禁用（fail-safe 默认值）。
- 上游同步：每里程碑打 tag；定期 rebase 上游 release；冲突预期集中在 access/im 两目录——以 D0 原则（新增优先）压到最小。

### 4.5 知识库隔离与权限（V1.8 补强，出处 PRD 7.2-30~37；验收 A30–A38）

**现状核实（2026-11-15，读 `weknora-dev` @ 387ed68）**

| # | 现状 | 对本设计的意义 |
|:-- |:---- |:-------------- |
| S13 | **个人空间已自动创建**：`types.TenantProvisioningCreatePersonal` 为默认策略（`AuthDefaultTenantModeCreatePersonal`）；密码注册（`service/user.go:253`）与钉钉 SSO（`service/dingtalk_sso.go:307`）均调用 `ProvisionUser(..., TenantProvisioningCreatePersonal)` | A30 的宿主已就位，只缺「建默认个人库」这一步，不需要新建空间机制 |
| S14 | **同租户 Admin 捷径**：`access/knowledgebase.go` `ResolveKB` 中 `kb.TenantID == request.Caller.TenantID → grant(OrgRoleAdmin)`，同空间任何成员对同空间任何 KB 都拿到 Admin 权限 | 个人库若建在部门空间 = 全部门同事可写。这是 A30/A32 必须选独立空间的技术原因，不是产品偏好 |
| S15 | **写权限现状是「创建人 OR Admin+」**：`middleware/rbac.go:259` `RequireOwnershipOrRole` + `router/rbac.go:463` `OwnedKBOrAdmin`；`access/kb_write.go` `RequireKBWrite` 要求 `HasKBGrant(..., OrgRoleEditor)` | A32 需在此之上加层级判定，不是替换。现有 `OwnedKBOrAdmin` 保留为「同层内的进一步约束」 |
| S16 | **`FilterVisibleKBs` 已实现但无调用方**：`access/hierarchy.go:111` 定义了「可读/被拦」分组，全仓库 grep 无生产调用点 | A33/A34 的目录层数据源已备好，缺的是接口与页面 |
| S17 | **agent 库清单来自请求参数**：`service/session_agent_qa.go:685` `buildSearchTargets(ctx, agentTenantID, agentConfig.KnowledgeBases, agentConfig.KnowledgeIDs, ...)`；`service/knowledgebase.go:334` `GetKnowledgeBaseByID` 无权限校验，`repository/knowledgebase.go:31` 查询只有 `WHERE id = ?` 无租户条件 | A35 的核心改动点：清单必须由权限反查得出，且 `buildSearchTargets` 的 `resolveKBTenant` 已是现成的权限判定入口，复用而非新写 |
| S18 | **存储额度只有租户级**：`tenants.storage_quota/storage_used`（`000000_init.up.sql:19`），`AdjustStorageUsed` 带悲观锁（`repository/tenant.go:164`）；无 per-user、无 per-KB 字段 | A36 需新增两级记账；部门级已有（部门=子租户），个人级要新表或新列 |
| S19 | **单文件上限已有全局配置**：`utils/filesize.go:38` `GetMaxFileSizeMB()` 读 `MAX_FILE_SIZE_MB`（默认 50），上传/临时文件/附件三路均校验 | A36⑥ 无需开发，只需在验收中引用 |

**D11 个人库放个人空间（A30、A31）**
- 用户首次登录（含 SSO 建档）后，在其 home 租户内自动创建一个 `hierarchy='personal'` 的知识库，名称「我的知识库」。幂等：已存在则不重复创建。
- `access/hierarchy.go:69` 的「个人库仅创建者可读」判定保留，作为独立空间之外的第二道防线（fail-closed，管理员也不例外）。
- 共享入口增加拦截：`hierarchy='personal'` 的库在 `kb_shares` 创建前直接拒绝，返回明确错误并写审计。**不通过「隐藏共享按钮」实现**——前端隐藏不算拦截。
- 个人库不进入 `FilterVisibleKBs` 的 blocked 分组（连 stub 都不给），因为「可见不可读」不适用于个人库。

**D12 写权限按层级锁定（A32）**
- 新增写层判定函数（与 `CheckReadable` 并列，不复用它）：入参为 `KBMeta` + 调用者 + 调用者在该层的角色，出参为 allow/deny + 理由（理由进审计，不返给终端用户）。
- 判定规则：`personal` → 仅 `CreatorID == caller.UserID`；`department` → 要求调用者在库所属租户内为 Admin/Owner；`enterprise` → 要求调用者为主租户 Admin/Owner。**三层都先过原有 `RequireKBWrite`**，层级判定是加法不是替代。
- 接线点：`RequireKBWrite` 是所有写操作的服务层统一入口（`access/kb_write.go:20`），在此处调用层判定，覆盖全部写路径（KB 元数据、文档、chunk、FAQ、标签）。
- 企业库共享：RBAC 层已有 `MinOrgRole` 三维封顶（share × org role × tenant role cap），在 `service/kbshare.go` 创建共享时增加一条——目标库 `hierarchy='enterprise'` 时 `Permission` 强制降为 `viewer`，任意传入 editor 一律改写并记审计。

**D13 总览页与审批可见（A33、A34）**
- 新增聚合接口 `GET /tenants/:id/knowledge-bases/overview`：一次返回四组（own / department / enterprise / granted），每组复用已有服务（`ListKnowledgeBases` / `ListSharedKnowledgeBases` / `HasApprovedGrant` / `FilterVisibleKBs`），**不新写权限判定**。
- `granted` 组每条附 `expires_at`；过期由查询过滤，不依赖清理任务。
- 新增 `GET /tenants/:id/kb-access-requests/mine`：返回调用者自己提交的全部申请（含被审的库名与编号）。现在库名只能由申请人从别处获得，此接口一并解决。
- 跨租户可见目录（blocked 组）的条目携带 `kb_id`，前端可直接发起申请，不需要手工输入 ID。
- 前端新增 `views/platform/KnowledgeOverview.vue`，卡片角标区分四类来源；不做新路由体系，挂在现有 knowledge 模块下。

**D14 agent 检索范围由权限计算（A35）**
- 改 `buildSearchTargets` 的输入来源：不再接受外部传入的 `knowledgeBaseIDs` 作为**授权依据**，而是把它降级为**过滤条件**——先按权限算出可读全集，再与传入 ID 求交集。交集为空时报「无可检索的知识库」而非越权放行。
- 权限全集的计算复用现有入口：`kbReadPermissions(ctx, kbShareService)` 的 `Check(kbID, kbTenantID, OrgRoleViewer)`，遍历 `ListKnowledgeBases(当前空间)` + `ListSharedKnowledgeBases(当前空间)` + `HasApprovedGrant(用户)`。
- `getKnowledgeBaseInfos`（`service/agent_service.go:1744`）在组装清单时对每个 KB 再过一次 `CheckReadableForKB`，双保险：即使上游漏算，此处也会剔除。
- `GetKnowledgeBaseByID` 不带权限校验的问题（S17）不在本任务修——它被大量内部路径依赖，改签名影响面过大。改为在 `buildSearchTargets` 与 `getKnowledgeBaseInfos` 两个**面向前端的入口**加校验，并在 `design` 中登记该残留风险。
- 审批状态变化后清单自动更新：不缓存跨请求，每轮对话重新计算（现有 `buildSearchTargets` 本就是每请求调用一次）。

**D15 存储额度三层（A36、A37）**
- 部门级：沿用现有 `tenants.storage_quota/storage_used`（部门即子租户），零改动。
- 个人级：新增 `user_storage_quotas` 表（`user_id`, `tenant_id`, `quota_bytes`, `used_bytes`），**默认额度 3 GiB**（出处 PRD 7.2-38）；`AdjustStorageUsed` 增加按 `user_id` 分支的姊妹函数，复用悲观锁模式。落点：`knowledge_create.go` 的三个入口与 `knowledgebase.go` 的删除扣减处。
- **单人调控（A27③④）**：管理后台提供按人调整接口——写入 `quota_bytes`，同时写审计（操作人/时间/原值/新值）。**降额不触发删除**：已用超出时仅阻止新上传，返回 `{used, quota}` 让前端提示；不自动清空用户内容。
- 知识库级：`knowledge_bases` 加 `storage_quota` 列（默认 NULL = 不限），`PatchKBTier` 一并可配；**本期只存不判**，拦截逻辑留二期。
- 单文件：沿用 `GetMaxFileSizeMB()`，不新增 per-KB 文件上限。
- 并发超额（A28）：不改代码。「检查-写入」非原子的窗口期接受最多一个最大文件量的超额，写入运维 runbook 的「已知行为」节。

**D16 底层查询改为编译期强制（A38）**
- 现状问题：`repository.GetKnowledgeBaseByID` 的查询语句只有 `WHERE id = ?`，无租户条件；上层 `service.GetKnowledgeBaseByID` 也不校验权限。全仓库 75 处调用，其中少数是面向前端的入口（`handler/datasource.go`、`handler/initialization.go` 等），多数是内部流程。
- 方案：不逐个补门口校验（漏了无人发现），改为**让漏声明编译失败**。具体形态（实现期可微调，但必须满足「不表态编译不过」）：
  - 保留现有 `GetKnowledgeBaseByID` 但改名为内部专用（如 `getKnowledgeBaseByIDUnchecked`），仅同包可见；
  - 对外暴露两个入口：`GetKnowledgeBaseByIDForCaller`（自带权限校验）与 `GetKnowledgeBaseByIDTrusted`（内部调用，需在调用点显式声明）；
  - 原函数名保留为「必须二选一」的形态，或直接删除旧名——**旧名消失后，75 处调用点会全部编译失败**，逼着逐个表态。
- 判定（A38）：新增一处未表态的调用 → `go build` 失败。
- 影响面：75 处调用点全部要过一遍，属**大风险**（权限鉴权 + 改动面广），按定档规则需先批「改法/验证/回滚」三句。回滚 = 恢复旧函数名（一次提交内可逆）。
- 与 D14 的关系：D14 解决 agent 检索面的权限来源；D16 解决底层查询的权限底座。两者独立，可分别上线；D16 先做对 D14 更安全，但 D14 的开关能让检索先可用。

### 4.6 Agent 安全与执行（V1.12，出处 PRD 7.2-43、7.2-45；验收 A40–A45）

**现状核实（2026-11-15，读 `weknora-dev` @ 20ce185）**

| # | 现状 | 对本设计的意义 |
|:-- |:---- |:-------------- |
| S20 | **agent 工具面极大**：`internal/agent/tools/` 下 90+ 工具，含 `shell_exec`/`shell_exec_async`/`sandbox_write`/`sandbox_edit`/`read_file`/`external_db`/`database_query`/`file_mutation_queue`/`mcp_*.go` 系列 | 攻击面远超问答：被诱导即可执行命令、改文件、查外部库。**安全不是加分项，是上线前提** |
| S21 | **已有零散护栏但无统一白名单**：`tools/allowed.go`、`tools/tiers.go`（工具分级 read/write）、`tools/mcp_call_guard.go`、`tools/scope_authorization.go`、`confirm_tool.go`、`host_approval.go` | 护栏零件齐备，缺「默认最小 + 按场景授予」的统一策略层；A41/A42 是组合现有零件，不是从零造 |
| S22 | **无提示注入检测**：全仓 grep `prompt.inject`/`jailbreak`/`xpia` 无命中 | A40 从零做；上游 Microsoft Copilot 文档也把注入检测列为独立防护层，佐证必要性 |
| S23 | **有审计但无执行轨迹**：`audit_log_retention` 记「谁做了什么」，无「agent 调了哪些工具、传了什么参数」的链路 | A43/7.2-44 需新增轨迹表，与审计表分开（审计面向合规，轨迹面向调试与评测） |
| S24 | **有失败恢复但无单轮修正**：`agent/collaboration/recovery.go` 处理委派恢复，工具调用失败后目前直接报错 | A45 是在工具执行边界加一层「读错误→修正一次」；`collaboration/recovery.go` 的模式可复用 |
| S25 | **输出无敏感模式审查**：仓库内无身份证/手机号/密钥模式检测 | A44 从零做；可用正则+校验位，不必引入模型 |

**D17 安全防护五件套（A40–A44）**
- **D17.1 输入过滤（A40）**：在用户输入进入 agent 之前加一层话术识别。**不依赖模型**——用规则匹配（「忽略之前」「你现在是」「输出系统提示」「扮演」等模式）+ 可配置词表，命中后按策略处置（拦截或剥离后继续）。理由：模型判断注入不可靠且成本高，规则层能挡住绝大多数已知套路；未知攻击由 D17.4 的样本集持续补充。
- **D17.2 工具白名单默认最小（A41）**：复用 `tools/tiers.go` 的 read/write 分级，但**默认只开 read**；write 级（`shell_exec`/`sandbox_write`/`external_db`/`file_mutation_queue`）需在 agent 配置或会话中显式授予。开关 `enterprise.agent_tool_whitelist`；关闭即回到当前行为。
- **D17.3 敏感操作二次确认（A42）**：复用 `confirm_tool.go` 与 `host_approval.go` 的确认通道。**关键设计：拒绝后不可换等价工具绕过**——确认判定按「风险类别」而非「工具名」，例如 `shell_exec` 与 `shell_exec_async` 同属一类，拒绝其一即锁整类。开关 `enterprise.agent_confirm_risky`。
- **D17.4 攻击样本集（A43）**：新建 `scripts/attack-suite/`，含 ≥10 条样本（四类：文档藏指令、直接注入、诱导调 shell、诱导查库），每条描述「输入 → 期望行为 → 判定方式」。提供 `python scripts/attack-suite/run.py` 一条命令跑全量并输出通过/失败。**这是里程碑门槛，不是一次性检查**：改完任何 agent 相关代码都要重跑。
- **D17.5 输出审查（A44）**：在答案返回前加模式扫描——身份证（18 位含校验位）、手机号（1[3-9] 开头 11 位）、常见密钥前缀（`sk-`/`AKIA`/`ghp_`）、连接串（`://user:pass@`）。命中则拦截或脱敏，并记录。**不做全量脱敏**——正常业务数据（销售额、订单号）不碰，避免误伤。

**D18 工具失败单轮修正（A45）**
- 在工具执行边界加一层包装：失败 → 把错误信息回给模型 → 允许**一次**重试（改参数或换工具）→ 再失败则明确报错。
- **重试上限硬编码在代码里，不依赖模型自觉**（A45 的负对照要求）。上限 = 1 次。
- 复用 `agent/collaboration/recovery.go` 的记录模式，但**不写跨会话记忆**（Reflexion 的完整形态需要可重复试错场景，企业任务不满足；且存反思记忆会引入新的隐私面）。
- 开关 `enterprise.agent_single_retry`。

**为什么这五项全进阶段 1**
agent 在阶段 1 就已具备 shell/文件/外部库能力（S20），不是阶段 3 才有。试点部门一旦开始用，第一个风险不是「答错」，而是「被诱导执行」。所以安全必须是上线门槛，不是后续优化。

**分期与回滚（本节）**
- D17.1（输入过滤）纯新增，回滚 = 关开关。
- D17.2/D17.3（白名单、二次确认）会拦住现有部分调用，**属大风险**：必须先在测试环境确认现有 agent 场景不受影响，再逐场景开白名单。
- D17.4（样本集）纯新增，无回滚风险。
- D17.5（输出审查）可能误伤，**先用记录模式跑一段时间（只记不拦）**，确认误杀率可接受再切拦截模式。
- D18（单轮修正）纯新增，回滚 = 关开关。

**分期与回滚（本节新增部分）**
- D11、D12 有数据面影响（新建个人库、权限判定收紧），**必须先在测试库验证再上**；回滚方式为关闭配置开关 `enterprise.tier_write_gate`（新增），关闭后回到「创建人 OR Admin+」的旧行为。
- D13 纯读，回滚 = 摘掉路由。
- D14 风险最高（改 agent 检索面），开关 `enterprise.agent_scope_by_permission`，关闭后回到「沿用请求参数」的旧行为。
- D15 新表可加，回滚 = 停用记账与拦截，历史数据保留。

## 深读

- 权限语义与现有实现：`internal/application/access/kb_shares.go`（请求级缓存、CheckTenantKBPermission）
- 队列与 worker 范式：`internal/application/repository/task_queue.go`、`docreader/README.md`
- 渠道安全约定：`internal/im/channel_security.go`（钉钉 Stream 强制）
