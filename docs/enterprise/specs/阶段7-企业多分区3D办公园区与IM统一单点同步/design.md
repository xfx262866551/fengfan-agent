# design：企业多分区 3D 办公园区、岗位/AI 工位与 IM 统一单点同步（阶段 7）

> 对应 `requirements.md`（R1–R6，A95–A100）与 `tasks.md`（任务 184–189）。
> 工程原则：**最大化复用现有底座（`dingtalk_sso.go`、`dingtalk_directory_sync.go`、`external_org_nodes`、`external_identities`、`TeamPresenceAggregator`、`im_approval_card_service`、`FileService`、`AuthWithRevocation`）**，严守容器装配零匿名接口断言契约（任务 174）与隐私零原文铁律。

---

### D1 阶段 6d P1 收口与组织/岗位/品牌/AI 工位及离线态数据事件底座（任务 184 / A95）

1. **双库增量迁移（PG `000179_office_campus_and_profiles` / SQLite `000085_office_campus_and_profiles`）**：
   - 同步递增 `expectedSQLiteMigrationVersion`（`84 → 85`），在 `TestSQLiteMigrations*` 中增加新列存在性断言：
     - `tenant_members`：新增 `job_title VARCHAR(64) NOT NULL DEFAULT ''`、`job_category VARCHAR(32) NOT NULL DEFAULT 'general'`、`seat_index INT NOT NULL DEFAULT 0`；
     - `tenants`：新增 `office_config JSONB`（SQLite `TEXT`），存 JSON 结构 `types.TenantOfficeConfig`（根租户：`BrandLogoURL`、`BrandSlogan`、`AccentColor`、`ThemePreset`；部门子租户：`ZoneColor`、`FloorNo`、`SortOrder`、`ZoneStyle`）；
     - `custom_agents`：新增 `office_seat_enabled BOOLEAN NOT NULL DEFAULT FALSE`；
     - `automations`：新增 `office_seat_enabled BOOLEAN NOT NULL DEFAULT FALSE`。
2. **部门改名/空间更新与组织变更广播**：
   - 在 `internal/application/service/org_structure.go` 增加 `UpdateDepartment(ctx, caller, deptID, req)`（仅公司管理员可调，非公司管理员 `403`；校验非空、≤64 rune、同公司活跃部门不重名、`office_config` Hex 色值与 `floor_no ∈ [1,20]` 合法，写 `audit_logs` `department.updated`）；路由挂 `PATCH /api/v1/tenants/:id/departments/:dept_id`（`PathTenantMatch()`）；
   - 定义窄接口 `OfficeOrgChangeNotifier { NotifyOrgChanged(companyTenantID uint64, reason string) }`（经 `container_wiring.go` 零匿名断言注入 `orgStructureService`、`tenantMemberService`、`MemberLifecycleService`、`IMDirectorySyncService`、`OfficeBrandService`）；
   - `TeamPresenceAggregator` 维护单调递增 `orgVersion atomic.Uint64` 并在 `NotifyOrgChanged` 时递增 + `fanout()`；`OfficeSSEMessage` 保留白名单结构并补 `OrgVersion uint64` 与 `EventKind`（`presence` / `org_changed` / `directive`），绝不承载原文。
3. **真实在线/离线区分与 AI 数字员工态势投影**：
   - `TeamPresenceAggregator` 维护轻量的 `lastSeen map[string]time.Time`（认证中间件或活跃业务调用节流刷新 `TouchUserActivity(tenantID, userID)`，每用户每 60s 最多写一次，零 DB 压力）；
   - `Presence()` 计算人类员工 `online_state`：有未过期工作态 → `working`；否则若 `now - lastSeen <= 10m` 或存在活跃 SSE 订阅 → `idle`（在线空闲，展示亮屏屏保）；否则 → `offline`（离线，熄屏待机）；
   - `Presence()` 注入窄接口 `OfficeAISeatReader`（读取当前可见部门下 `office_seat_enabled = true` 的共享 `custom_agents` [`visibility == 'department'`] 与启用中的 `automations` + 最近运行态 `automation_runs`），投影为 `PresenceItem{ SeatKind: "ai_agent"|"ai_automation", AIEntityID, DeptTenantID, Status, ScreenBadge, TopicLabel(脱敏), SeatIndex }`；
   - `OfficePresenceSnapshot` 增加 `OrgVersion`、`CompanyBrand`（只读白名单）与 `Zones []*OfficeZoneRef`（含总部专区 `is_hq: true` 与全部活跃部门含 0 人空部门，按 `(floor_no, sort_order, tenant_id)` 稳定排序）。
