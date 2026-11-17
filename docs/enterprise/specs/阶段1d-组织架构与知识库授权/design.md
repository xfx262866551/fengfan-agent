# design：组织架构与知识库授权（阶段 1d）

状态：草稿　档位：C　对应 requirements A49–A60

## 1 现状核实（S 系列）

### S1 租户模型

`tenants` 表现有 `parent_id bigint`（迁移 000149）与 `idx_tenants_parent_id` 索引。
**字段和索引都在，但没有任何代码按 parent_id 做层级判定，也没有界面能设置它。**
当前 8 个租户全部 `parent_id IS NULL`（已随测试数据清空归零）。

### S2 成员与角色

`tenant_members`：`(user_id, tenant_id, role, status, invited_by, joined_at)`，唯一索引 `(user_id, tenant_id)`。

`TenantRole` 现有 5 值：`owner / admin / contributor / viewer / auditor`（`internal/types/tenant_member.go:21-36`）。

**注意**：现有角色是**租户内**角色，没有"公司管理者"与"部门管理者"的区分。
两者都可映射到 `admin`，但判定时必须叠加「这个租户是根租户还是子租户」。

### S3 知识库层级

`knowledge_bases.hierarchy varchar(16) not null default 'department'`（迁移 000137），
取值 `personal / department / enterprise`（`internal/types/enterprise_kb.go:102-110`）。

**建库时没有任何代码设置 hierarchy**（`knowledgebase.go:157 CreateKnowledgeBase` 只设 TenantID 和 CreatorID），
所以现在建的库全部走默认值 `department` —— 这就是"公司库和部门库分不出来"的直接原因。

`SetKBTier` 接口存在（`service/kb_tier_admin.go:64`），但**没有 HTTP 路由暴露**，也没有界面。

### S4 检索链路

`buildSearchTargets`（`session_knowledge_qa.go:488`）已实现按权限算库清单：
```go
scopeByPermission := agentScopeEnabled(ctx, s.knowledgeBaseService)
```
开关 `enterprise.agent_scope_by_permission`（任务 35）。

检索执行 `searchByTargets`（`chat_pipeline/search.go:416`）**按库 ID 逐库检索**，
注释明确写着 `cross-tenant KBs backed by the same vector space` —— **架构本就支持跨租户**。

`HybridSearch`（`knowledgebase_search.go:183`）的注释：「`GetKnowledgeBaseByIDs` is intentionally tenant-agnostic」。

**结论：检索层不需要改，只需保证 `buildSearchTargets` 算得准。**

### S5 前端现状

| 组件 | 现状 |
|:-----|:-----|
| `settings/TenantMembers.vue` | 有成员列表、角色矩阵、邀请、审计标签页 —— **可复用** |
| `views/organization/OrganizationList.vue` | 完整的组织（共享空间）CRUD —— **本期不动** |
| `views/knowledge/KnowledgeBaseEditorModal.vue` | 建库弹窗，**无层级选择** |
| `components/KBShareSettings.vue` | 分享面板，**已能读 `hierarchy`** |
| 部门管理页 | **不存在** |
| 借调/分享界面 | **不存在** |
| 加入申请界面 | **不存在** |

### S6 无部门状态的现状

当前 `Register`（`service/user.go`）末尾会调 `PersonalKBProvisioner.EnsureDefaultPersonalKB` 自动建个人库，
并给新用户分配**独立租户**。这与"一人必属一个部门"直接矛盾，**必须改造**。

## 2 方案决策（D 系列）

### D1 租户层级：公司 = 根租户，部门 = 子租户

**决策**：复用 `tenants.parent_id`，不新建 departments 表。

- 公司：`parent_id IS NULL`，**全库有且仅有 1 条**
- 部门：`parent_id = 公司 id`
- 用户归属：`tenant_members.tenant_id` 指向**子租户**（部门）

**为什么不新建表**：现有 `tenant_member` / `hierarchy` / 权限判定全部围绕 tenant_id 建立，
新建表意味着所有查询都要加 join，改动面反而更大。

