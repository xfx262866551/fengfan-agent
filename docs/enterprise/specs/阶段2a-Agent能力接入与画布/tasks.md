# tasks：Agent 能力接入与画布（阶段 2a）

状态：草稿　档位：C　来源 PRD：7.2-53、7.2-54

> 任务编号从 **75** 起（1d 已用到 74）。验收 A67–A70。

## 1 任务概览

| 编号段 | 主题 | 任务数 |
|:------ |:---- |:------ |
| 75 | 能力接入三分法落到评审规则 | 1 |
| 76–78 | 营销出图 agent 化（Skill + tool + 引导） | 3 |
| 79–81 | 画布（面板、版本、能力校验） | 3 |
| 82 | OA 的 MCP 通道 | 1 |
| **合计** | | **8** |

**建议执行顺序**：75 → 76 → 77 → 78 → 79 → 80 → 81 → 82
（76 在 77 之前：先让 agent 会问，再让 agent 会画）

## 2 任务表

| # | 任务 | 验证 | 验收 |
|:--|:-----|:-----|:-----|
| 75 | **能力接入三分法写成评审规则**：在 `AGENTS.md` 与 PRD 落一条——新增能力必须声明属于 tool / MCP / Skill，禁止只做 HTTP 端点 + 前端按钮 | 文档中存在该规则；拿营销出图做反例说明 | A67⑤ |
| 76 | **营销出图 Skill 编写**：`marketing-image` Skill，含「开始时检查什么、缺什么问什么、能查的自己查、出图后怎么自检、不满意怎么重试」；用现成 `ask_user` 工具，不新建工具 | 用户说「做张新品海报」→ agent 弹尺寸选项（方图/竖图/横图），品牌规范能查到就不问 | A68②③⑤ |
| 77 | **`generate_marketing_image` tool 化**：在 `agent/tools/` 新建 tool，内部复用现有 `MarketingService`；支持 `reference_image` 参数（图生图）；保留原 HTTP 端点不动 | agent 在对话中能直接出图；`catalog.go` 能查到该 tool；原 `/marketing/images` 仍可用 | A68① |
| 78 | **出图结果推送到画布**：tool 返回后，前端把图片推入画布当前版本，同时在对话里展示 | 出图后右侧画布出现图片，对话里也有 | A68④ |
| 79 | **画布面板**：`CanvasPanel.vue`，右侧常驻可关闭；至少支持图片渲染；带下载 | 出图后右侧显示；关闭后可从对话重新打开 | A69①②⑤ |
| 80 | **画布版本历史**：每次改写新增版本，可回看切换；保留最近 N 个（默认 10） | 连改 3 次后第 1 版仍能找回；超出上限删最旧 blob 但保留元数据 | A69③④⑥ |
| 81 | **出图模型能力声明与校验**：配置项 `MARKETING_IMAGE_CAPABILITIES`（逗号分隔的能力列表）；模型不支持 `image2image`/`edit` 时，画布的「继续改」禁用并说明原因 | 配一个只有文生图的模型 → 「继续改」按钮禁用且有提示；换成支持图生图的 → 可用 | A70 |
| 82 | **OA 的 MCP 通道**：保留现有 `query_external_db` tool（双轨），新增 MCP 接入方式，企业可自写 server；提供一份 MCP server 示例 | 内置 tool 仍可用；按示例写的 MCP server 能被 agent 发现并调用 | A67③ |
| 101 | ✅ **修复：实时 SSE 把出图结果删空**。`clientStripFieldsByTool` 补 `ToolGenerateMarketingImage: {}`（空条目避免 nil 回落到落库表；活流保留 blob，落库仍剥） | 回归测试 `TestMarketingImageClientKeepsBlobButPersistStripsIt`：client 含 `image_data_uri`、persist 不含 | A68④ |
| 102 | ✅ **修复：前端读错 SSE 载荷层级**。`pushMarketingImageToCanvas` 改为顶层读 `image_data_uri`，保留 `data` 子对象兼容（重放/历史路径）；`MarketingImageResult.vue` 本就取顶层，无需改 | 浏览器实测：出图后画布出新版本、对话卡片渲染图片（v6b 联跑） | A68④ |
| 103 | ✅ **修复：图生图「上一张」跨轮丢失**。`LastImageCache` 导出，`agentService.marketingImageLast` 持有共享实例，`NewMarketingImageTool(...).WithLastCache(...)` 注入 | `TestMarketingImageToolSharedLastCacheAcrossInstances`（两实例模拟两回合）；实弹两回合 `reference_image="last"` 均命中（审计 refs=1） | A68⑤ |
| 104 | **修复：host/Lite 后端内置 Skill 不可达**。`hostSkillsForRun` 末尾合并 `builtinOfficeSkillRows`；确认 host 后端 `offerSkills` 判定 | `read_file(skill://marketing-image/SKILL.md)` 返回内容 | A67④ |
| 105 | **补验：品牌库自查**（依赖 104）。绑含品牌规范的部门库复跑「做张新品海报」 | 工具序列含 `search_knowledge`，且 `ask_user` 不问品牌色/字体 | A68③ |
| 106 | ✅ **补验：画布版本与切回**（依赖 101/102）。连续出两张图 | v6b CDP 联跑：画布 5 个版本 chip（文生图 + 图生图自检链），切回 v1 内容真切换（createdAt 变化），对话多张图可见 | A68④ |
| 108 | ✅ 已修并双构建验收（2026-11-21，`9ca1ba4`） **修：标准构建下内置 Skill 仍不可达**（104 只覆盖了 desktop/Lite 分支）。`effectiveTenantSkills` 在 `configID == ""` 时第一行 return nil，内置技能一起被挡；参照 104 思路先返回 `builtinOfficeSkillRows`（不吃 cfg）而非 nil | 标准构建（`-tags sqlite_fts5 ./cmd/server`）下 `read_file(skill://marketing-image/SKILL.md)` 返回正文；有 sandbox config 的 remote 路径行为不变；负对照同 104 ④⑤ | A68③④ |
| 109 | ✅ 已修（2026-11-21，`9bfd9d1`；`generate_marketing_image` 策略登记 + 四语言 key 归位，check-i18n 16/16） **修：2a 引入的两处自动化测试红灯**。①`internal/agent/modelcontext` 为 `generate_marketing_image` 补齐 `toolHandlePolicies`（修 `TestAvailableToolDefinitionsDeclareModelHandlePolicies`）；②`zh-CN`/`zh-TW`/`ko-KR`/`ru-RU` 四个语言包把 `generateMarketingImage` 从 `agentEditor.tools.*` 移回 `tools.*`，与 `en-US`/`ja-JP` 对齐（修 `npm run check-i18n`） | `go test -tags sqlite_fts5 ./internal/agent/tools -run TestAvailableToolDefinitionsDeclareModelHandlePolicies` 通过；`npm run check-i18n` 16/16 全绿 | A68① |
| 115 | ✅ 已修（2026-11-21，`4e554a1`） **产品界面与旁路收敛（PM 拍板）**：①侧栏 `frontend/src/stores/menu.ts` 隐藏早期遗留的独立按钮页「营销工具（`/platform/marketing`）」（出图统一走对话+画布，后端 `/marketing/*` 保留兼容 A68③）；②侧栏「外部数据源」「运营统计」收紧为仅公司管理员可见；③废弃的 `/tenants/:id/kb-access-requests`（PRD 7.2-55）在 `enterprise.org_structure=true` 时关闭写入口（返回 410），`citation_trace.go` 统一对齐 `kb_access_grants` | 浏览器实测侧栏无「营销工具」旧页、部门管理员看不到「外部数据源/运营统计」；组织模式下 POST `/kb-access-requests` 返回 410 | A67⑤ |
| 116 | ✅ 已修（2026-11-21，`89edc0a`） **文档工作流接入 Agent 对话 + 跨部门审批**：①将已写的文档工作流封装为内置 tool（支持在对话/画布起草后直接由 Agent 创建或提交人审单），符合 PRD 7.2-53 能力三分法；②允许公司管理员（根租户 Admin/Owner）跨子租户审批下属部门提交的文档，解决「单管理者部门禁止自批」的死锁 | 对话中要求起草公文并提交审批 → Agent 调工具建单入审；未审导出仍 409；部门唯一管理者提交后公司管理员可审批通过 | A67①② |
| 120 | ✅ 已交付并验收（2026-11-21，`6a7051d`） **默认「智能推理」智能体打通全部企业工具与内置技能 + 提示词彻底去 `Tencent/WeKnora`**：①`config/builtin_agents.yaml` 与 `config/agent_type_presets.yaml` 补齐 `skills_selection_mode: "all"` 与 `generate_marketing_image`、`submit_document_workflow`；`EnsureDefaults()` 兜底 `"all"`；`tool-capabilities.ts` / `capabilities.go` 登记；②`config/prompt_templates/*.yaml` 全部改 `You are Fengfan (风帆), an enterprise intelligent assistant...` | `:18080` Chrome(`bsk`) 实测默认「智能推理」日志打印 `SkillsSelectionMode=all` 与 `Skills manager initialized with 6 skills`，自称「风帆（Fengfan）」无 `WeKnora`/`腾讯`，并调 `read_file(skill://office-gongwen/SKILL.md)` + `ask_user` + `submit_document_workflow` | A67①④ |
| 122 | ✅ 已交付并验收（2026-11-21，`ece9df7`+`d88bce6`） **新对话首页（`creatChat.vue`）四大企业高频场景卡片 + 公文起草联动右侧画布（`CanvasPanel.vue`）一键送审**：①`settings.ts` 默认选 `builtin-smart-reasoning`，`creatChat.vue` 增 4 张场景卡（点击切换智能推理并填入提问）；②`document_workflow.go` 返回 `content` 并在 `persist.go` 活流保留/落库剥离，`useChatStreamHandler.ts` 自动推入画布；③`CanvasPanel.vue` 新增「提交审批」按钮与状态徽标 | 前端 52 用例、后端单测全绿；Chrome(`bsk`) 实测 `verify_creatchat.png`、`verify_canvas.png`（点击送审变「待领导审批」）、`verify_canvas_live.png`（对话调 `submit_document_workflow` 自动开画布） | A69①② |
| 126 | ✅ 已交付（2026-11-21，`8128ee2`） **修复右侧画布（`CanvasPanel.vue`）公文未审可下载绕过人审门禁漏洞 + 剥离 `<kb>` 原始标签 + 补齐阶段 2 正式验收规范（消灭断点 #3）**：①当画布承载公文工作流且状态非 `approved`/`published` 时禁用下载按钮并提示人审门禁，已批准时走后端 `exportDocumentWorkflow` 接口记导出审计；②文本推入 `chatCanvas` 前剥离 `<kb\b[^>]*\/?>` 引用占位标签；③在阶段 2a requirements 与自查表中补齐早期三模块正式验收条款并关闭矩阵断点 #3 | 单测 3 例（未审禁下/已审调接口/剥离 `<kb>`）+ Chrome(`bsk`) 实测未审公文在画布无法下载 | A69①② |
| 127 | ✅ 已交付（2026-11-21，`8128ee2`+`59382f6`+`e711c58`） **补齐「文档工作流（`DocumentWorkflows.vue`）」总公司管理员跨部门审批前端切换与操作视图**：①`isAdmin` 扩展包含 `authStore.isCompanyAdmin`；②为总公司管理员新增「所属部门 / 全公司」视角切换器（或支持全公司列表聚合），使总公司管理员可在网页端直接查看并跨部门批准/驳回下属部门提交的待审公文，闭合任务 116 前端链路 | Chrome(`bsk`) 与真实 PG 实测研发部张三提交公文后，总公司 `admin` 在文档工作流页面直接看到并跨部门批准、导出 | A67①② |
| 135 | ✅ 已交付（2026-11-21）**金蝶 K3Cloud / 用友 YonBIP 双适配器 ERP MCP Server + 内置 `erp-analysis` Skill**：新增 `examples/mcp-erp-server/`（实现金蝶 WebAPI Cookie 会话/`ExecuteBillQuery`/`Save` 草稿、用友 YonBIP HMAC-SHA256 `selfAppAuth` 与 OpenAPI 及 `mock` 模式，提供 6 个 ERP 工具）；新增并内嵌 `erp-analysis` Skill | `examples/mcp-erp-server/test_tools.py` 10/10、`TestBuiltin*`/`TestOfficeSkill*` 单测、实时 `:8021/mcp` 握手发现 6 工具 | A67③④ |
| 136 | ✅ 已交付（2026-11-22） **（模块 A，审计 #7/#8）会话产物持久化、右侧画布按会话隔离回放与「产物」模块（`/platform/artifacts`）全量打通 + 修复 `marketingImageLast` 并发竞态**：①在 `NewAgentService` 构造函数中一次性初始化 `marketingImageLast`（配 `sync.Once` 守护 `lastImageCache()`），删除请求路径无锁懒加载（修 `go test -race` 竞态）；②`generate_marketing_image` 产出的图片字节通过 `FileService` 落盘并写入 `message_artifacts`（`tool_result.data` 保留受鉴权 `image_url`/`artifact_file_name`），`LastImageCache` 未命中时回退读取本会话最近一条图片 artifact 支持跨重启继续改图；③`submit_document_workflow` 建单时同步生成 `.md` 快照写入 `message_artifacts`，新增 `DocumentWorkflowResult.vue` 并在 `ToolResultRenderer.vue`/`AgentStreamDisplay.vue` 注册文档工作流专属回放卡片（支持按 `workflow_id` 拉取最新正文/状态并在画布重开）；④`frontend/src/views/chat/index.vue` 与 `creatChat.vue` 切换会话时先重置 `useChatCanvasStore`，加载历史消息后由 `canvasHistoryRestore.ts` 自动重构图片、文档草稿与 `query_external_db` 透视表到画布版本栈 | `go test -tags sqlite_fts5 -race ./internal/application/service -run TestAgentServiceMarketingImageLastConcurrentNoRace` 无竞态；`artifact_persister_test.go` 3 大单测与前端 `canvasHistoryRestore.test.ts` / `CanvasPanel.test.ts` / `styleGuard.test.mjs`（18/18）、`check-i18n`（16/16）、`type-check`、双构建全过 | A68④, A69⑦ |
| 140 | ✅ 已交付（2026-11-22） **（模块 C，审计 #15/#16）前端冗余依赖与隐藏废弃路由/MySQL 迁移清理瘦身**：①移除 `frontend/package.json` 零引用的 `webpack` 依赖，`frontend/nginx.conf` 配置 `gzip on`、`gzip_static on`、`gzip_types` 与 `/assets/` 静态强缓存（`max-age=31536000, immutable`）；②下线 `frontend/src/router/index.ts` 中可 URL 直达的隐藏旧路由 `/platform/marketing`（重定向至 `/platform/creatChat`）及 `frontend/src/config/integrations.ts` 中已废弃的 `CliIntegrationLanding.vue` 引用；③明确主库仅支持 PostgreSQL 与 SQLite，清理不再维护的 `migrations/mysql/*.sql`（19 个文件）并更新 `migrations/mysql/README.md` 归档说明，修复 Windows 下 `TestMigrationDirectoriesLoad` 与 `TestMigrationSourcesHaveUniqueVersions` | `npm run type-check` / `npm run check-i18n`（16/16）/ `styleGuard.test.mjs`（10/10）/ `npm run build` 通过且 `package.json` 无 `webpack`；访问 `/platform/marketing` 重定向至对话页；`go test -tags sqlite_fts5 ./internal/database/...` 与 `check-trace.py` 全绿 | A67⑤ |
| 141 | ✅ 已交付并真机实测验收（2026-11-22） **历史会话产物卡片与画布自动回放及企业工具 i18n 死键收口**：①在 `handleMsgList` 执行 `markRaw` 前调用 `enrichAgentEventsForHistory` 补全 `display_type`/`image_url`/`artifact_index`/`session_id`/`message_id`（失败工具不回填），扩展 `onAfterMsgList({ isScrollType })` 防止上滑分页重置画布，并修复 `pushMarketingImageToCanvas` `image_url`/`artifactRef` 回退；②后端 `external_db.go` 返回 `display_type: "external_db_query"` 并适配 `persist.go`，前端新增 `ExternalDBResult.vue`（复用 `buildExternalDBPayload`），在 `AgentStreamDisplay.vue` 回答下方钉出完成且成功态产物卡片并修复 `handleViewInCanvas` 优先打开产物画布；③`restoreSessionVersions` 有产物自动展开、无产物自动收起（不改写用户 `localStorage`），`CanvasPanel.vue` 补齐 `.canvas-dataview*` 样式、移除后台卡顿 `<Transition name="canvas-panel">` 且隐藏态不预拉取受保护图片，`chatCanvas.ts` `resetForSession` 改为默认 `visible=false`；④6 语言包补齐 `agentStream.tools.*`、`externalDataSources.edit`、`common.saved` 与 `TOOL_NAME_KEYS` 映射 | 代码+单测+`:18080` `bsk` 全链实测通过：`141①-⑦` 实测出图 `eb2be2e3`（`1312×736`）、切空会话收起无冗余请求、重开与重启 `:18080` 后仍自动渲染卡片与画布、`/platform/artifacts` 下载合法 PNG（`419,585 B`、`89504e470d0a1a0a`）、`f68609c1` 透视表卡片与画布样式整齐、数据中台弹窗零死键、控制台 0 报错 | A68④, A69⑦ |
| 171 | ✅ 复核通过（2026-11-29，复核者独立复验 `02f492b5a`） **自定义智能体去模型化 + 个人私密可见性 `private`/`department`**：①双库迁移 PG `000173` + SQLite `000079`（`custom_agents.visibility VARCHAR(32) NOT NULL DEFAULT 'department'` + 组合索引 `(tenant_id, visibility, created_by)`，`expectedSQLiteMigrationVersion` → 79），存量自定义智能体默认 `department` 保证不凭空消失，内置智能体恒全局可见；②`internal/types/custom_agent.go` 新增 `AgentVisibilityPrivate`/`AgentVisibilityDepartment` 白名单与非法值 400；创建默认 `private`，普通员工显式传 `department` 返回 403，Admin/Owner 可 `PUT`/`PATCH` 双向切换，`CopyAgent` 副本一律 `private` + `created_by=caller`；③全链路隔离：`ListAgents` 过滤非本人 `private`，`GetAgent`/`UpdateAgent`/`PatchAgent`/`DeleteAgent`/`CopyAgent`/`GetSuggestedQuestions` 与问答执行入口（`session_agent_qa.go`/`session_knowledge_qa.go`/`agent_service.go`）对他人 `private` 一律拒绝，`agent_share.go` 禁止跨组织共享 `private`；④联动任务 157：`isSharedOrPublicAgent` 把 `department` 视为部门公共资产保留在原部门，`private` 按个人资产移交/归档；⑤去模型化：`UsesWorkspaceModelFallback` 放开自定义智能体，`model_id`/`rerank_model_id`/`vlm_model_id`/`query_understand_model_id`/`asr_model_id` 可全部留空（`""` = 动态跟随公司默认模型与容灾池），运行时分别回退 `selectChatModelID`/`pickWorkspaceRerankModelID`/公司默认 VLM，仅当智能体与公司默认均不可用才返回中文可读提示；普通员工（非 Admin/Owner）创建/更新时后端强制清空上述模型 ID，仅 Admin/Owner 可显式覆盖；⑥前端 `AgentEditorModal.vue`/`AgentList.vue` 去模型化（普通员工完全隐藏 6 个模型选择器并提示「模型由公司统一配置并自动容灾」，管理员收进默认折叠的「高级 · 模型覆盖」）+ 卡片「个人私密」/「部门共享」徽标 + 6 语言词条 | `go test -race -tags sqlite_fts5 ./internal/database/...`（含 version=79）、`./internal/types/...`、`./internal/application/repository/...`、`./internal/application/service/...`（custom_agent/session/share/org_lifecycle）、`./internal/handler/...`（custom_agent）、`./internal/router/...` `-race` 全绿；`npm run type-check`/`check-i18n`/`npm test`/`npm run build` 通过并同步 `web/`；`:18080`+`bsk` 双角色双分辨率实测（lisi 无模型下拉框+私密智能体可对话+重登仍在+同部门他人看不到且直调 403/404；管理员 department 智能体同部门可见+高级区默认折叠；1440×900 与 1280×720 控制台 0 报错） | A67 |