4. **阶段 6d 底座 4 项非 3D P1 精准修复**：
   - **P1-1（台账 401）**：`DirectiveAuditLedgerModal.vue` 删除 `<a :href>`，改用 `exportDirectivesBlob()`（走项目现有 `axios`/带 `Authorization: Bearer` + `X-Tenant-ID` 的 `fetch`），校验 `res.ok` 后 `URL.createObjectURL(blob)` 触发下载并延迟 `revokeObjectURL`，非 2xx 弹明确错误提示；
   - **P1-2（SSE 污染下钻 & 401/403 无限重连 & 双合并）**：`stores/officeCollaboration.ts` `startStream(tenantId, deptTenantId)` 将 `dept_tenant_id` 编入 query；`OfficeCollaborationView.vue` 切换部门时先 `stopStream()` 再 `startStream()`；删除 lines 249–254 重复调用；`applyPresenceFrame` 以服务端裁剪后的完整 `items` / `zones` / `org_version` 做原子替换（同步清理离职/停用成员）；在 `fetchEventSource` `onopen` 遇到 `401`/`403` 时设置不可重试错误并从 `onerror` 显式 `throw` 终止重连（且 `.catch` 不对认证致命错误调用 `scheduleReconnect()`）；
   - **P1-4（翻绿触发 & 员工页自刷新）**：`applyPresenceFrame` 对比替换前后每个 `user_id` 的 `pending_directive_count`，若 `prev > 0 && next < prev` 则立即 `pushBeacon({ userId, kind: 'acknowledged' })` 并 `directiveRevision++`（抽屉监听 `directiveRevision` 自动重拉往来流水）；`MyCollaborationView.vue` 监听 `store.directiveRevision` / `store.lastUpdatedAt` 节流刷新 `inbox` 与 `timeline`，并在挂载时解析 `route.query.directive_id` 自动高亮展开目标批示；
   - **P1-5（状态机 & 国际化门禁）**：`EmployeeActivityDrawer.vue` 补主管「标为已完成」操作按钮（`d.status === 'replied'` 或管理核验完成时调用 `completeDirective`）；抽屉与 `MyCollaborationView.vue` 回复按钮门控改为 `d.status !== 'replied' && d.status !== 'completed'`；在 `frontend/src/i18n/localeKeyAudit.test.ts` 补齐登记全部 7 份阶段 6d Vue 组件；多选批量发令限制每次 ≤20 人并提示原因。

---

### D2 公司品牌、部门空间、员工岗位与 AI 数字员工管理面（任务 185 / A96）

