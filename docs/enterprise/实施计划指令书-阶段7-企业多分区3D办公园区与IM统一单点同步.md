# 实施计划指令书：阶段 7（企业多分区 3D 办公园区、岗位/AI 工位与 IM 统一单点同步）

> **编制**：架构与复核会话（2026-12-01）
> **状态**：**规划已定案（业务方已拍板全部 3 项决策，可按批次逐任务启动开发）** —— 阶段 6a–6c（任务 `176`–`181`）已全部独立复验签收；阶段 6d（任务 `182`–`183`）遗留 5 项 P1 缺陷已正式折入阶段 7（任务 `184` / `186`）；阶段 7 编号 **`184`–`189`**（`A95`–`A100`）已落盘 PRD、Spec 与追踪矩阵。
> **用途**：供开发会话直接按批次、逐任务串行施工的完整执行蓝图。复制第 5 章对应棒次的启动指令即可零歧义推进。

---

## 1. 总览与五条不可逾越的工程红线

阶段 7 按 **7a → 7b → 7c** 三个顺承批次推进（共 6 个单任务，每任务均独立可测、独立过门禁、独立提交）：
- **批次 7a · 底座 P1 收口 + 组织/岗位/品牌/AI 数据事件与管理面（任务 `184`–`185`）**：先清零阶段 6d 全部非 3D P1 缺陷（台账 401 导出、SSE 部门污染/无限重连、完结与重答按钮、`localeKeyAudit`），同时落地双库迁移、开放部门改名与空间配置、实时 `org_changed` 广播、真实在线/离线区分、以及公司品牌/员工岗位/部门 AI 数字员工配置管理面。
- **批次 7b · 多部门独立空间 3D 办公园区与品牌/岗位/AI 视觉（任务 `186`–`187`）**：将 3D 场景从单房间升级为玻璃隔断多部门独立办公园区（L1 园区总览俯视 ↔ L2 平滑飞入单部门 + 总部区 + 多楼层 + 空部门待入驻态 + 组织/人员动态空间联动 + 清零 6d 3D 渲染 P1），并落地企业 Logo/标语品牌视觉、员工「姓名+岗位」铭牌与岗位道具、部门共享 AI 数字员工同场工位与离线熄屏态。
- **批次 7c · 三端 IM 统一单点登录（SSO）+ 组织岗位单向自动同步与收口（任务 `188`–`189`）**：最大化复用既有钉钉 SSO（`dingtalk_sso.go`）与钉钉通讯录同步（`dingtalk_directory_sync.go`），统一补齐飞书与企业微信 SSO、批示卡片免登 Deep Link，以及三端 IM 组织/员工/岗位单向自动同步（联动任务 157 离职即时吊销与 3D 园区实时变更）并完成全量收口。

### 五条硬红线（任何任务违反直接打回）
1. **复用既有底座，禁止重复造轮子（PRD 7.2-6）**：飞书/企微 SSO 必须复用 `UserServiceDingTalkGateway`、`ExternalIdentityService`、`secutils.SignOIDCState` 与 `isHTTPSRequest`；三端组织同步必须泛化复用 `dingtalk_directory_sync.go` 与 `external_org_nodes`；公司 Logo 上传必须复用 `FileService`。
2. **容器零匿名接口断言（任务 174 契约）**：`internal/container/container.go` 永久保持 `0` 处 `.(interface{...})` 断言，所有新依赖经 `container_wiring.go` 编译期强类型窄接口装配并过 AST 测试。
3. **隐私、隔离与安全硬底线**：
   - 态势快照/SSE/AI 抽屉严禁回传个人库、员工原始提问、AI 回复正文或智能体系统提示词；
   - 个人 `private` 自定义智能体严禁上架为部门 AI 数字员工工位（服务端 `403`）；
   - 公司 Logo 上传严禁接受 SVG（防 XSS），强校验 PNG/JPG/WebP 真实位图魔数 ≤2MB；
   - SSO 与批示 Deep Link 必须过站内相对路径白名单（拦截 `https://`、`//evil.com`、`javascript:`），且离职/冻结账号回调一律拒签发 token；
   - IM 同步按 `source` 严格隔离，绝不误停用纯手工创建的部门。
