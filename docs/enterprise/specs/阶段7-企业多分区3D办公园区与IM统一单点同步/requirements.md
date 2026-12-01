# requirements：企业多分区 3D 办公园区、岗位/AI 工位与 IM 统一单点同步（阶段 7）

状态：规划已定案（2026-12-01 业务方确认全部三项决策，可启动开发）　档位：C　定档日期：2026-12-01　来源 PRD：企业agent平台-PRD.md（7.2-68、7.2-69、7.2-70、8-58、8-59、8-60）
视觉基准：延续阶段 6 参考图 `docs/enterprise/specs/阶段6-知识引擎增强与3D办公协同/assets/office-3d-reference.jpg` 的明亮现代办公风美学，并由「单空间」演进为「多部门独立分区办公园区」
前置：阶段 1d 组织架构（`tenants.parent_id`）、阶段 1a 钉钉 SSO 与通讯录同步（`dingtalk_sso.go`/`dingtalk_directory_sync.go`/`external_org_nodes`/`external_identities`）、阶段 5c 离职即时吊销（任务 157 `AuthWithRevocation`）、阶段 5d IM 审批卡片（任务 159 `im_approval_card_service`）、阶段 6c 实时态势与上级指令底座（任务 180/181 已签收）、阶段 6d 3D 办公室初版底座（任务 182/183，其 5 项 P1 缺陷整体并入本阶段收口）

## 1 背景与目标

阶段 6c（实时态势 SSE 与上级指令闭环）已独立复验签收，阶段 6d（Three.js 现代办公风 3D 数字员工办公室初版）已跑通懒加载与基本渲染。在审视真实企业落地体验后，业务方明确提出 6 项核心演进方向并拍板 3 项关键架构决策：

1. **多部门独立空间与总览↔分区切换**：所有部门员工不应挤在同一个开放空间，各部门应拥有带玻璃隔断、门牌与风格识别的独立办公区；公司管理员默认进入「总览俯视图」俯瞰全公司各部门分区与总部专区，点击任一部门区域平滑飞入该部门内部，支持楼层切换与一键回总览。
2. **组织与人员变更的实时空间联动**：新增、修改（改名/空间配色与楼层）、停用/恢复部门时，3D 办公园区实时增减/变化对应部门区域；新增、入部、修改岗位/工位、调岗、离职/退部员工时，对应部门的 3D 工位按稳定工位号即时增删/迁移，不打乱原同事工位。
3. **公司品牌特征、员工岗位特征与人机同场 AI 工位（决策 1=B）**：3D 空间融入企业 Logo（玻璃入口门蚀刻 + 前台背景墙发光字/Logo + 待机屏保）与企业标语/主色；员工铭牌清晰呈现「姓名 · 岗位」并按岗位大类提供差异化桌面与形象道具；部门内**人类员工与已启用的部门共享 AI 数字员工（共享自定义智能体 + 部门定时自动化）同场共存**，AI 工位具备独立视觉标识与脱敏运行记录抽屉；同时区分「在线空闲」与「离线」状态。
4. **钉钉 / 飞书 / 企业微信统一单点登录（SSO）与单向组织岗位同步（决策 2=B）**：在既有钉钉 SSO 与钉钉通讯录同步基础上，统一补齐飞书与企业微信 SSO 登录/绑定、IM 批示卡片免登 Deep Link（点击卡片直达对应批示）、以及三端 IM 组织架构/员工/岗位单向同步（自动联动离职即时吊销与 3D 办公室区域/工位实时变更）。
5. **合并收口阶段 6d 的 5 项 P1 缺陷（决策 3）**：不再对旧版单空间做临时返工，直接把复核查出的 5 项 P1 缺陷（台账直链导出 401、SSE 丢部门参数与 401/403 无限重连及双合并、3D 铭牌状态点白底白点/共享几何误释放/纹理泄漏、每帧全量 `rebuildScene` 与回复翻绿断链、指令状态机完结/重复回复按钮与 `localeKeyAudit` 漏登记）一并纳入阶段 7 彻底清零。

**总目标**：按 **7a（底座 P1 收口 + 数据/事件与管理面，任务 `184`–`185`）→ 7b（多分区 3D 办公园区 + 品牌/岗位/AI 工位与离线态，任务 `186`–`187`）→ 7c（三端 IM 统一单点登录 + IM 组织岗位单向同步与全量收口，任务 `188`–`189`）** 三批次 6 任务稳步交付，每任务独立可验证、向后兼容、零破坏现有主干能力。

## 2 非目标（严防膨胀边界）