1. **后端接口契约（统一挂 `PathTenantMatch()`）**：
   - `GET /api/v1/tenants/:id/office/brand`：本公司任意成员可读公司品牌配置（用于 3D 场景、2D 平面图与屏保渲染）；
   - `PUT /api/v1/tenants/:id/office/brand`：仅公司管理员可写（部门管理员/普通员工 `403`）；校验 `slogan ≤ 48 rune`、`accent_color` 匹配 `^#[0-9a-fA-F]{6}$`、`theme_preset ∈ {"modern_blue","warm_wood","slate_minimal"}`；写 `audit_logs` `office.brand_updated` 并调用 `NotifyOrgChanged`；
   - `POST /api/v1/tenants/:id/office/brand/logo`：仅公司管理员可上传；复用 `FileService` 落盘，限制 `≤ 2MB`，用 `http.DetectContentType` + `image.DecodeConfig` 强制校验真实 PNG/JPEG/WebP 位图（**显式拒绝 SVG/HTML/脚本**），返回同源受控只读路径 `GET /api/v1/tenants/:id/office/brand/logo/:file_id`（防外部跨域污染 `CanvasTexture`）；
   - `PATCH /api/v1/tenants/:id/members/:user_id/profile`：公司管理员可改本公司任意活跃成员，部门管理员仅可改本部门活跃成员（跨部门 `403`），普通员工 `403`；校验 `job_title ≤ 64 rune`、`job_category` 8 值白名单、`seat_index ∈ [0, 999]`；写 `audit_logs` `member.profile_updated` 并调用 `NotifyOrgChanged`；
   - `GET /api/v1/tenants/:id/office/ai-seats` & `PUT /api/v1/tenants/:id/office/ai-seats`：返回本部门可选共享智能体（`visibility == 'department'`）与部门自动化清单及启用状态；更新时强校验所有目标 ID 归属该部门且严禁 `visibility == 'private'`（否则 `403`），单部门上限 `8` 个 AI 工位；写 `audit_logs` `office.ai_seat_updated` 并调用 `NotifyOrgChanged`。
2. **前端管理界面复用**：
   - 不新开零散顶层菜单，直接增强既有「设置 → 部门管理（`Departments.vue`）」与新增轻量设置抽屉组件 `OfficeConfigDrawer.vue`（可从办公室 HUD 顶栏或部门管理页直达）：
     - 部门卡片/表格行增加「编辑部门名称与 3D 空间（楼层/分区色/排序）」对话框；
     - 部门成员列表支持编辑「岗位称谓」「岗位大类」「固定工位号」；
     - 管理员专属 Tab：「公司 3D 品牌设置（Logo 上传/预览、标语、主色调）」「部门 AI 数字员工工位开关」。

---

### D3 多部门独立空间 3D 办公园区与动态空间变更（任务 186 / A97）

1. **模块化场景分层（保持 `vendor-three` 懒加载 `0` 主包泄漏）**：
   - 拆分为清晰的 `frontend/src/components/office3d/` 模块：
     - `officeCampusModel.ts`（纯 TS 可单测布局计算器）：根据 `zones`、`items`、`floorNo` 计算每个部门独立房间的世界坐标矩形（每层 2×3 最多 6 个部门房间 + 前区走廊/前台与总部专区）、工位稳定坐标（优先按 `seat_index > 0` 落槽，冲突或 `0` 时顺序补空槽，确保增删 1 人不打乱原同事坐标）；
     - `OfficeCampusBuilder.ts`：构建 L1 园区多房间结构（磨砂玻璃隔断墙、铝合金框、独立部门门牌灯箱 `CanvasTexture`、各部门柔和区分地毯色块、公共阳光落地窗与走廊绿植、0 人空部门「待入驻」整洁玻璃空房）；
     - `OfficeWorkstationGrid.ts` + `OfficeScene.ts`：支持 **`viewMode: 'overview' | 'department'`** 双视图模式：
       - **L1 `overview`（园区总览俯视）**：高角度广角相机俯瞰整层所有独立部门房间；每房间顶部悬浮部门门牌与实时在岗/工作中/AI 计数；鼠标悬停高亮房间外框，点击任意部门房间触发平滑相机飞行（`lerp` 0.65s）切换进入该部门 L2 视图；
       - **L2 `department`（单部门室内特写）**：呈现高清晰度网格工位（≤24/页超额分页）、完整动态超宽显示器、小人与铭牌，保留点击工位弹抽屉、搜索定位与流光动效；
       - **HUD 导航升级（`OfficeHudBar.vue`）**：左上提供面包屑（`园区总览 1F > 研发部`）、`1F/2F` 楼层切换器、点击即切的部门快速跳转芯片及微型平面缩略图；部门管理员直落本部门 L2（不暴露他部门总览入口，严守 RBAC）。