## 3 风险与开关

| 任务 | 风险 | 说明 |
|:-----|:-----|:-----|
| 77 tool 化 | 中（新增 tool 触及 catalog 与权限分级） | tool 分级为 `read`（只读）；出图算消耗型操作，需确认是否要二次确认 |
| 79–80 画布 | 中（新前端组件 + 版本存储） | 版本 blob 占存储，需要上限 |
| 81 能力校验 | 低（纯配置） | 声明式，提供商能力无法自动探测 |
| 82 MCP | 中（外部进程接入，安全面扩大） | MCP server 是企业自己写的，需明确信任边界 |

**大风险三句话要求**：任务 77（新增 tool 触及工具目录与分级）、82（MCP 引入外部进程）。

## 4 待用户确认（阻塞任务 79–80）

| 问题 | 推荐 |
|:-----|:-----|
| 画布何时出现 | 首次自动弹出 + 记住用户选择 |
| 画布承载哪些类型 | 图片 + 网页 + 文档预览 |
| 版本保留几个 | 最近 10 个 |

## 5 记录

| 日期 | 谁 | 事项 |
|:----|:--|:----|
| 2026-11-17 | 人+agent | 从用户「营销/OA/ERP 搞错方向了」的质疑建立本 spec。查证：营销出图是 HTTP 端点（agent 调不到），OA 查询已是 tool（方向正确），三条通道（tool/skill/MCP）基础设施均已存在但营销走错。PRD 记 7.2-53/7.2-54 |
| 2026-11-20 | 人+agent | **阶段 2a 第一批交付（75/79/80/82）**：75 AGENTS.md 三分法（fa62126）；79 CanvasPanel 画布面板（CDP 8/8）；80 画布版本历史（CDP 4/4）；82 `examples/mcp-oa-server/` 可运行 OA MCP 示例——WeKnora `/mcp-services/:id/test` 发现 5 工具、MCP client 实测调用 `query_leave_balance` 返回剩余 10 天，`query_external_db` 零改动。76/77/78/81 未做（等出图模型） |
| 2026-11-20 | 人（复核） | **2a 第二批复核（76/77/78/81）：77 与 81 通过，76/78 不通过**。复核方式：自建 HEAD(`0d7c97d`) + 三实例对照（18080 全能力 / 18082 未配置 / 18083 仅 text2image）+ bsk 实测，未采信开发会话汇报。**通过**：77①-⑤ 全过（真实出图 2K/3:4 18.5s；`/marketing/images` 负对照 1024×1024 12.5s；未配置 503；审计不含 key；catalog 可见）；81 三验收全过（缺 `image2image` → 按钮 `[disabled]` + 提示）。**不通过 4 项**，登记为新任务：101 实时 SSE 删掉 `image_data_uri`、102 前端读错载荷层级（两者叠加使出图进不了对话/画布）、103 `lastImageCache` 每轮重建致图生图跨轮必失败、104 host 后端不合并内置 Skill 致 Skill 不可达；105/106 为随之无法验证的两条验收。**开发会话汇报与实测的差距**：汇报里「78 完成」实际是「代码写了但图片从没显示过」，其单测 `TestMarketingImageToolLastReference` 因在同一 tool 实例内连调而恒绿，掩盖了跨轮缺陷 |
| 2026-11-20 | 人+agent | **修复 101/102/103，补验 106（104/105 仍开放）**：101 `persist.go` 空剥除条目 + 回归测试；102 前端顶层读取 + 嵌套兼容；103 `LastImageCache` 提升到 `agentService` 跨回合共享 + 两实例单测。**v6b 页面自发起联跑（全程不重载）4/4**：文生图→画布 v1 + 对话卡片 2624px；「改成暖橙色」→ 图生图自检链把画布推到 5 chips（审计 refs 0→1→…全命中，跨回合 `last` 生效）；chip 切回 v1 内容真切换；「继续改」预填正常。curl 复核 continue-stream 线格式 `data.image_data_uri` 顶层在（3.4MB 流）。**104 未修**：v6b 两轮 `read_file skill://` 仍报 `skills are not enabled for this reader`，agent 靠 system_prompt 完成出图；105 随之仍未验到 |
| 2026-11-22 | 人+agent | **交付任务 136（会话产物持久化、画布按会话隔离回放与 `/platform/artifacts` 打通 + 修 `marketingImageLast` 竞态）**：①`agent_service.go` 构造函数预初始化 `marketingImageLast` 并配 `sync.Once`（`-race` 并发单测 0 竞态）；②`DBToolArtifactPersister` 将 `generate_marketing_image` 解码图片与 `submit_document_workflow` `.md` 快照写入 `FileService` + `message_artifacts`（`tool://` 前缀持久化保留），`reference_image="last"` 内存未命中自动回退读取会话最近图片产物；③前端新增 `DocumentWorkflowResult.vue` 回放卡片、`protectedImageLoader.ts` 鉴权图片加载与 `canvasHistoryRestore.ts` 会话切换隔离及历史回放（支持图片、公文草稿异步补正文、外部 DB 透视表按时间序回填画布版本栈） |
| 2026-11-22 | 人+agent | **交付并真机验收任务 141**：修复 `markRaw` 前历史补齐、`AgentStreamDisplay` 回答下方钉出产物卡片、`ExternalDBResult.vue`、`CanvasPanel` 无产物自动收起与隐藏态止拉图、6 语言死键清零；并在 `:18080` `bsk` 实测抓出并一并修复 `.canvas-dataview*` 缺样式、`resetForSession` 误开空画布及后台标签下 `<Transition>` 卡住 `translateX(100%)` 问题；重编同步 `web/` 后通过 `141①-⑦` 全部真机实测与 PNG 下载校验 |
