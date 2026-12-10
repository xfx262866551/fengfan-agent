package i18n

func init() {
	RegisterExact(map[string]string{
		// ── agent_workflow.go – tool result summaries ──────────────────
		"当前工作区暂无已发布的可视化工作流。":                "No published visual workflows in this workspace.",
		"。流程已暂停在人工审批节点，请审批人前往工作流编排器完成审批后续跑。": "The workflow paused at a human approval node; ask the approver to complete it in the workflow console.",
		"。错误：":  ". Error: ",
		"\n输出：":  "\nOutput: ",

		// ── external_db.go – formatExternalDBResult ───────────────────
		"（查询未返回结果）":          "(No results returned)",
		"查询成功，但没有符合条件的记录。\n": "Query succeeded but found no matching records.\n",
		"\n[数据来源] ":            "\n[Data source] ",
		"外部数据源":               "External data source",
		"；表: ":                 "; Tables: ",
		"；SQL摘要: ":             "; SQL digest: ",
		"行数上限":                 "row limit",
		"结果体积上限":               "result size limit",
	})

	// ── agent_workflow.go – parameterised summaries ───────────────
	RegisterPattern(
		`^当前工作区共有 (\d+) 条已发布工作流：$`,
		"This workspace has $1 published workflow(s):",
	)
	RegisterPattern(
		`^工作流「(.+?)」运行状态：(.+?)（run_id: (.+?)）$`,
		`Workflow "$1" status: $2 (run_id: $3)`,
	)

	// ── external_db.go – truncation notice ────────────────────────
	RegisterPattern(
		`^\[注意\] 结果因(.+?)被截断，只看到前 (\d+) 行；回答时须说明这一点。$`,
		"[Note] Results truncated due to $1; only the first $2 rows are shown. Mention this in your answer.",
	)
}
