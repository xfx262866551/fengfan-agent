# design：数字办公室首页化与统一助手（阶段 8）

> 对应 `requirements.md`（R1–R6，A101–A106）与 `tasks.md`（任务 190–195）。
> 工程原则：**最大化复用现有底座**（`AssistantPanel.vue`、`AssistantPageBridge.vue`、`internal/agent/operations`、`ExecutionGuard`、`SupervisorDirectiveService`、`OfficeCollaborationService`、`TeamPresenceAggregator`、`office3d/*`、`GlobalCommandPalette`、`WikiPortalService`、`PortalView.vue`），严守四条硬纪律：
> 1. **容器零匿名接口断言（任务 174）**：`internal/container/container.go` 永久保持 `0` 处 `.(interface{...})` 断言，新依赖全部经强类型窄接口装配；
> 2. **隐私白名单 DTO 零原文**：办公室态势快照、SSE、待办摘要与大屏类型物理不含 `prompt`/`answer`/`content`/`personal_kb_name`/路径/文件名；
> 3. **Three.js 严格懒加载**：`assert-three-lazy.mjs` 在 `frontend/dist` 与 `web/` 双产物保持主包 `0` three；
> 4. **双库迁移成对同步**：阶段 8 如涉及表结构变更，从 PG `000180` / SQLite `000086` 起按提交顺序成对递增，同步更新 `expectedSQLiteMigrationVersion` 并在迁移测试断言新列存在。

---

### D1 实机走查 6 项缺陷清零与壳层层级栈规范（任务 190 / A101）

1. **办公室 6 档全局层级栈（`OfficeCollaborationView.vue` / `OfficeHudBar.vue` / `OfficeMemberList.vue`）**：
   - 在 `OfficeCollaborationView.vue` 根容器统一声明 CSS 变量层级表，取代散落硬编码 `z-index`：
     - `--office-z-canvas: 0`（Three.js 3D 画布）
     - `--office-z-alt-view: 10`（`Office2DFloorPlan` 与 `OfficeMemberList`）
     - `--office-z-hud: 20`（`OfficeHudBar` 左右悬浮卡）
     - `--office-z-assistant: 30`（预留 8a 底部对话栏与右侧面板）
     - `--office-z-drawer: 40`（`OfficeConfigDrawer`、`EmployeeActivityDrawer` 及后续个人控制台浮层）
     - `--office-z-modal: 50`（`DirectiveAuditLedgerModal` 与高危二次确认弹窗）
   - 为 `OfficeMemberList.vue` 顶部增加与 HUD 高度匹配的安全顶距（`padding-top`）或将批量操作栏纳入独立流式顶区，彻底避免悬浮 HUD 压住「全选本组 / 批量下发指令」。
2. **只读知识门户管理面 `403` 定性与布局修正（`WikiPortalService` / `WirePortalScopeAuthorizer` / 知识库门户设置组件）**：
   - 排查链路：通过真实 API 创建公司级知识库，以公司根租户 Owner 身份请求 `GET /api/v1/knowledge-bases/:id/portal`，逐段核查 `container.go` 中 `service.WirePortalScopeAuthorizer(kbs, portals)` 装配、中间件 `TenantID` 与 `CheckWritableForKB` 对公司根租户 Owner 的判定，以及门户未发布返回 `404`/`empty` 时前端是否正确识别为「未发布」而非落入「无权限」提示分支；
   - 修正门户设置页签内 3 档访问范围单选组（`t-radio-group`）的 Flex/块级布局，消除阶梯状缩进；
   - 在 `验收自查表.md` 明确写清复现定性结论（「真缺陷并已修复」或「仅种子数据成因，已修正布局」）。
3. **只读知识门户安全 Markdown 渲染与目录树（`PortalView.vue`）**：
   - 替换 `frontend/src/views/knowledge/PortalView.vue:42` 的纯文本插值 `<div class="portal-page__content">{{ page.content }}</div>`，直接复用主对话消息同源的安全 Markdown 渲染与 DOMPurify/白名单净化工具（渲染标题、加粗、列表、代码块、表格，自动剥离 `<script>`、`onerror` 与 `javascript:` 协议）；
   - 为 `.portal-node` 目录树按钮补充 `border: none; background: transparent;` 与悬停/激活高对比态样式，消除浏览器原生边框。
