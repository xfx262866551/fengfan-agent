package i18n

// catalog_service_office.go – i18n catalog for Batch E (office / directives /
// automation / integrations / types / utils). Part 1: exact entries.

func init() {
	RegisterExact(map[string]string{
		// ── office_ai_seats.go ─────────────────────────────────────────
		"AI 工位存储服务未配置":                    "AI seat storage service is not configured",
		"AI 工位实体 ID 不能为空":                 "AI seat entity ID must not be empty",
		"AI 工位实体 ID 不能重复":                 "AI seat entity ID must not be duplicated",
		"仅可管理本公司及下属部门的 AI 工位":             "You can only manage AI seats for your company and its departments",
		"仅可启用本部门非内置的共享智能体":                "Only non-built-in shared agents in your department can be enabled",
		"仅可启用本部门已启用的定时自动化":                "Only enabled scheduled automations in your department can be enabled",
		"公司管理员必须通过 dept_tenant_id 指定目标部门": "Company administrators must specify a target department via dept_tenant_id",
		"仅公司管理员或部门管理员可管理 AI 工位":           "Only company or department administrators can manage AI seats",

		// ── office_ai_seats.go – validation ────────────────────────────
		"共享智能体名称不能为空且不超过 64 个字符": "Shared agent name must not be empty and must be at most 64 characters",
		"单个部门最多启用 8 个 AI 工位":     "A single department can enable at most 8 AI seats",
		"目标部门已停用":                "Target department is disabled",

		// ── office_ai_activity.go ──────────────────────────────────────
		"AI 数字员工工位不可用": "AI digital employee seat is unavailable",
		"AI 数字员工工位不存在": "AI digital employee seat not found",

		// ── office_ai_seat_reader.go – badges & labels ─────────────────
		"AI 待命":            "AI standby",
		"部门共享智能体":          "Department shared agent",
		"AI 执行中":           "AI executing",
		"共享智能体正在推进任务":      "Shared agent is working on a task",
		"正在推进共享智能体任务":      "Working on shared agent task",
		"自动化待命":            "Automation standby",
		"部门定时自动化":          "Department scheduled automation",
		"自动化排队":            "Automation queued",
		"定时任务已排队等待执行":      "Scheduled task queued for execution",
		"定时任务已入队等待执行":      "Scheduled task has been enqueued for execution",
		"待审批":              "Pending approval",
		"定时任务等待人工确认":       "Scheduled task awaiting manual confirmation",
		"已生成阶段结果，等待人工审批确认": "Stage results generated; awaiting manual approval",
		"自动化执行中":           "Automation executing",
		"定时任务正在执行":         "Scheduled task is running",
		"正在执行部门定时自动化任务":    "Running department scheduled automation task",
		"自动化异常":            "Automation error",
		"最近一次执行失败":         "Last execution failed",
		"最近一次定时任务执行未成功":    "Last scheduled task execution was unsuccessful",
		"正在执行确认指令":         "Executing confirmed directive",
		"正在执行已确认的协作指令":     "Executing the confirmed collaboration directive",

		// ── office_ai_seat_reader.go – AI tool display names ───────────
		"已完成知识库检索":   "Knowledge base search completed",
		"已完成联网资料查证":  "Online reference verification completed",
		"已完成结构化数据分析": "Structured data analysis completed",
		"已完成文档段落核对":  "Document paragraph verification completed",
		"已完成知识门户查阅":  "Knowledge portal browsing completed",
		"已完成多步推理规划":  "Multi-step reasoning planning completed",
		"已完成工具协同步骤":  "Tool collaboration step completed",

		// ── office_collaboration.go – AI seat job title ─────────────────
		"AI 数字员工": "AI Digital Employee",

		// ── office_brand.go ────────────────────────────────────────────
		"没有需要更新的公司品牌字段":                              "No company brand fields to update",
		"公司显示名不能为空且最长 64 个字符":                        "Company display name must not be empty and must be at most 64 characters",
		"公司标语最长 48 个字符":                              "Company slogan must be at most 48 characters",
		"企业主色必须是 #RRGGBB 格式":                         "Accent color must be in #RRGGBB format",
		"主题预设不在白名单内":                                 "Theme preset is not in the allowed list",
		"Logo 存储服务未配置":                               "Logo storage service is not configured",
		"Logo 存储未返回受控资源句柄":                           "Logo storage did not return a controlled resource handle",
		"公司 Logo 不存在":                                "Company logo not found",
		"公司 Logo 不存在或已失效":                            "Company logo not found or has expired",
		"Logo 文件不能为空":                                "Logo file must not be empty",
		"Logo 仅允许真实 PNG/JPEG/WebP 位图，拒绝 SVG/HTML/脚本": "Logo must be a real PNG/JPEG/WebP bitmap; SVG/HTML/scripts are rejected",
		"Logo 图片内容无法解码":                              "Logo image content could not be decoded",
		"Logo 文件扩展名与真实图片类型不匹配":                       "Logo file extension does not match the actual image type",

		// ── office_weather_service.go – avatar ─────────────────────────
		"未登录用户无法修改 3D 形象":    "You must be logged in to change your 3D avatar",
		"所选 3D 形象不在平台内置白名单中": "The selected 3D avatar is not in the platform built-in list",
		"用户服务未就绪":            "User service is not ready",
		"未找到当前登录用户":          "Current logged-in user not found",
		"账号已停用":              "Account has been disabled",

		// ── office_weather_service.go – weather condition labels ────────
		"瑞雪": "Snow",
		"细雨": "Rain",
		"薄雾": "Mist",
		"微风": "Breeze",
		"多云": "Cloudy",
		"少云": "Partly cloudy",
		"晴朗": "Clear",

		// ── team_presence_aggregator.go – sanitized output ──────────────
		"涉密内容（已脱敏）": "Sensitive content (redacted)",
		"[已脱敏]":     "[REDACTED]",

		// ── directive_im_notifier.go – card text ───────────────────────
		"上级批示": "Supervisor directive",
		"催办":   "Reminder",
		"交办":   "Assignment",
		"审批反馈": "Approval feedback",
		"批示":   "Directive",

		// ── directive_ai_executor.go ───────────────────────────────────
		"AI 指令执行失败，请稍后重试。": "AI directive execution failed; please try again later.",

		// ── im_sso_service.go & dingtalk_sso.go ────────────────────────
		"登录成功": "Login successful",

		// ── external_datasource_service.go ─────────────────────────────
		"仅公司管理员可配置外部数据源": "Only company administrators can configure external data sources",

		// ── external_identity_service.go (sentinel errors) ─────────────
		"该外部账号已绑定其他平台账号，请先解绑后再试":                 "This external account is already bound to another platform account; please unbind first",
		"当前平台账号已绑定其他同渠道外部账号，请先解除原绑定":             "Your platform account is already bound to another external account on the same channel; please unbind first",
		"您当前尚未设置本地登录密码，无法解绑唯一的外部登录账号；请先设置密码后再解绑": "You have not set a local login password and cannot unbind your only external login account; please set a password first",
		"未找到对应的外部账号绑定记录":                         "No matching external account binding record found",

		// ── chat_pipeline/progress.go ──────────────────────────────────
		"已完成问题理解":  "Query understanding completed",
		"未检索到相关内容": "No relevant content retrieved",

		// ── utils/storage_error.go ─────────────────────────────────────
		"Endpoint 地址格式错误：请去除 http:// 或 https:// 前缀，只填写域名或 IP 地址和端口（例如：minio.example.com:9000）": "Endpoint address format error: please remove the http:// or https:// prefix and enter only the domain or IP address and port (e.g. minio.example.com:9000)",
		"DNS 解析失败，请检查地址是否正确":       "DNS resolution failed; please check the address",
		"连接被拒绝，请确认服务已启动且端口正确":      "Connection refused; please verify the service is running and the port is correct",
		"无法路由到目标地址，请检查网络配置":        "Unable to route to the target address; please check network configuration",
		"连接超时，请检查网络或服务状态":          "Connection timed out; please check the network or service status",
		"认证失败，请检查访问凭证是否正确":         "Authentication failed; please check the access credentials",
		"TLS/SSL 证书错误，请检查 SSL 配置":  "TLS/SSL certificate error; please check the SSL configuration",
		"Bucket 不存在，请检查名称和 Region": "Bucket does not exist; please check the name and Region",
		"连接失败，请检查配置参数是否正确":         "Connection failed; please check the configuration parameters",

		// ── team_presence_aggregator.go – focus mode badge ──────────────
		"专注勿扰": "Do Not Disturb",

		// ── tenant_skill_host.go ───────────────────────────────────────
		"本机": "Local",

		// ── tenant_skill_stop.go & tenant_skill_reaper.go ──────────────
		"安装已停止": "Installation stopped",
		"安装进程中断: the process died before the install finished": "Installation interrupted: the process died before the install finished",

		// ── types/office_collaboration.go – OfficeBadgeFor ─────────────
		"检索知识库": "Searching knowledge base",
		"起草公文中": "Drafting document",
		"问数分析中": "Querying data",
		"出图生成中": "Generating image",
		"待验收":   "Awaiting review",
		"遇到问题":  "Issue encountered",
		"空闲待命":  "Idle",

		// ── types/office_collaboration.go – TimelineLabelFor ───────────
		"起草文档": "Draft document",
		"问数分析": "Data query",
		"生成图片": "Generate image",
		"提交审批": "Submit for approval",
		"其他活动": "Other activity",

		// ── types/artifact_versions.go ──────────────────────────────────
		"正文引用的历史版本": "Referenced previous version",
		"本轮生成的文件":   "File generated this turn",

		// ── types/enterprise_kb.go ─────────────────────────────────────
		"临时会话文件": "Temporary session file",

		// ── types/faq.go ───────────────────────────────────────────────
		"未分类": "Uncategorized",

		// ── types/memory.go ────────────────────────────────────────────
		"【已隐藏】": "[HIDDEN]",

		// ── types/placeholder.go – labels ──────────────────────────────
		"用户问题":   "User question",
		"检索内容":   "Retrieved content",
		"当前时间":   "Current time",
		"当前星期":   "Current day of week",
		"历史对话":   "Conversation history",
		"昨天日期":   "Yesterday's date",
		"助手回答":   "Assistant answer",
		"知识库列表":  "Knowledge base list",
		"网络搜索状态": "Web search status",
		"用户语言":   "User language",

		// ── types/placeholder.go – descriptions ────────────────────────
		"用户当前的问题或查询内容":   "The user's current question or query",
		"从知识库检索到的相关内容列表": "List of relevant content retrieved from the knowledge base",
		"当前日期（ISO 格式：2006-01-02）。只用日期、不用时钟，避免秒级变化打断 provider 前缀缓存。": "Current date (ISO format: 2006-01-02). Date only, no clock, to avoid per-second changes breaking provider prefix caching.",
		"当前星期几（如：星期一、Monday）":                                             "Current day of the week (e.g. Monday)",
		"格式化的历史对话内容，用于多轮对话改写":                                             "Formatted conversation history for multi-turn dialogue rewriting",
		"昨天的日期（格式：2006-01-02）":                                            "Yesterday's date (format: 2006-01-02)",
		"助手的回答内容（用于对话历史格式化）":                                              "Assistant's answer content (for conversation history formatting)",
		"自动格式化的知识库列表，包含名称、描述、文档数量等信息":                                     "Auto-formatted list of knowledge bases, including name, description, document count, etc.",
		"网络搜索工具是否启用的状态（Enabled 或 Disabled）":                               "Whether the web search tool is enabled (Enabled or Disabled)",
		"用户界面的语言偏好，如 Chinese (Simplified)、English、Korean 等，用于控制 LLM 回答语言": "User interface language preference, e.g. Chinese (Simplified), English, Korean, etc., used to control LLM response language",
	})
}
