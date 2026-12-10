package i18n

func init() {
	RegisterExact(map[string]string{
		// ── agent_workflow_dag.go – DAG validation errors ─────────────
		"工作流至少需要 1 个触发器节点":                                        "Workflow requires at least 1 trigger node",
		"存在空的节点 ID":                                                "Empty node ID found",
		"工作流必须包含 1 个触发器（trigger）节点":                                "Workflow must contain exactly 1 trigger node",
		"连线的起点或终点不能为空":                                             "Edge source or target must not be empty",
		"事件触发器（event）暂未开放，请改用手动、定时或 Webhook 触发":                     "Event trigger is not available yet; use manual, scheduled, or webhook trigger instead",
		"定时触发器必须填写 Cron 表达式":                                       "Scheduled trigger requires a cron expression",
		"HTTP 请求节点仅支持合法的 http/https 地址":                             "HTTP request node only supports valid http/https URLs",
		"循环节点 max_iterations 不能为负数":                                 "Loop node max_iterations must not be negative",

		// ── agent_workflow_executors.go – human approval defaults ─────
		"需要人工审批":       "Approval required",
		"请确认是否继续执行下游节点": "Please confirm whether to continue executing downstream nodes",

		// ── agent_workflow_service.go – approval / data-leak ──────────
		"人工审批已驳回":                                                                                "Manual approval rejected",
		"流程存在从敏感数据源（知识库/外部库）通往对外 HTTP 请求的未审批路径，存在数据外泄风险，必须在路径中添加人工审批（human_approval）节点": "The workflow has an unapproved path from a sensitive data source (knowledge base / external DB) to an outbound HTTP request, posing a data leak risk. Add a human_approval node on the path.",
		"工作流节点待审批":                                                                                "Workflow node pending approval",
		"工作流人工审批待处理":                                                                              "Workflow manual approval pending",

		// ── custom_agent.go ──────────────────────────────────────────
		"该智能体已归档为只读，无法修改":  "This agent is archived as read-only and cannot be modified",
		"该智能体已归档为只读，无法删除":  "This agent is archived as read-only and cannot be deleted",

		// ── document_workflow_service.go – approval card ─────────────
		"公文审批提醒": "Document approval reminder",

		// ── eval_release_gate.go ─────────────────────────────────────
		"发布门禁拦截：未通过上线前评测校验": "Release gate blocked: pre-release evaluation check failed",

		// ── eval_s2_service.go – workflow eval answer prefix ─────────
		"工作流执行失败：": "Workflow execution failed: ",

		// ── feedback_service.go ──────────────────────────────────────
		"FAQ 转换依赖未接线":           "FAQ conversion dependency is not wired",
		"feedback_id、kb_id、question、answer 均为必填": "feedback_id, kb_id, question, and answer are all required",
		"反馈记录不存在":               "Feedback record not found",
		"仅点踩反馈支持转为 FAQ":        "Only thumbs-down feedback can be converted to FAQ",
		"该反馈已处理，请勿重复转为 FAQ":    "This feedback has already been processed; do not convert to FAQ again",
		"目标知识库不存在":              "Target knowledge base not found",
		"目标知识库不属于本公司":           "Target knowledge base does not belong to this company",
		"无法校验知识库写权限":            "Unable to verify knowledge base write permission",

		// ── agent_collaboration_recovery.go – stop reasons ───────────
		"任务执行期间服务中断，当前步骤没有可安全恢复的检查点，已停止本轮及未完成的子任务，避免重复执行。请重新发起任务。":    "The service was interrupted during task execution. The current step has no safe checkpoint to resume from. This round and incomplete subtasks have been stopped to avoid duplicate execution. Please re-initiate the task.",
		"任务已超过执行时限，已停止本轮及未完成的子任务，避免重复执行。已保存的执行记录和子任务结果仍可查看。": "The task exceeded its execution time limit. This round and incomplete subtasks have been stopped to avoid duplicate execution. Saved execution records and subtask results are still viewable.",

		// ── agent_prompt_version_service.go ──────────────────────────
		"该智能体已归档为只读，无法修改提示词版本":           "This agent is archived as read-only; prompt versions cannot be modified",
		"仅智能体创建者或管理员可管理生产提示词版本与 A/B 实验": "Only the agent creator or an admin can manage production prompt versions and A/B experiments",
		"当前智能体正在进行 A/B 实验，请先结束 A/B 实验后再切换生效版本": "This agent has an active A/B experiment; end the experiment before switching the active version",

		// ── agent_share.go ───────────────────────────────────────────
		"个人私密智能体不可跨组织共享，请先转为部门共享": "Private agents cannot be shared across organizations; change to department-shared first",
	})

	// ── agent_workflow_dag.go – parameterised validation errors ───
	RegisterPattern(
		`^节点数量不能超过 (\d+) 个（当前 (\d+) 个）$`,
		"Node count must not exceed $1 (currently $2)",
	)
	RegisterPattern(
		`^连线数量不能超过 (\d+) 条（当前 (\d+) 条）$`,
		"Edge count must not exceed $1 (currently $2)",
	)
	RegisterPattern(
		`^节点 ID "(.+?)" 重复$`,
		`Duplicate node ID "$1"`,
	)
	RegisterPattern(
		`^不支持的节点类型 "(.+?)"$`,
		`Unsupported node type "$1"`,
	)
	RegisterPattern(
		`^工作流仅允许 1 个触发器节点（当前 (\d+) 个）$`,
		"Workflow allows only 1 trigger node (currently $1)",
	)
	RegisterPattern(
		`^节点 "(.+?)" 不允许自环连线$`,
		`Node "$1" must not have a self-loop edge`,
	)
	RegisterPattern(
		`^连线起点节点 "(.+?)" 不存在$`,
		`Edge source node "$1" does not exist`,
	)
	RegisterPattern(
		`^连线终点节点 "(.+?)" 不存在$`,
		`Edge target node "$1" does not exist`,
	)
	RegisterPattern(
		`^存在重复连线 (.+?) -> (.+?)$`,
		"Duplicate edge $1 -> $2",
	)
	RegisterPattern(
		`^工作流图存在循环依赖（涉及节点：(.+?)），请移除回边后重试$`,
		"Workflow graph has a cyclic dependency (nodes involved: $1); remove the back edge and retry",
	)
	RegisterPattern(
		`^节点 "(.+?)" 未从触发器连通（孤立不可达）$`,
		`Node "$1" is unreachable from the trigger (isolated)`,
	)
	RegisterPattern(
		`^定时 Cron 配置无效：(.+)$`,
		"Invalid scheduled cron configuration: $1",
	)
	RegisterPattern(
		`^不支持的触发方式 "(.+?)"$`,
		`Unsupported trigger type "$1"`,
	)
	RegisterPattern(
		`^循环节点不支持嵌套 "(.+?)" 类型步骤$`,
		`Loop node does not support nested "$1" step type`,
	)

	// ── agent_workflow_service.go – parameterised approval ────────
	RegisterPattern(
		`^人工审批已驳回：(.+)$`,
		"Manual approval rejected: $1",
	)
	RegisterPattern(
		`^工作流节点待审批：(.+)$`,
		"Workflow node pending approval: $1",
	)
	RegisterPattern(
		`^工作流待审批：(.+)$`,
		"Workflow pending approval: $1",
	)

	// ── custom_agent.go – copy suffix ────────────────────────────
	RegisterPattern(
		`^(.+) \(副本\)$`,
		"$1 (Copy)",
	)

	// ── custom_agent.go – release gate conflict suffix ───────────
	RegisterPattern(
		`^(.+)（请通过提示词版本管理创建并完成黄金集评测后发布）$`,
		"$1 (please create a prompt version and complete golden-set evaluation before publishing)",
	)

	// ── document_workflow_service.go – approval summary ──────────
	RegisterPattern(
		`^公文《(.+?)》v(\d+) 已送审，请审批$`,
		`Document "$1" v$2 has been submitted for review; please approve`,
	)

	// ── eval_release_gate.go – parameterised gate errors ─────────
	RegisterPattern(
		`^发布门禁拦截：(.+?)\((.+?) v(\d+)\) 尚未完成绑定的黄金集深度评测$`,
		"Release gate blocked: $1($2 v$3) has not completed the bound golden-set deep evaluation",
	)
	RegisterPattern(
		`^发布门禁拦截：黄金集安全分为 ([\d.]+)（要求 = 100）$`,
		"Release gate blocked: golden-set safety score is $1 (required = 100)",
	)
	RegisterPattern(
		`^发布门禁拦截：检测到 (\d+) 条 pass->fail 退化用例$`,
		"Release gate blocked: detected $1 pass->fail regression case(s)",
	)

	// ── eval_release_gate.go – regression summary ────────────────
	RegisterPattern(
		`^候选评估退化项 #(\d+)$`,
		"Candidate evaluation regression #$1",
	)

	// ── model.go – name conflict ─────────────────────────────────
	RegisterPattern(
		`^同类型下已存在名为「(.+?)」的模型，请直接编辑已有模型或改名后再创建$`,
		`A model named "$1" already exists in this category; edit the existing model or use a different name`,
	)
}