4. **双库迁移成对校验**：所有新增列必须成对提交 `migrations/versioned/000179+`（PG）与 `migrations/sqlite/000085+`（SQLite），同步递增 `expectedSQLiteMigrationVersion` 并在迁移测试断言新列存在。
5. **Three.js 严格懒加载 + 零渲染泄漏**：`node frontend/scripts/assert-three-lazy.mjs` 必须在 `frontend/dist` 与 `web/` 上均 100% PASS（主包 `0` three）；状态类 SSE 严禁触发整场 `rebuildScene()`；全部动态 `CanvasTexture` 入 `track()` 销毁、绝不误释放共享 `trailGeometry`。

---

## 2. 阶段 6d 遗留 5 项 P1 缺陷收口映射表（必逐条核销）

| 遗留编号 | 复核确认缺陷（HEAD `108b8cd65`） | 归属任务 | 核销验收判据 |
| :--- | :--- | :--- | :--- |
| **6d P1-1** | `DirectiveAuditLedgerModal.vue` `<a download>` 缺 Bearer+`X-Tenant-ID` 头，浏览器导出必 `401` 却弹成功提示 | **任务 184** | 改鉴权头 `Blob` 下载 + 校验 `res.ok` + 单测与 `:18080` 实测导出 `200` |
| **6d P1-2** | `stores/officeCollaboration.ts` SSE 丢 `?dept_tenant_id=`、切部门不重建流、双次 `applyPresenceFrame`、401/403 无限重连 | **任务 184** | 透传 `dept_tenant_id`、切部门重建、全量替换清理离职人员、401/403 停连单测全绿 |
| **6d P1-3** | `OfficeScene.ts` 初始化/重建铭牌圆点传裸 CSS 变量成白底白点；首条流光误 `dispose` 共享 `trailGeometry`；`nameplateTexture` 未 `track()` 每次 `rebuild` 漏 24 份纹理 | **任务 186** | 全部 Canvas2D 色值过 `resolveCssVarColor`、不释放共享几何（3 次连续流光单测）、`nameplateTexture` 入 `track()` 销毁断言 |
| **6d P1-4** | `OfficeCollaborationView.vue` `watch([pagedMembers,...])` 每帧 SSE 全场 `rebuildScene()` 打断飞行；回复未触发绿光翻绿与 `directiveRevision++`；`MyCollaborationView` 漏监听 SSE 自刷新 | **任务 184 + 任务 186** | 184：`pending >0→0` 推 `acknowledged` + `directiveRevision++` + 员工页自刷新；186：按 `layoutSignature` 拆分，状态帧只走 `updateMember()` 不重建不打断飞行 |
| **6d P1-5** | 抽屉/员工页回复按钮漏排 `replied` 态易触 `409`；抽屉缺主管「标为已完成」按钮（`completeDirective` 闲置）；7 份 6d Vue 未入 `localeKeyAudit.test.ts` | **任务 184** | 补完结按钮 + 修正回复门控 + 7 份 6d Vue（及新增 7a Vue）全入 `localeKeyAudit.test.ts` 通过 |

---

## 3. 分批施工蓝图（任务 `184`–`189`）

### 批次 7a：底座收口与配置管理面（任务 `184` → `185`）

#### 任务 184（7a / A95 / D1）：阶段 6d 非 3D P1 收口 + 组织/岗位/品牌/AI 工位与离线态数据事件底座
- **后端范围**：
  - 双库迁移 `000179_office_campus_and_profiles`（PG）/`000085_office_campus_and_profiles`（SQLite，`expectedSQLiteMigrationVersion` `84 → 85`）：`tenant_members.{job_title, job_category, seat_index}`、`tenants.office_config`、`custom_agents.office_seat_enabled`、`automations.office_seat_enabled`；
  - `org_structure.go` / `handler/org_structure.go`：新增 `PATCH /api/v1/tenants/:id/departments/:dept_id`（开放公司管理员修改部门名与空间配置，写 `department.updated` 审计，非公司管理员 `403`）；
  - `team_presence_aggregator.go` / `office_collaboration.go` / `container_wiring.go`：新增 `OfficeOrgChangeNotifier`（接入部门新建/修改/停用/恢复、成员入部/新增/调岗/改岗位/离职/退部）、`org_version` 单调递增与 SSE `org_changed` 帧、轻量 `TouchUserActivity`（60s 节流区分在线 `idle` 与 `offline`）、白名单 `PresenceItem`（扩 `job_title`/`job_category`/`seat_index`/`seat_kind`/`ai_entity_id`/`online_state`）与 `OfficePresenceSnapshot`（扩 `org_version`/`company_brand`/`zones` 含 0 人空部门与总部专区，经窄接口 `OfficeAISeatReader` 投影已启用部门共享 Agent 与定时自动化）。
