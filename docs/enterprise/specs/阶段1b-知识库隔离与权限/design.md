# design：知识库隔离与权限（阶段 1b）

状态：草稿　档位：C　来源 PRD：企业agent平台-PRD.md（7.2-30~39）

> 本 spec 是阶段 1 的第二份，从「阶段1-底座与知识问答」拆出。
> 拆出原因：该 spec 任务数达 48 项，超出 TierSpec 的 40 条上限，按主题纵切。
> 依赖：阶段 1a 的租户模型、access 包、审计与租户角色体系（均已实现）。
> 关联：本文的 S13–S19 与基座 spec 的 S1–S12 是**同一次代码核实的延续**，编号不重复。

## 1 背景

阶段 1a 交付后，知识库已能按三层（企业/部门/个人）建库与判定读取，但**写入权限与隔离边界仍未收口**：

- 个人库若建在部门空间，同空间成员会被「同租户 = Admin」捷径默认可读可写（S14）
- 写权限现状是「创建人 OR Admin+」，不区分层级
- 「可见不可读」的目录层函数（`FilterVisibleKBs`）已实现但无调用方
- agent 的可检索库清单来自请求参数，不受权限约束
- 存储额度只有租户级

## 2 范围

**做什么**：个人库独立空间与禁止共享、读写权限按层级锁定、知识库总览页、审批结果可见、agent 检索范围由权限计算、存储额度三层粒度、并发超额已知行为、底层查询编译期强制。

**不做什么**：阶段 1a 已交付的三层建库与读取判定不改（只在其上加写层与目录层）；不做跨租户的数据迁移工具；不做个人库的共享白名单例外。

## 3 验收标准

（逐条见 `requirements.md`；本节只给索引）

| 编号 | 一句话 |
|:---- |:------ |
| A30 | 个人库归属个人独立空间 |
| A31 | 个人库禁止共享 |
| A32 | 读写权限按层级锁定 |
| A33 | 知识库总览页 |
| A34 | 审批结果对申请人可见 |
| A35 | agent 检索范围由权限计算 |
| A36 | 存储额度三层粒度（含 3 GiB 默认与单人调控） |
| A37 | 并发超额为已知行为（文档交付） |
| A38 | 知识库底层查询强制表态 |
| A39 | 知识资产至少一路端到端可用 |

## 4 现状与方案

### 4.1 现状核实（2026-11-15，读 `weknora-dev` @ 387ed68）

| # | 现状 | 对本设计的意义 |
|:-- |:---- |:-------------- |
| S13 | **个人空间已自动创建**：`types.TenantProvisioningCreatePersonal` 为默认策略（`AuthDefaultTenantModeCreatePersonal`）；密码注册（`service/user.go:253`）与钉钉 SSO（`service/dingtalk_sso.go:307`）均调用 `ProvisionUser(..., TenantProvisioningCreatePersonal)` | A30 的宿主已就位，只缺「建默认个人库」这一步，不需要新建空间机制 |
| S14 | **同租户 Admin 捷径**：`access/knowledgebase.go` `ResolveKB` 中 `kb.TenantID == request.Caller.TenantID → grant(OrgRoleAdmin)`，同空间任何成员对同空间任何 KB 都拿到 Admin 权限 | 个人库若建在部门空间 = 全部门同事可写。这是 A30/A32 必须选独立空间的技术原因，不是产品偏好 |
| S15 | **写权限现状是「创建人 OR Admin+」**：`middleware/rbac.go:259` `RequireOwnershipOrRole` + `router/rbac.go:463` `OwnedKBOrAdmin`；`access/kb_write.go` `RequireKBWrite` 要求 `HasKBGrant(..., OrgRoleEditor)` | A32 需在此之上加层级判定，不是替换。现有 `OwnedKBOrAdmin` 保留为「同层内的进一步约束」 |
| S16 | **`FilterVisibleKBs` 已实现但无调用方**：`access/hierarchy.go:111` 定义了「可读/被拦」分组，全仓库 grep 无生产调用点 | A33/A34 的目录层数据源已备好，缺的是接口与页面 |
| S17 | **agent 库清单来自请求参数**：`service/session_agent_qa.go:685` `buildSearchTargets(ctx, agentTenantID, agentConfig.KnowledgeBases, agentConfig.KnowledgeIDs, ...)`；`service/knowledgebase.go:334` `GetKnowledgeBaseByID` 无权限校验，`repository/knowledgebase.go:31` 查询只有 `WHERE id = ?` 无租户条件 | A35 的核心改动点：清单必须由权限反查得出，且 `buildSearchTargets` 的 `resolveKBTenant` 已是现成的权限判定入口，复用而非新写 |
| S18 | **存储额度只有租户级**：`tenants.storage_quota/storage_used`（`000000_init.up.sql:19`），`AdjustStorageUsed` 带悲观锁（`repository/tenant.go:164`）；无 per-user、无 per-KB 字段 | A36 需新增两级记账；部门级已有（部门=子租户），个人级要新表或新列 |
| S19 | **单文件上限已有全局配置**：`utils/filesize.go:38` `GetMaxFileSizeMB()` 读 `MAX_FILE_SIZE_MB`（默认 50），上传/临时文件/附件三路均校验 | A36 无需开发，只需在验收中引用 |