| 不做 | 理由 |
| :--- | :--- |
| 物理删除部门租户、历史知识库或指令/审计记录 | 部门「删减」统一走既有软停用冻结机制（保护历史知识库与审计完整），3D 办公园区对停用部门立即撤离区域、恢复启用即重新呈现；放开公司管理员修改部门名称与空间配置（修正 8-40 不可改名限制，记审计） |
| 双向回写修改钉钉 / 飞书 / 企微源端通讯录 | IM 同步严格采用**单向同步（IM → 风帆）**，避免误写客户企业主通讯录产生治理风险 |
| 把员工个人私密（`private`）智能体或个人知识库暴露到 3D AI 工位 | 严守任务 171/180 隐私与隔离红线：仅允许部门管理员/公司管理员显式启用的「部门共享（`department`）自定义智能体」与「部门定时自动化」入驻 AI 工位，个人 `private` 智能体上架一律 `403`；AI 抽屉严禁暴露提示词全文与个人库内容 |
| 监控员工电脑桌面、考勤打卡设备或定位 | 在线/离线（`offline`）仅基于风帆平台自身活跃请求/SSE 心跳窗口判定，绝不采集本机软件或外部硬件行为 |
| 引入重型第三方 `.glb` 模型包或拖慢主对话首屏 | 延续阶段 6d 轻量程序化 Three.js 路线（`InstancedMesh` + 按需 `CanvasTexture`），`three` 严格保留在 `/platform/office` 懒加载异步 chunk，主对话首屏零增量 |
| 允许未经校验的外部域名跳转（Open Redirect） | IM 批示卡片与 SSO 登录回跳 `redirect` 参数必须经过服务端与前端双层站内相对路径白名单校验，严禁跳转到外部站点或 `javascript:` 协议 |

## 3 功能需求

### 批次 7a：阶段 6d 底座 P1 收口、组织/岗位/AI 数据事件底座与配置管理面

#### R1 阶段 6d 底座 5 项 P1 收口 + 组织/岗位/品牌/AI 工位与离线态数据事件底座（任务 184，7a）
- R1.1 **双库 Schema 扩展（PG `000179` / SQLite `000085`，同步递增 `expectedSQLiteMigrationVersion` 至 `85`）**：
  - `tenant_members` 新增：`job_title VARCHAR(64) NOT NULL DEFAULT ''`（员工岗位称谓，如「高级后端工程师」「法务经理」）、`job_category VARCHAR(32) NOT NULL DEFAULT 'general'`（岗位视觉大类枚举：`engineering` / `product` / `design` / `ops` / `sales` / `finance_hr` / `executive` / `general`）、`seat_index INT NOT NULL DEFAULT 0`（部门内稳定工位序号，`0` 表示自动分配并持久化避免他人变动导致全员换座）；
  - `tenants` 新增：`office_config TEXT`（PG `JSONB` / SQLite `TEXT`），根租户存公司品牌配置（`logo_url` / `slogan` / `accent_color` / `theme_preset`），部门子租户存分区空间配置（`zone_color` / `floor_no` / `sort_order` / `zone_style`）；
  - `custom_agents` 与 `automations` 新增 `office_seat_enabled BOOLEAN NOT NULL DEFAULT FALSE`（是否入驻所属部门 3D AI 数字员工工位）。
- R1.2 **部门修改能力补齐与组织/员工变更实时事件广播**：
  - 修订 PRD 8-40 中「部门不可改名」的限制：新增公司管理员专属 `PATCH /api/v1/tenants/:id/departments/:dept_id`（支持修改部门显示名 `name` 唯一性校验及部门 `office_config`，非公司管理员返回 `403`，修改写 `audit_logs` `department.updated`）；部门「删减」保持软停用冻结语义（不物理删库表与历史知识库）；
  - 在部门新建、改名/改空间配置、停用/恢复，以及成员入部审批通过、添加成员、修改角色/岗位/工位、跨部门调岗、离职停用、主动退出部门等全部组织写路径完成后，触发 `TeamPresenceAggregator.NotifyOrgChanged()`，递增单调 `org_version` 并向在线 SSE 订阅者广播 `type: "org_changed"`（或刷新携带新 `org_version` 的快照）。
