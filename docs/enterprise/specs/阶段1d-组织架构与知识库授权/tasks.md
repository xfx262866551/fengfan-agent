# tasks：组织架构与知识库授权（阶段 1d）

状态：草稿　档位：C　来源 PRD：7.2-48 ~ 7.2-51、8-35 ~ 8-43

> 本 spec 从阶段 1b 拆出（产品主线在界面上不存在，属 P0 缺口）。
> 任务编号从 **54** 起，**不与阶段 1a（1–30）、1b（31–53）、1c（43–49）、阶段 3（31–43）冲突**。

## 1 任务概览

| 编号段 | 主题 | 任务数 |
|:------ |:---- |:------ |
| 54–57 | 组织架构（租户层级、部门 CRUD、管理者、加入审批） | 4 |
| 58–59 | 无部门状态与部门停用冻结 | 2 |
| 60–61 | 建库层级入口与审计 | 2 |
| 62–64 | 借调、再分配、个人库分享 | 3 |
| 65 | 检索范围补规则 | 1 |
| 66–67 | 前端界面（部门管理、知识库列表/借调分享） | 2 |
| 68 | 收尾与联调 | 1 |
| **合计** | | **15** |

**建议执行顺序**：54 → 55 → 56 → 57 → 58 → 59 → 60 → 61 → 62 → 63 → 64 → 65 → 66 → 67 → 68
（先底座后界面；65 必须在 62–64 之后，因为依赖授权表）

## 2 任务表

