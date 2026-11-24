# design：企业能力深化与资产运营（阶段 5）

状态：已定案　前置：requirements 已定案（来源 PRD `企业agent平台-PRD.md` `7.2-60`–`7.2-63`）

## 1 架构定位

阶段 5 在阶段 1–4 已落成的模块化单体底座之上做**纵向能力深化**，严禁另起微服务、严禁绕开公司/部门根子租户模型，所有新增表均双库迁移（PG `000166+` 与 SQLite `000072+` 并递增 `expectedSQLiteMigrationVersion`）。

## 2 能力接入三分法声明（遵循 PRD 8-45 / `AGENTS.md`）

| 新增能力项 | 三分定性 | 具体理由 |
| :--- | :--- | :--- |
| 合同初审 / 双版本比对 / 会议纪要 / HR 顾问 / 财务合规 / 营销文案 / 经营简报 / 项目复盘（任务 153） | **Skill**（纯指令包） | 需要「先查哪本制度库、如何按红黄灯评估条款、缺少边界时调用 `ask_user` 问什么、成稿后如何联动 `submit_document_workflow` 送审」的多步骤业务编排知识 |
| `.docx` / `.pptx` / `.xlsx` 真实交付文档导出（任务 153 协作） | **现有沙箱 CLI/Python 工具链** | 通过既有 `shell_exec` 在隔离沙箱调用开源库生成二进制产物，不发明重复 HTTP 下载端点 |
| 三级提示词模板、首页场景卡、岗位智能体样板（任务 154） | **对话前置编排资产（Prompt/Agent Preset）** | 在用户发起对话或管理员配置智能体时生效，复用现有 `PromptTemplate` 与 `CustomAgent` 能力 |
| FinOps 配额检测与自动降级路由（任务 155） | **后端核心链路守卫（Model/Pipeline 中间层）** | 需要强类型、不可绕过、低延迟且关联 `llm_usage` 与容灾备池调度，归核心平台能力 |
| 知识质量点踩队列转 FAQ / 到期扫描提醒（任务 156） | **管理后台运营工作台 + 后台定时扫描** | 承接现有反馈与知识库写入权限门 |
| 人员离职调岗一键交接 / 审计安全导出 / 水印与防爆破 / 健康体检（任务 157/158/160） | **平台安全与运维治理能力（Service + 中间件）** | 涉及事务授权回收、JWT 撤销与中间件限流，属于基础治理设施 |
| 钉钉/飞书/企微交互式审批卡片回调（任务 159） | **渠道连接器扩展（Channel Adapter）** | 扩展既有四渠道出入口，将审批动作映射回已有核心服务 |

## 3 开源复用评估清单（遵循 PRD 7.2-6）

| 领域 | 复用 / 选型方案 | 结论 |
| :--- | :--- | :--- |
| 真实 Office 文件导出 | 沙箱既有 `python-docx` / `python-pptx` / `openpyxl` | **直接复用沙箱生态**，零 Go 侧重造文档渲染引擎 |
| 消耗累加与计价模型 | 阶段 4 已有 `llm_usage`、`estimated_cost_micros`、`ops_stats`、`FailoverPool` | **直接复用**，不建独立计费微服务 |
| 权限收回与组织变更 | 阶段 1d 已有 `kb_access_grants`、`departments`、`tenant_members`、`audit_logs` | **直接复用**，避免新造第二套授权表 |
| 动态水印绘制 | 前端纯 Canvas / 内联 SVG `background-image` 平铺 | **零外部依赖**，40 行纯前端函数搞定，无需引入第三方重包 |
| API 限流 | 标准令牌桶 / Redis Lua 滑窗 + 进程内 `sync.Mutex` 内存切片回退 | 轻量确定性实现，不绑死单机或外部网关 |
| IM 交互卡片回调 | 复用现有 `internal/im/` 四渠道客户端与 HMAC 验签模式 | **沿用既有渠道适配器骨架** |

## 4 关键设计决策（D1–D8）

### D1 内置高频 Skill 精简描述与画布送审闭环（任务 153）

- 现状：`internal/application/service/builtin_skills.go` 仅包含 7 个非桌面 Skill + `agent-browser`（每份 39–52 行）。
- 决策：新增 8 个内置 `SKILL.md` 到 `officeSkillSources`，每份精炼在 55–90 行之间，`description` 严格控制在 45 词以内（中英双语触发词 + 明确使用/禁止边界），防止系统提示目录膨胀；同时更新现有 `office-gongwen`/`office-weekly`/`office-report`/`office-ppt`/`office-email` 的结尾步骤，引导 Agent 产出成稿后调用 `submit_document_workflow` 或推荐用户在画布点击「提交审批」。

### D2 三级提示词库与配置型场景卡的混合回退（任务 154）

