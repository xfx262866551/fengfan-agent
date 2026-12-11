package i18n

// catalog_r4.go – i18n catalog for Round 2 / R4 (knowledge, knowledge_create,
// knowledge_expiry_runner, knowledge_faq, knowledge_faq_import overlay).

func init() {
	RegisterExact(map[string]string{
		// ── knowledge.go ──────────────────────────────────────────────
		"请先为知识库选择存储引擎，再上传内容。请前往知识库设置页面进行配置。": "Please select a storage engine for the knowledge base before uploading content. Go to knowledge base settings to configure.",
		"源文件夹路径不能为空":        "Source folder path cannot be empty",
		"目标文件夹路径不能为空":       "Destination folder path cannot be empty",
		"不能将文件夹移动到它自己的子目录下": "Cannot move a folder into its own subdirectory",

		// ── knowledge_create.go ───────────────────────────────────────
		"请求内容不能为空":              "Request content cannot be empty",
		"内容不能为空":                "Content cannot be empty",
		"标题包含非法字符或超出长度限制":       "Title contains invalid characters or exceeds the length limit",
		"状态仅支持 draft 或 publish": "Status must be draft or publish",
		"仅支持手工知识的在线编辑":          "Only manual knowledge supports online editing",

		// ── knowledge_expiry_runner.go – notification body ────────────
		"以下知识文档已超过有效期：":      "The following knowledge documents have expired: ",
		"以下知识文档将在 7 天内到期：":   "The following knowledge documents will expire within 7 days: ",
		"仅作到期提醒，系统不会自动删除原文。": "This is an expiry reminder only; the system will not automatically delete the originals.",

		// ── knowledge_faq.go – request / entry validation ─────────────
		"请求体不能为空":                              "Request body cannot be empty",
		"条目ID不能为空":                             "Entry ID cannot be empty",
		"FAQ条目不存在":                             "FAQ entry not found",
		"仅支持更新 FAQ 条目":                         "Only FAQ entries can be updated",
		"相似问列表不能为空":                            "Similar question list cannot be empty",
		"获取 FAQ 元数据失败":                         "Failed to retrieve FAQ metadata",
		"仅支持更新 FAQ 条目标签":                       "Only FAQ entry tags can be updated",
		"请选择需要删除的 FAQ 条目":                      "Please select FAQ entries to delete",
		"FAQ 文档不属于当前知识库":                       "FAQ document does not belong to the current knowledge base",
		"知识库 ID 不能为空":                          "Knowledge base ID cannot be empty",
		"仅 FAQ 知识库支持该操作":                       "Only FAQ knowledge bases support this operation",
		"FAQ 条目容器":                             "FAQ entry container",
		"标准问或相似问与已有条目重复":                       "Standard or similar question duplicates an existing entry",
		"至少提供一个答案":                             "At least one answer is required",
		"answer_strategy 必须是 'all' 或 'random'": "answer_strategy must be 'all' or 'random'",
	})

	// ── Pattern entries ──────────────────────────────────────────────

	// knowledge.go – tag validation (string IDs, distinct from \d+ pattern)
	RegisterPattern(
		`^标签 ([^\s]+) 不存在$`,
		"Tag $1 not found")
	RegisterPattern(
		`^标签 ([^\s]+) 不属于知识库 ([^\s]+)$`,
		"Tag $1 does not belong to knowledge base $2")

	// knowledge_create.go – content validation
	RegisterPattern(
		`^内容长度超出限制（最多(\d+)个字符）$`,
		"Content length exceeds the limit (max $1 characters)")
	RegisterPattern(
		`^段落 (\d+) 包含非法内容$`,
		"Paragraph $1 contains invalid content")

	// knowledge_create.go – default manual title
	RegisterPattern(
		`^手工知识-(.+)$`,
		"Manual Knowledge-$1")

	// knowledge_expiry_runner.go – notification title
	RegisterPattern(
		`^文档已过期提醒（(\d+) 篇文档）$`,
		"Document expiry reminder ($1 documents)")
	RegisterPattern(
		`^文档即将到期提醒（(\d+) 篇文档）$`,
		"Upcoming document expiry reminder ($1 documents)")

	// knowledge_expiry_runner.go – notification body items
	RegisterPattern(
		`^《(.+)》（到期：(.+)）$`,
		`"$1" (expires: $2)`)
	RegisterPattern(
		`^ 等共 (\d+) 篇。$`,
		" and $1 more.")

	// knowledge_faq.go – duplicate / conflict validation
	RegisterPattern(
		`^相似问「(.+)」不能与标准问相同$`,
		`Similar question "$1" must not be the same as the standard question`)
	RegisterPattern(
		`^相似问「(.+)」重复$`,
		`Similar question "$1" is duplicated`)
	RegisterPattern(
		`^反例问题「(.+)」不能与标准问相同$`,
		`Negative question "$1" must not be the same as the standard question`)
	RegisterPattern(
		`^反例问题「(.+)」不能与相似问相同$`,
		`Negative question "$1" must not be the same as a similar question`)
	RegisterPattern(
		`^反例问题「(.+)」重复$`,
		`Negative question "$1" is duplicated`)
	RegisterPattern(
		`^标准问「(.+)」已存在$`,
		`Standard question "$1" already exists`)
	RegisterPattern(
		`^相似问「(.+)」已存在$`,
		`Similar question "$1" already exists`)
}