### 4.2 方案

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
- **实现注记（任务33，2026-11-16）**：写判定落在 `(*knowledgeBaseService).CheckWritableForKB`，**先过 `EnterpriseGates.CheckReadable` 再叠加层级写角色**，因此保证「写 ⊆ 读」，不会出现「搜不到却能改」；反过来「能搜到但改不了」是设计（普通成员/共享 editor 只读）。接线三处：① `KBAccessWrite` 中间件（覆盖 KB 元数据 update/delete、上传、FAQ、标签等 HTTP 写路由，并把 checker 注入下游 context）；② `access.RequireKBWrite` 读取 context 中的 checker（覆盖服务层写路径）；③ `kbWritableIDs` 在 API key scope / TenantRole 前置之后叠加层级判定（agent wiki 写工具与 HTTP 写权限一致）。`WithKBTaskWrite` 的 **task grant 明确豁免**（数据源同步/文档提取/自动标签/FAQ worker 不被误伤）。开关 `enterprise.tier_write_gate` 默认开，关闭回到「创建人 OR Admin+」。
- **实现注记（任务34，2026-11-16）**：企业库共享的 viewer 强制落在 `service/kbshare.go` 的 `ShareKnowledgeBase`（含 upsert 历史行）与 `UpdateSharePermission`，统一先把请求权限算成 effective 再鉴权/落库；被改写时额外落 `kb.share_permission_forced` 审计（requested/effective/operation）。`handler/knowledgebase.go` 的详情响应新增 `hierarchy`（tier meta 读取，失败则省略），前端 `KBShareSettings.vue` 据此只在企业库提供「只读」。**viewer 是数据归一化，不是第二道授权门**：写不进去由任务33 的层级判定负责；规则生效前的历史 editor 行仍由层级门拒绝写，前端按只读展示。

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
- `GetKnowledgeBaseByID` 不带权限校验的问题（S17）由 D16 单独解决——它被大量内部路径依赖，不能在此顺手改。
- 审批状态变化后清单自动更新：不缓存跨请求，每轮对话重新计算（现有 `buildSearchTargets` 本就是每请求调用一次）。

