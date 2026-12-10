package i18n

// catalog_service_org3.go – i18n catalog for system_setting.go registry
// Description fields (shown in the management settings UI).

func init() {
	RegisterExact(map[string]string{
		// ── ssrf.whitelist ─────────────────────────────────────────────
		"SSRF 防护白名单。可填入 example.com / *.foo.com / 10.0.0.0/8 / 2001:db8::1。" +
			"修改后立即生效。SSRF_WHITELIST_EXTRA 环境变量仍由部署方维护，不在此处覆盖。": "SSRF protection allowlist. You may enter example.com / *.foo.com / 10.0.0.0/8 / 2001:db8::1. " +
			"Changes take effect immediately. The SSRF_WHITELIST_EXTRA env var is still maintained by the deployer and is not overridden here.",

		// ── enterprise.agent_scope_by_permission ───────────────────────
		"agent 可检索知识库范围是否由权限计算（A35 / PRD 7.2-35）。开启后：可检索清单 = " +
			"调用者在该空间可读的库集合与 agent 配置范围的交集；请求里的越权库编号被静默丢弃，" +
			"不回显、不报错。关闭后回到旧的\u201c沿用请求参数 + 单库权限校验\u201d行为。修改后下一轮对话生效。": "Whether the agent's searchable KB scope is computed by permissions (A35 / PRD 7.2-35). " +
			"When enabled: searchable list = intersection of the caller's readable KBs and the agent config scope; " +
			"unauthorized KB IDs in the request are silently dropped. When disabled, the legacy behavior is used. Changes take effect on the next conversation turn.",

		// ── enterprise.tier_write_gate ─────────────────────────────────
		"知识库写权限是否按层级锁定（A32 / PRD 7.2-32）。开启后：个人库仅创建者可写、" +
			"部门库仅部门管理者可写、企业库仅主租户管理者可写；写操作先过读门（写 ⊆ 读）。" +
			"关闭后回到旧的\u201c创建人 OR Admin+\u201d行为。修改后下一次写请求生效。": "Whether KB write permissions are locked by hierarchy (A32 / PRD 7.2-32). " +
			"When enabled: personal KBs are writable only by the creator, department KBs only by the department manager, " +
			"enterprise KBs only by the root tenant manager; write ops must pass the read gate first. Changes take effect on the next write request.",

		// ── enterprise.graph_hybrid_retrieval ──────────────────────────
		"企业实体别名归一 + 图谱混合检索（任务176/A87、PRD 7.2-64、design D1）。开启后：" +
			"混合检索会按当前用户 SearchTargets 交集加载生效别名词表，对命中别名的查询补充一次" +
			"标准名召回并按 0.85 权重并入融合结果；补充召回的分块还要过 " +
			"(tenant_id, kb_id, knowledge_id) 三连校验。默认开启；显式配置 false/0 时关闭。" +
			"修改后下一次检索生效。": "Enterprise entity alias normalization + graph hybrid retrieval. " +
			"When enabled, hybrid retrieval loads the active alias vocabulary scoped to the user's SearchTargets, " +
			"supplements matched alias queries with a canonical name recall at 0.85 weight, " +
			"and validates supplementary chunks against (tenant_id, kb_id, knowledge_id). Enabled by default. Changes take effect on the next retrieval.",

		// ── enterprise.org_structure ───────────────────────────────────
		"组织架构（公司-部门两级租户，A49\u2013A60 / PRD 7.2-48~51）。开启后：注册不再自动建" +
			"独立租户与个人库（新用户为无部门状态，须申请加入部门）、部门管理页可用、" +
			"建库层级按身份校验（公司管理者=企业库/个人库，部门管理者=部门库/个人库，员工=个人库）。" +
			"关闭后回到旧流程：注册即建租户+自动个人库、部门管理页隐藏、建库层级固定 personal。" +
			"修改后对新请求立即生效。": "Organization structure (company-department two-level tenants). " +
			"When enabled, registration no longer auto-creates a standalone tenant or personal KB; new users must apply to join a department. " +
			"When disabled, the legacy flow is used. Changes take effect immediately for new requests.",
	})
}