- **前端范围**：一次性修复 6d P1-1（Blob 鉴权导出）、P1-2（SSE `dept_tenant_id`、切部门重建、全量替换、401/403 停连）、P1-4 非 3D 侧（`pending >0→0` 翻绿事件 + `MyCollaborationView` 自刷新与 `?directive_id=` 定位）、P1-5（抽屉主管完结按钮、`replied` 态门控、7 份 6d Vue 纳入 `localeKeyAudit.test.ts`、批量多选 ≤20 人提示）。
- **必做验证与负对照**：双库迁移新列断言；部门改名越权 `403`；SSE `org_changed` 与离线态 `-race` 单测；零原文泄露断言；台账导出 `200`、401/403 停连与 `localeKeyAudit` 前端单测；`:18080` 真机验证。

#### 任务 185（7a / A96 / D2）：公司品牌、部门空间、员工岗位与 AI 数字员工工位管理面
- **后端范围**：
  - `GET/PUT /api/v1/tenants/:id/office/brand` 与 `POST /api/v1/tenants/:id/office/brand/logo`（仅公司管理员可写 `403` 负对照；复用 `FileService`；位图 PNG/JPG/WebP 魔数校验 ≤2MB，**显式拒绝 SVG**；同源只读返回）；
  - `PATCH /api/v1/tenants/:id/members/:user_id/profile`（公司管理员全公司 / 部门管理员仅本部门，跨部门与员工 `403`，编辑 `job_title`/`job_category`/`seat_index`）；
  - `GET/PUT /api/v1/tenants/:id/office/ai-seats`（勾选本部门 `visibility=='department'` 共享 Agent 与定时自动化，单部门上限 8；尝试上架 `private` 智能体或他部门实体返回 `403`）；
  - 全部写接口落 `audit_logs` 并触发 `NotifyOrgChanged`。
- **前端范围**：增强 `views/settings/Departments.vue`（部门改名与空间配色/楼层、员工行内岗位/大类/工位号编辑）并新增 `OfficeConfigDrawer.vue`（公司品牌设置与 Logo 上传预览、部门 AI 数字员工工位开关，可从办公室 HUD 或部门管理页打开）；6 语言 i18n 入 `localeKeyAudit.test.ts`，过 `styleGuard`。
- **必做验证与负对照**：SVG 拒绝、部门管理员改品牌 `403`、跨部门改岗位 `403`、上架 `private` Agent `403`；`:18080` `bsk` 双分辨率实机配置并验证刷新生效。

---

### 批次 7b：多分区 3D 办公园区与品牌/岗位/AI 视觉（任务 `186` → `187`）

#### 任务 186（7b / A97 / D3）：多部门独立空间 3D 办公园区（总览俯视 ↔ 单部门飞入 + 动态空间变更 + 6d 3D P1 清零）
- **前端 3D 重构范围**：
  - 新增 `officeCampusModel.ts`（纯 TS 布局与 `seat_index` 稳定排座算法）与 `OfficeCampusBuilder.ts`（每层 4–6 独立玻璃隔断部门房间 + 总部专区 + `1F/2F` 楼层切换 + 0 人空部门待入驻玻璃房 + >24 人徽标）；
  - 重构 `OfficeScene.ts` / `OfficeWorkstationGrid.ts` / `OfficeHudBar.vue` / `OfficeCollaborationView.vue`：支持 **L1 园区总览俯视 ↔ L2 点击平滑飞入单部门**（面包屑 + 微型平面图一键回总览/切部门；部门管理员直落本部门）；
  - 按 `layoutSignature` 拆分重建与增量更新（仅状态/批示帧走 `updateMember()` 不重建不打断镜头飞行）；组织/员工 SSE 实时驱动房间增改停与稳定工位变更；
  - **彻底清零 6d 3D P1-3 与 P1-4**：初始化/重建铭牌圆点全走 `resolveCssVarColor`、流光清理绝不释放共享 `trailGeometry`、`nameplateTexture.texture` 全入 `track()` 销毁、员工回复播放真实绿光信标与临时绿色脉冲；
  - 同步升级 `Office2DFloorPlan.vue` 与 `OfficeMemberList.vue` 为多部门分区总览与下钻视图。
