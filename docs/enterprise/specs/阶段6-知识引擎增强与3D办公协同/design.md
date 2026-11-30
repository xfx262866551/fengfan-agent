# design：知识引擎深度增强与 3D 现代办公协同（阶段 6）

状态：规划已定案（暂不启动开发）　前置：requirements 已定案（来源 PRD `企业agent平台-PRD.md` `7.2-64`–`7.2-67`）
视觉标杆：`docs/enterprise/specs/阶段6-知识引擎增强与3D办公协同/assets/office-3d-reference.jpg`

## 1 架构定位

阶段 6 继续在风帆（WeKnora 企业版）模块化单体 + worker 架构上纵向扩展，**不引入 JitKnow 独立实例、不另起微服务、不另建第二套认证或组织权限表**。全部新增持久化表与扩列采用 PG 与 SQLite 双库迁移（计划迁移号从当前基线顺延：PG `000175+`、SQLite `000081+`，同步递增 `expectedSQLiteMigrationVersion` 并在 `TestSQLiteMigrations*` 断言新表存在）。

业务上拆为**两条完全解耦的可选交付轨道**，互不阻塞，可由业务方决定任一轨道先行启动：
- **轨道一（6a–6b，任务 `176`–`179`）**：知识引擎深度增强——把 JitKnow 最具差异化的「实体别名图谱混合检索、过期文档策略隔离、Citations 页码原位高亮、Wiki 只读知识门户」原生补强进现有 RAG 与 Wiki 链路。
- **轨道二（6c–6d，任务 `180`–`183`）**：现代办公风 3D 数字员工办公室与上级指令追溯——复用 `EventBus`、`org_structure`、`audit_logs`、`agent_trajectories` 与 `im_approval_card_service`，交付实时态势 SSE、不可篡改上级指令闭环与对标视觉参考图 `assets/office-3d-reference.jpg` 的 Three.js 懒加载 3D 现代办公舱。

## 2 能力接入三分法声明（遵循 PRD 8-45 / `AGENTS.md`）

| 新增能力项 | 三分定性 | 具体理由 |
| :--- | :--- | :--- |
| 实体别名归一与图谱并入默认混合检索（任务 176） | **后端核心检索管线增强** | 必须运行在 `SearchTargets` 鉴权交集与父块三连校验内部，确保零越权与稳定召回 |
| 文档过期检索降权 / 隔离策略（任务 177） | **后端核心检索管线守卫** | 承接任务 156 `expires_at`，必须在向量/BM25/Rerank 召回与引用组装层强制执行 |
| Citations 页码位置提取与原位高亮对照（任务 178） | **解析元数据规范 + 前端预览增强** | 与文档解析/分块及前端预览组件强绑定，统一走知识库读权限门 |
| Wiki 只读知识门户发布（任务 179） | **已有 Wiki 模块门户化扩展 + RBAC/令牌门** | 复用既有 `wiki_pages` 与层级权限门，仅提供受控只读门户视图与审计 |
| 团队实时工作态势聚合、SSE 与脱敏时间轴（任务 180） | **平台治理只读投影与实时流服务** | 聚合系统事件与脱敏历史留痕供管理者总览，不是对话内主动工具（不暴露给 LLM 防止窥探同事动态） |
| 上级交互指令与不可篡改追溯闭环（任务 181） | **平台治理强审计业务服务 + IM 渠道复用** | 需要强 RBAC、只追加状态机、不可删除审计与复用既有 `im_approval_card_service` 四步验签回调 |
| 现代办公风 3D 数字员工办公室与交互抽屉（任务 182–183） | **独立懒加载前端工作台视图** | 作为管理/协同可视界面消费 6c 鉴权 API 与 SSE，不破坏主对话画布性能 |

## 3 开源复用评估清单（遵循 PRD 7.2-6）