| # | 任务 | 验证 | 验收 |
|:-- |:---- |:---- |:---- |
| 54 | **数据模型落地**：`tenants.parent_id` 层级约束（单一根租户唯一索引、禁止三层）+ `kb_access_grants` 表 + `department_join_requests` 表（PG/SQLite/MySQL 三套迁移）+ `enterprise.org_structure` 开关注册 | 迁移可上可下；插入第二个根租户失败；插入三级租户失败 | A49①② |
| 55 | **部门 CRUD**：创建/停用/恢复部门（**不可删除、不可改名**）+ 公司根租户自动初始化 + 仅公司管理者可操作 | 建部门成功且 `parent_id` 指向公司；删除/改名接口不存在或 403；普通员工操作 403 | A49③ |
| 56 | **部门管理者指定**：从公司员工中选人设为某部门管理者，选完立即授权（无需重登） | 被指定者能建部门库、能审批借调；普通员工指定他人 403；一人可管 A 部门同时是 B 部门成员 | A50 |
| 57 | **加入申请与审批**：员工提交申请（选部门+理由）→ 管理员批准/拒绝 → 批准后成为部门成员并**自动建个人库** | 新用户无部门只能看申请页；批准后立即有权限；拒绝后可重新申请；无部门调知识库 API 403 | A51 |
| 58 | **无部门状态改造**：注册不再建独立租户、不再建个人库；`tenant_id` 置公司占位；权限判定入口统一拦截 | 新注册用户调任何知识库 API 均 403；但仍能提交加入申请；主动退出部门后立即变无部门 | A52①②③④ |
| 59 | **部门停用冻结**：停用后成员全部无权限、该部门知识库全部冻结（含 agent 检索）、公司管理者仍有权限、恢复后全部还原 | 停用后原成员 403；公司管理者仍可查；agent 检索不到该部门的库；恢复后全部回来 | A52⑤⑥⑦、A60 |
| 60 | **建库层级入口与身份校验**：`CreateKnowledgeBase` 加 hierarchy 白名单（公司管理者=enterprise/personal；部门管理者=department/personal；员工=personal）+ 前端按身份过滤选项 | 三种身份正负对照各两条；普通员工传 enterprise/department 均 403 | A53 |
| 61 | **知识库操作审计**：创建/修改/删除/分享/借调/取消 每次落 `audit_logs`（操作人、时间、库 ID、类型、结果） | 执行任一操作后审计表有记录；关键字段齐全 | A54 |
| 62 | **部门库列表全公司可见**：列表接口返回所有部门库（仅名称/所属部门/文档数），**不含内容**；已停用部门的库不出现 | 任意员工能看到别部门库列表；直接调详情/检索 API 403 | A55 |
| 63 | **借调申请与审批**：申请人填天数（1天~永久）+ 理由，支持**批量多选库**；管理者审批时可「只给申请人」或「借到本部门」；**普通员工无「借到本部门」选项**（后端强制） | 正负对照：员工传「借到本部门」403；到期后可见列表消失并发通知；授权方随时取消立即生效 | A56 |
| 64 | **再分配与转授禁令 + 个人库分享**：借到本部门后管理者可指定成员（全部/部分）；**被授权者不能再转授**（后端拦截）；个人库本人可分享给同事（1天~永久），被分享人不能再转 | 被指定者能看但不能转；A 借调给自己后分享给 B → 403；个人库分享后 agent 可检索；取消后立即失效 | A57、A58 |
| 65 | **检索范围补规则**：`buildSearchTargets` 的清单来源加「借调来的 + 借到本部门分配的 + 别人分享的」，并排除停用部门的库 | 构造请求让 agent 检索无权限库 → 结果为空且不泄露存在性；停用部门的库从所有人检索范围消失（公司管理者除外） | A59 |
| 66 | **前端：部门管理页**（设置 → 部门管理）：部门列表、新建、停用、指定管理者、待审批区（方案1：同页下方） | 公司管理员能完成全流程；普通员工看不到该页 | A49③、A50、A51 |
| 67 | **前端：知识库列表分区 + 建库层级选择 + 借调/分享对话框**：列表分「我的知识库」「可申请的部门库」两区（角标：公司/部门/个人/借调剩X天/分享自XX）；建库弹窗按身份过滤层级；新增申请借调、分享、审批三个对话框 | 人工走查：三种身份各自看到正确选项；借调全程可走通；到期后卡片消失 | A53、A55~A58 |
| 68 | **收尾**：A49–A60 验收自查表 + 前端构建同步 `web/` + 全链路联调（建公司→建两部门→三账号交叉验证） | 自查表全绿；两个部门三账号交叉负对照全部 403；登录→建库→借调→提问全通 | 全部 |
| 131 | ✅ 已交付（2026-11-21）**推理模型自定义思考协议格式与多档思考强度配置**：`ModelEditorDialog.vue` 增可视化 `thinking_format` 协议下拉与 8 档 `thinking_levels`（`off/auto/minimal/low/medium/high/xhigh/max`）多选并同步 `spec.compat`；`ModelCatalog.vue` 解锁通用/自定义推理模型目录思考强度配置 | `TestResolveGenericWithCustomThinkingFormatAndLevels`（6 子例）+ `modelEditorFlow`/`modelCatalogState` 前端单测 + 浏览器实测 | A64 |
| 165 | ✅ 复核通过（2026-11-28，复核者独立复验 `49defe7eb`） **三项精确工程收口**：①`routes_enterprise.go` 剩余 8 个 `/tenants/:id/*` 子路由组（`kbs`/`settings`/`sessions`/`memories`/`external-identities`/`external-data-sources`/`marketing`/`knowledge-bases/:kb_id/marketing`）补 `g.PathTenantMatch()`，消除跨租户路径静默回退到自身数据返回 200 的口径割裂（`document-workflows` 刻意不挂：其 `:id` 是总公司管理员的跨部门审批视角；`kb-access-requests` 属 PRD 8-47 废弃接口保持不动）；②`KBAccssReminderRunner` 加 `WithOrgStructureChecker` 开关，组织架构开启时跳过已废弃的 `kb_access_requests` 表空转扫描；并把活跃 `kb_access_grants` 借调/分享到期从「用户查「我的授权」被动触发」升级为 `EnterpriseRetentionRunner` 每日主动结算 + `kb_grant` 站内通知（幂等靠 `ExpireDue` 的 active→expired 翻转）；③`touchAPIKeyLastUsedAsync` 落库加 5s 超时防 goroutine 永挂，并清零三处测试假仓（`fakeTenantAPIKeyRepo`/`deletedBundles`/`updateFailsWhen`）的 `-race` 竞态 | `TestEnterpriseRemainingRoutesPathTenantMatch`（跨租户 403 / 非法 id 400 / 同租户放行 / document-workflows 不误伤）；`TestEnterpriseRetentionSettlesExpiredBorrowGrantsAndNotifiesOnce`（两轮幂等，通知仅 1 条）；`TestKBAccessReminderSkipsDeprecatedTableWhenOrgStructureEnabled`（旧表查询 0 次）；`TestTenantAPIKeyService` `-count=3` 零 DATA RACE；`go test -race -tags sqlite_fts5 ./internal/router/...` | A56, A58 |