**D15 存储额度三层（A36、A37）**
- 部门级：沿用现有 `tenants.storage_quota/storage_used`（部门即子租户），零改动。
- 个人级：新增 `user_storage_quotas` 表（`user_id`, `tenant_id`, `quota_bytes`, `used_bytes`），**默认额度 3 GiB**（出处 PRD 7.2-38）；`AdjustStorageUsed` 增加按 `user_id` 分支的姊妹函数，复用悲观锁模式。落点：`knowledge_create.go` 的三个入口与 `knowledgebase.go` 的删除扣减处。
- **单人调控（A36③④）**：管理后台提供按人调整接口——写入 `quota_bytes`，同时写审计（操作人/时间/原值/新值）。**降额不触发删除**：已用超出时仅阻止新上传，返回 `{used, quota}` 让前端提示；不自动清空用户内容。
- 知识库级：`knowledge_bases` 加 `storage_quota` 列（默认 NULL = 不限），`PatchKBTier` 一并可配；**本期只存不判**，拦截逻辑留二期。
- 单文件：沿用 `GetMaxFileSizeMB()`，不新增 per-KB 文件上限。
- 并发超额（A37）：不改代码。「检查-写入」非原子的窗口期接受最多一个最大文件量的超额，写入运维 runbook 的「已知行为」节。
- **实现注记（任务36，2026-11-16）**：个人额度落在独立的 `UserStorageQuotaService`（表主键 `user_id`，`tenant_id` 记录归属；`SELECT ... FOR UPDATE` 悲观锁，负值夹 0），而不是给 `tenantRepo.AdjustStorageUsed` 加 user 分支——签到/解析/删除/后台调控共用同一把锁与同一套错误语义。`quota_bytes=0` 表示禁止继续上传（不是不限）。记账发生在解析/索引完成后，删除按已记录 `StorageSize` 回退；降额只改 `quota_bytes`，不触碰 `used_bytes` 与内容行。MySQL DDL 已写（`migrations/mysql/000060`，与 SQLite/PG 等价），但 `DB_DRIVER=mysql` 尚未接线。
- **实现注记（任务37，2026-11-16）**：库级上限落在 `knowledge_bases.storage_quota`（BIGINT NULL=不限，迁移 `versioned/000153`、`sqlite/000061`、`mysql/000061`）。写入入口是 `PatchKBTier`：`storage_quota` 省略=不改，`clear_storage_quota=true`=恢复不限，负数或两者同时传会被拒；审计记有效值（字节数或 `unlimited`）。`types.KnowledgeBase` 同步暴露该字段供详情回显。**本期不读该列做任何上传/记账判定**（单测以 0 上限验证上传门仍放行），拦截逻辑留二期。单文件上限继续用 `utils.GetMaxFileSizeMB()`，未新增 per-KB 文件上限。

**D16 底层查询改为编译期强制（A38）**
- 现状问题：`repository.GetKnowledgeBaseByID` 的查询语句只有 `WHERE id = ?`，无租户条件；上层 `service.GetKnowledgeBaseByID` 也不校验权限。全仓库 75 处调用，其中少数是面向前端的入口（`handler/datasource.go`、`handler/initialization.go` 等），多数是内部流程。
- 方案：不逐个补门口校验（漏了无人发现），改为**让漏声明编译失败**。具体形态（实现期可微调，但必须满足「不表态编译不过」）：
  - 保留现有 `GetKnowledgeBaseByID` 但改名为内部专用（如 `getKnowledgeBaseByIDUnchecked`），仅同包可见；
  - 对外暴露两个入口：`GetKnowledgeBaseByIDForCaller`（自带权限校验）与 `GetKnowledgeBaseByIDTrusted`（内部调用，需在调用点显式声明）；
  - 原函数名保留为「必须二选一」的形态，或直接删除旧名——**旧名消失后，75 处调用点会全部编译失败**，逼着逐个表态。
- 判定（A38）：新增一处未表态的调用 → `go build` 失败。
- 影响面：75 处调用点全部要过一遍，属**大风险**（权限鉴权 + 改动面广），按定档规则需先批「改法/验证/回滚」三句。回滚 = 恢复旧函数名（一次提交内可逆）。
- 与 D14 的关系：D14 解决 agent 检索面的权限来源；D16 解决底层查询的权限底座。两者独立，可分别上线；D16 先做对 D14 更安全，但 D14 的开关能让检索先可用。

**D19 品牌改名与开源致谢（A46、A47）**
- 登录页只保留中性项目名（风帆），不出现 WeKnora 标识或 Tencent/WeKnora 链接；WeKnora 致谢、MIT 许可与 LICENSE 链接集中到「设置 → 系统信息」。
- 产品对外名称统一为「风帆」：页面标题/meta 随 locale 切换（`app.title`/`app.description`，`App.vue` 监听 locale 写入 `document.title` 与 meta description）；登录页项目名、内置助手名与描述走六语言；内置助手在 `config/builtin_agents.yaml` 的 i18n 名称同步（前端 `assistant.title` 是兜底显示名）。
- 构建产物：Makefile `BINARY_NAME=fengfan`；`frontend/package.json` name 改 `fengfan-web`；docker-compose 只改 `container_name`，**镜像名保持 `wechatopenai/weknora-*`**。
- **明确不做（风险登记，有意识取舍）**：
  - 不改 `go.mod` 模块路径 `github.com/Tencent/WeKnora`：全仓 2822 个 .go 文件引用（1282 非测试 + 1540 测试），上游当前落后 82 个提交，持续同步时改包名会永久抬高冲突解决成本；这是取舍，不是漏做。
  - 不改仓库目录名 `weknora-dev`：git worktree 需重建，收益低于成本。
  - 不改「关于/系统信息」的 WeKnora 致谢与 MIT 署名：MIT 许可要求保留版权与许可声明，不可去除。
  - 不改 WeKnoraCloud / WeKnora CLI / WeKnora Skill 等上游接入名：它们是功能/服务名，不是本项目对外品牌，改名会破坏接入文档与上游兼容。
  - 不改镜像名：`wechatopenai/weknora-*` 是官方镜像，改名后拉不到。