- R1.3 **扩展实时态势白名单 DTO（零原文铁律不变）**：
  - `OfficePresenceSnapshot` 增加：`org_version`、`company_brand`（公司名、Logo URL、标语、主色）、`zones`（按楼层与 `sort_order` 排序的活跃部门空间清单，含 0 人空部门与总部专区，不含已停用部门，携带每个部门的成员数、工作中数、AI 工位数、空间配色与楼层）；
  - `PresenceItem` 扩充白名单字段：`seat_kind`（`human` / `ai_agent` / `ai_automation`）、`ai_entity_id`（AI 工位关联实体 ID）、`job_title`、`job_category`、`seat_index`、`online_state`（`working` / `idle` / `offline`）；其中人类员工基于最近活跃心跳/认证活动窗口区分「在线空闲（`idle`）」与「离线（`offline`）」，AI 工位按所属智能体近期活跃会话或 `automation_runs` 当前执行态呈现 `working` / `idle` / `error`。仍严禁出现 `prompt` / `answer` / `content` / `personal_kb_name` 字段。
- R1.4 **一次清零阶段 6d 全部非 3D 底座 P1 缺陷**：
  - 修复 P1-1：`DirectiveAuditLedgerModal.vue` CSV/JSONL 导出改用携带 `Authorization: Bearer` 与 `X-Tenant-ID` 的 `Blob` 异步下载并校验 HTTP 响应状态（非 `2xx` 显式报错），彻底根除浏览器 `<a download>` 401；
  - 修复 P1-2：`stores/officeCollaboration.ts` 启动 SSE 时正确透传 `?dept_tenant_id=`、切换部门自动重建流、收到快照/增量帧按当前范围完整替换 `items`（移除重复双次 `applyPresenceFrame` 并能即时清理离职/停用成员）、遇到 `401`/`403` 立即停止重连不再死循环；
  - 修复 P1-4（非 3D 侧）：通过比对 `pending_directive_count` 从 `>0` 降至 `0`（或收到对应刷新事件）可靠触发 `pushBeacon({ kind: 'acknowledged' })` 与 `directiveRevision++`；`MyCollaborationView.vue` 监听 SSE 变更自动刷新待办批示与时间轴，并支持读取 `?directive_id=` 查询参数自动定位展开目标批示；
  - 修复 P1-5：`EmployeeActivityDrawer.vue` 补齐主管「标为已完成」按钮（调用既有 `completeDirective`）并将回复按钮条件收紧为 `d.status !== 'replied' && d.status !== 'completed'`（`MyCollaborationView.vue` 同步修正）；将阶段 6d 全部 7 份 Vue 文件登记进 `frontend/src/i18n/localeKeyAudit.test.ts`；多选批量发令增加单次上限 `20` 人前端提示（对齐后端 20/min 限流）。

#### R2 公司品牌、部门空间、员工岗位与 AI 数字员工工位管理面（任务 185，7a）
- R2.1 **公司品牌与部门空间配置接口（全挂 `PathTenantMatch()` + RBAC + `audit_logs`）**：
  - `GET /api/v1/tenants/:id/office/brand`（本公司任意已登录成员可读）与 `PUT /api/v1/tenants/:id/office/brand`（仅公司管理员可写，部门管理员/员工返回 `403`），支持配置公司显示名/标语（≤48 字）、企业主色调（白名单 Hex 校验）、主题预设及公司 Logo 上传（`POST /api/v1/tenants/:id/office/brand/logo`，复用 `FileService`，严格限制 PNG/JPG/WebP ≤2MB，校验真实文件头魔数，不接受原始 SVG 防存储型 XSS）；
  - 部门空间配置与改名复用 R1.2 `PATCH /api/v1/tenants/:id/departments/:dept_id`（校验楼层 `1..20`、配色 Hex 白名单、部门名长度 ≤64 且同公司不重名）。
- R2.2 **员工岗位与固定工位号管理**：
  - 新增 `PATCH /api/v1/tenants/:id/members/:user_id/profile`（公司管理员可管全公司成员，部门管理员仅可管本部门活跃成员，跨部门与普通员工返回 `403`；写 `audit_logs` `member.profile_updated` 并广播 `member_changed`），支持设置 `job_title`（≤64 字）、`job_category`（8 档白名单）与 `seat_index`（≥0）。
- R2.3 **部门 AI 数字员工工位管理**：
  - 新增 `GET /api/v1/tenants/:id/office/ai-seats` 与 `PUT /api/v1/tenants/:id/office/ai-seats`（仅公司管理员或该部门管理员可配置，跨部门与普通员工 `403`；写 `audit_logs` `office.ai_seat_updated` 并广播 `org_changed`）；
  - 严格隔离红线：仅允许勾选该部门下 `visibility == 'department'` 的共享自定义智能体与该部门启用的定时自动化；若请求包含他人或本人的 `private` 个人智能体、或他部门实体，服务端一律拒绝返回 `403`。