4. **3D 品牌墙避让、HUD 分段胶囊与 L1 相机包围盒取景（`OfficeBrandRenderer.ts` / `OfficeCampusBuilder.ts` / `OfficeScene.ts` / `OfficeHudBar.vue`）**：
   - 抬升前台品牌墙标语排版基准线或下移/两侧错开前方矮柜与音箱坐标，确保标语完整清晰无遮挡；
   - `OfficeHudBar.vue` 视图切换胶囊的激活态增加 `padding: 4px 10px`（左右 `≥8px`）与圆角背景；
   - `OfficeScene.ts` 的 L1 总览相机依据当前楼层 `campusRooms` 合并包围盒（`Box3`）与视口宽高比（`aspect`）动态计算安全视距与倾角，确保 `1440×900` 与 `1280×720` 下 `1F` 三房间完整入镜。
5. **2D 平面图与部门岗位表布局优化（`Office2DFloorPlan.vue` / `Departments.vue`）**：
   - `Office2DFloorPlan.vue` L2 工位卡采用垂直 flex 明确分区（工位头与深色显示器状态区留固定 `gap` 不重叠），AI 工位名称支持 2 行折行 + `title`/`t-tooltip` 完整展示；
   - `Departments.vue` 员工岗位表收紧邮箱/岗位列宽并将操作列设为 `fixed: 'right'`（或折叠低频操作进下拉菜单），保证 `1440×900` 免横滚可见可点。
6. **消除 `/api/v1/eval/status` `404` 噪音**：
   - 定位前端请求 `/api/v1/eval/status` 的调用点（能力探测或侧栏菜单初始化）与后端 `EvalConsoleHandler` 路由注册，使路由真实对齐或在评测模块未启用时通过统一能力位跳过轮询，确保全站走查控制台 `0` 报错。

---

### D2 办公室首页壳层、全员可见范围、个人控制台与统一待办（任务 191 / A102）

1. **首页路由与登录回跳（`frontend/src/router/index.ts` / `Login.vue`）**：
   - 将 `/` 重定向与 `Login.vue` 默认落地页由 `/platform/knowledge-bases` 切换为 `/platform/office`；有合法站内 `redirect_path`（经 `sanitizeInternalRedirect` 校验）时仍优先跳转深链；保留 Lite 端 `LITE_LAST_PATH_KEY` 恢复机制。
2. **后端可见范围扩展与无部门态（`OfficeCollaborationService` / `TeamPresenceAggregator`）**：
   - 扩展 `OfficeCollaborationService` 的范围裁剪模型：
     - 公司管理员：`company`（全公司多分区）；
     - 部门管理员：`department`（本部门）；
     - **普通员工**：由原先 `self` 升级为 `department_peer`（返回本部门同事 + 本部门共享 AI 工位的白名单态势列表与本部门 Zone，绝不返回其他部门数据；`GetMemberTimeline` 查他人仍 `403` + `rbac.access_denied` 审计；`SupervisorDirectiveService.CreateDirective` 对真人同事仍 `403`）；
     - **无部门 / 部门停用用户**：返回空部门列表 + `scope: "unassigned"` 标识，前端渲染「待分配部门 · 临时接待工位」与复用 8-42 的「申请加入部门」入口，不返回任何企业内部部门或成员数据。
