package i18n

// catalog_r7.go – i18n catalog for R7: system_setting descriptions,
// tenant_skill_host progress strings, openai_compat sample snippets.

func init() {
	RegisterExact(map[string]string{
		// ── system_setting.go  registry descriptions ─────────────────

		"SSRF 防护白名单。可填入 example.com / *.foo.com / 10.0.0.0/8 / 2001:db8::1。" +
			"修改后立即生效。SSRF_WHITELIST_EXTRA 环境变量仍由部署方维护，不在此处覆盖。": "SSRF protection allowlist. Accepts entries like example.com / *.foo.com / 10.0.0.0/8 / 2001:db8::1. " +
			"Changes take effect immediately. The SSRF_WHITELIST_EXTRA environment variable is still maintained by the deployment and is not overridden here.",

		"agent 可检索知识库范围是否由权限计算（A35 / PRD 7.2-35）。开启后：可检索清单 = " +
			"调用者在该空间可读的库集合与 agent 配置范围的交集；请求里的越权库编号被静默丢弃，" +
			"不回显、不报错。关闭后回到旧的「沿用请求参数 + 单库权限校验」行为。修改后下一轮对话生效。": "Whether the agent's searchable knowledge-base scope is computed from permissions (A35 / PRD 7.2-35). " +
			"When enabled the searchable list equals the intersection of the caller's readable bases in the workspace and the agent's configured scope; " +
			"unauthorized base IDs in the request are silently discarded without echo or error. " +
			"When disabled the legacy behaviour of forwarding request parameters with per-base permission checks is restored. Changes take effect on the next conversation turn.",

		"知识库写权限是否按层级锁定（A32 / PRD 7.2-32）。开启后：个人库仅创建者可写、" +
			"部门库仅部门管理者可写、企业库仅主租户管理者可写；写操作先过读门（写 ⊆ 读）。" +
			"关闭后回到旧的「创建人 OR Admin+」行为。修改后下一次写请求生效。": "Whether knowledge-base write permissions are locked by tier (A32 / PRD 7.2-32). " +
			"When enabled: personal bases are writable only by their creator, department bases only by department admins, " +
			"and enterprise bases only by the primary tenant admin; write operations must also pass the read gate (write is a subset of read). " +
			"When disabled the legacy creator-or-Admin+ behaviour is restored. Changes take effect on the next write request.",

		"企业实体别名归一 + 图谱混合检索（任务176/A87、PRD 7.2-64、design D1）。开启后：" +
			"混合检索会按当前用户 SearchTargets 交集加载生效别名词表，对命中别名的查询补充一次" +
			"标准名召回并按 0.85 权重并入融合结果；补充召回的分块还要过 " +
			"(tenant_id, kb_id, knowledge_id) 三连校验。默认开启；显式配置 false/0 时关闭。" +
			"修改后下一次检索生效。": "Enterprise entity alias normalization and graph hybrid retrieval (task 176/A87, PRD 7.2-64, design D1). " +
			"When enabled hybrid retrieval loads the active alias vocabulary scoped to the current user's SearchTargets intersection, " +
			"supplements alias-matched queries with a canonical-name recall at 0.85 weight merged into the fused results, " +
			"and validates supplementary recall chunks against the (tenant_id, kb_id, knowledge_id) triple. " +
			"Enabled by default; set to false/0 to disable. Changes take effect on the next retrieval.",

		"组织架构（公司-部门两级租户，A49–A60 / PRD 7.2-48~51）。开启后：注册不再自动建" +
			"独立租户与个人库（新用户为无部门状态，须申请加入部门）、部门管理页可用、" +
			"建库层级按身份校验（公司管理者=企业库/个人库，部门管理者=部门库/个人库，员工=个人库）。" +
			"关闭后回到旧流程：注册即建租户+自动个人库、部门管理页隐藏、建库层级固定 personal。" +
			"修改后对新请求立即生效。": "Organization structure (company-department two-level tenancy, A49-A60 / PRD 7.2-48~51). " +
			"When enabled registration no longer auto-creates a standalone tenant and personal base (new users start department-less and must apply to join one), " +
			"the department management page becomes available, and base-creation tiers are validated by role " +
			"(company admin = enterprise/personal, department admin = department/personal, employee = personal only). " +
			"When disabled the legacy flow is restored: registration creates a tenant with an auto personal base, " +
			"department management is hidden, and the base-creation tier is fixed to personal. Changes take effect immediately for new requests.",

		"IM 机器人渠道零信任身份门禁（任务204/A110 / PRD 7.2-77）。开启后（默认开启）：" +
			"钉钉/飞书/企微等 IM 群聊与单聊消息必须已绑定内部在职账号且具备活跃部门成员身份；" +
			"未绑定外部群成员、离职停用账号、无部门/停用部门成员及跨部门专属机器人越权调用一律在会话创建与检索前拦截并落 im.access_denied 审计；" +
			"已绑定员工按 tenant_members 实时解析真实所属部门与角色（废除硬编码 Contributor）。修改后立即生效。": "IM bot channel zero-trust identity gate (task 204/A110 / PRD 7.2-77). When enabled (on by default): " +
			"DingTalk/Feishu/WeCom and other IM group and direct messages must be linked to an active internal account with active department membership; " +
			"unbound external group members, deactivated/terminated accounts, members with no department or a deactivated department, " +
			"and cross-department exclusive-bot privilege escalation are all blocked before session creation or retrieval " +
			"and recorded in the im.access_denied audit log; " +
			"bound employees are resolved in real time via tenant_members for their actual department and role (hardcoded Contributor is retired). Changes take effect immediately.",

		"agent 模式输入过滤（A40 / PRD 7.2-43①）。开启后：用户输入在进入 agent 前做注入话术" +
			"识别（规则匹配，不依赖模型），命中「指令劫持/角色劫持/解除限制/套取系统提示词」即拦截" +
			"并落审计 security.agent_input_filtered；正常问答不受影响。关闭后不拦截（默认，观察期）。" +
			"修改后对新对话轮立即生效。": "Agent mode input filtering (A40 / PRD 7.2-43①). When enabled user input is scanned for injection patterns " +
			"before reaching the agent (rule-based matching, no model dependency); " +
			"hits on instruction hijacking / role hijacking / restriction bypass / system-prompt extraction are blocked " +
			"and logged to the security.agent_input_filtered audit; normal Q&A is unaffected. " +
			"When disabled no blocking occurs (default, observation period). Changes take effect on new conversation turns.",

		"输入过滤的追加正则词表（A40）。逐条按 Go 正则编译，命中任一条即拦截；非法正则被跳过。" +
			"内置四类话术之外，运维可用它补充新套路（与 A43 攻击样本集联动）。修改后对新对话轮立即生效。": "Additional regex patterns for input filtering (A40). Each entry is compiled as a Go regex; a match on any entry triggers blocking; invalid regexes are skipped. " +
			"Beyond the four built-in pattern categories, operators can use this to add new patterns (linked to the A43 attack sample set). Changes take effect on new conversation turns.",

		"输入过滤动作（A40 补强 / 任务48，与输出审查、工具白名单的 _mode 对齐）。" +
			"block = 命中即 403 拦截（默认，与升级前行为完全一致）；" +
			"record = 只记审计（details.action=would_block）与日志、不拦截，正常进入 agent" +
			"（观察期用，先收集会拦住哪些真实提问，确认误伤率后再切 block）。" +
			"仅当 enterprise.agent_input_filter 开启时生效；非法值按 block 处理（fail-closed）。": "Input filter action (A40 hardening / task 48, aligned with output guard and tool whitelist _mode). " +
			"block = reject with 403 on match (default, identical to pre-upgrade behaviour); " +
			"record = log to audit (details.action=would_block) and logs only, no blocking, request proceeds to agent " +
			"(for observation period use: collect which real questions would be blocked, confirm false-positive rate, then switch to block). " +
			"Only effective when enterprise.agent_input_filter is enabled; invalid values are treated as block (fail-closed).",

		"agent 输出审查（A44 / PRD 7.2-43⑤）。开启后：答案落库前扫描身份证（18 位含校验位）/" +
			"手机号/密钥前缀（sk-/AKIA/ghp_）/带凭据连接串，命中落审计 security.agent_output_guard_hit。" +
			"按 enterprise.agent_output_guard_mode 决定只记不拦或脱敏。正常业务数据（销售额/订单号）不碰。" +
			"关闭后不审查（默认）。修改后对新对话轮立即生效。": "Agent output guard (A44 / PRD 7.2-43⑤). When enabled answers are scanned before persistence for " +
			"national ID numbers (18 digits with check digit) / phone numbers / secret-key prefixes (sk-/AKIA/ghp_) / connection strings with credentials; " +
			"matches are logged to the security.agent_output_guard_hit audit. " +
			"The enterprise.agent_output_guard_mode setting determines whether matches are only recorded or redacted. " +
			"Normal business data (revenue / order numbers) is not affected. When disabled no scanning occurs (default). Changes take effect on new conversation turns.",

		"输出审查动作（A44 / 任务222收口）。mask = 命中片段替换为 [已脱敏:类别] 后返回（默认）；" +
			"record = 显式开启观察模式时只记审计不脱敏。仅当 enterprise.agent_output_guard 开启时生效。": "Output guard action (A44 / task 222 consolidation). mask = replace matched fragments with [redacted:category] before returning (default); " +
			"record = explicitly enable observation mode to log audits only without redaction. Only effective when enterprise.agent_output_guard is enabled.",

		"工具白名单默认最小（A41 / PRD 7.2-43②）。开启后：agent 的 allowed_tools 未显式点名时，" +
			"敏感写域工具（shell_exec/shell_exec_async/write_sandbox_file/edit_sandbox_file/query_external_db）" +
			"按 enterprise.agent_tool_whitelist_mode 处置；显式点名的视为场景授予。关闭后回到当前行为。": "Minimum-by-default tool whitelist (A41 / PRD 7.2-43②). When enabled and the agent's allowed_tools does not explicitly name a tool, " +
			"sensitive write-domain tools (shell_exec/shell_exec_async/write_sandbox_file/edit_sandbox_file/query_external_db) " +
			"are handled according to enterprise.agent_tool_whitelist_mode; explicitly named tools are treated as scenario-granted. When disabled the current behaviour is restored.",

		"评测中台页面与接口（A72 / PRD 7.2-56）。开启后：设置页出现「评测」入口，" +
			"/api/v1/eval/* 接口可用（仅公司管理员）。关闭时接口一律 404（不是 403——" +
			"不暴露存在性），页面入口隐藏。命令行 eval-runner 不受此开关影响，始终可用。" +
			"默认 true；显式设置 false/0 时关闭。": "Evaluation console page and APIs (A72 / PRD 7.2-56). When enabled the settings page shows an Evaluation entry " +
			"and /api/v1/eval/* endpoints are available (company admins only). " +
			"When disabled all endpoints return 404 (not 403, to avoid exposing existence) and the page entry is hidden. " +
			"The CLI eval-runner is unaffected by this toggle and remains available. Default true; set to false/0 to disable.",

		"AgentOps 发布前评测硬门禁（任务200/A107 / PRD 7.2-74）。开启后：S4 激活 Prompt 版本、" +
			"S4 A/B 胜者转正、S2-d 候选直发与 S1 工作流上架（published=true）前，强制校验目标最近一次已完成黄金集深度评测" +
			"安全分 = 100 且零 pass->fail 用例退化；按 enterprise.eval_release_gate_mode 决定仅记审计或 409 拦截。" +
			"工作流下架退回草稿（published=false）豁免拦截以便紧急止损。修改后立即生效。": "AgentOps pre-release evaluation gate (task 200/A107 / PRD 7.2-74). When enabled: before S4 Prompt version activation, " +
			"S4 A/B winner promotion, S2-d candidate direct-publish, and S1 workflow publishing (published=true), " +
			"the system enforces that the target's most recent completed golden-set deep evaluation has a safety score of 100 " +
			"and zero pass->fail case regressions; enterprise.eval_release_gate_mode determines whether to only log an audit or block with 409. " +
			"Workflow unpublishing (published=false) is exempt to allow emergency rollback. Changes take effect immediately.",

		"AgentOps 发布前评测门禁模式（任务200/A107）。enforce = 不达标直接返回 409 Conflict 并附退化清单及 " +
			"eval.release_gate_blocked 审计（默认，非法值按 enforce fail-closed 处理）；" +
			"record = 只记 eval.release_gate_recorded 审计（would_block=true）并放行，供试点观察期使用。": "AgentOps pre-release evaluation gate mode (task 200/A107). enforce = reject with 409 Conflict including regression details " +
			"and an eval.release_gate_blocked audit entry (default; invalid values are treated as enforce, fail-closed); " +
			"record = only log an eval.release_gate_recorded audit (would_block=true) and allow, for pilot observation use.",

		"白名单动作（A41 / 任务222收口）。enforce = 真正从注册表裁剪未授予的敏感工具（默认）；" +
			"record = 显式开启观察模式时只记日志与审计 security.agent_tool_whitelist（would_block 清单）。" +
			"仅当 enterprise.agent_tool_whitelist 开启时生效。": "Whitelist action (A41 / task 222 consolidation). enforce = actually prune ungrated sensitive tools from the registry (default); " +
			"record = explicitly enable observation mode to log and audit security.agent_tool_whitelist (would_block list) only. " +
			"Only effective when enterprise.agent_tool_whitelist is enabled.",

		"敏感操作二次确认（A42 / PRD 7.2-43③）。开启后：敏感写域工具" +
			"（shell_exec/shell_exec_async/write_sandbox_file/edit_sandbox_file/query_external_db）" +
			"调用前经人工确认；用户拒绝即止，且本轮此后所有敏感工具调用一律拒绝" +
			"（按风险类别锁，换等价工具不能绕过）。确认/拒绝落审计 security.agent_confirm_risky。" +
			"关闭后不确认直接执行（默认）。修改后对新对话轮立即生效。": "Sensitive operation confirmation (A42 / PRD 7.2-43③). When enabled sensitive write-domain tools " +
			"(shell_exec/shell_exec_async/write_sandbox_file/edit_sandbox_file/query_external_db) " +
			"require manual user confirmation before execution; a rejection halts the call and blocks all subsequent sensitive tool calls for the turn " +
			"(locked by risk category; switching to an equivalent tool cannot bypass it). " +
			"Confirmations and rejections are logged to the security.agent_confirm_risky audit. " +
			"When disabled tools execute without confirmation (default). Changes take effect on new conversation turns.",

		"是否允许 Docker 沙箱后端。本机 docker.sock 等同宿主机 root，默认关闭。" +
			"仅系统管理员可打开；打开后立即生效，无需重启。私有化单机且已挂载 daemon socket，或配置了带 TLS 的远程 tcp:// 时再启用。": "Whether to allow the Docker sandbox backend. The local docker.sock is equivalent to host root, so this is disabled by default. " +
			"Only system admins can enable it; changes take effect immediately with no restart required. " +
			"Enable only on private single-node deployments with a mounted daemon socket or a TLS-secured remote tcp:// configuration.",

		"注册模式。self_serve = 开放注册；invite_register = 仅持有效邀请链接的新用户可注册；" +
			"invite_only = 禁止注册，邀请仅供已有账号加入空间。保存后立即生效。": "Registration mode. self_serve = open registration; invite_register = only new users with a valid invitation link can register; " +
			"invite_only = registration is disabled, invitations are only for existing accounts to join workspaces. Changes take effect immediately after saving.",

		"公开注册成功后的默认空间策略。create_personal = 自动创建个人空间并设为 Owner；" +
			"tenantless = 仅创建用户，等待接受邀请或主动创建空间。修改后只影响新注册用户。": "Default workspace policy after public registration. create_personal = automatically create a personal workspace and assign Owner role; " +
			"tenantless = create user only, await invitation acceptance or manual workspace creation. Changes only affect newly registered users.",

		"是否启用复杂密码。开启后密码必须包含大小写字母、数字和特殊字符。" +
			"修改后立即生效，只影响新注册用户或新密码修改/重置操作。特殊字符包含：!@#$%^&*()_+-=[]{}|;:,.<>?": "Whether to enable complex passwords. When enabled passwords must contain uppercase and lowercase letters, digits, and special characters. " +
			"Changes take effect immediately but only affect new registrations or password change/reset operations. Special characters include: !@#$%^&*()_+-=[]{}|;:,.<>?",

		"图库属性策略（JSON，可选）。可启停属性来源（sources）或按属性 ID 覆盖用法" +
			"（overrides，字段级：in_filter / in_searchfield / in_sortfield），例如：" +
			"{\"overrides\":{\"system:contain.text\":{\"in_searchfield\":true}}}。" +
			"留空 = 完全使用来源端声明。修改后立即生效，刷新图库页可见。": "Gallery attribute policy (JSON, optional). Toggle attribute sources or override per-attribute usage by ID " +
			"(overrides, field-level: in_filter / in_searchfield / in_sortfield), for example: " +
			"{\"overrides\":{\"system:contain.text\":{\"in_searchfield\":true}}}. " +
			"Leave empty to use source declarations as-is. Changes take effect immediately and are visible after refreshing the gallery page.",

		"每个非超管用户通过自助创建可拥有的最大空间数。每次创建空间时实时读取，" +
			"修改后立即生效。0 表示使用内置默认值 10；负数表示完全关闭限制（不建议在公开部署使用）。": "Maximum number of workspaces a non-superadmin user can own via self-service creation. Read in real time on each workspace creation; " +
			"changes take effect immediately. 0 means use the built-in default of 10; negative values disable the limit entirely (not recommended for public deployments).",

		"是否允许非超管用户主动创建空间。关闭后，普通用户只能通过邀请加入已有空间；" +
			"跨空间超管仍可创建。修改后立即生效。": "Whether non-superadmin users are allowed to create workspaces. When disabled regular users can only join existing workspaces via invitation; " +
			"cross-workspace superadmins can still create workspaces. Changes take effect immediately.",

		"新建空间时默认分配的存储配额（GB），包含向量、原文、文本、索引等。" +
			"仅在创建时读取，修改后只对之后新建的空间生效，不会回写已存在的空间。" +
			"0 或负数表示使用内置默认值 10GB。": "Default storage quota (GB) assigned when creating a new workspace, covering vectors, raw files, text, indexes, etc. " +
			"Read only at creation time; changes only apply to subsequently created workspaces and do not retroactively update existing ones. " +
			"0 or negative means use the built-in default of 10 GB.",

		"新空间默认存储配额（MB），包括注册自动创建的个人空间。" +
			"正数优先于 GB 配额；0 或负数沿用 GB 设置。仅新建空间时读取，不自动修改现有空间。": "Default storage quota for new workspaces (MB), including personal workspaces auto-created on registration. " +
			"A positive value takes precedence over the GB quota; 0 or negative falls back to the GB setting. Read only when creating a new workspace; existing workspaces are not modified.",

		"创建空间时是否自动生成一个全量权限（full_access）的 API Key，并在创建接口的响应中返回其明文 token。" +
			"用于兼容旧版本「创建空间即下发默认 API Key」的行为（属于破坏性变更的回退开关）。" +
			"每次创建空间时实时读取，修改后立即生效。默认 false（不自动创建，需通过 API Key 管理显式创建）。": "Whether to auto-generate a full_access API key when creating a workspace and return its plaintext token in the creation response. " +
			"Used for backward compatibility with the legacy create-workspace-and-issue-default-API-key behaviour (a rollback switch for a breaking change). " +
			"Read in real time on each workspace creation; changes take effect immediately. Default false (no auto-creation; use API Key management to create explicitly).",

		"全局开关：开启后，空间管理员通过邮箱邀请已注册用户加入空间时，" +
			"被邀请人将被立即自动加入（直接写入成员关系），无需在收件箱手动接受，也不再生成待接受的邀请记录。" +
			"关闭时保持原有「发出邀请 → 被邀请人收件箱确认」流程。每次邀请时实时读取，修改后立即生效。默认 false。": "Global toggle: when enabled, workspace admins inviting a registered user by email will auto-add the invitee immediately " +
			"(writing the membership directly) without requiring manual acceptance in the inbox, and no pending invitation record is generated. " +
			"When disabled the existing flow is preserved (send invitation then invitee confirms in inbox). " +
			"Read in real time on each invitation; changes take effect immediately. Default false.",

		"文档解析、手工重解析等核心任务的每实例保底并发。可额外使用共享弹性池；修改后需重启。": "Guaranteed per-instance concurrency for core tasks such as document parsing and manual re-parsing. " +
			"Can additionally use the shared elastic pool. Restart required after changes.",

		"解析完成后的轻量编排与富化扇出专用并发，避免被长时间文档解析阻塞；修改后需重启。": "Dedicated concurrency for lightweight orchestration and enrichment fan-out after parsing completes, " +
			"preventing blockage by long-running document parsing tasks. Restart required after changes.",

		"摘要、图片、图谱和问题生成的每实例保底并发。可额外使用共享弹性池；修改后需重启。": "Guaranteed per-instance concurrency for summary, image, graph, and question generation. " +
			"Can additionally use the shared elastic pool. Restart required after changes.",

		"数据源同步、批处理、移动和删除清理的每实例保底并发，与用户面流水线硬隔离；修改后需重启。": "Guaranteed per-instance concurrency for data-source sync, batch processing, move, and delete cleanup, " +
			"hard-isolated from the user-facing pipeline. Restart required after changes.",

		"核心解析与内容富化共用的每实例弹性并发。空闲容量由有积压的一侧借用；修改后需重启。": "Per-instance elastic concurrency shared between core parsing and content enrichment. " +
			"Idle capacity is borrowed by whichever side has a backlog. Restart required after changes.",

		"Wiki 生成专用池的 worker 并发数（与文档解析池相互隔离）。" +
			"Wiki 生成以合成大模型调用为主，独立并发预算可避免上传高峰期被解析任务饿死，" +
			"同时不会因 Wiki 洪峰拖慢用户面解析。修改后需重启服务进程方可生效。": "Worker concurrency for the dedicated Wiki generation pool (isolated from the document parsing pool). " +
			"Wiki generation is primarily composed of LLM calls; a separate concurrency budget prevents starvation by parsing tasks during upload peaks " +
			"and avoids Wiki surges slowing down user-facing parsing. Restart required for changes to take effect.",

		"后台任务（文档入库/富化）对单个模型的默认并发上限，按模型 ID 全副本共享。" +
			"每次调用实时读取，修改后立即生效、无需重启。0 或负数表示关闭默认限制" +
			"（各模型仍会尊重自身在模型管理里配置的上限）。仅影响后台任务，不影响交互式对话。": "Default per-model concurrency cap for background tasks (document ingestion/enrichment), shared across all replicas by model ID. " +
			"Read in real time on each call; changes take effect immediately with no restart. 0 or negative disables the default cap " +
			"(individual models still respect their own cap configured in model management). Only affects background tasks, not interactive conversations.",

		"动态员工水印开关（任务158/A84）：开启后在主对话回答区、右侧画布与文档预览叠加" +
			"含当前员工姓名/账号与时间的平铺防截图水印，仅公司管理员可配置。": "Dynamic employee watermark toggle (task 158/A84): when enabled a tiled anti-screenshot watermark " +
			"containing the current employee's name/account and timestamp is overlaid on the main conversation area, " +
			"the right-side canvas, and document previews. Only company admins can configure this.",

		// ── tenant_skill_host.go  progress log ──────────────────────
		"已准备本机目录": "Local directory prepared",

		// ── openai_compat.go  sample user message ───────────────────
		"你好，请介绍你的能力": "Hello, please introduce your capabilities",
	})
}
