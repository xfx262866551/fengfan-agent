package i18n

// catalog_service_office2.go – i18n catalog for Batch E Part 2:
// my-todo / automation / alert / directives / WeKnoraCloud + fmt.Sprintf patterns.

func init() {
	RegisterExact(map[string]string{
		// ── my_todo_aggregator.go – default titles & assistant prompts ──
		"待审公文":               "Document pending review",
		"有一个工具调用等待我确认":       "A tool invocation is waiting for my confirmation",
		"有一个 MCP 授权等待我完成":    "An MCP authorization is waiting for me to complete",
		"助手有一个问题等待我回答":       "The assistant has a question waiting for my answer",
		"有一个助手操作等待我确认":       "An assistant operation is waiting for my confirmation",
		"有一个自动化运行等待我授权":      "An automation run is waiting for my authorization",
		"未读通知":               "Unread notification",
		"工作流人工审批待处理":         "Workflow manual approval pending",

		// ── my_todo_aggregator.go – assistant prompt prefixes ───────────
		"帮我看一下这条批示需要我做什么：":    "Help me check what I need to do with this directive: ",
		"帮我看一下这份待审公文： ":        "Help me review this document pending approval: ",
		"我有一个待确认的操作，帮我判断要不要继续": "I have a pending action; help me decide whether to proceed",
		"帮我看看这个自动化运行为什么需要我授权":  "Help me check why this automation run needs my authorization",
		"帮我看看这条通知需要我做什么":       "Help me check what I need to do about this notification",
		"帮我查看这条待审批的工作流运行状态":    "Help me check the status of this workflow run pending approval",

		// ── models/pool/alert.go ───────────────────────────────────────
		"该渠道已进入长冷却，自动切备会绕开它；请检查 API Key 或账户余额后手动解除冷却。": "This channel has entered a long cooldown and will be bypassed by automatic failover. Please check the API Key or account balance and manually lift the cooldown.",

		// ── automation_datasource.go – answer format labels ─────────────
		"行数": "row count",
		"满足": "met",
		"未满足": "not met",

		// ── external_query_executor.go – truncation ────────────────────
		"行数上限":  "row limit",
		"结果体积上限": "result size limit",

		// ── weknoracloud.go ────────────────────────────────────────────
		"WeKnoraCloud 凭证解密失败（服务重启后加密密钥已变更），请重新填写 APPID 和 APPSECRET": "WeKnoraCloud credential decryption failed (the encryption key changed after service restart); please re-enter APPID and APPSECRET",

		// ── im_approval_card_service.go – inline review reasons ─────────
		"IM 卡片审批": "IM card approval",

		// ── office_ai_seats.go – quick-create description suffix ────────
		"（部门共享 AI 数字员工）": " (department shared AI digital employee)",

		// ── automation_datasource.go – answer format inline ─────────────
		"（已截断）": "(truncated)",
	})

	// ── office_ai_seat_reader.go – fmt.Sprintf badges ──────────────
	RegisterPattern(`^已完成第 (\d+) 步推理执行$`, "Completed reasoning step $1")
	RegisterPattern(`^第 (\d+) 步：(.+)$`, "Step $1: $2")

	// ── directive_im_notifier.go – card summary ────────────────────
	RegisterPattern(`^上级(催办|交办|审批反馈|批示)：(.+)$`, "Supervisor $1: $2")

	// ── chat_pipeline/progress.go ──────────────────────────────────
	RegisterPattern(`^检索到 (\d+) 条相关内容$`, "Retrieved $1 relevant results")
	RegisterPattern(`^命中 (\d+) 条候选，相关性不足，未用于回答$`, "Found $1 candidates but relevance was insufficient; not used for the answer")

	// ── automation_push.go ─────────────────────────────────────────
	RegisterPattern(`^自动化失败：(.+)$`, "Automation failed: $1")
	RegisterPattern(`^原因：(.+)$`, "Reason: $1")
	RegisterPattern(`^自动化结果：(.+)$`, "Automation result: $1")

	// ── automation_datasource.go – answer format ───────────────────
	RegisterPattern(`^数据源：(.+)$`, "Data source: $1")
	RegisterPattern(`^表：(.+)$`, "Table: $1")
	RegisterPattern(`^命中 (\d+) 行`, "Matched $1 rows")
	RegisterPattern(`^阈值：(.+?) (.+?) (.+?)，实际 (.+?) → (.+?)$`, "Threshold: $1 $2 $3, actual $4 -> $5")

	// ── external_query_executor.go – truncation notice ─────────────
	RegisterPattern(
		`^\(结果因(.+?)被截断，仅显示前 (\d+) 行\)$`,
		"(Results truncated due to $1; showing only the first $2 rows)",
	)

	// ── models/pool/alert.go ───────────────────────────────────────
	RegisterPattern(`^模型渠道不可用：(.+)$`, "Model channel unavailable: $1")
	RegisterPattern(`^池：(.+?)（(.+?)）$`, "Pool: $1 ($2)")
	RegisterPattern(`^渠道：(.+?)（(.+?)）$`, "Channel: $1 ($2)")
	RegisterPattern(`^上游模型：(.+)$`, "Upstream model: $1")
	RegisterPattern(`^供应商：(.+)$`, "Provider: $1")
	RegisterPattern(`^列 (.+)$`, "Column $1")

	// ── my_todo_aggregator.go – workflow approval node ──────────────
	RegisterPattern(`^审批节点：(.+)$`, "Approval node: $1")
}