**约束落实**：
- 单一根租户：迁移加唯一部分索引 `CREATE UNIQUE INDEX ... ON tenants((1)) WHERE parent_id IS NULL`
- 禁止部门再挂部门（只支持两层）：应用层校验 `parent.parent_id IS NULL`

### D2 角色映射：公司管理者 / 部门管理者

**决策**：不新增角色值，用「角色 + 租户类型」组合判定。

| 业务概念 | 判定条件 |
|:---------|:---------|
| 公司管理者 | `tenant_members.role IN ('owner','admin')` AND 所在租户 `parent_id IS NULL` |
| 部门管理者 | `tenant_members.role IN ('owner','admin')` AND 所在租户 `parent_id IS NOT NULL` |
| 部门成员 | `role = 'contributor' or 'viewer'` AND 所在租户 `parent_id IS NOT NULL` |
| 无部门 | 在 `tenant_members` 中只有根租户的记录、或完全没有 active 记录 |

**为什么不新增角色值**：新增 `company_admin` / `dept_admin` 会与现有 5 个角色的权限矩阵冲突，
且所有既有权限检查都要改。组合判定只需在**判定入口**加一层，改动集中。

### D3 个人库：放在部门租户内，靠 hierarchy + creator 区分

**决策**：个人库的 `tenant_id` = 用户所属部门租户，`hierarchy = 'personal'`，`creator_id` = 用户。

**为什么不用独立租户**：用户要求「agent 无感查询所有有权限的库」，一个人若跨两个租户，
虽然检索层支持（S4），但个人库与部门库分属不同租户会让所有「部门内」的聚合查询都要跨租户 union，复杂度上升。
放在部门内更简单。

**必须同时修掉的漏洞**（S3 里 `ResolveKB` 的同租户 Admin 捷径）：
```
现状：kb.TenantID == caller.TenantID → grant(OrgRoleAdmin)     ← 会把别人的个人库给部门管理者
改为：若 kb.hierarchy == 'personal'，只有 kb.creator_id == caller.UserID 才授权
```

### D4 建库入口：按身份过滤，后端强制校验

**决策**：前端按身份显示选项，**后端独立校验**（前端过滤不作为安全边界）。

| 身份 | 可建 hierarchy |
|:-----|:---------------|
| 公司管理者 | `enterprise`、`personal` |
| 部门管理者 | `department`、`personal` |
| 普通成员 | `personal` |

**校验点**：`CreateKnowledgeBase` 里加 `hierarchy` 白名单校验，不匹配返回 403。

### D5 授权表：一张表承载借调、分享、再分配

**决策**：新建 `kb_access_grants`，统一承载三种授权来源。

```sql
CREATE TABLE kb_access_grants (
    id              varchar(36) PRIMARY KEY,
    kb_id           varchar(36) NOT NULL,
    -- 授权来源：borrow=借调, share=个人库分享, assign=借到本部门后的再分配
    grant_kind      varchar(16) NOT NULL,
    -- 授予对象（二选一）
    grantee_user_id varchar(36),
    grantee_tenant_id bigint,
    -- 权限级别：只读（本期只有这一种）
    access_level    varchar(16) NOT NULL DEFAULT 'read',
    -- 有效期：NULL 表示永久
    expires_at      timestamptz,
    -- 二次转授禁令：非 NULL 表示本授权来自另一条授权，禁止再转
    parent_grant_id varchar(36),
    -- 授权人 / 审批人
    granted_by      varchar(36) NOT NULL,
    approved_by     varchar(36),
    status          varchar(16) NOT NULL DEFAULT 'active',  -- active/revoked/expired
    created_at      timestamptz NOT NULL DEFAULT now(),
    revoked_at      timestamptz
);
```

**二次转授禁令的实现**：`parent_grant_id IS NOT NULL` 的授权，禁止再作为 `granted_by` 新建授权。