2. **增量更新与 6d 3D P1 缺陷根除**：
   - **根除 P1-4 每帧全量 `rebuildScene()`**：`OfficeCollaborationView.vue` 将监听键拆分为两层——
     1. 结构签名 `layoutSignature`（`orgVersion + viewMode + activeFloor + activeDeptId + sorted(seatKey:seatIndex:seatKind:jobCategory) + avatarSkin + brandVersion`）：仅在组织结构/楼层/成员名单/岗位/品牌/皮肤变更时触发局部或场景重建；
     2. 态值变更（`status` / `topic_label` / `pending_directive_count` / `online_state`）：仅调用 `scene.updateMember(item)` 增量重绘受影响工位的显示器与铭牌，**绝不重置相机与飞行动画**；
   - **根除 P1-3① 铭牌白底白点**：抽取统一 `resolveStatusDotHex(status, pendingCount, onlineState)`，所有进入 Canvas2D `fillStyle` 的颜色必须先经 `resolveCssVarColor` 转成 `#rrggbb` / `rgba(...)`（并补单测断言不存在原始 `var(--` 传给 Canvas2D）；
   - **根除 P1-3② 共享 `trailGeometry` 误释放**：`playBeacon()` 结束清理时仅释放每个信标独享的材质（或独立克隆几何），保留模块级共享 `trailGeometry` 直至整场景 `dispose()`，补回归单测连续播放 3 次信标几何 `attributes.position` 仍有效；
   - **根除 P1-3③ 纹理泄漏**：`OfficeWorkstationGrid.ts` 创建每台工位的 `nameplateTexture.texture` 与显示器 `screenTexture` 全部调用 `track(texture)`，补单测验证 `rebuild()` 后旧纹理均被 `dispose()`。
3. **2D 与列表多分区同步**：
   - `Office2DFloorPlan.vue` 与 `OfficeMemberList.vue` 同步提供「园区总览（按部门独立区域卡片分组，含 0 人空部门与总部区）↔ 单部门展开」视图，WebGL 异常自动降级零信息损失。

---

### D4 3D 公司品牌视觉 + 员工岗位特征 + AI 数字员工工位与离线态（任务 187 / A98）

1. **公司品牌视觉渲染（`OfficeBrandRenderer.ts`）**：
   - 入口磨砂玻璃门中央蚀刻半透明企业 Logo 纹样；园区前台主背景墙悬挂立体品牌灯箱（企业 Logo + 公司名称 + 标语）；待机商务屏保左下/顶部叠加公司品牌标识与主色光条；
   - Logo 纹理采用异步同源 `Image` 加载 + 渲染进 `CanvasTexture`，未配置 Logo 或加载异常时平滑绘制风帆默认几何徽标（绝不白屏或报 WebGL 纹理错误）。
2. **岗位特征铭牌与程序化道具（`AvatarBuilder.ts` + `OfficeWorkstationGrid.ts`）**：
   - 胶囊铭牌扩大垂直比例呈现双行：`姓名`（粗体深色）+ `岗位称谓`（次级灰蓝，如 `高级后端工程师`；空则回退角色标签）+ 左侧状态圆点 + 底部岗位大类细色条；
   - 8 类 `job_category` 对应轻量化程序化桌面/角色配件（全用基本几何体组合并按类合批，零外部 `.glb`）：`engineering`（双屏支架+头戴耳机）、`design`（彩色色板+数位笔）、`product`（便利贴立牌）、`finance_hr`（文件夹+计算器板）、`sales`（柱状趋势小牌）、`ops`（双绿灯状态盒）、`executive`（深胡桃大班台+高盆景）、`general`（极简记事本）。
3. **人机同场 AI 数字员工工位**：
   - 部门内按固定区域（或紧邻人类工位排尾）排布 `seat_kind !== 'human'` 的 AI 工位：地面铺设低饱和度冰蓝全息圆环底座（`#38bdf8`），转椅处替换为主色调统一的圆润数字助手/机器人 3D 形象（带微浮呼吸动效），铭牌左标 `AI` 蓝底胶囊；
   - 点击 AI 工位时，`EmployeeActivityDrawer.vue` 进入只读 AI 模式：展示 AI 类型（共享智能体 / 定时自动化）、所属部门、当前态与近 7 日脱敏执行记录/成功失败统计（复用现有 `automation_runs` 元数据或脱敏聚合时间轴，**绝不透出提示词或会话正文**，且隐藏人类批示下发区）。