- R2.4 **前端管理界面集成**：
  - 在既有「设置 → 部门管理（`Departments.vue`）」中补齐部门「编辑名称与 3D 空间」、员工行内「编辑岗位/工位」、以及「公司 3D 品牌配置」与「部门 AI 数字员工入驻」管理面板（办公室 HUD 同步提供管理员直达快捷按钮）；6 语言 i18n 全部纳入 `localeKeyAudit.test.ts`，样式过 `styleGuard`。

---

### 批次 7b：多部门独立空间 3D 办公园区、公司品牌与岗位/AI 工位视觉升级

#### R3 多部门独立空间 3D 办公园区与组织/人员动态空间变更（任务 186，7b）
- R3.1 **两级空间架构（L1 总览俯视 ↔ L2 单部门飞入）**：
  - **L1 园区总览俯视图**（公司管理员默认视角）：在同一楼层平面以玻璃隔断墙、门牌灯箱与分区浅色地毯清晰划分为「总部/管理层专区」+「各部门独立空间」（每层排布 4–6 个独立部门房间；公司活跃部门超过 6 个时自动生成 `1F / 2F / ...` 楼层切换器）；每个部门房间内实时渲染该部门微缩工位群、人机小人活跃态与门牌人数徽标（超 24 人部门展示总人数徽标，飞入后分页）；**新建的 0 人空部门清晰渲染为「整洁待入驻玻璃空房间（含部门门牌与待位轮廓）」**；
  - **L2 单部门室内特写视图**（部门管理员直入本部门，或公司管理员在总览点击任意部门房间/HUD 部门芯片触发相机 `lerp` 平滑飞入）：展示该部门完整清晰工位网格（每排 4–6 工位、单页 ≤24 工位超额分页）、动态超宽显示器看板、3D 小人与白色胶囊铭牌；顶栏面包屑与左上微型园区平面图支持一键返回「总览俯视」或跨部门平滑切换。
- R3.2 **组织与人员变更的实时无闪烁响应**：
  - 仅工作态/待批示数变化的 SSE 帧只走增量 `updateMember()`（重绘受影响显示器/铭牌），**严禁整场 `rebuildScene()` 拆除重建或打断正在进行的相机飞行**（彻底修复 6d P1-4）；
  - 收到 `org_changed`（部门新建/改名/改空间配色/停用/恢复）或成员增删调岗时，仅重建受影响的分区/工位并按 `seat_index` 保持原同事工位不乱跳，新增/变动区域给予柔和脉冲高亮提示。
- R3.3 **清零阶段 6d 全部 3D 渲染 P1 缺陷**：
  - 修复 P1-3①：`OfficeScene.ts` 初始化与重建铭牌状态圆点统一经 `resolveCssVarColor(...)` 解析后再写入 Canvas2D `fillStyle`，彻底消除白底白点；
  - 修复 P1-3②：流光信标动画销毁仅释放独立材质/网格包装，**绝不释放模块共享的 `trailGeometry`**，保障连续多次下发/回执流光动画恒常可用；
  - 修复 P1-3③：每台工位的 `nameplateTexture.texture` 全部纳入资源 `track()` 并在重建/卸载时正确 `dispose()`，零 GPU 纹理泄漏；
  - 修复 P1-4（3D 侧）：员工确认/回复批示后播放真实绿色 `acknowledged` 流光信标并在铭牌/显示器闪现临时绿色「已反馈」提示。
- R3.4 **2D 平面图与列表同步多分区升级 + 懒加载底线**：
  - `Office2DFloorPlan.vue` 与 `OfficeMemberList.vue` 同步支持「L1 全公司多部门园区卡片总览 ↔ L2 单部门分区工位」切换（含空部门展示与楼层分组）；WebGL 失效自动无损降级；`assert-three-lazy.mjs` 保持 100% PASS（主包零 `three`）。

#### R4 3D 公司品牌特征 + 员工岗位特征 + 人机同场 AI 工位与离线态（任务 187，7b）
- R4.1 **3D 办公室公司品牌视觉落地**：
  - 园区入口磨砂玻璃门与前台主背景墙渲染公司配置的企业 Logo（`CanvasTexture` + 跨域安全同源加载 + 未配置时优雅兜底风帆标志）、公司名称与企业标语；商务待机屏保与园区装饰色条联动企业主色 `accent_color`。
