package i18n

func init() {
	RegisterExact(map[string]string{
		// ── service.go – fallback replies ──────────────────────────────
		"抱歉，我暂时无法回答这个问题。":       "Sorry, I am unable to answer this question at the moment.",
		"抱歉，处理您的问题时出现了异常，请稍后再试。": "Sorry, an error occurred while processing your question. Please try again later.",
		"抱歉，回答已被取消。":             "Sorry, the answer has been cancelled.",

		// ── service.go – rate limit / queue / error replies ────────────
		"您的消息发送过于频繁，请稍后再试。":      "You are sending messages too frequently. Please try again later.",
		"当前排队人数较多，请稍后再试。":        "The queue is currently full. Please try again later.",
		"收到，当前排队中，请稍候 ⏳":        "Got it, your message is queued. Please wait ⏳",
		"抱歉，执行指令时出现了异常，请稍后再试。":   "Sorry, an error occurred while executing the command. Please try again later.",
		"未知指令，发送 `/help` 查看所有可用指令。": "Unknown command. Send `/help` to see all available commands.",
		"❌ 无法读取此附件，请重试或改用文字描述。":  "❌ Unable to read this attachment. Please retry or describe it in text.",
		"⚠️ 您的账号暂无权限使用该 IM 机器人。":  "⚠️ Your account does not have permission to use this IM bot.",
		"您的消息等待超时，请重新发送。":        "Your message timed out in the queue. Please resend.",

		// ── service.go – empty message replies ────────────────────────
		"未能识别这条语音中的文字内容。请改用纯文本发送，或再说一遍。":          "Could not recognize text from this voice message. Please send as plain text or try again.",
		"暂不支持视频消息。请改用纯文本发送；图片或文件请单独发送。":           "Video messages are not supported. Please send as plain text; send images or files separately.",
		"未能识别这条消息中的文字内容。请改用纯文本发送；图片或文件请单独发送。":      "Could not recognize text from this message. Please send as plain text; send images or files separately.",
		"未命名文件":                                        "Unnamed file",
		"我上传了文件「%s」。请确认已收到，并告知我接下来可以如何协助。":         "I uploaded the file \"%s\". Please confirm you received it and let me know how I can help.",
		"收到，前面还有 %d 条消息在处理，请稍候 ⏳":                    "Got it, %d messages are ahead of yours. Please wait ⏳",

		// ── service.go – MCP OAuth notice ─────────────────────────────
		"⚠️ 以下 MCP 服务需要授权后才能使用，请点击链接完成授权，然后重新发送你的消息：\n": "⚠️ The following MCP services require authorization. Please click the link to authorize, then resend your message:\n",
		"• %s：%s":                     "• %s: %s",
		"• %s（请在 WeKnora 管理后台完成 OAuth 授权）": "• %s (please complete OAuth authorization in the WeKnora admin console)",

		// ── cmd_clear.go ──────────────────────────────────────────────
		"✅ 对话已清空，下次消息将开始全新会话。":    "✅ Conversation cleared. Your next message will start a new session.",
		"清空对话记忆，下次消息将开始全新会话":      "Clear conversation memory; the next message starts a fresh session",

		// ── cmd_stop.go ───────────────────────────────────────────────
		"✅ 已请求中止当前回答。":        "✅ Request to stop the current answer has been sent.",
		"中止当前正在进行的回答":         "Stop the answer currently in progress",

		// ── cmd_help.go ───────────────────────────────────────────────
		"显示可用指令列表，或查看某个指令的详细用法":          "Show available commands, or view detailed usage of a specific command",
		"**可用指令**\n\n":                      "**Available Commands**\n\n",
		"未知指令 `%s`，发送 `/help` 查看所有可用指令。":  "Unknown command `%s`. Send `/help` to see all available commands.",
		"\n发送 `/help <指令名>` 查看详细用法":         "\nSend `/help <command>` to view detailed usage",

		// ── cmd_search.go ─────────────────────────────────────────────
		"直接检索知识库原文（不经 AI 总结），例如：/search 退款政策":   "Search knowledge base text directly (without AI summary), e.g. /search refund policy",
		"请输入搜索内容，例如：`/search 退款政策`":               "Please enter a search query, e.g. `/search refund policy`",
		"未在知识库中找到与「%s」相关的内容。":                     "No results found in the knowledge base for \"%s\".",
		"🔍 **搜索「%s」** — 找到 %d 条结果\n\n":           "🔍 **Search \"%s\"** — %d results found\n\n",
		"匹配度：%.0f%%\n":                              "Relevance: %.0f%%\n",
		"_（仅显示前 %d 条，共 %d 条）_":                     "_(Showing first %d of %d results)_",

		// ── cmd_info.go ───────────────────────────────────────────────
		"查看当前智能体的信息与能力":           "View current agent info and capabilities",
		"未命名智能体":                   "Unnamed Agent",
		"\n未绑定智能体，发送 `/help` 查看可用指令。": "\nNo agent bound. Send `/help` to see available commands.",
		"\n🧠 **Agent模式**\n":          "\n🧠 **Agent Mode**\n",
		"支持多步思考、工具调用（ReAct）\n":      "Supports multi-step reasoning and tool calls (ReAct)\n",
		"基于知识库检索直接回答（RAG）\n":        "Answers directly from knowledge base retrieval (RAG)\n",
		"\n📚 **知识库**\n":              "\n📚 **Knowledge Bases**\n",
		"  全部启用（按个人权限范围检索）\n":       "  All enabled (searched within personal permission scope)\n",
		"  未配置\n":                    "  Not configured\n",
		"\n⚡ **Skills**\n":            "\n⚡ **Skills**\n",
		"  全部启用\n":                   "  All enabled\n",
		"\n🔌 **MCP 服务**\n":           "\n🔌 **MCP Services**\n",
		"  全部接入\n":                   "  All connected\n",
		"\n🌐 **网络搜索**\n":             "\n🌐 **Web Search**\n",
		"  已启用\n":                    "  Enabled\n",
		"  未启用\n":                    "  Not enabled\n",
		"流式输出":                      "Streaming output",
		"完整输出":                      "Full output",
		"输出模式":                      "Output Mode",
		"\n---\n发送 `/help` 查看所有可用指令": "\n---\nSend `/help` to see all available commands",
		"  共 %d 个（当前权限可见）\n":        "  %d total (visible under current permissions)\n",
		"  已关联 %d 个知识库（按个人权限过滤）\n":  "  %d knowledge bases linked (filtered by personal permissions)\n",
		"  已选择 %d 个\n":              "  %d selected\n",
		"  已接入 %d 个服务\n":            "  %d services connected\n",

		// ── im_zero_trust_bridge.go – deny messages ───────────────────
		"⚠️ 您的 IM 账号尚未绑定企业内部账号，无法访问内部知识库。请先使用企业单点登录（SSO）或在网页端「个人设置 → 账号绑定」完成绑定后再试。": "⚠️ Your IM account is not linked to an internal enterprise account and cannot access internal knowledge bases. Please use enterprise SSO or go to \"Personal Settings > Account Binding\" on the web to complete the linking first.",
		"⚠️ 您的企业账号已停用或权限已回收，无法通过 IM 机器人访问内部资源。":                                              "⚠️ Your enterprise account has been deactivated or your permissions have been revoked. You cannot access internal resources via the IM bot.",
		"⚠️ 您当前尚未加入任何部门，暂无法使用内部知识问答。请先登录网页端申请加入所属部门并等待管理员审批。":                                  "⚠️ You have not joined any department yet and cannot use internal knowledge Q&A. Please log in to the web to apply to join your department and wait for admin approval.",
		"⚠️ 您所属的部门或当前机器人所属部门已停用，相关知识库与问答服务已冻结。":                                              "⚠️ Your department or the department this bot belongs to has been deactivated. The associated knowledge bases and Q&A services are frozen.",
		"⚠️ 该机器人为其他部门专属渠道，您不在该部门成员范围内，无权访问。":                                                "⚠️ This bot is a channel exclusive to another department. You are not a member of that department and do not have access.",
		"⚠️ 身份权限核验暂时不可用，请稍后再试。":                                                             "⚠️ Identity verification is temporarily unavailable. Please try again later.",

		// ── approvalcard/card.go – card button labels ─────────────────
		"待审批事项":       "Pending Approval",
		"通过":          "Approve",
		"驳回":          "Reject",
		"申请人：%s\n":    "Applicant: %s\n",
		"说明：%s\n":     "Description: %s\n",
		"申请单号：%s\n":   "Application No.: %s\n",
		"【审批通知】%s":    "[Approval Notice] %s",
		"申请人：":        "Applicant: ",
		"详情：":         "Details: ",
		"请前往系统审批：":    "Please go to the system to approve: ",

		// ── feishu/region.go – thinking placeholders ──────────────────
		"正在思考...": "Thinking...",
		"图片":     "Image",
	})

	RegisterExact(map[string]string{
		// ── tool_display.go – tool name labels ────────────────────────
		"知识库检索":   "Knowledge Base Search",
		"搜索关键词":   "Search Keywords",
		"阅读文档":    "Read Document",
		"浏览文档列表":  "Browse Document List",
		"网络搜索":    "Web Search",
		"网页抓取":    "Web Fetch",
		"获取文档信息":  "Get Document Info",
		"查看知识分块":  "View Knowledge Chunks",
		"查找相关文档":  "Find Related Documents",
		"获取文档内容":  "Get Document Content",
		"Wiki 搜索": "Wiki Search",
		"Wiki 阅读": "Wiki Read",
		"精读源文档":   "Deep-Read Source Document",
		"计划管理":    "Task Management",
		"向用户提问":   "Ask User",
		"知识图谱抽取":  "Knowledge Graph Extraction",
		"思考":      "Thinking",
		"查看图片内容":  "View Image Content",
		"理解问题":    "Understand Query",
		"知识图谱查询":  "Knowledge Graph Query",
		"读取技能":    "Read Skill",
		"执行技能脚本":  "Execute Skill Script",
		"列出沙箱文件":  "List Sandbox Files",
		"读取沙箱文件":  "Read Sandbox File",
		"写入沙箱文件":  "Write Sandbox File",
		"编辑沙箱文件":  "Edit Sandbox File",
		"执行沙箱命令":  "Execute Sandbox Command",
		"数据分析":    "Data Analysis",
		"数据结构":    "Data Schema",
		"数据库查询":   "Database Query",

		// ── tool_display.go – RAG pipeline progress ───────────────────
		"正在理解问题...":          "Understanding query...",
		"已完成问题理解":            "Query understanding complete",
		"正在检索网络：「%s」":        "Searching the web: \"%s\"",
		"正在检索网络...":          "Searching the web...",
		"正在检索知识库和网络：「%s」":    "Searching knowledge base and web: \"%s\"",
		"正在检索知识库和网络...":      "Searching knowledge base and web...",
		"正在检索知识库：「%s」":       "Searching knowledge base: \"%s\"",
		"正在检索知识库...":         "Searching knowledge base...",
		"正在查看图片内容...":        "Viewing image content...",
		"正在调用 %s...":         "Calling %s...",

		// ── tool_display.go – status descriptions ─────────────────────
		"检索知识库":     "Search knowledge base",
		"检索知识库失败":   "Knowledge base search failed",
		"调用 %s 失败":  "Failed to call %s",
		"网络搜索失败":    "Web search failed",
		"搜索关键词失败":   "Keyword search failed",
		"获取文档信息失败":  "Get document info failed",
		"阅读文档失败":    "Read document failed",
		"浏览文档列表失败":  "Browse document list failed",
		"完成思考":      "Thinking complete",
		"思考失败":      "Thinking failed",
		"更新任务列表":    "Update task list",
		"更新任务列表失败":  "Update task list failed",
		"已查看图片内容":   "Image content viewed",
		"图片内容查看失败":  "Image content view failed",
		"调用 %s":     "Called %s",

		// ── tool_display.go – retrieval done titles ───────────────────
		"网络检索":    "Web retrieval",
		"网络检索失败":  "Web retrieval failed",
		"检索知识库和网络": "Search knowledge base and web",
		"检索失败":    "Search failed",

		// ── tool_display.go – summaries ───────────────────────────────
		"未找到匹配的内容":                        "No matching content found",
		"找到 %d 条网页":                        "%d web pages found",
		"找到 %d 个结果，来自 %d 个文件":              "%d results found from %d files",
		"找到 %d 个结果（%d 篇文档，%d 条网页）":         "%d results found (%d documents, %d web pages)",
		"找到 %d 个结果":                        "%d results found",
		"找到 %d 个网络搜索结果":                    "%d web search results found",
		"找到 %d 个匹配片段，来自 %d 个文档":            "%d matching chunks found from %d documents",
		"知识库中没有文档":                         "No documents in the knowledge base",
		"列出 %d / %d 个文档":                    "Listed %d / %d documents",
		"已加载 %d / %v 个分块":                   "Loaded %d / %v chunks",
		" · 第 %d 页，每页 %d 个":                 " · page %d, %d per page",
		"获取文档：%s":                           "Get document: %s",
		"查看 FAQ：%s":                         "View FAQ: %s",
		"文档":                                "Document",
		"查看 %s":                             "View %s",

		// ── think.go – think block headers ────────────────────────────
		"> 💭 **思考中...**\n": "> 💭 **Thinking...**\n",
		"> 💭 **思考过程**\n":   "> 💭 **Thought Process**\n",
		"> 💭 *思考中...*\n":   "> 💭 *Thinking...*\n",
		"> 💭 *思考过程*\n":     "> 💭 *Thought Process*\n",

		// ── dingtalk/adapter.go – multi-picture hint ──────────────────
		"（该消息共 %d 张图片，当前仅处理第一张）": "(This message contains %d images; only the first one is processed)",
	})
}