**为什么一张表**：三种来源在检索时的效果完全一样（"这个人能看这个库"），
分表会让 `buildSearchTargets` 要做三次 union。一张表一次查询搞定。

### D6 加入申请：新表

```sql
CREATE TABLE department_join_requests (
    id           varchar(36) PRIMARY KEY,
    user_id      varchar(36) NOT NULL,
    dept_tenant_id bigint NOT NULL,
    reason       text,
    status       varchar(16) NOT NULL DEFAULT 'pending',  -- pending/approved/rejected
    reviewed_by  varchar(36),
    reviewed_at  timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now()
);
```

**注意**：现有 `organization_join_requests` 是**共享空间**的，与部门无关，不动。

### D7 无部门状态：改造注册流程

**决策**：注册时**不再建租户、不再建个人库**，只建用户 + 一条待审批状态。

```
注册 → users 表建记录（tenant_id 先置为公司租户 id，仅作占位）
     → tenant_members 不建记录
     → 状态 = 无部门
     → 界面只显示申请页
```

**个人库何时建**：加入部门获批后，自动在该部门租户下建「我的知识库」。

**为什么 tenant_id 先置公司租户**：多数查询依赖 `tenant_id` 非空；
置为公司租户可以让用户读到"申请页"所需的最小数据，而业务 API 仍按 `tenant_members` 判定权限拦截。

### D8 部门停用：冻结语义

**决策**：`tenants.status = 'disabled'`，判定入口统一检查。

| 对象 | 停用后行为 |
|:-----|:-----------|
| 部门成员 | 权限判定直接返回无权限（等同无部门） |
| 部门的知识库 | `buildSearchTargets` 跳过；详情 API 返回 403（公司管理者除外） |
| 公司管理者 | 仍可读写（用于恢复） |

**恢复**：`status = 'active'`，上述行为自动还原（不删任何数据）。

### D9 前端：五个改动点

| # | 位置 | 改动 |
|:--|:-----|:-----|
| 1 | 设置 → **新增「部门管理」页** | 部门列表、新建、停用、指定管理者、待审批区 |
| 2 | 知识库列表页 | 分两区：「我的知识库」「可申请的部门库」 |
| 3 | 建库弹窗 | 加层级选择（按身份过滤） |
| 4 | 新增**借调/分享对话框** | 申请借调、分享个人库、审批 |
| 5 | 登录后路由守卫 | 无部门 → 强制跳转申请页 |

### D10 检索范围：补规则，不改架构

`buildSearchTargets` 的库清单来源改为：

```
有权限的库 =
    公司库（全公司可见，排除停用部门创建的）
  ∪ 本部门库（排除停用）
  ∪ 自己的个人库
  ∪ 借调来的（kb_access_grants: grantee_user_id = me AND status=active AND 未过期）
  ∪ 借到本部门后被分配给我的（grantee_user_id = me，parent_grant_id 非空）
  ∪ 别人分享给我的（grant_kind = 'share'）
  − 已停用部门的库（公司管理者除外）
```

### D11 模型归属：只有公司管理员配，全公司共用（A64 / PRD 7.2-52）

**问题**：`repository/model.go:29-31` 的查询条件是 `(tenant_id = ? OR is_builtin = true)`。
公司-部门结构建起来后，模型配在公司根租户，部门租户查不到 —— 表现为建库弹窗的
LLM/Embedding 下拉为空、知识库页提示"需要先在设置中配置模型信息"。

**决策**：把模型查询的租户口径从"当前租户"改为"公司根租户"，并收紧写入权限。

| 项 | 决策 |
|:---|:-----|
| 读 | 查询条件改为「`tenant_id = 公司根租户` OR `is_builtin = true`」 |
| 写 | 只有公司管理者可新增/修改/删除模型；部门管理者与员工 → 403 |
| 界面 | 部门与员工的设置里**不显示**"模型"分组；看不到也改不了 |
| 未配置 | 提问时报「请联系管理员配置模型」，不静默失败 |
| 内置兜底 | `is_builtin` 模型仍只有系统管理员可管 |