- R4.2 **员工岗位特征与铭牌层次升级**：
  - 白色圆角胶囊铭牌清晰呈现双层信息：**姓名** + **岗位称谓**（未配置 `job_title` 时回退部门角色中文标签），左缘附带状态圆点与岗位大类细色条；
  - 按 8 种 `job_category` 为工位与小人附加程序化低面特征道具（如 `engineering` 双联屏/耳机、`design` 调色板/数位板、`finance_hr` 账本/计算器、`sales` 业绩趋势板、`product` 需求白板、`ops` 监控仪表、`executive` 大班台/绿植盆景、`general` 极简笔记本，全部程序化几何合批渲染，零外部 `.glb`）；右侧抽屉、2D 卡片与列表同步展示岗位。
- R4.3 **人机同场 AI 数字员工工位**：
  - 部门启用的共享自定义智能体（`ai_agent`）与定时自动化（`ai_automation`）在所属部门空间内拥有专属 AI 工位：冰蓝发光全息底座环 + 风格化数字助手/机器人 3D 造型 + `AI` 胶囊角标 + 显示器实时呈现运行态（`执行中`/`待命`/`异常`）与脱敏任务名；
  - 点击 AI 工位滑出「AI 数字员工协同抽屉」，展示名称、类型、所属部门、近 7 日脱敏执行记录与成功/失败计数（严禁泄露系统提示词、原始问答及个人库信息；不展示人类批示表单）。
- R4.4 **真实在线与离线视觉区分**：
  - `offline` 员工工位显示器切换为熄屏微光待机态、铭牌圆点呈浅灰离线态、转椅微侧显空置感，与在线 `idle`（亮屏趣味/商务屏保）和 `working`（深海蓝看板）一目了然区分；左上 HUD 清晰区分「在岗人数 · 工作中 · AI 数字员工」。

---

### 批次 7c：三端 IM 统一单点登录（SSO）、批示卡片免登与组织岗位自动同步

#### R5 钉钉 / 飞书 / 企业微信统一单点登录（SSO）与批示卡片免登 Deep Link（任务 188，7c）
- R5.1 **后端三端统一 IM SSO 引擎（复用既有钉钉 SSO 底座）**：
  - 抽离并复用现有 `DingTalkSSOService`、`UserServiceDingTalkGateway`、`ExternalIdentityService`、`secutils.SignOIDCState` 与 HttpOnly `nonce`/`state_mode` Cookie 机制，在保持 `/api/v1/auth/dingtalk/{config,url,callback,bind}` 100% 向后兼容的前提下，新增：
    - **飞书 SSO**：`GET /api/v1/auth/feishu/config`、`GET /api/v1/auth/feishu/url`、`POST /api/v1/auth/feishu/callback`、`POST /api/v1/auth/feishu/bind`（环境变量 `FEISHU_APP_ID` / `FEISHU_APP_SECRET`）；
    - **企业微信 SSO**：`GET /api/v1/auth/wecom/config`、`GET /api/v1/auth/wecom/url`、`POST /api/v1/auth/wecom/callback`、`POST /api/v1/auth/wecom/bind`（环境变量 `WECOM_CORP_ID` / `WECOM_AGENT_ID` / `WECOM_APP_SECRET`）；
  - 所有三端外呼强制经 `secutils.NewSSRFSafeHTTPClient`；未配置凭据时 `/config` 返回 `enabled: false`、授权/回调端点返回 `404`（fail-safe）；统一挂登录限流并写 `audit_logs`。