- 表 `prompt_templates_library` 使用 `scope` (`company`|`department`|`personal`) + `tenant_id` + `owner_user_id`；查询时按用户所属公司根租户 ∪ 当前部门租户 ∪ 本人私有记录返回并标记来源徽标。
- 首页场景卡配置（`workspace_scenario_cards` 或扩展租户 KV）：部门有自配置则叠加/覆盖公司配置；两者均未配时无条件回退到 [enterpriseOverrides.ts](file:///E:/My_Agent/weknora-agent/weknora-dev/frontend/src/i18n/enterpriseOverrides.ts) 默认 4 卡，零破坏升级。

### D3 FinOps 预算双态缓存与 100% 策略分治（任务 155）

- 预算判别置于模型解析门槛之前（`session_knowledge_qa` / `session_agent_qa` / `GetChatModel` 调用入口前）：
  - 月度已用 Token/微元读取优先走短 TTL（15–30s）租户/用户累计缓存（新请求成功记账后异步递增缓存），防止每次提问全表扫描 `llm_usage`；
  - 达到 80% 时以 `(scope_type, scope_id, month_key, threshold=80)` 唯一约束原子写入预警记录后异步投递通知，确保同月同档不重复告警；
  - 达到 100% 时：`block` 直接返回友好提示；`downgrade_pool` 若已配置有效备池 ID 则覆盖本回合目标模型为备池，由阶段 4 `FailoverChat` 正常调度并把实际消耗记在备池成员 ID 上。

### D4 点踩转 FAQ 与有效期只提醒不自删（任务 156）

- 点踩原因存储于反馈/消息评价扩展列；「一键转 FAQ」只作为管理员打开/创建所属有写权限 FAQ 知识库条目的预填入口，复用现有 `CheckWritableForKB` 权限门，防止越权写入他部门知识库。
- `knowledge.expires_at`（可空时间列）只做定时巡检提醒与管理台标签筛选，**严禁后台自动软删或拦截检索**（防止业务重要红头文件因管理员忘续期突然在问答里“失踪”）。

### D5 离职会话秒级失效的 `revoked_after` 时间戳门（任务 157）

- 鉴于已有无状态 JWT 在有效期内不查库的特性，在认证中间件增加轻量「用户令牌吊销水位检查」：离职冻结操作同步在用户表/Redis 写入 `tokens_revoked_after = NOW()`；认证中间件比对 Token `iat < tokens_revoked_after` 即拒绝 `401 Unauthorized`，同时清理刷新令牌。事务内一并撤销 `kb_access_grants` 与交接 `knowledge_bases` / `custom_agents`。

### D6 全域安全出口标准与防注入（任务 158）

- 前端动态水印独立封装 `WatermarkOverlay.vue`（SVG Base64 平铺、`pointer-events: none`、`z-index` 低于弹窗但高于正文），受全局配置开关控制。
- 审计导出严格复用统一 `SanitizeCSVCell()` 工具规则（前缀 `=`, `+`, `-`, `@`, `\t`, `\r` 且含前导空白去除后加 `'`），并支持 JSONL 流式下载；同步补 `Departments.vue` 待审批列表 Join 用户表显示真实姓名与邮箱。
- 限流中间件遵循「Redis 可用走 Redis 滑动计数；Redis 不可用或单机模式自动回退带定期清理的内存滑窗 map」，始终返回标准 `429 Retry-After`。

### D7 IM 交互回调的零信任四步验签（任务 159）

- 无论钉钉、飞书还是企微卡片回调均走统一内核：
  1. **通道原生验签**：验证请求时间戳与渠道签名（钉钉 `timestamp + sign`、飞书加密/VerifyToken、企微回调加解密校验）；
  2. **一次性 Action Nonce 防重放**：每个发出按钮绑定唯一 `action_token`（存库记录状态 `pending` → `consumed`）；同一 `action_token` 二次请求直接拒绝幂等返回；
  3. **身份映射与实时权限重判**：通过外部 UnionID/OpenID 解析为平台内部 `UserID`，并重新校验其此刻是否仍为对应部门管理员/审批人（防止离职或撤职后点旧消息卡片批准）；
  4. **单路径业务执行与落审**：调用现有审批服务方法，`audit_logs.user_id` 记为映射后的审批人。

### D8 平台健康体检只读探测与凭证隔离（任务 160）

- `GET /system/health-overview` 复用各组件接口（`db.Ping`、`redis.Ping`、`modelPool` `HealthStore`、`parserEngine` 探活、外部数据源轻量连接测试），**严禁把外部数据库密码或 API Key 透回前端**——只返状态（`healthy`/`degraded`/`down`/`unconfigured`）、延迟 ms、简要脱敏错误原因与模型池活跃/冷却成员计数。

## 5 分期落地表（每批可独立上线、独立验收）

| 子阶段 | 包含任务 | 能否独立上线 | 谁来验、验什么 |
| :--- | :--- | :--- | :--- |
| **前置** | 任务 151–152 | ✅ 必先上线 | 复核者：阶段 4 全部 P0/P1 修复与角色文案纠正全绿 |
| **5a** | 任务 153–154 | ✅ 可独立上线 | 复核者：15/16 个内置 Skill、三级提示词 `/` 呼出、`{{变量}}`、部门场景卡、6 岗位样板 |
| **5b** | 任务 155–156 | ✅ 可独立上线 | 复核者：80% 预警、100% 阻断/降级/告警、点踩转 FAQ 权限与有效期到期提醒 |
| **5c** | 任务 157–158 | ✅ 可独立上线 | 复核者：离职即时 401 + 授权清零 + 资产移交、动态水印、CSV 注入中和、防爆破 429、待审批姓名 |
| **5d** | 任务 159–160 | ✅ 可独立上线 | 复核者：IM 卡片伪造签名/重放拒绝与审批闭环、`/platform/health` 面板、外部真环境 Runbook |

## 6 回滚与迁移策略

- 所有新数据库迁移采用纯粹增量新增表或新增可空列（`knowledge.expires_at`、`users.tokens_revoked_after`），回滚仅需回退应用代码，不破坏阶段 1–4 存量业务表数据。
- 每个功能模块默认提供零侵入初始状态（无配额=不阻断、水印开关默认关、无自定义场景卡=回退默认 4 卡、无 IM 卡片凭据=维持现有通知回退）。