3. **统一待办聚合接口（`GET /api/v1/me/todos`）**：
   - 新增轻量只读聚合服务 `MyTodoAggregatorService` 与 Handler（全部依赖经命名窄接口装配，容器 `0` 匿名断言），并行只读汇总 5 路既有数据源：
     1. `SupervisorDirectiveService`（我收到的未完结批示）；
     2. `DocumentWorkflowService`（待我审批的文档工作流）；
     3. `hitl.Broker` / `SuspendedRunService`（待我确认的 Agent HITL 操作）；
     4. `AutomationService` / `MCPToolApprovalService`（待我授权的自动化审批）；
     5. `NotificationService`（未读通知）。
   - 输出统一白名单 DTO：`{ id, kind, urgency, title, summary, created_at, deep_link, assistant_prompt }`，严禁携带文档/会话全文；按 `urgency`（高→低）+ 时间倒序排列。
4. **办公室壳层与个人控制台前端（新独立组件，最小改动 `platform/index.vue`）**：
   - 在 `frontend/src/components/office-shell/` 下新建模块化组件：`OfficeBottomChatBar.vue`（底部常驻对话输入栏）、`PersonalConsoleOverlay.vue`（点本人工位/头像展开的浮层控制台，第一屏左「我的事」+ 右「快捷对话与置顶优先前 4 条会话」，第二屏原菜单功能卡片按角色灰调并悬停提示所需角色，用量区仅显示本人使用量不露模型/配额/预算）、`UnassignedReceptionCard.vue`（无部门临时接待工位）；
   - `OfficeCollaborationView.vue` 与 `Office2DFloorPlan.vue` / `OfficeMemberList.vue` 均支持点击本人工位打开 `PersonalConsoleOverlay`，`<768px` 自动落入列表视图 + 底部对话栏；
   - `platform/index.vue` 中原 `Menu.vue` 在 8a 阶段保持完整且支持折叠。

---

### D3 统一助手合并、会话历史管理与全站上下文（任务 192 / A103）

1. **会话体系合一（复用 `AssistantPanel.vue` + `stores/assistant.ts` + 既有 `sessions` API）**：
   - 将主聊天页与右侧 `AssistantPanel.vue` 收拢至同一套会话 Store（单一 `activeSessionId`、共享流式控制器与消息缓存）；`/platform/chat/*` 作为深链路由打开同一会话内容；
   - `OfficeBottomChatBar.vue` 输入提交后直接写入当前会话（若未展开右侧面板则自动展开 `AssistantPanel` 停靠/悬浮承接流式输出）；面板折叠或切会话时流式请求在 Store 中持续接收直至结束。
2. **会话历史全功能（搜索/置顶/重命名/导出/二次确认删除）**：
   - 先核查 `sessions` 表与既有 `SessionHandler` / `SessionHistoryHandler` 接口：复用既有会话重命名与导出能力（对齐 7.2-25 / 任务 158 脱敏与个人隔离）；若 `sessions` 表缺少 `is_pinned` 字段，则提交成对迁移（PG `000180` / SQLite `000086`，递增 `expectedSQLiteMigrationVersion`）补齐置顶字段与 `PATCH /api/v1/sessions/:id/pin`；
   - 前端 `AssistantPanel.vue` 历史视图增加：顶部搜索框、置顶优先 + 日期分组列表、行内重命名、本人导出（MD/JSON Blob 下载）、以及删除二次点击确认（明确不提供任何公开分享外链）；
   - 「让助手处理 / 让助手做」动作统一调用 `assistantStore.startFreshTaskSession({ prompt, pageContext })`，强制新建独立会话。
3. **全站页面上下文与 `@` / `/` 业务唤起（扩展 `AssistantPageBridge.vue`）**：
   - 将 `AssistantPageBridge.vue` 的路由感知映射从 7 页扩至全部 `/platform/*` 业务路由，并监听办公室 Store 中当前选中的部门/员工/AI 工位元数据（仅白名单 ID/名称/岗位）；
   - 主聊天页接入 `AssistantPageBridge` 与 `run_operation`（后端仍强校验仅 `PrincipalWebUser` 可调用操作目录）；
   - 统一输入框扩展 `@` 提及源（按当前用户权限过滤：本范围同事、本部门 AI 工位、知识库、智能体、自动化、文档工作流）与 `/`「业务动作」分组（并存既有三级提示词模板）。