- R5.2 **安全与账号生命周期强校验**：
  - 登录回调严格校验 `users.is_active == true` 与任务 157 吊销状态：已离职/冻结账号即使持有 IM 授权码也**严禁**签发 JWT（返回 `401`/`403` 并落审计）；
  - `OIDCStatePayload` 支持携带可选安全回跳路径 `RedirectPath`；服务端与前端双层执行 `ValidateSafeInternalRedirect`（仅允许站内相对路径如 `/platform/...`，严格拦截 `https://`、`//evil.com`、`javascript:`、`\` 与换行符等开放重定向载荷，非法输入回退 `/platform/chat`）。
- R5.3 **前端统一登录页与账号绑定**：
  - `Login.vue` 动态查询 `/auth/{dingtalk,feishu,wecom,oidc}/config`，按已配置状态展示钉钉 / 飞书 / 企业微信单点登录按钮（补齐飞书/企微品牌图标与 6 语言文案，零硬编码中文）；扫码/授权回调自动签入并跳回 `redirect` 指定的站内页面；
  - 用户个人中心/安全设置页支持查看已绑定的钉钉/飞书/企微外部身份并发起扫码绑定。
- R5.4 **IM 批示卡片免登 Deep Link 闭环**：
  - `DirectiveIMNotifier` 在构造钉钉/飞书/企微批示卡片时，若配置了 `WEKNORA_PUBLIC_BASE_URL`，自动生成 `DetailURL` 指向 `/platform/my-collaboration?directive_id=<id>`（并附带可选 `?sso=<provider>` 引导）；员工在 IM 点击卡片链接时，未登录自动经对应渠道 SSO 登录并安全回跳至目标批示条目展开回复面板，已登录直接定位该条批示。

#### R6 三端 IM（钉钉/飞书/企微）组织架构与岗位单向自动同步及全量收口（任务 189，7c）
- R6.1 **复用泛化通讯录同步引擎（禁止重复造轮子）**：
  - 在既有 `dingtalk_directory_sync.go`（`external_org_nodes` / `external_identities` / 单根租户保护 / `DirectoryChangeSink`）基础上泛化为支持 `source ∈ {"dingtalk", "feishu", "wecom"}` 的多源 `IMDirectorySyncService`（保留 `NewDingTalkDirectorySync` 向后兼容包装）；
  - 扩展 `DirectoryUser` 增加 `JobTitle`、`JobCategory`（内置常见中英文岗位关键词映射兜底，不覆盖管理员已手工调整的非 `general` 分类）、`Email`、`Active`；
  - 新增 `FeishuDirectoryClient` 与 `WeComDirectoryClient`（均为接口可注入 Mock，生产实现走 `NewSSRFSafeHTTPClient` 并仅从环境变量读凭据）。
- R6.2 **同步联动离职即时吊销与 3D 办公园区实时变更**：
  - 单向同步事务中：IM 新增部门→自动创建子租户与 `external_org_nodes`；IM 部门改名→同步更新 `tenants.name`；IM 部门撤销→停用子租户；IM 新增/调岗/修改岗位员工→创建或更新账号、`tenant_members` 与 `job_title`；
  - **安全底线**：若员工在 IM 中离职（`Active == false`）或从全部有效部门消失，同步完成后自动触发任务 157 即时吊销（`users.is_active = false` + 刷新 `tokens_revoked_after` / `authrevocation` 缓存，1 秒内旧 JWT 失效 `401`）并写 `audit_logs`；
  - 同步事务提交后，统一触发 `TeamPresenceAggregator.NotifyOrgChanged()`，3D 多分区数字办公室无需手动刷新即同步长出/撤离部门空间与增删/迁移员工工位。
- R6.3 **公司管理员同步管理面与周期调度**：
  - 提供公司管理员专属 `GET /api/v1/tenants/:id/im-sync/status`（返回三端凭据就绪态、上次同步时间/结果摘要与定时配置）与 `POST /api/v1/tenants/:id/im-sync/:provider/trigger`（手动触发单次对账，非公司管理员 `403`，挂单飞并发锁与限流，每次同步落 `audit_logs`）；泛化 `DingTalkDirectorySyncRunner` 支持按配置渠道周期同步；前端部门管理页新增「IM 组织同步」状态与一键同步入口（6 语言）。
- R6.4 **全量收口验收**：
  - 三端 Mock 适配器端到端同步测试（含新增/改名/停用部门、新增带岗位/调岗/离职吊销员工、断言 3D 快照与 SSE `org_changed` 同步变化）+ 全量 `verify-enterprise.py`、`test_verify_enterprise.py`、`assert-three-lazy.mjs`、双分辨率 `bsk` 走查与 `check-trace.py` 退出码 `0`。

## 4 非功能需求

| 项 | 要求 |
| :--- | :--- |
| 数据一致性与双库迁移 | 全部新增列均需成对编写 `migrations/versioned/000179+`（PG）与 `migrations/sqlite/000085+`（SQLite），递增 `expectedSQLiteMigrationVersion` 并在迁移测试断言新列存在 |
| 容器装配契约（任务 174） | `internal/container/container.go` 永久保持 `0` 处匿名接口类型断言（`go/ast` 门禁守护），所有新依赖均经编译期强类型窄接口装配 |
| 3D 性能与内存零泄漏 | `three` 严格懒加载（主入口闭包 `0` 引入）；状态 SSE 增量更新禁全量 `rebuildScene()`；所有动态 `CanvasTexture` 与临时对象纳入 `track()` 销毁，无共享几何误释放，核显办公电脑在多分区总览与 24 工位特写下稳定交互 |
| 安全与隐私硬底线 | 严禁泄露个人库/原始提问/AI 回复正文/私人智能体；SSO 严格执行 HMAC `state` + `nonce` Cookie + `AuthWithRevocation` + 开放重定向白名单；Logo 上传严格校验位图魔数与大小限制；所有敏感写接口落 `audit_logs` |
| 国际化与样式门禁 | 全部新增与既有阶段 6d/7 前端组件 100% 接入 6 语言 i18n 并登记入 `localeKeyAudit.test.ts`，`styleGuard` 零新增违例 |

## 5 验收标准（A95–A100）

| 编号 | 验收标准 | 判定方式 |
| :--- | :--- | :--- |
| A95 | **阶段 6d 5 项 P1 底座收口 + 组织/岗位/AI 与离线态数据事件底座（任务 184，7a）**：①PG `000179`/SQLite `000085` 迁移与 `expectedSQLiteMigrationVersion=85` 通过；②公司管理员可修改部门名与空间配置（非公司管理员 `403`，写审计），组织/成员增改停用调岗离职实时推 SSE `org_changed`；③态势白名单 DTO 返回 `zones`/`company_brand`/`job_title`/`job_category`/`seat_index`/`seat_kind`/`online_state`（含 `offline` 区分）且零原文泄露；④阶段 6d 底座缺陷全清：台账 Blob 导出携带鉴权头返回 200（无 401）、SSE 携带 `?dept_tenant_id=` 且 401/403 停连不循环、抽屉含「标为已完成」且 `replied` 态禁重复点回复、`MyCollaborationView` SSE 自动刷新并支持 `?directive_id=`、7 份 6d Vue 全部纳入 `localeKeyAudit.test.ts` 通过 | 双库迁移测试 + 部门改名/权限 `403` + SSE `org_changed` & 离线态 `-race` 单测 + 台账鉴权导出/SSE 防无限重连/状态机前端单测 + `localeKeyAudit` 全绿 + `:18080` 真机验证 |
| A96 | **公司品牌、部门空间、员工岗位与 AI 数字员工工位管理面（任务 185，7a）**：①公司管理员可上传位图 Logo（拒绝非白名单类型/超大文件/SVG）、配置公司标语与主色，部门管理员/员工写操作返回 `403`；②公司/部门管理员可在本范围编辑员工 `job_title`/`job_category`/`seat_index`（跨部门 `403`）；③管理员可将部门共享 Agent 与定时自动化启用为 AI 数字员工工位，尝试上架 `private` 个人智能体或他部门实体返回 `403`；④全部变更落 `audit_logs` 并触发实时刷新，前端管理界面 6 语言与 `styleGuard` 全绿 | 后端 RBAC/文件校验/`private` Agent `403` 负对照单测 + 前端管理面交互与 `localeKeyAudit`/`styleGuard` + `:18080` `bsk` 实机配置走查 |
| A97 | **多部门独立空间 3D 办公园区与动态空间变更（任务 186，7b）**：①公司管理员默认进入 L1 园区总览俯视图（各部门带玻璃隔断、门牌与独立分区 + 总部专区 + 多层切换 + 0 人空部门整洁待入驻态），点击任一部门平滑飞入 L2 单部门室内视图并可一键回总览/切部门；②部门新增/改名/配色/停用与员工入部/调岗/离职通过 SSE 实时反映到 3D 区域与稳定工位，且仅工作态变更只做增量 `updateMember()` 不触发整场 `rebuildScene()`；③彻底修复 6d 3D P1-3（初始化/重建铭牌圆点颜色正确非白底白点、连续多次流光不释放共享 `trailGeometry`、重建无 `CanvasTexture` 泄漏）与 P1-4 员工回复真实绿色流光闭环；④2D/列表同步多分区，WebGL 失效自动降级，`assert-three-lazy.mjs` 主包 `0` three | 3D 多分区场景/增量更新/资源 dispose/流光复用单测 + `assert-three-lazy.mjs` PASS + `:18080` `bsk` 双分辨率总览↔飞入、增停部门与增删员工实时变化走查 |
| A98 | **3D 公司品牌视觉 + 员工岗位特征 + 人机同场 AI 工位与离线态（任务 187，7b）**：①3D 玻璃入口门与前台背景墙清晰渲染公司 Logo/名称/标语（未配时优雅兜底风帆标志），屏保与装饰联动主色；②员工 3D 铭牌分层呈现「姓名 + 岗位」且不同 `job_category` 呈现差异化桌面/角色特征道具；③部门启用的共享 Agent 与定时自动化以独立冰蓝全息 AI 工位同场呈现实时运行态，点击滑出脱敏 AI 运行抽屉（无提示词泄露、无人类批示入口）；④`offline` 员工熄屏待机态与在线 `idle` 屏保及 `working` 看板清晰区分 | 品牌降级/岗位特征映射/AI 工位与离线态渲染单测 + 零原文/零私密智能体负对照 + `:18080` `bsk` `1440×900`/`1280×720` 真机多角色验证 |
| A99 | **钉钉 / 飞书 / 企业微信统一单点登录（SSO）与批示卡片免登 Deep Link（任务 188，7c）**：①`/auth/feishu/{config,url,callback,bind}` 与 `/auth/wecom/{config,url,callback,bind}` 与既有 `/auth/dingtalk/*` 共享统一安全模型（HMAC `state` + HttpOnly `nonce`/`state_mode` Cookie + SSRF 安全客户端 + 凭据缺失返回 `enabled:false`/`404`）；②离职/冻结账号经 SSO 回调一律拒签发 token；③开放重定向负对照（`https://evil.com`、`//evil.com`、`javascript:alert(1)`）全部被拦截回退；④登录页按配置动态呈现三端 IM 登录按钮，个人设置支持绑定三端身份；⑤IM 批示卡片携带安全 Deep Link，点击后经登录/已登录自动直达 `/platform/my-collaboration?directive_id=<id>` 并展开对应批示 | 三端 SSO Mock 交换/CSRF/重放/离职拒登/开放重定向负对照 `-race` 单测 + 前端登录/绑定/Deep Link 跳转单测 + `:18080` `bsk` 走查 |
| A100 | **三端 IM 组织架构与岗位单向自动同步及阶段 7 全量收口（任务 189，7c）**：①泛化 `IMDirectorySyncService` 兼容钉钉/飞书/企微三端单向同步（复用 `external_org_nodes`/`external_identities`/单根租户守卫），完整同步部门增改停与员工增删调岗及 `job_title`；②IM 离职/移出全员立即触发任务 157 令牌吊销（旧 JWT 返回 `401`）并落审计；③同步完成后自动推送 `org_changed`，3D 多分区办公室快照与实时流即时更新区域与工位；④公司管理员可查状态与手动触发（非公司管理员 `403`、并发防重入）；⑤全量 `verify-enterprise.py`、`test_verify_enterprise.py`、`assert-three-lazy.mjs`、`check-trace.py` 全绿收口 | 三端 Mock 全生命周期同步集成测试（部门增改停 + 员工入调离 + 岗位同步 + 旧 JWT `401` 吊销 + SSE `org_changed` 断言）+ 权限 `403` 单测 + 全量门禁与双分辨率 `bsk` 终验 |

## 6 风险与应对

| 风险 | 说明 | 应对 |
| :--- | :--- | :--- |
| 多分区总览工位与玻璃隔断几何过多导致核显掉帧 | 企业有 6+ 部门、数十上百人时，若总览把所有桌椅显示器都按高细节逐个建 Mesh，DrawCall 飙升 | 总览按楼层每层上限 6 个独立部门区 + 总部区；静态墙体/地板/桌椅统一 `InstancedMesh`；总览视图仅在每部门呈现紧凑概览工位或 LOD 简化屏幕，飞入 L2 单部门后再渲染高清 `CanvasTexture` 显示器与精细岗位道具 |
| 公司上传 Logo 引发 XSS 或跨域 Canvas 污染 | 若允许直接上传未净化 SVG 或加载外链图片，可能导致 XSS 或 `CanvasTexture` 报 `Tainted canvas` 崩溃 | 仅允许同源上传 PNG/JPG/WebP（≤2MB，服务端 `http.DetectContentType` + 图片解码校验真实魔数），经受控同源只读端点返回，失败自动回退内置矢量风帆标志 |
| IM 组织同步误把手工创建的本地部门停用 | 企业可能同时存在「手工建的部门」与「IM 同步来的部门」，同步快照只含 IM 部门 | 延续既有 `external_org_nodes(source, external_dept_id)` 精确映射：只对「带该 `source` 映射记录的部门与成员」执行缺失停用/移除，绝不误伤其他来源或纯手工建立的部门与管理员账号 |
| AI 工位数量失控或泄露私密智能体 | 部门成员可能创建大量试验性个人智能体 | 默认 `office_seat_enabled = false`（显式白名单启用）；后端强制校验仅 `visibility == 'department'` 的共享智能体与所属部门自动化可上架，单部门 AI 工位上限 `8` 个防喧宾夺主 |
| SSO Deep Link 被恶意构造用于钓鱼跳转 | 攻击者伪造 `?redirect=https://phish.example` 借 SSO 跳转 | 服务端签入 HMAC `state` 前与回调后、前端路由守卫处三道执行 `ValidateSafeInternalRedirect` 白名单校验，只放行单斜杠开头的合法站内路径 |