## 2.1 走查发现的问题（2026-11-17，浏览器实测）

> 任务 66/67 交付后由人用真实浏览器走查发现。**自动化联调用 curl 手写正确路径、
> 前端构建不检查未定义变量**，所以全部未被执行层发现。
> 后续每个前端批次都必须有一次真实浏览器点击验证。

| # | 任务 | 问题 | 严重度 | 来源 | 验收 | 结论 / 做法 |
|:--|:-----|:-----|:-------|:-----|:-----|:-----------|
| 69 | **API 路径前缀与缺失导入（已修）** | ①`api/organization/departments.ts` 全部 20 个接口缺 `/api/v1` 前缀（项目惯例是写全前缀，见 `api/tenant/index.ts:155`），请求打到 SPA 路由返回 index.html，前端解析失败；②`views/settings/Departments.vue:247` 调用 `listDepartmentKBs()` 但 import 里没有；③`DepartmentCatalogPanel.vue:73` TS18048 | 🔴 致命 | 人走查 | A62 | 已在 `bf65df5` 修复：20 个接口补前缀、补 import、修 type-check。构建产物核对为 `/api/v1/tenants/...`，无裸 `/tenants/` 残留 |
| 70 | **设部门管理者改为选人，不再要求输入 UUID（已修）** | 当前界面是「输入员工用户 ID」文本框，管理员无法知道别人的 UUID（实测需手填 `0a012aad-...`）。PRD 7.2-51① 要求「从公司员工中选」 | 🔴 功能不可用 | 人走查 | A61 | 已改为 `t-select` 可搜索下拉，数据来自 `GET /api/v1/tenants/company-members`；选项显示姓名/邮箱/部门。默认拒绝外部租户用户。浏览器实测：选「张三（zhangsan@fengfan.local）· 研发部」后立即显示在管理者列表 |
| 71 | **服务进程异常退出无记录（已处理）** | 2026-11-17 16:29 之后 18080 进程消失，日志无崩溃/无 panic/无 OOM，需排查。重启时还必须显式加载 `.env`，否则报 `unsupported database driver` | 🔴 服务可用性 | 人走查 | A63 | 已查明：旧进程由 `Start-Process` 从临时工具会话启动，无服务托管；日志/事件/WER/Defender 均无崩溃记录，判定为父作业对象清理导致的外部终止。新增 `scripts/start-server.sh`（显式 `.env`、追加日志、健康检查），启动方式与排查步骤写入 `运维runbook.md`。脚本启动进程实测 uptime 2318s（>30 分钟） |
| 72 | **模型归属改为公司根租户（已修，7.2-52）** | 模型配在公司根租户，但查询条件仍是 `(tenant_id = 当前租户 OR is_builtin)`，部门/个人租户查不到。表现为：建库弹窗 LLM/Embedding 下拉为空、知识库页提示「需要先在设置中配置模型信息」 | 🔴 功能不可用 | 人走查 | A64 | 已按 D11 实现：`ListModels/GetModelByID` 等统一读公司根租户；写接口要求当前租户=根租户（部门直写 403）；前端模型/默认配置入口仅公司管理员可见；非管理员提示「请联系管理员配置模型」。浏览器实测：管理员建公司库、部门管理者建部门库，两边模型下拉均有 GLM/BGE 值 |