4. **同源权限与确认门禁**：
   - 复用后端 `ExecutionGuard`（执行前实时查 `user.IsActive` + 角色权限）与 HITL 二次确认通道，前端在右侧面板内渲染与菜单一致的确认卡片；无权调用时返回清晰的中文拒绝说明及所需角色。

---

### D4 `@x-agent` 业务操作目录全量补齐（任务 193 / A104）

1. **零新增冗余接口，纯 `@x-agent` 声明补全（`internal/agent/operations`）**：
   - 延续 `internal/agent/operations/catalog.go` 从 Swagger 注释编译操作白名单的既定机制，逐模块为以下 11 组既有 Handler 补全 `@x-agent` 注解与响应字段白名单投影（`Field`），绝不绕过路由或新写平行端点：
     - **办公室与指令**：`OfficeCollaborationHandler`（态势/时间轴）、`SupervisorDirectiveHandler`（发令/回复/完结/台账/我的收件箱）；
     - **文档工作流**：`DocumentWorkflowHandler`（审批/驳回/发布/导出）；
     - **自动化**：`AutomationHandler`（授权审批/取消运行）；
     - **治理与只读运营**：`OpsHandler`、`BudgetQuotaHandler`、`KnowledgeQualityHandler`（读为主；点踩转 FAQ 为 `write`）、`HealthOverviewHandler`、`AuditLogHandler`；
     - **组织与成员**：`OrgStructureHandler`、`TenantMemberHandler`、`TenantInvitationHandler`、`OrgBorrowHandler`；
     - **渠道与密钥**：`IMHandler`、`EmbedChannelHandler`、`TenantAPIKey`；
     - **个人数据**：`Notification`、`MemoryHandler`、`FeedbackHandler`；
     - **知识库增强**：`WikiPortalHandler`、`EntityAliasHandler`、`ExpiryPolicyHandler`；
     - **智能体/产出物/数据与模型**：`CustomAgentHandler`（分享/启停）、产物删除/下载、`ExternalDataSourceHandler`、`ModelHandler` 与目录发布。
2. **风险分级红线与守护测试**：
   - 组织/部门/成员变更、审计清理、预算配额变更及全量删除操作统一标记 `policy.RiskDestructive`（触发二次确认）；
   - 执行仍经真实 Gin `Dispatcher`（`operations.HandlerDispatcher`），确保 `AuthWithRevocation`、RBAC、`PathTenantMatch` 与 `audit_logs`（`actor_user_id` = 真实发起人）零绕过；
   - 在 `internal/agent/operations/` 新增覆盖断言测试 `TestEnterpriseOperationsCatalogCoverage`，显式列出全部必选 operation ID 并断言悉数存在且高危项风险等级为 `destructive`；在 `internal/handler/` 或 `operations` 补齐普通员工调 `destructive` 组织操作被拒、部门管理员跨部门被拒及审计归因发起人的负对照测试。

---

### D5 业务迁入办公室面板与左栏渐进收敛（任务 194 / A105）

1. **个人控制台第二屏业务卡片闭环**：
   - 定义集中式能力目录 `frontend/src/config/officeConsoleCatalog.ts`，统一声明全部 13 张业务卡片的名称、图标、所需角色/能力位、打开形态（`panel` 内嵌面板 vs `fullscreen` 重型全屏页）、默认路由深链及「让助手做」引导词；无权限时自动灰调并在悬停 Tooltip 说明所需角色。
2. **内嵌业务面板与重型页迷你悬浮窗**：
   - 在办公室壳层右侧/主区支持以内嵌面板（`OfficeBusinessPanel.vue`）直接承载高频轻交互页面：知识库速览、自动化列表、文档工作流审阅、我的协同与批示；
   - 点击重型管理页（知识库深度管理、自动化编排、组织架构与成员管理等）时正常进入对应全屏路由，同时在左下/右下渲染轻量 `OfficeMiniPiP.vue` 悬浮小窗（显示当前在岗/待办计数并支持一键返回 `/platform/office`，全屏期间自动挂起 3D `requestAnimationFrame` 零后台 GPU 消耗）；所有旧路由深链保持原样直达。
