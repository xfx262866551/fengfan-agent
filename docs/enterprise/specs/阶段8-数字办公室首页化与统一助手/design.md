# design：数字办公室首页化与统一助手（阶段 8）

> 对应 `requirements.md`（R1–R6，A101–A106）与 `tasks.md`（任务 190–195）。
> 施工主轴：**代码开发先行（D1–D5 / 任务 190–194），全量美术与视觉精修后置独立收口（D6 / 任务 195）**。
> 工程原则：**最大化复用现有底座**（`AssistantPanel.vue`、`AssistantPageBridge.vue`、`internal/agent/operations`、`ExecutionGuard`、`SupervisorDirectiveService`、`OfficeCollaborationService`、`TeamPresenceAggregator`、`office3d/*`、`GlobalCommandPalette`、`WikiPortalService`、`PortalView.vue`），严守四条硬纪律：
> 1. **容器零匿名接口断言（任务 174）**：`internal/container/container.go` 永久保持 `0` 处 `.(interface{...})` 断言，新依赖全部经强类型窄接口装配；
> 2. **隐私白名单 DTO 零原文**：办公室态势快照、SSE、待办摘要与大屏类型物理不含 `prompt`/`answer`/`content`/`personal_kb_name`/路径/文件名；
> 3. **Three.js 严格懒加载**：`assert-three-lazy.mjs` 在 `frontend/dist` 与 `web/` 双产物保持主包 `0` three；
> 4. **双库迁移成对同步**：凡涉及表结构变更，从 PG `000180` / SQLite `000086` 起按提交顺序成对递增，同步更新 `expectedSQLiteMigrationVersion` 并在迁移测试断言新列存在。

---

### D1 既有功能缺陷清零 + 全员可见范围与统一待办后端底座（任务 190 / A101 · 代码先行）

1. **办公室 6 档层级栈解除点击阻断（`OfficeCollaborationView.vue` / `OfficeHudBar.vue` / `OfficeMemberList.vue`）**：
   - 在 `OfficeCollaborationView.vue` 统一声明 6 档 CSS 变量层级栈：`--office-z-canvas: 0` ＜ `--office-z-alt-view: 10` ＜ `--office-z-hud: 20` ＜ `--office-z-assistant: 30` ＜ `--office-z-drawer: 40` ＜ `--office-z-modal: 50`，先彻底解除抽屉标题/关闭钮/页签与列表批量操作栏被 HUD 压住无法点击的功能阻断（精细像素留白留至 D6 统一美化）。
2. **只读知识门户 `403` 定性修复、Markdown 安全渲染与消除 `eval/status 404`**：
   - **门户管理 `403`（`WikiPortalService` / `WirePortalScopeAuthorizer`）**：通过真实 API 建公司库复现公司根租户 Owner 调用 `GET /api/v1/knowledge-bases/:id/portal`，核对 `CheckWritableForKB` 与未发布态区分，确保公司 Owner 返 `200`（未发布不误报无权限）、部门管理员只读、员工 `403`，在自查表写明定性结论；
   - **安全 Markdown 渲染（`PortalView.vue:42`）**：复用主对话同源安全 Markdown 渲染与 XSS 净化器替代裸 `{{ page.content }}`，单测验证 `<script>`/`javascript:` 被剥离；
   - **消除 `GET /api/v1/eval/status 404`**：对齐真实路由或在评测未装配时跳过探测，消除全站控制台网络噪音。
3. **后端全员可见范围与无部门态（`OfficeCollaborationService` / `TeamPresenceAggregator`）**：
   - 扩展 `OfficeCollaborationService` 范围裁剪：公司管理员 `company`、部门管理员 `department`、普通员工升级为 `department_peer`（返回本部门同事 + 本部门共享 AI 工位白名单态势，查他人时间轴与对真人发令仍返回 `403` + `rbac.access_denied` 审计）、无部门/停用部门用户返回 `scope: "unassigned"`（空组织数据，零泄露）。
4. **统一待办聚合接口（`GET /api/v1/me/todos`）**：
   - 新增只读聚合服务 `MyTodoAggregatorService` 与 Handler（全部依赖经强类型窄接口装配，容器 `0` 匿名断言），并行只读汇总 5 路既有数据源：`SupervisorDirectiveService`（收到批示）、`DocumentWorkflowService`（待审公文）、`hitl.Broker`/`SuspendedRunService`（待确认 Agent 操作）、`AutomationService`/`MCPToolApprovalService`（自动化授权）、`NotificationService`（未读通知）；
   - 输出统一白名单 DTO：`{ id, kind, urgency, title, summary, created_at, deep_link, assistant_prompt }`，按紧急度+时间排序、零全文泄露。

---

### D2 办公室首页功能壳层、个人控制台骨架与统一助手合并（任务 191 / A102 · 代码先行）