**任务 69–72 已完成。** 任务 72 属 PRD 7.2-52，已按 design D11 实现并验收。

## 2.3 任务 73 的遗留缺陷：内置智能体模型绑定（2026-11-18）

| # | 任务 | 问题 | 严重度 | 证据 | 验收 | 做法 |
|:--|:-----|:-----|:-------|:-----|:-----|:-----|
| 83 | **内置智能体的模型绑定与「设为默认」入口（已修，A64⑦）** | ①`session_agent_qa.go:162` 在 `model_id==""` 时直接报错、**无兜底**；而快速问答路径（`session_knowledge_qa.go:275` → `PickDefaultModel`）有三级兜底（`DefaultFor` → `is_default` → 列表第一个）。**两条路径行为不一致**。②`types.Model` 的 `is_default` / `default_for` **全仓库只有读、没有写**——`PUT /api/v1/models/:id` 的 `UpdateModel` 不处理这两个字段，模型管理界面也没有「设为默认」入口 | 🔴 开箱不可用 | 部门成员选内置「智能推理」→「未就绪，需要配置对话模型和重排模型」；`GET /models` 却返回 4 个模型；agent config 的 `model_id` 为 `""` | A64⑦ | **已实现（2026-11-18）**，详见 `阶段1b/任务49-内置智能体模型绑定.md` 与验收自查 §1.8：①`UsesWorkspaceModelFallback` 覆盖全部 `builtin-*`，空 model_id 走 `DefaultFor`/`is_default`/首个可用（**自定义智能体空 model_id 仍报错**，有单测与 curl 负对照）；前端 readiness 同步放开内置智能体；②`PUT /models/:id` 的 default-only 分支 → `SetModelDefault`，同时写模型行 `is_default` 与公司根租户 `DefaultSettings` 槽位（同类型只留一个默认），前端模型卡片加「设为默认」与「默认」徽标；③落审计 `model.default_changed`（操作人/目标模型/用途），仅公司管理员可操作（部门直调 403）。浏览器实测：张三（租户 11）选「智能推理」直接问答成功；admin 在模型页「设为默认」后徽标出现；模型全删的清晰错误由单测覆盖 |

## 2.2b 任务 84：模型同名唯一约束（2026-11-18）

| # | 任务 | 问题 | 严重度 | 证据 | 验收 | 做法 |
|:--|:-----|:-----|:-------|:-----|:-----|:-----|
| 84 | **模型同名唯一约束缺失（已修，A71）** | ①DB 层 `models` 表**没有 `(tenant_id, type, name)` 唯一约束**（索引只有 pkey/is_builtin/managed_by/source/type）；②`CreateModel`（`model.go:166` 附近）**不查重**，直接创建；两层都缺 → 可建无限同名模型。③连带：两个同名可同时是默认（`clearOtherTypeDefaults` 只按 type 清，挡不住建重复） | 🔴 数据完整性 | 库内实测两条 `glm-5.3-flash`（`062356d6` 2026-11-15 / `2fc4a832` 2026-11-18）**都 `is_default=t`**；用户明确「一个名字模型应该只有一个的」 | 详见 `任务50-模型同名唯一.md` §4 的 8 条 | **已实现（2026-11-18）**，见验收自查 §1.9：①迁移 `versioned/000157`、`sqlite/000065`、`mysql/000065` 三套同步——**同一迁移内先按「被 default_settings 引用 > 创建早」软删存量重复、再加唯一索引** `(tenant_id, type, lower(name)) WHERE deleted_at IS NULL`（本机库实测 156→157 迁移后只剩 `062356d6` 一条活跃，大小写变体重复被清）；②`CreateModel`/`UpdateModel` 改名查重，冲突 409 可读提示「同类型下已存在名为…」；③复制自动取不冲突行名（`-copy` 后缀）并把源模型名写入 `extra_config.remote_model_name`，线上调用 id 不变。curl 负对照：不同类型同名放行、软删后重建放行、不同租户同名放行（单测）；浏览器：新建重名显示可读报错不 500 |