- **必做验证与负对照**：多分区布局、防全量 rebuild、铭牌颜色解析、3 次连续流光共享几何安全、`dispose` 单测；`assert-three-lazy.mjs`（`dist` 与 `web/`）PASS；`:18080` `bsk` 双分辨率实测总览↔飞入、动态新建/改名/停用部门与增删员工 3D 空间变化。

#### 任务 187（7b / A98 / D4）：3D 公司品牌视觉 + 员工岗位特征 + 人机同场 AI 工位与离线态
- **前端 3D & 抽屉范围**：
  - 新增 `OfficeBrandRenderer.ts`：玻璃入口门 Logo 蚀刻、前台主背景墙 Logo/名称/标语灯箱、商务待机屏保品牌徽标与企业主色联动（未配或加载失败优雅兜底风帆标志）；
  - 升级铭牌双行层次「姓名 + 岗位」与岗位大类色条，`AvatarBuilder.ts`/`OfficeWorkstationGrid.ts` 按 8 类 `job_category` 程序化渲染轻量桌面/角色特征道具（零 `.glb`），抽屉与 2D/列表同步显岗位；
  - 落地人机同场 AI 数字员工工位（冰蓝全息底座环 + 风格化数字助手 3D 形象 + `AI` 蓝底铭牌角标 + 实时执行态显示器），点击打开只读 AI 运行抽屉（脱敏近 7 日执行记录与成功计数，无提示词泄露、无人类批示表单）；
  - 落地 `offline` 员工熄屏微光显示器 + 浅灰圆点 + 转椅微侧空置感，清晰区分在线 `idle` 屏保与 `working` 看板。
- **必做验证与负对照**：品牌兜底/岗位映射/AI 工位/离线态单测；零私密智能体/零原文负对照；`assert-three-lazy.mjs` PASS；`:18080` `bsk` 双分辨率走查零报错。

---

### 批次 7c：三端 IM 统一单点登录与组织岗位自动同步（任务 `188` → `189`）

#### 任务 188（7c / A99 / D5）：钉钉 / 飞书 / 企业微信统一单点登录（SSO）与批示卡片免登 Deep Link
- **后端范围**：
  - 复用 `dingtalk_sso.go`（保持 `/auth/dingtalk/*` 100% 兼容），抽象统一 `IMSSOService` / `IMSSOExchanger` / `IMSSOHandler`，新增飞书（`/auth/feishu/{config,url,callback,bind}`）与企业微信（`/auth/wecom/{config,url,callback,bind}`）SSO，全外呼 `NewSSRFSafeHTTPClient`，环境变量凭据，未配返回 `enabled:false`/`404`；
  - `secutils.OIDCStatePayload` 扩 `RedirectPath` 并实现 `ValidateSafeInternalRedirect`（双端拦截开放重定向）；登录签发前强校验 `user.IsActive` 与任务 157 吊销状态（离职/冻结账号一律拒签发并落审计）；
  - `DirectiveIMNotifier` 在配置 `WEKNORA_PUBLIC_BASE_URL` 时自动向批示卡片写入 `/platform/my-collaboration?directive_id=<id>` 安全 Deep Link。
- **前端范围**：`Login.vue` 动态探测展示已启用钉钉/飞书/企微登录按钮（补飞书/企微 SVG 与 6 语言），支持回调后安全回跳目标路径；个人设置页增加三端 IM 身份绑定视图；路由守卫透传站内 `redirect` 实现批示免登直达。
- **必做验证与负对照**：三端 Mock 换码、CSRF/重放、离职冻结账号拒登、开放重定向（`https://evil.com`、`//evil.com`、`javascript:alert(1)`）负对照 `-race` 单测；前端动态按钮、绑定与 Deep Link 定位单测；`:18080` `bsk` 走查。