**D20 主界面内页残留品牌清理与 logo 接入（A48）**
- **问题来源**：D19 只覆盖登录页与页面标题。主界面内页有两处用户可见残留：侧栏左上角 `components/menu.vue:6` 直接引用位图 `@/assets/img/weknora.png`（400×126，横排图文，含 WEKNORA 字样）；主区居中大标题 `createChat.title` 六语言全为「Hi，我是 WeKnora…」。前者是**资产层**残留（改文案清不掉），后者是**文案层**残留。
- **资产决策**：新增 `docs/brand/fengfan-mark.svg`（透明底、`currentColor` 描边），与 `fengfan-logo.svg`（深底方块版，用于 favicon/应用图标）共用同一路径数据。侧栏顶部是浅色背景，深底方块会突兀，故此处用透明底版。
- **形态决策**：用户 2026-11-16 22:36 明确选 **A 方案——只放图形、不带文字**（原位置是图文横排位图）。因此 logo 从 400×126 横排变成正方形，`.logo { width:108px; height:auto }` 会把高度撑到 108px，破坏 `.logo_row { height:39px }`；**必须同步改 CSS**（建议 `height:28px; width:auto`）。
- **主题适配**：`fengfan-mark.svg` 用 `currentColor`。浅色主题描边 `#0B2545`；深色主题必须改为浅色描边，否则深蓝线在深蓝底上消失。内联 SVG 才能继承 `color`，若用 `<img>` 需准备深浅两版或改用 CSS `filter`。
- **边界（不改清单）**：工具 ID `search_weknora_docs`/`read_weknora_doc`、`localStorage` key `WeKnora_*`/`weknora_current_kb`、JWT 声明 `aud=weknora`、环境变量 `WEKNORA_*`、`BUILTIN_WEKNORA_ASSISTANT_ID`、`go.mod` 模块路径、SystemInfo 致谢——理由同 D19，改了会坏功能或违反 MIT。
- **流程教训**：2026-11-16 曾误判「登录页仍有 WeKnora」，实为 `web/` 停在 19:30 旧构建、源码 21:32 才改。`web/` 是外挂目录（`internal/router/static.go` 的 `http.FileServer` 从磁盘读），**前端改完必须重建并同步 `web/`**，否则浏览器加载旧产物。此项写入任务 53 §53.4。

### 4.3 分期与回滚

- D11、D12 有数据面影响（新建个人库、权限判定收紧），**必须先在测试库验证再上**；回滚方式为关闭配置开关 `enterprise.tier_write_gate`（新增），关闭后回到「创建人 OR Admin+」的旧行为。
- D13 纯读，回滚 = 摘掉路由。
- D14 风险最高（改 agent 检索面），开关 `enterprise.agent_scope_by_permission`，关闭后回到「沿用请求参数」的旧行为。
- D15 新表可加，回滚 = 停用记账与拦截，历史数据保留。
- D16 回滚 = 恢复旧函数名（一次提交内可逆）。
- D19 纯展示/构建改名的回滚 = 恢复旧文案、`BINARY_NAME`、包名与容器名；不涉及数据与接口，回滚无数据影响。不改 Go 模块路径与镜像名是刻意约束，回滚不涉及。

## 深读

- 权限语义与现有实现：`internal/application/access/kb_shares.go`（请求级缓存、CheckTenantKBPermission）
- 可见目录层：`internal/application/access/hierarchy.go`
- 写权限入口：`internal/application/access/kb_write.go`
- 基座 spec 的现状核实（S1–S12）：`../阶段1-底座与知识问答/design.md`
