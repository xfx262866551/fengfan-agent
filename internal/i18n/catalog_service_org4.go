package i18n

// catalog_service_org4.go – i18n catalog for system_setting.go registry
// Description fields (continued).

func init() {
	RegisterExact(map[string]string{
		// ── im.zero_trust ──────────────────────────────────────────────
		"IM 机器人渠道零信任身份门禁（任务204/A110 / PRD 7.2-77）。开启后（默认开启）：" +
			"钉钉/飞书/企微等 IM 群聊与单聊消息必须已绑定内部在职账号且具备活跃部门成员身份；" +
			"未绑定外部群成员、离职停用账号、无部门/停用部门成员及跨部门专属机器人越权调用一律在会话创建与检索前拦截并落 im.access_denied 审计；" +
			"已绑定员工按 tenant_members 实时解析真实所属部门与角色（废除硬编码 Contributor）。修改后立即生效。": "IM bot channel zero-trust identity gate. When enabled (default): " +
			"DingTalk/Feishu/WeCom messages must have a bound active internal account with active department membership; " +
			"unbound external members, deactivated accounts, and cross-department unauthorized calls are blocked and audited. Changes take effect immediately.",

		// ── enterprise.agent_input_filter ──────────────────────────────
		"agent 模式输入过滤（A40 / PRD 7.2-43\u2460）。开启后：用户输入在进入 agent 前做注入话术" +
			"识别（规则匹配，不依赖模型），命中「指令劫持/角色劫持/解除限制/套取系统提示词」即拦截" +
			"并落审计 security.agent_input_filtered；正常问答不受影响。关闭后不拦截（默认，观察期）。" +
			"修改后对新对话轮立即生效。": "Agent mode input filter. When enabled, user input is scanned for injection patterns before entering the agent. " +
			"Hits are blocked and audited. Normal Q&A is unaffected. Changes take effect on new conversation turns.",

		// ── enterprise.agent_input_filter_extra_rules ──────────────────
		"输入过滤的追加正则词表（A40）。逐条按 Go 正则编译，命中任一条即拦截；非法正则被跳过。" +
			"内置四类话术之外，运维可用它补充新套路（与 A43 攻击样本集联动）。修改后对新对话轮立即生效。": "Extra regex rules for input filtering. Each entry is compiled as a Go regex; a match on any triggers blocking. " +
			"Invalid regexes are skipped. Changes take effect on new conversation turns.",

		// ── enterprise.agent_input_filter_mode ─────────────────────────
		"输入过滤动作（A40 补强 / 任务48，与输出审查、工具白名单的 _mode 对齐）。" +
			"block = 命中即 403 拦截（默认，与升级前行为完全一致）；" +
			"record = 只记审计（details.action=would_block）与日志、不拦截，正常进入 agent" +
			"（观察期用，先收集会拦住哪些真实提问，确认误伤率后再切 block）。" +
			"仅当 enterprise.agent_input_filter 开启时生效；非法值按 block 处理（fail-closed）。": "Input filter action mode. block = intercept with 403 on hit (default); " +
			"record = audit only without blocking (observation period). Only effective when enterprise.agent_input_filter is enabled; invalid values default to block (fail-closed).",

		// ── enterprise.agent_output_guard ──────────────────────────────
		"agent 输出审查（A44 / PRD 7.2-43\u2464）。开启后：答案落库前扫描身份证（18 位含校验位）/" +
			"手机号/密钥前缀（sk-/AKIA/ghp_）/带凭据连接串，命中落审计 security.agent_output_guard_hit。" +
			"按 enterprise.agent_output_guard_mode 决定只记不拦或脱敏。正常业务数据（销售额/订单号）不碰。" +
			"关闭后不审查（默认）。修改后对新对话轮立即生效。": "Agent output guard. When enabled, answers are scanned before storage for ID numbers, phone numbers, secret key prefixes, " +
			"and credential connection strings. Action depends on enterprise.agent_output_guard_mode. Changes take effect on new conversation turns.",

		// ── enterprise.agent_output_guard_mode ─────────────────────────
		"输出审查动作（A44 / 任务222收口）。mask = 命中片段替换为 [已脱敏:类别] 后返回（默认）；" +
			"record = 显式开启观察模式时只记审计不脱敏。仅当 enterprise.agent_output_guard 开启时生效。": "Output guard action mode. mask = replace matched fragments with [redacted:category] (default); " +
			"record = audit only without masking. Only effective when enterprise.agent_output_guard is enabled.",

		// ── enterprise.agent_tool_whitelist ────────────────────────────
		"工具白名单默认最小（A41 / PRD 7.2-43\u2461）。开启后：agent 的 allowed_tools 未显式点名时，" +
			"敏感写域工具（shell_exec/shell_exec_async/write_sandbox_file/edit_sandbox_file/query_external_db）" +
			"按 enterprise.agent_tool_whitelist_mode 处置；显式点名的视为场景授予。关闭后回到当前行为。": "Minimum tool whitelist. When enabled, sensitive write-domain tools not explicitly named in allowed_tools " +
			"are handled per enterprise.agent_tool_whitelist_mode. Explicitly named tools are treated as scenario grants.",

		// ── enterprise.eval_console ────────────────────────────────────
		"评测中台页面与接口（A72 / PRD 7.2-56）。开启后：设置页出现「评测」入口，" +
			"/api/v1/eval/* 接口可用（仅公司管理员）。关闭时接口一律 404（不是 403\u2014\u2014" +
			"不暴露存在性），页面入口隐藏。命令行 eval-runner 不受此开关影响，始终可用。" +
			"默认 true；显式设置 false/0 时关闭。": "Evaluation console pages and APIs. When enabled, the settings page shows the Evaluation entry and /api/v1/eval/* APIs are available (company admins only). " +
			"When disabled, APIs return 404. Default true.",

		// ── enterprise.eval_release_gate ──────────────────────────────
		"AgentOps 发布前评测硬门禁（任务200/A107 / PRD 7.2-74）。开启后：S4 激活 Prompt 版本、" +
			"S4 A/B 胜者转正、S2-d 候选直发与 S1 工作流上架（published=true）前，强制校验目标最近一次已完成黄金集深度评测" +
			"安全分 = 100 且零 pass->fail 用例退化；按 enterprise.eval_release_gate_mode 决定仅记审计或 409 拦截。" +
			"工作流下架退回草稿（published=false）豁免拦截以便紧急止损。修改后立即生效。": "AgentOps pre-release evaluation gate. When enabled, publishing operations require the latest golden-set evaluation " +
			"to have a safety score of 100 with zero pass->fail regressions. Action depends on enterprise.eval_release_gate_mode. Changes take effect immediately.",

		// ── enterprise.eval_release_gate_mode ─────────────────────────
		"AgentOps 发布前评测门禁模式（任务200/A107）。enforce = 不达标直接返回 409 Conflict 并附退化清单及 " +
			"eval.release_gate_blocked 审计（默认，非法值按 enforce fail-closed 处理）；" +
			"record = 只记 eval.release_gate_recorded 审计（would_block=true）并放行，供试点观察期使用。": "AgentOps release gate mode. enforce = return 409 Conflict with regression list (default); " +
			"record = audit only and allow (for observation period). Invalid values default to enforce.",

		// ── enterprise.agent_tool_whitelist_mode ──────────────────────
		"白名单动作（A41 / 任务222收口）。enforce = 真正从注册表裁剪未授予的敏感工具（默认）；" +
			"record = 显式开启观察模式时只记日志与审计 security.agent_tool_whitelist（would_block 清单）。" +
			"仅当 enterprise.agent_tool_whitelist 开启时生效。": "Whitelist action mode. enforce = actually trim ungrantened sensitive tools from the registry (default); " +
			"record = audit only. Only effective when enterprise.agent_tool_whitelist is enabled.",

		// ── enterprise.agent_confirm_risky ─────────────────────────────
		"敏感操作二次确认（A42 / PRD 7.2-43\u2462）。开启后：敏感写域工具" +
			"（shell_exec/shell_exec_async/write_sandbox_file/edit_sandbox_file/query_external_db）" +
			"调用前经人工确认；用户拒绝即止，且本轮此后所有敏感工具调用一律拒绝" +
			"（按风险类别锁，换等价工具不能绕过）。确认/拒绝落审计 security.agent_confirm_risky。" +
			"关闭后不确认直接执行（默认）。修改后对新对话轮立即生效。": "Risky operation confirmation. When enabled, sensitive write-domain tools require manual confirmation before execution. " +
			"A rejection locks all sensitive tools for the remainder of the turn. Changes take effect on new conversation turns.",
	})
}