1. **首页默认落地与无部门接待态（`frontend/src/router/index.ts` / `Login.vue`）**：
   - 将 `/` 重定向与 `Login.vue` 默认回跳切换至 `/platform/office`（站内合法 `redirect_path` 优先，所有旧深链与 Lite `LITE_LAST_PATH_KEY` 保持不变）；
   - 在 `frontend/src/components/office-shell/` 新建功能组件（最小改动 `platform/index.vue`）：`OfficeBottomChatBar.vue`、`PersonalConsoleOverlay.vue`（第一屏左「我的事」接 `/api/v1/me/todos` + 右「快捷对话与置顶优先前 4 条」、第二屏原菜单功能卡片按角色灰调且无办公室卡、用量仅显本人消耗）、`UnassignedReceptionCard.vue`（无部门临时接待工位，复用 8-42 入部申请）；2D/列表等价，`<768px` 切换列表+对话；本任务保留可折叠左侧菜单，外观保持清晰可用即可，不做过度像素雕琢。
2. **统一助手会话体系合一与历史管理（复用 `AssistantPanel.vue` + `stores/assistant.ts`）**：
   - 合并主聊天页与右侧 `AssistantPanel.vue` 为单一会话 Store（`/platform/chat/*` 作深链互通），底部对话栏输入提交直接驱动同一会话并展开右侧面板，切会话保留消息且后台流式回复不断；
   - 核查既有 `sessions` 表结构与 `SessionHandler`/`SessionHistoryHandler`：复用重命名与本人导出（MD/JSON Blob）；确缺 `is_pinned` 列时成对提交 PG `000180` / SQLite `000086` 迁移（递增 `expectedSQLiteMigrationVersion`）并补 `PATCH /api/v1/sessions/:id/pin`；前端补齐搜索、置顶优先+日期分组、行内重命名、本人导出与二次确认删除（不做外链分享）；「让助手处理/做」统一调用 `startFreshTaskSession` 开新会话。
3. **全站页面上下文与 `@` / `/` 业务唤起（扩展 `AssistantPageBridge.vue`）**：
   - 将 `AssistantPageBridge.vue` 从 7 页扩展覆盖至全部 `/platform/*` 路由（含办公室选中对象白名单元数据）；打通主聊天页页面上下文与 `run_operation`（严格限 `PrincipalWebUser`）；
   - 输入框扩展 `@` 按权提及（同事/AI 工位/知识库/智能体/自动化/文档工作流）与 `/`「业务动作」分组（并存三级提示词模板）；复用 `ExecutionGuard` 与同源确认门禁。

---

### D3 `@x-agent` 业务操作目录全量补齐（任务 192 / A103 · 代码先行）

1. **纯 `@x-agent` 声明补全（`internal/agent/operations`）**：
   - 严格沿用 `internal/agent/operations/catalog.go` 从 Swagger 注释编译操作白名单机制，不新造平行 HTTP 接口，逐一为以下 11 组既有 Handler 补全 `@x-agent` 注解与响应白名单字段投影：
     - 办公室与指令（`OfficeCollaborationHandler`、`SupervisorDirectiveHandler`）；
     - 文档工作流（`DocumentWorkflowHandler`：审/驳/发/导）；
     - 自动化（`AutomationHandler`：授权审批/取消运行）；
     - 运营/预算/质量/健康/审计（`OpsHandler`、`BudgetQuotaHandler`、`KnowledgeQualityHandler`、`HealthOverviewHandler`、`AuditLogHandler`，读为主、点踩转 FAQ 为 `write`）；
     - 组织与成员（`OrgStructureHandler`、`TenantMemberHandler`、`TenantInvitationHandler`、`OrgBorrowHandler`）；
     - 渠道与密钥（`IMHandler`、`EmbedChannelHandler`、`TenantAPIKey`）；
     - 个人数据（`Notification`、`MemoryHandler`、`FeedbackHandler`）；
     - 知识库增强（`WikiPortalHandler`、`EntityAliasHandler`、`ExpiryPolicyHandler`）；
     - 智能体分享与启停（`CustomAgentHandler`）、产出物删除/下载、外部数据源与模型目录（`ExternalDataSourceHandler`、`ModelHandler`）。
2. **风险分级与覆盖守护测试**：
   - 组织/部门/成员变更、审计清理、预算配额变更及全量删除标定 `policy.RiskDestructive`（强制二次确认）；执行经真实 Gin `HandlerDispatcher`，保障 `AuthWithRevocation`、RBAC、`PathTenantMatch` 与 `audit_logs`（`actor_user_id` = 真实发起人）零绕过；
   - 新增 `TestEnterpriseOperationsCatalogCoverage` 断言必选操作 ID 全量在册及 `destructive` 分级正确，并补普通员工与跨部门管理员越权拒绝、审计归因发起人 `-race` 负对照测试。

---

### D4 业务能力迁入办公室面板与左栏渐进收敛（任务 193 / A104 · 代码先行）