3. **`⌘K` 与左侧菜单收敛门禁**：
   - 更新 `GlobalCommandPalette.vue` 收录控制台全部 13 项业务入口与「返回办公室」「展开个人控制台」快捷动作；
   - 在 `stores/ui.ts` 增加 `classicSidebarVisible` 用户偏好（持久化在 `localStorage` 并暴露于「系统设置 → 通用/界面」）；满足「A104 缺口为 0 且控制台+对话双通」条件时默认折叠/隐藏传统左栏，用户随时可一键切回经典侧栏。

---

### D6 真人对 AI 数字员工工位下发指令、在线本人确认执行与收口（任务 195 / A106）

1. **双库增量迁移（PG `000180+` / SQLite `000086+`）**：
   - 为 `supervisor_directives` 新增：
     - `target_kind VARCHAR(24) NOT NULL DEFAULT 'human'`（枚举：`human` / `ai_agent` / `ai_automation`）；
     - `target_entity_id VARCHAR(64) NOT NULL DEFAULT ''`（AI 工位对应的 `custom_agent.id` 或 `automation.id`）；
     - `execution_session_id VARCHAR(64) NOT NULL DEFAULT ''`（确认执行后关联的会话或自动化运行 ID，仅发起人可读）；
   - 递增 `expectedSQLiteMigrationVersion` 并在 `TestSQLiteMigrations*` 断言新列存在；兼容既有 `target_kind='human'` 记录零回归。
2. **服务层状态机与在线确认执行器（扩展 `SupervisorDirectiveService`）**：
   - 保持既有的「正文不可改删 + 事件只追加 + 状态单调向前」三条铁律；为 AI 目标定义专属单调流转：`pending_confirmation → executing → completed`（或 `failed`）；
   - **发令权校验**：允许拥有对应部门/公司权限的真人（含普通员工对本部门已启用 AI 工位、管理员对本范围 AI 工位）发起 AI 指令；强制校验目标 AI 归属合法且 `office_seat_enabled == true` 且非 `private` 个人智能体，跨部门或 `private` 返回 `403`；
   - **在线本人确认端点**：新增 `POST /api/v1/tenants/:id/directives/:directive_id/confirm`（挂 `PathTenantMatch()`）：
     - 严格校验 `caller.UserID == directive.SenderUserID`（他人代确认返回 `403`）；
     - 经注入的窄接口 `DirectiveOnlineChecker`（由 `TeamPresenceAggregator` 实现，零匿名断言）校验发起人当前处于在线态（离线时拒绝执行并保持 `pending_confirmation`，绝不后台偷偷执行）；
     - 校验通过后原子抢占状态为 `executing`，通过窄接口 `DirectiveAIExecutor` 以**发起人本人 `ctx` 与身份权限**发起 `CustomAgent` 对话执行或触发 `Automation` 单次运行，执行结果只落 `execution_session_id` 与脱敏终态 `completed`/`failed` + 追加 `directive_events` + 写 `audit_logs`（审计不写指令正文或路径）。
3. **办公室大屏白名单回写与前端闭环**：
   - AI 指令执行期间向 `TeamPresenceAggregator` 上报脱敏工作态（AI 工位显示「执行指令中」与流光动画，结束回归待命）；办公室快照与 SSE 物理不含指令正文与产出正文；
   - 升级 `EmployeeActivityDrawer.vue` 的 AI 工位模式：新增向该 AI 工位下发指令表单、发起人本人「在线确认执行」按钮与仅发起人可见的执行结果跳转链接；`DirectiveAuditLedgerModal.vue` 展示「已执行 / 已完成」状态。
4. **全量门禁与三分辨率收口**：
   - 跑通全量 Go `-race`、双构建、`verify-enterprise.py`、`test_verify_enterprise.py`、`assert-three-lazy.mjs`、`check-trace.py`，并以 `bsk` 完成 `1440×900`、`1280×720` 及 `390×844`（移动端列表+对话）三分辨率终验。