**为什么不让部门配**：用户定案（7.2-52）——部门配模型会让 key 扩散、成本算不清，
且部门管理员可能用个人 key 绕过公司管控。

**迁移影响**：现存的模型记录都在公司根租户下（任务 54 后只保留 1 个根租户），
无需数据迁移；只需改查询口径与写入校验。

### D12 走查补强：设管理者必须能选人（A61）

**问题**：任务 66 交付的部门管理页，设管理者是"输入员工用户 ID"文本框，管理员无法知道别人的 UUID。
实测必须手填 `0a012aad-b706-45a5-a708-1db85dd4d0a9` 才能生效。

**决策**：改为下拉选人（带搜索），显示姓名与邮箱，数据来自公司成员列表接口。

**为什么算缺陷而不算优化**：PRD 7.2-51① 明确写"从公司员工中选，选完即授予权限"，
裸 UUID 输入不满足该验收项，且实际上让功能不可用。

### D13 走查暴露的流程缺口（A62 / A63）

**A62 路径前缀**：阶段 1d 的 20 个前端接口全部漏写 `/api/v1` 前缀，请求打到 SPA 路由
返回 index.html（HTTP 200、内容是 HTML），前端解析失败。**为什么自动化没抓到**：
E2E 用 curl 手写了正确路径，`vite build` 不检查运行时未定义变量。

**流程决策**：每个前端批次交付前，**必须有一次真实浏览器点击验证**（打开页面、填表、
提交、看结果），不能只靠 curl 联调 + 构建通过。此条写入 A62④，作为验收硬门槛。

**A63 进程存活**：2026-11-17 16:29 后 18080 进程消失，日志无 panic/OOM/信号记录。
另发现启动必须显式加载 `.env`（否则 `unsupported database driver`），
此启动方式此前未写进文档，导致重启失败一次。

**流程决策**：部署步骤必须写成可复制的命令（含 `.env` 加载），并写入 runbook。

### D14 列表口径与权限门口径不一致（A65）

**问题**：`service/knowledgebase.go:415-418` 的 `ListKnowledgeBases` 只做
`repo.ListKnowledgeBasesByTenantID(ctx, 当前租户)`，**不经过权限门**。

结果是**权限门与列表口径两套逻辑分叉**：

| 路径 | 是否走权限门 | 公司库可见 |
|:-----|:-------------|:-----------|
| 按 ID 读详情 / 检索内容 | ✅ 走（`kb_tier_gate.go:276-283` 有公司库放行分支） | **可见**（实测 200） |
| 知识库列表 | ❌ 不走，只按 `tenant_id` 过滤 | **不可见**（实测缺失） |

所以部门员工「拿不到 ID 就永远进不去」——功能事实上不可用。

**决策**：列表改为「权限门聚合」，不再单纯按 tenant_id 过滤：

```
列表内容 =
    本租户的库（原有行为）
  ∪ 公司根租户下 hierarchy=enterprise 且未冻结的库
  ∪ 已生效的借调/分享授权指向的库（kb_access_grants）
  − 停用部门的库（公司管理者除外）
```

**实现要点**：
- 不要改成「全库扫一遍再逐个过权限门」——数据量大时不可接受，且容易漏判
- 用一个**有界的候选集**：本租户 + 根租户的 enterprise 库 + grants 表里指向我的库 ID
- 公司库要对公司管理者去重（他在根租户，本来就查得到）
- 列表只返回元数据；**内容读取继续走既有权限门**，不做第二个判定

**为什么这是缺陷不是新需求**：PRD 8-37 / 7.2-49① 已明确「公司库默认全公司可见」，
权限门也实现了，只是列表没接上，属实现不一致。

### D15 分享个人库的选人（A66）