1. **集中式业务能力目录与内嵌面板**：
   - 新增 `frontend/src/config/officeConsoleCatalog.ts` 定义全部 13 张业务卡片的角色条件、打开形态（`panel` vs `fullscreen`）、路由深链与「让助手做」引导词；
   - 新增功能版 `OfficeBusinessPanel.vue` 承接知识库、自动化、文档工作流、我的协同四类高频内嵌面板；重型页面（知识库深度管理、自动化编排、组织架构）全屏打开并挂载功能版 `OfficeMiniPiP.vue` 一键返回小窗（全屏期间暂停后台 3D 渲染帧循环）；所有旧路由深链保持可用。
2. **`⌘K` 全覆盖与左栏渐进收敛**：
   - 更新 `GlobalCommandPalette.vue` 覆盖全部 13 项入口与返回办公室/展开控制台动作；
   - 在 `stores/ui.ts` 增加 `classicSidebarVisible` 持久化偏好（暴露于系统设置）；满足「A103 缺口归零且全入口对话+控制台双通」时默认隐藏左栏并可一键恢复经典侧栏；2D、列表与移动端等价打通。

---

### D5 真人对 AI 数字员工工位下发指令与在线本人确认执行（任务 194 / A105 · 代码收尾）

1. **双库成对增量迁移（PG `000180+` / SQLite `000086+`）**：
   - 为 `supervisor_directives` 增 `target_kind VARCHAR(24) NOT NULL DEFAULT 'human'`、`target_entity_id VARCHAR(64) NOT NULL DEFAULT ''`、`execution_session_id VARCHAR(64) NOT NULL DEFAULT ''`，递增 `expectedSQLiteMigrationVersion` 并在迁移测试断言新列存在。
2. **扩展 `SupervisorDirectiveService`（保持正文不可改删、事件只追加、状态单调向前）**：
   - 发令校验：仅允许指向发起人有权调用且 `office_seat_enabled == true` 的部门共享 AI（跨部门 AI 或 `private` 个人智能体返回 `403`）；AI 指令初始状态为 `pending_confirmation`，单调推进至 `executing → completed / failed`；
   - 新增 `POST /api/v1/tenants/:id/directives/:directive_id/confirm`（`PathTenantMatch()`）：强制校验 `caller.UserID == directive.SenderUserID`（他人确认 `403`）且经窄接口 `DirectiveOnlineChecker`（`TeamPresenceAggregator` 实现）确认发起人当前在线（离线保持挂起绝不执行）；通过后原子抢占为 `executing`，经窄接口 `DirectiveAIExecutor` 以**发起人本人身份与权限**创建 Agent 会话或触发单次自动化执行；
   - 态势回写严格白名单（零 prompt/产出正文/路径），指令正文与产出仅发起人可见，台账显「已执行 / 已完成」；`EmployeeActivityDrawer.vue` AI 抽屉与 `DirectiveAuditLedgerModal.vue` 接入发令、本人在线确认与台账展示。

---

### D6 全量 3D/2D 美术视觉精修、首页壳层交互打磨与三分辨率终验（任务 195 / A106 · 独立美术精修）

> **强约束**：本任务仅做前端 CSS/排版/动效/3D 构图与美术打磨，**严禁改动后端鉴权、数据模型与状态机逻辑**。

1. **3D 办公室与品牌墙视觉精修（`OfficeBrandRenderer.ts` / `OfficeCampusBuilder.ts` / `OfficeScene.ts` / `OfficeHudBar.vue`）**：
   - 调整前台深蓝品牌背景墙标语纵坐标或木柜/音箱排布，彻底消除标语半遮挡；
   - 精修 `OfficeHudBar.vue` 分段胶囊（`3D / 2D 平面图 / 列表` 选中态左右 padding `≥8px`、圆角与对比度统一）；
   - `OfficeScene.ts` 的 L1 总览相机按当前楼层 `campusRooms` 合并包围盒（`Box3`）结合**实际可用画布尺寸**（适配底部对话栏 + 右侧助手面板展开/收起后的画布宽高比）动态计算视距，确保 `1440×900` 与 `1280×720` 下 `1F` 全部房间完整入镜不裁切；
   - 精修 AI 工位执行指令时的冰蓝/青色流光与状态视觉反馈。
2. **2D 平面图、表格、知识门户与阶段 8 全新壳层视觉统一**：
   - 精修 `Office2DFloorPlan.vue`（L2 AI 名称双行/Tooltip 完整显示、深色状态卡与工位头留足间距零贴叠）与 `Departments.vue` 岗位表（`1440×900` 固定操作列或折叠菜单免横滚）；
   - 精修 `PortalView.vue` 目录树（去原生按钮边框、清晰悬停与激活态、Markdown 正文排版舒适可读）与知识库门户设置页签（修正单选项阶梯缩进）；
   - 统筹精修底部对话栏、右侧统一助手面板、个人控制台浮层、无部门临时接待工位、办公室内嵌业务面板、悬浮迷你窗与 `<768px` 移动端（`390×844`）扁平可视化质感，核验 6 语言防折行、`localeKeyAudit`、`styleGuard` 与 `assert-three-lazy` 双产物全绿，并输出三分辨率修复前后 `bsk` 截图供复核者亲自肉眼验收。