| 领域 | 复用 / 选型方案 | 结论 |
| :--- | :--- | :--- |
| 3D 现代办公渲染引擎 | **`mrdoob/three.js`（MIT）** | **采用（独立懒加载路由）**。生态最成熟、轻量无框架绑定，通过 Vite 动态分包与 `CanvasTexture`/`InstancedMesh` 精准还原 `office-3d-reference.jpg` 视觉标杆且零主包体积污染 |
| 3D 等距办公风与语义分区布局范式 | **`Gaurav2693/ai-office`（MIT）**、**`DOMCHURCH/Gnosis`（MIT）** | **借鉴建模与状态映射思路，不整包搬运**（上游为 React/终端壳；我们结合参考图自建更整洁明亮的网格工位、动态显示器与萌宠/Q版双皮肤程序化网格） |
| 企业级 AI 知识库对标项目 | **`jitOffice/jitknow`** | **明确不引入独立实例与源码**（PRD 7.2-64）。避免双文档存储、双向量索引与破坏风帆物理隔离；仅原生吸收其 4 项差异化特性 |
| 重型替代 3D 引擎 / 外部美术包 / 实时网关 | `Babylon.js` / `PlayCanvas` / 重型 `.glb` 商业模型 / Kafka·Socket | **不采用**。体量过大或引入外部资产授权/构建复杂度；程序化低面几何 + `CanvasTexture` 体积可控且可主题化，SSE 基于现有 Go Gin + `EventBus` + Redis Pub/Sub 即可 |
| PDF 页码定位与文本高亮 | 前端既有 **`pdfjs-dist`**（含任务 169 CMaps）+ 预览组件 | **直接复用**，不额外引入第三方重型 PDF SDK |
| 双向 IM 通知卡片与导出安全 | 既有 **`im_approval_card_service`**、`audit_logs`、`SanitizeCSVCell` | **直接复用**，延续四步零信任回调门禁与防公式注入导出标准 |

## 4 关键设计决策（D1–D8）

### D1 企业实体别名归一与权限裁剪图谱检索（任务 176，6a）

- **数据模型**：PG/SQLite 新增 `kb_entity_aliases` 表，关键字段：`id`、`tenant_id`、`kb_id`（可空；非空时绑定具体知识库，为空时作用于本公司根或本部门公共检索）、`canonical_name`（标准实体名）、`alias_name`（别名/简称）、`scope_type`（`company`|`department`|`kb`）、`enabled`、`created_by`、软删时间戳；唯一约束覆盖活跃别名冲突校验。
- **可控融合流程**：在 `hybrid_search` / `search_knowledge` 内，开关 `enterprise.graph_hybrid_retrieval` 开启时：
  1. 先依据当前用户的**已鉴权 `SearchTargets` 集合**加载生效别名词表（禁止加载无权限部门或他人个人库的别名，防止词汇侧信道）；
  2. 对查询做有限词长/精确边界归一扩展后，调用既有 `GraphSearchService` 按单库安全通道召回受控实体关系关联分块；
  3. 召回分块强制与向量/BM25 结果按规范化 RRF 权重融合，并过既有 `enrichParentChunkContext` 三连校验 `(tenant_id, kb_id, knowledge_id)`。
- **权重取值**：词面别名归一权重 `0.85`；图谱子图召回归一权重 `0.7`（低于词面，理由：词面精确命中比关系联想更可信，图谱分块作为补充召回不应压过直接匹配）。两值均为经验值，如需调整改 `types` 层常量并在本文件同步。

### D2 过期文档分层检索策略与原文保护（任务 177，6a）

- **库级配置扩列**：在 `knowledge_bases` 增量新增带默认值的枚举列 `expiry_retrieval_policy VARCHAR(24) NOT NULL DEFAULT 'remind_only'`（枚举：`remind_only` | `demote` | `exclude`），并限制仅可通过 `CheckWritableForKB` 的管理者更新。
- **检索管线落点**：
  - `remind_only`：行为与任务 156 完全一致，零回归；
  - `demote`：检索底层回填文档 `expires_at`，若 `expires_at != nil && expires_at <= now`，在融合排序阶段对分数乘以降权因子（默认 `0.35`）并在结果条目写入 `is_expired = true`、`expires_at`；
  - `exclude`：在向量召回、关键词召回及父块/FAQ 兜底 SQL 过滤条件增加 `(k.expires_at IS NULL OR k.expires_at > NOW()) OR kb.expiry_retrieval_policy <> 'exclude'`；严禁对 `knowledges` 行或底层文件执行删除。