#### 任务 189（7c / A100 / D6）：三端 IM 组织架构与岗位单向自动同步及阶段 7 全量收口
- **后端范围**：
  - 复用泛化 `dingtalk_directory_sync.go` 为多源 `IMDirectorySyncService`（保留 `NewDingTalkDirectorySync` 兼容包装），扩展 `DirectoryUser`（`JobTitle`/`JobCategory` 启发式推断不覆盖手工值/`Email`/`Active`），新增 `FeishuDirectoryClient` 与 `WeComDirectoryClient`；
  - 按 `source` 严格隔离同步域（绝不误伤手工部门），部门改名同步更新 `tenants.name`，员工离职/移出全部部门立即联动任务 157 `RevokeUserTokens` + `users.is_active=false`（旧 JWT `401`）并写审计；提交后触发 `NotifyOrgChanged()` 实时更新 3D 园区；
  - 新增公司管理员专属 `GET /api/v1/tenants/:id/im-sync/status`、`POST /api/v1/tenants/:id/im-sync/:provider/trigger`（非公司管理员 `403`、并发单飞 `409`、写审计）与泛化定时调度器 `IMDirectorySyncRunner`。
- **前端范围**：`Departments.vue` 新增「IM 组织同步」状态条与手动一键同步按钮（6 语言入 `localeKeyAudit`，过 `styleGuard`）。
- **必做验证与全量收口**：三端 Mock 全生命周期同步集成测试（部门增改停 + 员工入调离 + 岗位同步 + 旧 JWT `401` 吊销 + SSE `org_changed` + 手工部门零误伤）+ 权限 `403`；全量 `verify-enterprise.py`、`test_verify_enterprise.py`、`assert-three-lazy.mjs`、`check-trace.py` 退出码 `0` 及 `:18080` `bsk` 双分辨率终验。

---

## 4. 可直接复制给开发会话的分棒启动指令

> **严格按单任务依次提交过门禁再推下一任务**。每棒完成后停下交由独立复核者复验。

### 4.1 阶段 7 第一棒（批次 7a：任务 `184` → `185`）

```text
这个项目是 WeKnora 企业二开（产品名：风帆），当前工作目录必须是 E:\My_Agent\weknora-agent\weknora-dev（分支 feat/enterprise-platform）。
前置确认：阶段 6a–6c（任务 176–181）已独立复验签收；阶段 6d（任务 182–183）复核查出的 5 项 P1 缺陷已折入阶段 7（任务 184 / 186）统一收口，不再单开 6d 临时返工。

先完整阅读以下真源文档，严禁不看 Spec 凭猜测施工：
1. AGENTS.md —— 本机构建环境（source scripts/dev-env.sh）、开源/既有底座复用纪律（7.2-6）、容器零匿名断言契约（任务 174）与 DoD 硬门禁
2. docs/enterprise/prd/企业agent平台-PRD.md §7.2-68 与 §8-58
3. docs/enterprise/specs/阶段7-企业多分区3D办公园区与IM统一单点同步/requirements.md（R1–R2, A95–A96）、design.md（D1–D2）、tasks.md（任务 184–185）
4. docs/enterprise/实施计划指令书-阶段7-企业多分区3D办公园区与IM统一单点同步.md §1–§3（含 §2 的 5 项 P1 核销表）
5. docs/enterprise/需求追踪矩阵.md

核心红线：
- 严格遵守容器零匿名接口断言契约（internal/container/container.go 保持 0 处）；
- 任务 184 涉及新增列，必须成对提交 PG（000179）与 SQLite（000085）迁移，同步递增 expectedSQLiteMigrationVersion 至 85 并在迁移测试断言新列存在；
- 严守隐私与隔离红线：态势 DTO 与 SSE 严禁出现原文/个人库字段；公司 Logo 上传复用 FileService 且仅允许 PNG/JPG/WebP 真实位图魔数（≤2MB，显式拒绝 SVG）；部门 AI 工位严禁上架个人 private 智能体（服务端 403）；
- 一次只推一个任务（先完整交付并提交任务 184，再进入任务 185）；每任务必须跑通双端 Go 构建（sqlite_fts5 与 sqlite_fts5,desktop）、受影响包 -race、frontend type-check / check-i18n（含 7 份 6d Vue + 新增 Vue 纳入 localeKeyAudit.test.ts）/ styleGuard、dist→web 全量同步、verify-enterprise.py 与 test_verify_enterprise.py 全 PASS、:18080 真机多角色验证、check-trace.py 退出码 0；
- 本地按 feat(scope): <描述>（任务184/A95） 提交，绝不 git push，严禁 --no-verify，需求追踪矩阵与验收自查表保持「🟡 待复核者独立复验」。

请从【任务 184 / A95：阶段 6d 底座 5 项 P1 收口 + 组织/岗位/品牌/AI 工位与离线态数据事件底座】开始实施。完成任务 184 和 185 后停下回报，等待复核者独立复验。
```