| 85 | **复制模型改为用户输入新名字（方案 C）** | 任务 84 加唯一约束后，`CopyModel` 用 `-copy` 后缀绕开冲突（`model.go:290-312`），并把真名藏进 `extra_config.remote_model_name`。用户明确选择方案 C：复制时让用户填新名字，像"另存为" | 🟡 体验与可维护性 | 列表出现 `glm-5.3-flash-copy`、`-copy-2` 这类名字；真名藏在 extra_config 里排查要多查一层；用户没有选择权 | 详见 `任务51-复制模型用户输入名字.md` §3 的 7 条 | ①后端 `CopyModel` 加可选 `name`（行名）参数，**为空返回 400「请指定新模型名」**（不再自动加后缀）；②前端点复制弹对话框，预填 `源名-2`、允许改、空值禁用确定；③默认走"行名=调用名"，不再写 `remote_model_name`（读取兼容保留）；"复制但保持调用同一厂商模型"的高级选项留作待办 |

## 2.2 第二轮走查发现（2026-11-17 晚，浏览器实测）
| # | 任务 | 问题 | 严重度 | 证据 | 验收 |
|:--|:-----|:-----|:-------|:-----|:-----|
| 73 | **知识库列表不包含公司库** | `service/knowledgebase.go:415-418` 的 `ListKnowledgeBases` 只做 `repo.ListKnowledgeBasesByTenantID(ctx, 当前租户)`，**完全不经过权限门**。所以张三（租户 11）的列表只有 `tenant_id=11` 的库，看不到 `tenant_id=1` 的公司库。<br>**注意**：**权限门本身是对的** —— `kb_tier_gate.go:276-283` 已有「公司库全公司可见」分支，实测张三按 ID 直读公司库返回 **200**。只是列表不给，用户无从知道库存在。 | 🔴 产品主线不可用 | 张三列表只有「研发部知识库/我的知识库」；`GET /api/v1/knowledge-bases/{公司库id}` → 200 | A65 |
| 74 | **分享个人库仍要填同事 UUID** | `views/knowledge/DepartmentCatalogPanel.vue:80` 用 `<t-input placeholder="同事用户 ID">`。与任务 70 修掉的是同一类问题（管理员/用户不可能知道别人的 UUID），只是出现在另一个面板。 | 🟡 功能难用 | 浏览器实测：张三的知识库页有「分享个人库」区块，输入框提示「同事用户 ID」 | A66 |
| 90 | **`internal/middleware` 测试编译失败（既有缺陷）** | 任务 73 给 `interfaces.TenantService` 加了 `GetCompanyRootTenant`（`types/interfaces/tenant.go:23`），但测试假实现 `fakeTenantService`（`middleware/embed_auth_test.go:136`）没同步补，导致 6 个测试文件 `build failed`、整包测试跑不了：`auth_internal_dispatch_test.go:43`、`auth_platform_api_key_test.go:75`、`auth_role_test.go:290,306`、`auth_tenantless_test.go:49`、`embed_auth_test.go:393`。<br>**与 2026-11-19 的 gofmt 批量格式化无关**——`git show HEAD:internal/middleware/auth_role_test.go \| grep -c GetCompanyRootTenant` 为 0，格式化前后一致。 | 🟡 测试不可用 | `go test ./internal/middleware/` → `FAIL ... [build failed]`；同批 18 个包都是 `ok ... [no tests to run]`，只有这一个挂 | 任务90 文内 §4 三条 + 全仓库 `go test -run '^$' ./...` 体检无新 `build failed`。详见 `任务90-修复middleware测试编译.md` |
| 119 | ✅ 已交付并验收（2026-11-21，`84df7a9`） **彻底消除原版多空间冲突、重做新人入司选部门页、精简侧栏菜单与清理乱码数据** | ①组织架构开启时 `resolveTenantSelfServiceCreationEnabled` 返回 `false`（`tenant_policy.go`，单测 4/4），封死自建空间；②重做 `WorkspaceOnboarding.vue` 为纯净入部申请页；③侧栏隐藏「共享空间」且普通员工仅留 4 项；④根租户改名 `风帆科技（总公司）`、乱码库与描述已清、租户 12 `default_storage_backend_id` 已修正 | 🔴 已闭环 | Chrome(`bsk`) 实测 `verify_onboarding.png`（无创建空间/邀请按钮）、`verify_admin_kb.png`、`verify_viewer_sidebar.png` 全过 | A51 |
| 162 | ✅ 复核通过（2026-11-28，复核者独立复验 `c01c035`/`b2afb3eb0`） **个人库目录与父块归属防越权及子部门配置继承（对应 `fc7d9ce` / `d8aa877` / `7e91ee5` / `c01c035` 安全侧）** | ①`buildKBDocumentListing` 收敛至 `SearchTargets`，未授权他人个人库不入会话目录；②`enrichParentChunkContext` 按归属租户分组查询并三连校验 `(tenant_id, kb_id, knowledge_id)` 与类型，拒绝跨租户/跨库/跨文档父块替换；③子部门继承公司根租户检索配置 | 🟢 已闭环 | `TestBuildKBDocumentListing`、`TestSearchKnowledgeTool_EnrichParentChunkContext`、`TestDepartmentTenantInheritsCompanyRootSettings` `-race` 全绿；`:18080` 独立实测 `lisi` `leaked=False, rows=0`、`admin` 正对照 `rows=2` | A59 |