### D3 Citations 位置锚点复用与原位对照缺口补齐（任务 178，6b）

- **严格复用上游（禁止重造轮子）**：上游已内置完整 `internal/types/source_locator.go`（`SourceLocator` 支持 `pdf.page`/`bbox`、`docx.block`、`slide`、`sheet`、`text.start/end`、`quote`）、`ChatReferencesDrawer.vue`、`ChatReferenceSourceView.vue`、`PdfSourceViewer.vue`（含任务 169 CMaps）与 `document-preview.vue`（已挂载任务 158 `WatermarkOverlay.vue`）。**严禁再造 `page_no`/`char_start` 平行字段或第二套预览抽屉**。
- **聚焦 4 项增量收口**：① `ChatReferencesDrawer.vue` 顶栏在 `sourceTarget` 状态下增加同组/跨组引用「上一条 / 下一条（`k / N`）」切换；② 将任务 177 的 `is_expired`/`expires_at` 透传到 `useChatReferencesDrawer`、`ChatReferencesDrawer` 列表及 `ChatReferenceSourceView` 顶栏显示「已过期参考」角标；③ `ChatReferenceSourceView` 在元数据/分块接口返回 `403` 时显式渲染无权限态并禁用 `target.content` 旧快照回退（防借调过期后信息泄露）；④ 确认历史无 `SourceLocators` 分块按 `quotes` 文本匹配降级高亮。

### D4 Wiki 只读门户与层级/令牌门控（任务 179，6b）

- **数据表与 Slug**：新增 `wiki_portals`（`id`, `kb_id` 唯一索引, `tenant_id`, `slug` 唯一索引, `title`, `description`, `access_mode`, `token_hash` 仅存 SHA-256 哈希, `expires_at`, `status`, `published_by`, `created_at`, `updated_at`）。
- **硬性隔离边界**：
  - `PublishPortal` 服务入口校验 `kb.Hierarchy != personal`（个人库直接 `403`，禁止任何对外/部门门户发布），并校验 `CheckWritableForKB`；
  - 访问校验 `ResolvePortalAccess`：当门户所在部门租户 `status = disabled` 时直接 `403` 冻结；`company_auth` 验证本公司活跃部门成员；`department_auth` 验证本部门活跃成员或未过期 `kb_access_grants`；`scoped_token` 采用常量时间哈希比对并校验有效期，所有门户读写变更写 `audit_logs`。

### D5 实时工作态势聚合、SSE 与防原文泄露架构（任务 180，6c）

- **状态聚合器 `TeamPresenceAggregator`**：
  - 遵循任务 174 确立的**零匿名接口断言契约**：在 `internal/application/service/container_wiring.go` 为新增服务定义强类型窄接口与 `New*ForContainer` 装配方法，编译期锁死依赖关系；
  - 聚合器维护按 `(company_tenant_id, dept_tenant_id, user_id)` 索引的轻量状态结构：`status_code`（`idle`/`searching_kb`/`drafting`/`querying_data`/`generating_image`/`waiting_approval`/`error`）、`screen_badge`（如「待验收」「起草公文中」「空闲待命」）、`topic_label`（脱敏主题摘要，≤ 48 字，供显示器看板渲染）、`pending_directive_count`、`avatar_variant`、`since` 及 TTL 自动回落 `idle`；多实例部署通过 Redis Pub/Sub（单机无 Redis 自动降级进程内通道）扇出增量；
  - `GET /api/v1/tenants/:id/office/stream` 挂载 `PathTenantMatch()` 与 RBAC 范围过滤（公司管理员看全公司及按部门筛选；部门管理员仅看本部门；普通员工仅看本人），推送 350ms 节流合并，单用户限最多 3 路并行 SSE 连接。
- **防原文泄露白名单 DTO**：`PresenceItem` 与 `TimelineEvent` 在序列化层使用严格白名单字段，物理上不包含 `prompt`、`answer`、`content`、`personal_kb_name` 等字段，并配合单元断言检验 JSON 载荷中绝不出现测试注入的原始提问或个人库名。