### 4.2 阶段 7 第二棒（批次 7b：任务 `186` → `187`｜待第一棒复核签收后启用）

```text
这个项目是 WeKnora 企业二开（产品名：风帆），工作目录 E:\My_Agent\weknora-agent\weknora-dev（分支 feat/enterprise-platform）。
前置确认：阶段 7a（任务 184–185）已独立复验签收。

先读真源文档：
1. docs/enterprise/specs/阶段7-企业多分区3D办公园区与IM统一单点同步/requirements.md（R3–R4, A97–A98）、design.md（D3–D4）、tasks.md（任务 186–187）
2. docs/enterprise/实施计划指令书-阶段7-企业多分区3D办公园区与IM统一单点同步.md §1–§3
3. 视觉美学基准：docs/enterprise/specs/阶段6-知识引擎增强与3D办公协同/assets/office-3d-reference.jpg

核心红线：
- node frontend/scripts/assert-three-lazy.mjs 必须在 frontend/dist 与 web/ 双产物均 PASS（主包 0 three）；
- 彻底清零 6d 3D P1-3/P1-4：所有 Canvas2D 色值过 resolveCssVarColor、流光结束绝不释放共享 trailGeometry、nameplateTexture 全入 track() 销毁、状态类 SSE 只走增量 updateMember() 严禁全量 rebuildScene() 打断镜头；
- 所有 3D 岗位道具与 AI 数字员工造型保持程序化低面几何（零外部 .glb），AI 抽屉严禁暴露提示词与个人库；
- 按单任务依次提交（186 → 187），每任务过全量门禁 + :18080 bsk 1440×900 & 1280×720 双分辨率实测（总览↔飞入、增改停部门、增删员工、AI 工位与离线态）+ check-trace.py 0。

请从【任务 186 / A97】开始实施，完成 186 与 187 后停下等待复核。
```

### 4.3 阶段 7 第三棒（批次 7c：任务 `188` → `189`｜待第二棒复核签收后启用）

```text
这个项目是 WeKnora 企业二开（产品名：风帆），工作目录 E:\My_Agent\weknora-agent\weknora-dev（分支 feat/enterprise-platform）。
前置确认：阶段 7b（任务 186–187）已独立复验签收。

先读真源文档：
1. docs/enterprise/specs/阶段7-企业多分区3D办公园区与IM统一单点同步/requirements.md（R5–R6, A99–A100）、design.md（D5–D6）、tasks.md（任务 188–189）
2. docs/enterprise/实施计划指令书-阶段7-企业多分区3D办公园区与IM统一单点同步.md §1 与 §3
3. 既有复用底座：internal/application/service/dingtalk_sso.go、internal/handler/dingtalk_sso.go、internal/application/service/dingtalk_directory_sync.go、internal/application/service/directive_im_notifier.go

核心红线：
- 严禁重复造轮子，必须复用既有钉钉 SSO 与通讯录同步底座，并保持 /auth/dingtalk/* 与 NewDingTalkDirectorySync 100% 向后兼容；
- 全外呼强制 NewSSRFSafeHTTPClient，凭据仅从环境变量读取，严禁将任何密钥写入源码/测试/日志；
- SSO 强制校验 user.IsActive 与任务 157 吊销状态（离职冻结账号拒签发 token），redirect 经双端 ValidateSafeInternalRedirect 严防开放重定向；
- IM 同步严格按 source 隔离绝不误停用手工部门，离职/移出全员立即触发任务 157 吊销旧 JWT（401），提交后广播 org_changed 驱动 3D 园区实时变更；
- 按单任务依次提交（188 → 189），容器保持 0 处匿名断言，全量门禁 + 双分辨率 bsk + check-trace.py 退出码 0。

请从【任务 188 / A99】开始实施，完成 188 与 189 后停下等待阶段 7 终验复核。
```