### A65 / A66 判定

- **A65（出处 8-37、7.2-49①，公司库全公司可见）**：公司库必须出现在**全公司每个员工的知识库列表**里。判定：
  ① 部门员工登录后，知识库列表包含公司根租户下的 `hierarchy=enterprise` 库；
  ② 列表里能看到名称、文档数，能点进去看内容（内容读取已有权限门，实测通过）；
  ③ 负对照：部门员工不能读**其他部门**的库（列表里只应出现公司库 + 本部门库 + 自己的库 + 借调/分享来的）；
  ④ 停用部门的员工不应因此获得公司库以外的新权限；
  ⑤ 公司管理者自己的列表里，公司库不重复出现。

- **A66（出处 7.2-50，个人库分享）**：分享个人库必须能**选人**，不能要求输入 UUID。判定：
  ① 分享目标为可搜索下拉，显示姓名/邮箱/部门；
  ② 选定后分享立即生效，已分享列表显示人名而非 ID；
  ③ 负对照：选非本公司用户 → 拒绝。

### 结论（2026-11-17 晚，已完成）

- **任务 73（A65）已修**：`ListKnowledgeBases` 改为有界候选集聚合——
  本租户 ∪ 公司根租户 `hierarchy=enterprise` 未冻结库 ∪ 有效授权指向我的库；
  其他部门未授权库不进入列表，公司管理者列表按 KB ID 去重。计数改用
  `kb.TenantID`，公司库文档数不再显示 0。浏览器实测张三列表包含「公司知识库」
  并可点入，市场部库不在主列表；admin 列表公司库只出现一次。