### D6 上级交互指令持久化表、双向通道与只追加追溯（任务 181，6c）

- **表结构与索引**：
  - `supervisor_directives`：主键 `id`、`company_tenant_id`、`sender_user_id`、`sender_role`、`target_user_id`、`target_dept_tenant_id`、`directive_type`（4 值枚举）、`title`、`content`、`related_entity_type`、`related_entity_id`、`batch_id`、`status`（5 态枚举：`sent`/`delivered`/`read`/`replied`/`completed`）、`reply_summary`、5 个状态时间戳（`sent_at`..`completed_at`）；索引 `(company_tenant_id, target_dept_tenant_id, sent_at DESC)` 与 `(target_user_id, status)`。
  - `directive_events`：`id`、`directive_id`、`actor_user_id`、`event_type`、`channel`（`web_sse`|`dingtalk`|`feishu`|`wecom`）、`note`、`created_at`；只支持 `INSERT`，服务层不提供 `UpdateContent` 或 `Delete` 方法。
- **双向触达与防重放**：
  - 下发指令同时写库、写 `audit_logs`（`directive.sent`）、推达员工个人 SSE；可选异步复用 `im_approval_card_service` 发送带唯一 `action_nonce` 的 IM 交互卡片（沿用四步验签与防重放回调）；员工在站内或 IM 回执后状态机推进并写 `directive_events` + `audit_logs` + 通知上级与 3D 态势 SSE。
- **限流与防注入导出**：发令接口接入 `ratelimit` 滑窗限流（`429 Retry-After`）；台账 CSV 导出复用 `SanitizeCSVCell()` 并落 `audit.exported`。

### D7 对标参考图的现代办公风 3D 数字员工办公室与降级渲染设计（任务 182，6d）

- **懒加载与模块隔离**：在 `frontend/src/router/index.ts` 注册独立路由 `/platform/office`，`OfficeCollaborationView.vue` 与 Three.js 场景引擎 `frontend/src/components/office3d/` 仅路由访问时动态 `import()`；Vite 分包配置把 `three` 独立拆入异步 chunk，构建检查确保主入口零 `three` 引用。
- **参考图 `assets/office-3d-reference.jpg` 场景与视觉架构**：
  1. **室内建筑与灯光**：`OfficeRoomBuilder.ts` 构建高角度俯视室景（45°–55° `PerspectiveCamera` + `OrbitControls` 阻尼限定俯仰角防穿底），含浅暖灰程序化地毯纹理、后侧落地大窗与阳光条纹投影、靠窗原木矮柜/档案盒/绿植与左侧半透明磨砂玻璃隔断门；
  2. **网格工位与 `InstancedMesh`**：`OfficeWorkstationGrid.ts` 按每排 4–6 工位排列（单视图上限 24 工位，超过 24 人时顶栏自动分组页签切换），静态原木/浅灰桌面、键盘鼠标、记事本、显示器支架与转椅全部使用 `InstancedMesh` 合批渲染；
  3. **动态显示器看板 `MonitorScreenRenderer.ts`**：为每台在场显示器维护一张独立 `HTMLCanvasElement` → `THREE.CanvasTexture`（仅在员工状态/主题/批示变化或空闲屏保低频节拍时刷新）：
     - 工作/待验收态：深海蓝/深蓝紫渐变卡片、状态角标（「待验收」「起草公文中」「检索知识库」「问数分析中」）+ 截断省略的脱敏任务摘要；
     - 待批示态：右上角渲染高对比琥珀色「待确认批示」角标；
     - 空闲态（`idle`）：根据管理员配置渲染「趣味休息屏保」（内置雨声钢琴/手冲咖啡/拼图等轻松 SVG/Canvas 矢量卡片，零真实桌面读取）或「商务简约待机屏保」（时钟+待命中）；
  4. **3D 小人与白色圆角胶囊铭牌 `AvatarBuilder.ts`**：采用程序化 Three.js 几何组合（零重型外部 `.glb` 依赖），提供「萌宠办公风（6 种代表造型/配色：小熊猫、白兔、熊猫、柴犬、狐狸、橘猫，按 `user_id` 稳定映射且支持个人偏好覆盖）」与「现代简约 Q 版职场人偶」双皮肤一键切换，工位工作中带轻微敲键盘/头部摆动动画；椅下方通过 `CSS2DRenderer` 或高清晰圆角 Sprite 渲染**白色圆角胶囊铭牌**（状态小圆点 + 姓名/岗位）；
  5. **HUD 与降级链路**：左上角毛玻璃卡片显示「风帆数字办公室 / 部门名」及 `N 位员工 · M 位工作中`（带部门下拉下钻）；右上角「查找员工」搜索定位（镜头 `lerp` 平滑移向目标工位并高亮外框）+「3D / 2D 平面图 / 列表」切换；WebGL 检测失败或报错自动切入共用同 Store 的 `Office2DFloorPlan.vue` / `OfficeMemberList.vue`。

