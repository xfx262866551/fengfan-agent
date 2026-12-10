package i18n

// catalog_service_kb3.go – i18n catalog for Batch D2 (knowledge FAQ, knowledge
// processing, knowledge quality, knowledge replace/util, knowledgebase access,
// model, session agent/knowledge QA, session fork/history).

func init() {
	RegisterExact(map[string]string{
		// ── knowledge_faq_batch.go ─────────────────────────────────────
		"FAQ 条目 ID 必须为正整数":   "FAQ entry ID must be a positive integer",
		"FAQ 条目不属于当前知识库":     "FAQ entry does not belong to the current knowledge base",
		"FAQ 条目不存在":          "FAQ entry not found",
		"标签 ID 必须为正整数":      "Tag ID must be a positive integer",

		// ── knowledge_faq_create_guard.go ──────────────────────────────
		"相同标准问的 FAQ 条目正在创建中，请勿重复提交": "An FAQ entry with the same standard question is being created; please do not submit again",

		// ── knowledge_faq_import.go – request validation ───────────────
		"FAQ 条目不能为空":          "FAQ entries cannot be empty",
		"模式仅支持 append 或 replace": "Mode must be append or replace",
		"task_id 格式不合法":       "Invalid task_id format",

		// ── knowledge_faq_import.go – progress / status ────────────────
		"任务已创建，等待处理":    "Task created, awaiting processing",
		"正在验证条目...":     "Validating entries...",
		"读取导入数据失败":      "Failed to read import data",
		"清理未索引数据失败":     "Failed to clean up unindexed data",
		"导入失败":          "Import failed",
		" (失败记录已导出为CSV)": " (failed records exported as CSV)",
		"验证完成":          "Validation complete",
		"导入完成":          "Import complete",

		// ── knowledge_faq_import.go – entry validation ─────────────────
		"条目不能为空":  "Entry cannot be empty",
		"标准问不能为空": "Standard question cannot be empty",
		"答案不能为空":  "Answer cannot be empty",
		"答案不能全为空": "Answers cannot all be empty",

		// ── knowledge_faq_import.go – CSV header ───────────────────────
		"错误原因,分类(必填),问题(必填),相似问题(选填-多个用##分隔),反例问题(选填-多个用##分隔),机器人回答(必填-多个用##分隔),是否全部回复(选填-默认FALSE),是否停用(选填-默认FALSE)\n": "Error Reason,Category (required),Question (required),Similar Questions (optional - separate with ##),Negative Questions (optional - separate with ##),Bot Answer (required - separate with ##),Reply All (optional - default FALSE),Disabled (optional - default FALSE)\n",

		// ── knowledge_process.go ───────────────────────────────────────
		"存储空间不足":               "Insufficient storage space",
		"无法获取手工知识内容":           "Unable to retrieve manual knowledge content",
		"解析已结束，无法取消":           "Parsing has finished and cannot be cancelled",
		"知识正在删除中，无法取消解析":       "Knowledge is being deleted; cannot cancel parsing",
		"用户已取消解析":              "User cancelled parsing",
		"上传音频文件需要设置ASR语音识别模型":  "Uploading audio files requires an ASR speech recognition model to be configured",
		"暂不支持视频文件":             "Video files are not currently supported",

		// ── knowledge_process_config.go ────────────────────────────────
		"上传图片文件需要设置VLM模型": "Uploading image files requires a VLM model to be configured",

		// ── knowledge_quality_service.go ───────────────────────────────
		"无法解析工作空间层级":       "Unable to resolve workspace hierarchy",
		"工作空间不存在":          "Workspace not found",
		"知识质量治理仅对公司管理员开放": "Knowledge quality management is only available to company administrators",

		// ── knowledge_replace.go ───────────────────────────────────────
		"FAQ 知识库不支持文件上传，请使用 FAQ 导入功能": "FAQ knowledge bases do not support file uploads; please use the FAQ import function",
		"文件名包含非法字符":                     "File name contains invalid characters",
		"文件夹路径包含非法字符":                   "Folder path contains invalid characters",

		// ── knowledge_util.go ──────────────────────────────────────────
		"无法确定文件类型":          "Unable to determine file type",
		"暂不支持上传视频文件":        "Video file uploads are not supported",
		"JSON 文件内容为空":       "JSON file content is empty",
		"JSON 文件内容无效，请检查格式": "Invalid JSON file content; please check the format",

		// ── knowledgebase_access.go ────────────────────────────────────
		"无法获取知识库所属空间": "Unable to retrieve the workspace that owns the knowledge base",
		"知识库所属空间不存在":  "The workspace that owns the knowledge base does not exist",

		// ── model.go ──────────────────────────────────────────────────
		"请指定新模型名":          "Please specify a new model name",
		"只有可用状态的模型可以设为默认": "Only models in available status can be set as default",
		"默认出图模型池":          "Default image generation model pool",

		// ── session_agent_qa.go / session_knowledge_qa.go ─────────────
		"no chat model is available for the agent: 尚未配置可用的对话模型，请联系管理员配置模型": "no chat model is available for the agent: no chat model is configured; please ask an administrator to set one up",
		"no chat model ID available: 尚未配置可用的对话模型，请联系管理员配置模型":              "no chat model ID available: no chat model is configured; please ask an administrator to set one up",

		// ── session_fork.go ───────────────────────────────────────────
		"（分支）": " (fork)",

		// ── session_history.go ────────────────────────────────────────
		"会话 ": "Session ",
	})

	// ── Pattern entries ──────────────────────────────────────────────

	// knowledge_faq_batch.go
	RegisterPattern(`^标签 (\d+) 不存在$`, "Tag $1 not found")

	// knowledge_faq_import.go – request validation
	RegisterPattern(
		`^该知识库已有导入任务正在进行中（任务ID: (.+)），请等待完成后再试$`,
		"An import task is already in progress for this knowledge base (Task ID: $1); please wait for it to finish")

	// knowledge_faq_import.go – conflict / progress messages
	RegisterPattern(`^(\d+)条相似问被移除$`, "$1 similar question(s) removed")
	RegisterPattern(`^(\d+)条反例被移除$`, "$1 negative example(s) removed")
	RegisterPattern(
		`^标准问冲突：与批次内第 (\d+) 条标准问重复$`,
		"Standard question conflict: duplicate of batch entry $1")
	RegisterPattern(
		`^标准问冲突：与知识库中标准问"(.+)"的相似问"(.+)"重复$`,
		`Standard question conflict: duplicate of similar question "$2" under standard question "$1"`)
	RegisterPattern(
		`^正在验证标准问 (\d+)/(\d+)\.\.\.$`,
		"Validating standard questions $1/$2...")
	RegisterPattern(
		`^「相似问冲突」："(.+)"与本条"标准问"冲突$`,
		`Similar question conflict: "$1" conflicts with this entry's standard question`)
	RegisterPattern(
		`^「相似问冲突」："(.+)"与知识库已有"标准问/相似问"冲突$`,
		`Similar question conflict: "$1" conflicts with an existing standard/similar question in knowledge base`)
	RegisterPattern(
		`^「相似问冲突」："(.+)"与第 (\d+) 行"标准问/相似问"冲突$`,
		`Similar question conflict: "$1" conflicts with standard/similar question in row $2`)
	RegisterPattern(
		`^正在验证相似问 (\d+)/(\d+)\.\.\.$`,
		"Validating similar questions $1/$2...")
	RegisterPattern(
		`^「反例冲突」："(.+)"与本条"标准问/相似问"冲突$`,
		`Negative example conflict: "$1" conflicts with this entry's standard/similar question`)
	RegisterPattern(
		`^正在验证反例 (\d+)/(\d+)\.\.\.$`,
		"Validating negative examples $1/$2...")
	RegisterPattern(
		`^后校验失败：合并后反例「(.+)」与相似问冲突$`,
		`Post-validation failed: merged negative example "$1" conflicts with similar question`)
	RegisterPattern(
		`^正在处理第 (\d+)/(\d+) 条$`,
		"Processing entry $1/$2")
	RegisterPattern(
		`^验证完成，开始导入 (\d+) 条有效数据\.\.\.$`,
		"Validation complete, importing $1 valid entries...")

	// knowledge_faq_import.go – result summary parts
	RegisterPattern(`^部分成功：(.+)$`, "Partial success: $1")
	RegisterPattern(`^上传 (\d+) 条$`, "Uploaded $1 entries")
	RegisterPattern(`^新增 (\d+) 条$`, "Added $1 entries")
	RegisterPattern(`^合并更新 (\d+) 条$`, "Merged $1 entries")
	RegisterPattern(`^成功 (\d+) 条$`, "Succeeded $1 entries")
	RegisterPattern(`^失败 (\d+) 条$`, "Failed $1 entries")
	RegisterPattern(`^部分失败 (\d+) 条$`, "Partially failed $1 entries")

	// knowledge_util.go
	RegisterPattern(`^不支持的文件类型: (.+)$`, "Unsupported file type: $1")

	// model.go
	RegisterPattern(
		`^同类型下已存在名为「(.+)」的模型，请直接编辑已有模型或改名后再创建$`,
		`A model named "$1" already exists in the same type; please edit the existing model or rename before creating`)

	// session_history.go – markdown export labels
	RegisterPattern(
		`^- 会话 ID：` + "`" + `(.+)` + "`" + `\n- 创建时间：(.+)\n- 消息数：(\d+)\n$`,
		"- Session ID: `$1`\n- Created: $2\n- Messages: $3\n")
}