复用任务 70 新增的 `GET /api/v1/tenants/company-members`，把
`DepartmentCatalogPanel.vue:80` 的裸 ID 输入框换成可搜索下拉。
与 D12 同一模式，不新增接口。

## 3 分期与回滚

### 3.1 分期

| 批 | 内容 | 可独立验证 |
|:---|:-----|:-----------|
| 1 | 迁移 + 部门 CRUD + 公司根租户约束（A49） | 建部门、查层级 |
| 2 | 部门管理者指定（A50）+ 加入申请审批（A51） | 指定管理者、审批通过 |
| 3 | 无部门状态 + 部门停用冻结（A52、A60） | 停用部门后原成员 403 |
| 4 | 建库层级入口 + 身份校验（A53）+ 审计（A54） | 三种身份建库 |
| 5 | 部门库列表可见（A55） | 员工能看到别部门库列表 |
| 6 | 借调申请审批 + 再分配 + 转授禁令（A56、A57） | 正负对照 |
| 7 | 个人库分享（A58） | 正负对照 |
| 8 | 检索范围补规则（A59） | 越权负对照 |
| 9 | 前端五处界面（D9） | 人工走查 |

**每批可独立上线并验证**，不必等全部做完。

### 3.2 回滚

| 改动 | 回滚方式 |
|:-----|:---------|
| 新表（`kb_access_grants`、`department_join_requests`） | 迁移有 down 脚本；不删表也可，功能开关关掉即不生效 |
| 注册流程改造（D7） | 开关 `enterprise.org_structure`，关闭后回到"注册即建租户"的旧行为 |
| 检索范围补规则（D10） | 复用任务 35 的开关 `enterprise.agent_scope_by_permission` |
| 部门停用冻结（D8） | 无独立开关；停用是显式操作，恢复即可 |
| 前端界面 | 按需隐藏入口；接口保留 |

**统一开关**：`enterprise.org_structure`（默认 false，试点验证通过后置 true）。
关闭时：注册走旧流程、部门管理页隐藏、建库层级固定为 personal（回到现状）。

### 3.3 数据迁移

**当前测试数据已清空**（2026-11-17 00:16），本 spec 不涉及历史数据迁移。

首次启用时需要一次性初始化：
1. 创建公司根租户（`parent_id IS NULL`）
2. 把现存的 `admin` 账号设为公司管理者
3. 其余账号保持"无部门"状态，等管理员审批

## 4 与既有实现的冲突清单

| 冲突点 | 现状 | 本 spec 处理 |
|:-------|:-----|:-------------|
| **注册即建租户** | `Register` 建独立租户 + 自动个人库 | 改为无部门状态（D7），开关控制 |
| **个人库禁止共享** | `ShareKnowledgeBase` 拒绝个人库（任务 32） | **改为允许本人分享**（A58），拒绝的是"被分享人再转" |
| **同租户 = Admin 捷径** | `ResolveKB` 里 `kb.TenantID == caller.TenantID` 直接给 Admin | 个人库必须先判 `creator_id`（D3） |
| **建库不设 hierarchy** | 全部走默认 `department` | 加白名单校验 + 显式设置（D4） |
| **`SetKBTier` 无路由** | 服务层有，HTTP 层没有 | 新增路由，仅公司管理者可调 |

## 5 大风险三句话（A49）

**改法**：复用 `tenants.parent_id` 表达公司-部门，不新建表；角色判定改为「角色 + 租户类型」组合；
注册流程改为无部门状态（开关 `enterprise.org_structure` 控制）；新增 `kb_access_grants` 承载借调/分享。

**验证**：A49–A60 逐条正负对照；两个部门 + 三个账号（公司管理员/部门A管理员/部门B员工）交叉验证；
关键负对照：部门B员工拿部门A库 ID 调检索必须 403；停用部门A后其成员全部 403。

**回滚**：关掉 `enterprise.org_structure` 回到旧流程（注册即建租户、建库固定 personal）；
新表保留不删（不影响旧逻辑）；部门停用是显式操作，恢复即可。