### D8 点击交互抽屉、批示流光闭环与权限收敛（任务 183，6d）

- **右侧协同交互抽屉 `EmployeeActivityDrawer.vue`**：通过 Raycaster 拾取点击任意 3D 工位/小人/显示器（或顶栏筛选/2D/列表点击，支持同部门多选批量模式），右侧滑出抽屉展示「正在推进（与显示器同步）」「近 7 日已做推进时间轴与待审直达」「上级批示/催办/交办下发与往来追溯」。
- **指令流光与实时角标闭环**：`Office3DScene` 监听 SSE `directive.sent` 事件时生成飞向目标工位显示器上方的深海蓝弧线粒子流光（约 1.2s），同时重绘目标工位显示器角标与胶囊圆点为琥珀色「待确认批示」；员工站内/IM 回执后，SSE 驱动角标翻绿「已反馈」并同步更新左上计数与抽屉流水。
- **菜单与角色隔离**：侧栏菜单为公司管理员与部门管理员显示「数字员工办公室」（`/platform/office`）；普通员工隐藏团队入口，提供「我的协同与批示」精简视图查看个人推进与收到的批示回执。

## 5 分期落地表（双轨规划定案，暂不启动开发）

| 轨道 / 批次 | 包含任务 | 能否独立上线 | 谁来验、验什么 |
| :--- | :--- | :--- | :--- |
| **轨道一 · 6a** | 任务 `176`–`177` | ✅ 可独立上线 | 复核者：实体别名归一召回、图谱混合零越权、黄金集无退化、过期策略 `remind_only`/`demote`/`exclude` |
| **轨道一 · 6b** | 任务 `178`–`179` | ✅ 可独立上线 | 复核者：Citations 页码跳转原位高亮、动态水印保留、Wiki 只读门户三档权限与个人库禁止发布 |
| **轨道二 · 6c** | 任务 `180`–`181` | ✅ 可独立上线 | 复核者：权限裁剪实时 SSE、零原文泄露、上级指令双向触达（站内+IM 卡片）、不可删改与防注入追溯导出 |
| **轨道二 · 6d** | 任务 `182`–`183` | ✅ 可独立上线 | 复核者：Three.js 懒加载零首屏增重、对标 `office-3d-reference.jpg` 的 3D 办公室与 2D 降级、点击抽屉发令流光与屏幕/铭牌实时翻绿及双分辨率真机验证 |

## 6 回滚与迁移策略

- 所有新数据库迁移均采用纯粹增量建表（`kb_entity_aliases`、`wiki_portals`、`supervisor_directives`、`directive_events`）与可空/安全默认值扩列（`knowledge_bases.expiry_retrieval_policy` 默认 `'remind_only'`），完全不修改阶段 1–5 既有核心表业务语义，回滚仅需回退应用版本并关闭对应功能开关。
- 前端 Three.js 引擎完全隔离在异步懒加载路由与独立目录中，若出现极端终端兼容问题，关闭或默认切至 `2D 平面图 / 列表` 即可保证协同与指令追溯业务零中断。
