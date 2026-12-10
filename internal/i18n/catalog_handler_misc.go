package i18n

func init() {
	RegisterExact(map[string]string{
		// ── budget_quota_handler.go & prompt_template_handler.go ────────
		"服务内部错误":    "Internal service error",
		"缺少配额 ID":   "Quota ID is required",
		"缺少模板 ID":   "Template ID is required",
		"缺少卡片 ID":   "Card ID is required",
		"tenant_id 参数必须是正整数": "tenant_id parameter must be a positive integer",

		// ── external_datacenter.go ─────────────────────────────────────
		"no enabled datasource; 一键装载演练库后再试": "no enabled datasource; load the demo dataset first and retry",

		// ── faq.go ─────────────────────────────────────────────────────
		"entry_id 必须是整数": "entry_id must be an integer",

		// ── knowledge.go ───────────────────────────────────────────────
		"存储空间不足": "Insufficient storage space",

		// ── knowledge_download.go ──────────────────────────────────────
		"请选择 1～200 个文档进行批量下载":           "Please select 1 to 200 documents for batch download",
		"文档 ID 不能为空":                     "Document ID must not be empty",
		"无法获取待下载文档，请稍后重试":               "Failed to fetch documents for download; please try again later",
		"所选文档没有可下载的原始文件，请取消选择后重试":       "The selected documents have no downloadable source files; please deselect them and retry",
		"无法创建下载压缩包，请稍后重试":               "Failed to create download archive; please try again later",
		"无法读取下载压缩包，请稍后重试":               "Failed to read download archive; please try again later",
		"下载已取消":                          "Download cancelled",
		"部分文件无法读取，未生成压缩包，请检查文档后重试":     "Some files could not be read; archive was not created. Please check the documents and retry",
		"无法写入下载压缩包，请稍后重试":               "Failed to write to download archive; please try again later",
		"所选文件合计超过 512 MiB，请分批下载":        "Selected files total more than 512 MiB; please download in smaller batches",
		"部分文件读取失败，未生成压缩包，请稍后重试":        "Some files failed to read; archive was not created. Please try again later",
		"无法完成下载压缩包，请稍后重试":               "Failed to finalise download archive; please try again later",

		// ── model_pool.go ──────────────────────────────────────────────
		"同一 Embedding 池只能使用同一上游模型（向量空间必须一致）": "All members of an Embedding pool must use the same upstream model (vector space must be consistent)",
		"同一 Embedding 池的向量维度必须一致":             "All members of an Embedding pool must have the same vector dimensions",
		"成员模型类型与池类型不一致":                       "Member model type does not match the pool type",
		"成员模型不存在或不属于本公司":                      "Member model not found or does not belong to this company",
		"模型池参数不合法":                            "Invalid model pool parameters",

		// ── office_config.go ───────────────────────────────────────────
		"Logo 文件不能超过 2MiB": "Logo file must not exceed 2 MiB",

		// ── openai_compat.go (inline JSON doc fields) ──────────────────
		"Authorization: Bearer <tenant_api_key>（需具备 chat 能力或全权访问，且允许访问该智能体）": "Authorization: Bearer <tenant_api_key> (requires chat capability or full access, and permission to access this agent)",
		"按 API Key 滑动窗口限流（默认 60 次/分钟，超限返回 HTTP 429 与 Retry-After）":         "Sliding-window rate limit per API Key (default 60 req/min; excess returns HTTP 429 with Retry-After)",

		// ── security_watermark.go ──────────────────────────────────────
		"仅公司管理员可配置安全水印开关": "Only company administrators can configure the security watermark toggle",

		// ── kb_tier_admin.go ───────────────────────────────────────────
		"该审批接口已停用，请使用知识库借调功能": "This approval endpoint has been retired; please use the knowledge base borrow feature",

		// ── session/handler.go ─────────────────────────────────────────
		"会话标题包含无效编码或乱码字符，请使用 UTF-8 编码重试": "Session title contains invalid encoding or garbled characters; please retry with UTF-8 encoding",

		// ── session/qa.go (SSE tool output) ────────────────────────────
		"已分析图片内容": "Image content analysed",
		"已查看图片内容": "Image content viewed",

		// ── tag.go ─────────────────────────────────────────────────────
		"删除选项不合法":        "Invalid delete options",
		"排除条目 ID 必须为正整数": "Excluded entry IDs must be positive integers",
		"标签不存在":          "Tag not found",
		"排除条目不属于当前知识库":   "Excluded entries do not belong to the current knowledge base",
		"排除条目不存在":        "Excluded entries not found",

		// ── tenant.go ──────────────────────────────────────────────────
		"存储引擎配置仅公司管理员可修改": "Only company administrators can modify the storage engine configuration",
		"解析引擎配置已更新":      "Parsing engine configuration updated",
		"存储引擎配置已更新":      "Storage engine configuration updated",

		// ── weknoracloud.go ────────────────────────────────────────────
		"凭证保存成功": "Credentials saved successfully",

		// ── org_borrow.go ──────────────────────────────────────────────
		"申请 ID 不能为空": "Application ID must not be empty",
		"授权 ID 不能为空": "Grant ID must not be empty",

		// ── org_structure.go / org_structure_office.go ──────────────────
		"部门 ID 不能为空": "Department ID must not be empty",
		"部门 ID 不合法":  "Invalid department ID",

		// ── organization.go ────────────────────────────────────────────
		"当前成员数已超过新的上限，请先移除成员或设置更大的上限": "Current member count exceeds the new limit; please remove members or set a higher limit",
		"该空间成员已满，无法加入":                 "This workspace has reached its member limit and cannot accept new members",
		"该空间成员已满，无法提交加入申请":             "This workspace has reached its member limit; join requests cannot be submitted",
		"空间成员已满，无法通过该加入申请":             "Workspace has reached its member limit; this join request cannot be approved",
		"该空间成员已满，无法添加新成员":              "This workspace has reached its member limit; new members cannot be added",

		// ── session/artifact_download.go ────────────────────────────────
		"关联文档工作流不存在": "Associated document workflow not found",
	})

	// ── patterns (fmt.Sprintf with Chinese) ────────────────────────────

	// knowledge.go – personal storage quota exceeded
	RegisterPattern(
		`^个人存储空间不足：已用 (\d+) 字节，上限 (\d+) 字节$`,
		"Insufficient personal storage: $1 bytes used, $2 bytes limit",
	)

	// knowledge.go – file size limit
	RegisterPattern(
		`^文件大小不能超过(\d+)MB$`,
		"File size must not exceed ${1}MB",
	)

	// session/qa.go – input guardrail block
	RegisterPattern(
		`^输入被安全策略拦截（命中规则 (.+)）。正常提问请换一种说法；如有误判请联系管理员。$`,
		"Input blocked by security policy (matched rule $1). Please rephrase your question; if this is a false positive, contact your administrator.",
	)

	// session/qa.go – attachment parsing results
	RegisterPattern(
		`^已解析 (\d+) 个附件$`,
		"$1 attachment(s) parsed",
	)
	RegisterPattern(
		`^已解析 (\d+) 个附件，(\d+) 个未完成已跳过$`,
		"$1 attachment(s) parsed, $2 incomplete skipped",
	)
	RegisterPattern(
		`^附件解析失败: (.+)$`,
		"Attachment parsing failed: $1",
	)
}