- **任务 74（A66）已修**：`DepartmentCatalogPanel.vue` 的裸 UUID 输入框换成
  公司员工可搜索下拉；`company-members` 改为本公司员工可读（不再限公司管理员），
  分享目标增加本公司员工校验。浏览器实测选「admin（admin@fengfan.local）」后
  分享成功，「我发出的授权」显示 `admin` 而非 UUID；外部租户用户由单测拒绝。


## 3 风险与开关

| 任务 | 风险 | 开关 | 关闭后行为 |
|:---- |:---- |:---- |:---------- |
| 54–58 组织架构 | **大**（改租户模型，触及所有租户查询） | `enterprise.org_structure` | 回到「注册即建租户 + 自动个人库」，部门管理页隐藏，建库层级固定 personal |
| 59 部门停用冻结 | 中（涉及检索与详情判定） | 无独立开关（停用本身是显式操作） | 恢复部门即还原 |
| 60 建库层级 | 中（无校验会越权建库） | 同上 `enterprise.org_structure` | 固定 personal |
| 63–64 借调/分享 | 中（授权表是新的越权入口） | 同上 | 关闭后不显示借调/分享入口，授权表不生效 |
| 65 检索补规则 | **大**（错则越权或该看的看不到） | `enterprise.agent_scope_by_permission`（复用任务 35） | 回到「沿用请求参数」 |

**大风险任务动手前必须先给三句话**（改法/验证/回滚）：任务 54、65。

## 4 复核范围

任务 68 的复核**必须包含既有用例**：

- 任务 31（个人库自动创建）**被本 spec 改造** → A30 需重跑
- 任务 32（个人库禁止共享）**被 7.2-50 推翻** → A31 需重写并重跑
- 任务 33/34（层级写权限）沿用作基础 → A32 需回归
- 任务 35（agent 检索范围）被扩展 → A35 需回归
- 任务 36/37（存储额度）不受影响，但个人库位置变了 → A36 需回归

**不能只验新增的 A49–A60。**

## 5 记录

| 日期 | 谁 | 事项 |
|:---- |:-- |:---- |
| 2026-11-17 | 人+agent | 从阶段 1b 拆出，独立成 spec。起因：用户发现公司库/部门库在界面上无法创建，查证后端有字段与接口但前端零入口，属 P0 缺口。测试数据已清空（7 用户/8 租户/6 库），无历史包袱，是改造最佳时机 |
| 2026-11-19 | agent | 任务90 完成：`fakeTenantService` 补 `GetCompanyRootTenant`（返回 `f.tenant`，不返回 nil，避免公司根租户分支空指针掩盖断言）。同包 `multipart_cleanup_test.go` 补 `TMP`/`TEMP`——Windows 的 `os.TempDir` 不读 `TMPDIR`，原测试在本机永远看不到 multipart 落盘。验证：`go test -tags sqlite_fts5 -count=1 ./internal/middleware/` → `ok`（鉴权/角色/租户全过）；全仓库 `go test -run '^$' ./...` 无 `build failed`（此前 19 个受影响包只修了 middleware，本轮确认其余包干净） |
| 2026-11-19 | agent | 任务85 完成（方案 C）：后端 `CopyModel` 签名加必填 `name`（行名=调用名），空名 400「请指定新模型名」，不再自动 `-copy` 后缀；`display_name` 省略等于 `name`；不继承源行 `remote_model_name`（读取兼容保留）；同名走任务84 查重 409。前端点「复制」改弹对话框（预填 `源名-2`、可编辑、空值/重名禁用确定、框下可读提示），六语言补 `modelSettings.copyDialog.*`；`copyModelConfig` 改传 `{name}`。实测：curl 空/缺 name→400、`GLM-5.3-FLASH`→409、新名→201 且 DB name=display_name=输入值、extra_config 空；浏览器真实点击完成复制并出现新卡，清空禁用/大小写重名提示均生效；任务84 的 old 自动后缀用例改写为「空名 400 + 用户命名 + 409」；测试行已软删 |