4. **离线态视觉表达**：
   - `online_state === 'offline'` 时：显示器绘制深灰低亮度熄屏微光（带柔和「离线」小标），转椅轻转 22° 呈空置感，小人半透明休眠/离席占位（视觉上清晰区分于在线 `idle` 亮屏屏保的在岗人员），铭牌圆点呈浅灰。

---

### D5 钉钉 / 飞书 / 企业微信统一单点登录（SSO）与批示卡片免登 Deep Link（任务 188 / A99）

1. **后端统一 IM SSO 抽象（复用不重造）**：
   - 将既有 `internal/application/service/dingtalk_sso.go` 中的 `DingTalkUserGateway` / `UserServiceDingTalkGateway` / `DingTalkIdentityStore` 复用为统一 `IMSSOService`（保持 `DingTalkSSOService` 与 `/auth/dingtalk/*` 路由签名 100% 兼容）；
   - 定义统一 `IMSSOExchanger` 接口：`Provider() string`、`BuildAuthorizeURL(redirectURI, state string) (string, error)`、`ExchangeUser(ctx, authCode string) (*types.IMSSOUserInfo, error)`；
   - 落地三个实现（均走 `secutils.NewSSRFSafeHTTPClient`）：
     1. 既有钉钉 `dingTalkSSOClient`（`DINGTALK_APP_KEY` / `DINGTALK_APP_SECRET`）；
     2. 新增飞书 `feishuSSOClient`（`FEISHU_APP_ID` / `FEISHU_APP_SECRET`，换取 `app_access_token` → `authen/v1/oidc/access_token` → `authen/v1/user_info` 获取 `open_id`/`union_id`/`user_id`/`name`/`email`）；
     3. 新增企业微信 `wecomSSOClient`（`WECOM_CORP_ID` / `WECOM_AGENT_ID` / `WECOM_APP_SECRET`，扫码授权 `login.work.weixin.qq.com/wwlogin/sso/login` / 工作台 OAuth → `gettoken` → `auth/getuserinfo` + `user/get` 获取 `userid`/`name`/`email`）。
   - 新增通用 `IMSSOHandler` 注册 `/auth/feishu/{config,url,callback,bind}` 与 `/auth/wecom/{config,url,callback,bind}`，沿用钉钉已验证通过的安全契约：
     - 独立 per-provider HttpOnly Cookie（`feishu_sso_nonce`/`feishu_oauth_state_mode`、`wecom_sso_nonce`/`wecom_oauth_state_mode`），反代 HTTPS `isHTTPSRequest` 自动 `Secure`；
     - `secutils.OIDCStatePayload` 扩展 `RedirectPath string`；新增 `secutils.ValidateSafeInternalRedirect(raw string) string` 严格校验站内相对路径（必须以 `/` 开头、禁止 `//`、`\`、控制字符、协议前缀，否则返回 `""`）；
     - 签发本地 JWT 前强制校验 `user.IsActive` 与任务 157 `AuthWithRevocation` 冻结态——离职/冻结账号一律拒绝签发 token（返回 `403/401` + `audit_logs` `auth.sso_denied_inactive`）。
2. **前端统一登录页、绑定面板与批示卡片免登 Deep Link**：
   - `Login.vue` 并行请求 `/auth/{dingtalk,feishu,wecom,oidc}/config`，动态渲染已启用的三端 IM SSO 按钮（新增 `feishu.svg`/`wecom.svg`）；登录页识别 URL `?redirect=<safePath>` 与 `?sso=dingtalk|feishu|wecom` 参数，将其透传至 `/auth/:provider/url` 的 `redirect_path`，回调成功后跳回校验后的 `redirect_path`；
   - 个人账号设置增加「第三方 IM 绑定」区，展示钉钉/飞书/企微绑定状态与扫码绑定按钮（调用 `/auth/:provider/bind`）；
   - `DirectiveIMNotifier.NotifyDirective` 若配置了 `WEKNORA_PUBLIC_BASE_URL`，自动构造 `DetailURL = base + "/platform/my-collaboration?directive_id=" + directive.ID` 写入审批/批示卡片；路由守卫未登录访问 `/platform/my-collaboration?directive_id=...` 时保留完整站内 `redirect` 跳至 `/login`，SSO 登录后直达并自动展开对应批示。

---

### D6 三端 IM 组织架构与岗位单向自动同步及全量收口（任务 189 / A100）

1. **复用泛化通讯录对账引擎（`im_directory_sync.go`）**：
   - 泛化既有 `internal/application/service/dingtalk_directory_sync.go` 为多源 `IMDirectorySyncService`（支持 `source ∈ {"dingtalk","feishu","wecom"}`，保留 `NewDingTalkDirectorySync` 兼容包装避免破坏任何既有单测）：
     - 扩展 `DirectoryUser`：`JobTitle string`、`JobCategory string`、`Email string`、`Active bool`（默认 `true`，仅显式标记离职/停用为 `false`）；
     - 内置 `InferJobCategoryFromTitle(title string) string` 启发式映射（研发/工程/前端/后端/算法/测试→`engineering`、设计/UI/UX→`design`、产品→`product`、财务/人事/HR/法务/行政→`finance_hr`、销售/商务/市场→`sales`、运维/运营→`ops`、总监/VP/CEO/总经理→`executive`），仅当现有 `job_category == "" || == "general"` 时自动写入，**绝不覆盖管理员手工指定的岗位大类**；
     - 新增 `FeishuDirectoryClient`（飞书 `contact/v3/departments` 与 `contact/v3/users` 分页拉取，含 `job_title`）与 `WeComDirectoryClient`（企微 `department/list` 与 `user/list`，含 `position` 映射为 `JobTitle`），全部走 `NewSSRFSafeHTTPClient`；
     - 部门改名处理：当 `external_org_nodes` 已映射某 `tenant_id` 且源端部门名变化时，更新 `tenants.name` 与 `external_org_nodes.name` 并记 `department.synced_renamed` 审计；
     - 严格来源隔离：移除失效成员资格与停用缺失部门时，**仅作用在 `external_org_nodes.source == 当前 provider` 的受管集合上**，绝不误停用纯手工创建的部门或非同步管理员。
2. **离职即时吊销与 3D 园区实时联动**：
   - 当同步检测到某用户 `Active == false` 或被移出该来源下全部有效部门且无其他活跃部门成员行时，在同一收口流程中置 `users.is_active = false`、调用任务 157 窄接口 `RevokeUserTokens(ctx, userID)`（更新 `tokens_revoked_after` + 刷新 `authrevocation` 缓存）并记录 `audit_logs` `im_sync.user_offboarded`；
   - 事务成功提交后，只要本次同步存在部门或成员/岗位变更，即调用 `OfficeOrgChangeNotifier.NotifyOrgChanged(rootTenantID, "im_sync:" + provider)`，驱动 3D 办公园区实时更新分区与工位。
3. **管理员同步管理面与周期调度**：
   - 新增公司管理员专属接口（`routes_enterprise.go` 挂 `PathTenantMatch()`，非公司管理员 `403`）：
     - `GET /api/v1/tenants/:id/im-sync/status`：返回 `dingtalk`/`feishu`/`wecom` 三端凭据配置态、最近同步时间/状态/统计摘要（绝不返回任何 Secret）；
     - `POST /api/v1/tenants/:id/im-sync/:provider/trigger`：带单飞互斥锁（同源并发同步返回 `409`）与限流，执行一次完整对账并返回统计结果，落 `audit_logs` `im_sync.triggered`；
   - 泛化 `DingTalkDirectorySyncRunner` 为 `IMDirectorySyncRunner`，支持按环境变量配置开启一个或多个已配凭据渠道的定时增量对账；前端 `Departments.vue` 顶部增加「IM 组织同步」状态条与一键同步按钮（6 语言）。
