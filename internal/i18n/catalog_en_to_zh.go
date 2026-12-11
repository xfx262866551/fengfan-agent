package i18n

// catalog_en_to_zh.go – reverse catalog (English literal -> Chinese).
//
// Background: many AppError call sites carry an English literal, e.g.
// NewNotFoundError("knowledge base not found"). Those never matched
// exactErrorEN (keyed by Chinese), so zh-CN users saw English verbatim.
// This file supplies the reverse mapping.
//
// Selection rule: entries here cover messages that (a) appear at multiple
// call sites or (b) surface on common user paths. Messages with no entry
// fall through unchanged — never worse than before.
//
// Keep values natural Chinese, not literal word-by-word renderings.

func init() {
	RegisterEnglishToChinese(map[string]string{
		// ── 通用请求校验（出现频次最高，横跨数十个 handler） ──────────

		"Invalid request parameters":          "请求参数无效",
		"Invalid request data":                "请求数据无效",
		"invalid request body":                "请求体格式无效",
		"Invalid request":                     "请求无效",
		"request body is too large":           "请求体过大",
		"Unauthorized":                        "未授权",
		"unauthorized":                        "未授权",
		"authentication required":             "需要身份认证",
		"missing caller identity":             "缺少调用者身份",
		"caller user id missing from context": "上下文中缺少调用者用户 ID",
		"Internal server error":               "服务器内部错误",
		"internal error":                      "内部错误",

		// ── 空间 / 租户 ──────────────────────────────────────────────

		"Workspace ID cannot be empty":                        "工作空间 ID 不能为空",
		"Workspace is empty":                                  "工作空间为空",
		"Invalid workspace ID":                                "工作空间 ID 无效",
		"invalid tenant id":                                   "租户 ID 无效",
		"invalid dept_tenant_id":                              "部门租户 ID 无效",
		"workspace mismatch":                                  "工作空间不匹配",
		"caller does not belong to this workspace":            "调用者不属于该工作空间",
		"Your workspace is not a member of this organization": "你的工作空间不是该组织的成员",

		// ── 资源不存在（各实体高频） ──────────────────────────────────

		"knowledge base not found":        "知识库不存在",
		"knowledge not found":             "知识不存在",
		"skill not found":                 "技能不存在",
		"skill catalog is not configured": "技能目录未配置",
		"Session not found":               "会话不存在",
		"session not found":               "会话不存在",
		"Model not found":                 "模型不存在",
		"Agent not found":                 "智能体不存在",
		"MCP service not found":           "MCP 服务不存在",
		"model pool not found":            "模型池不存在",
		"storage backend not found":       "存储后端不存在",
		"sandbox config not found":        "沙箱配置不存在",
		"invitation not found":            "邀请不存在",
		"message not found":               "消息不存在",
		"prompt version not found":        "提示词版本不存在",
		"chunk not found":                 "分块不存在",
		"Chunk not found":                 "分块不存在",
		"artifact not found":              "产出物不存在",
		"FAQ entry not found":             "FAQ 条目不存在",
		"tag not found":                   "标签不存在",

		// ── ID / 字段校验 ────────────────────────────────────────────

		"Knowledge ID cannot be empty": "知识 ID 不能为空",
		"Model ID cannot be empty":     "模型 ID 不能为空",
		"Agent ID cannot be empty":     "智能体 ID 不能为空",
		"name is required":             "名称不能为空",
		"token is required":            "令牌不能为空",
		"user_id is required":          "user_id 不能为空",
		"message_id is required":       "message_id 不能为空",
		"redirect_uri is required":     "redirect_uri 不能为空",
		"file is required":             "文件不能为空",

		// ── 权限 / 角色 ─────────────────────────────────────────────

		"Invalid role; must be viewer, editor, or admin":     "角色无效；必须是 viewer、editor 或 admin",
		"role must be one of owner/admin/contributor/viewer": "角色必须是 owner、admin、contributor 或 viewer 之一",
		"im sync requires company administrator":             "IM 同步需要公司管理员权限",

		// ── 数据处理 / 冲突 ─────────────────────────────────────────

		"Failed to submit processing task":         "提交处理任务失败",
		"document access restricted by ACL policy": "该文档受 ACL 策略限制，无法访问",
		"personal skill name is already taken":     "个人技能名称已被占用",
		"failed to update credentials":             "更新凭据失败",
		"unknown credential field":                 "未知的凭据字段",

		// ── 提示词 / 评测 ────────────────────────────────────────────

		"prompt content cannot be empty":                           "提示词内容不能为空",
		"prompt content exceeds maximum length (64000 characters)": "提示词内容超出最大长度（64000 字符）",
		"control and variant versions must be distinct":            "对照组与实验组版本必须不同",

		// ── 外部集成 / 连接器 ────────────────────────────────────────

		"connector name is required":     "连接器名称不能为空",
		"knowledge_base_id is required":  "knowledge_base_id 不能为空",
		"connector name cannot be empty": "连接器名称不能为空",

		// ── 公司级配置（审计报告明确点名的案例） ─────────────────────
		// office_brand.go 的品牌配置守卫。此前中文用户看到英文原文。

		"only company admins may update company brand": "仅公司管理员可修改公司品牌",
		"workspace does not belong to the company":     "该工作空间不属于本公司",

		// ── 权限拒绝（高频，跨多个 handler） ────────────────────────

		"Permission denied":                                          "权限不足",
		"Permission denied or invalid operation":                     "权限不足或操作无效",
		"knowledge base access denied":                               "无权访问该知识库",
		"No permission to update knowledge base":                     "无权修改该知识库",
		"No permission to create knowledge":                          "无权创建知识",
		"An explicit read grant for this knowledge base is required": "需要该知识库的显式读授权",
		"no permission for this shared agent":                        "无权使用该共享智能体",

		// ── 资源不存在（补充） ──────────────────────────────────────

		"Knowledge not found":                                  "知识不存在",
		"Source knowledge base not found":                      "源知识库不存在",
		"Organization not found":                               "组织不存在",
		"API key not found":                                    "API Key 不存在",
		"Attachment not found":                                 "附件不存在",
		"saved credential not found":                           "已保存的凭据不存在",
		"pending authorization not found or already completed": "待处理的授权不存在或已完成",
		"pending authorization already resolved (timeout / cancel raced your action)": "待处理的授权已结束（超时或取消抢先）",

		// ── 字段校验（补充） ────────────────────────────────────────

		"auth_code is required":         "auth_code 不能为空",
		"tenant_id is required":         "tenant_id 不能为空",
		"enabled is required":           "enabled 不能为空",
		"Chunk ID cannot be empty":      "分块 ID 不能为空",
		"Attachment ID cannot be empty": "附件 ID 不能为空",
		"Query content cannot be empty": "查询内容不能为空",
		"expires_at must be RFC3339":    "expires_at 必须是 RFC3339 格式",
		"Invalid API key ID":            "API Key ID 无效",
		"Invalid invite code":           "邀请码无效",
		"Invalid artifact index":        "产出物索引无效",
		"invalid session kind":          "会话类型无效",
		"invalid scope tenant":          "作用域租户无效",

		// ── 会话 / 消息上下文 ───────────────────────────────────────

		"missing user context":      "缺少用户上下文",
		"Missing workspace context": "缺少工作空间上下文",
		"user mismatch: only the session owner may resolve this prompt": "用户不匹配：仅会话所有者可处理该提示",
		"steer_id already belongs to another message":                   "steer_id 已属于另一条消息",
		"automation conversations do not accept manual messages":        "自动化会话不接受手动消息",
		"invalid session kind for manual message":                       "会话类型不支持手动消息",

		// ── 知识库 / 分块一致性（内部不变量） ────────────────────────

		"chunk does not belong to its knowledge document": "分块不属于其知识文档",
		"chunk does not belong to its knowledge base":     "分块不属于其知识库",
		"knowledge does not belong to its knowledge base": "知识不属于其知识库",

		// ── 智能体 / 共享 ───────────────────────────────────────────

		"Built-in agents cannot be shared": "内置智能体不可共享",
		"Cannot delete built-in agent":     "不可删除内置智能体",
		"Cannot modify built-in agent":     "不可修改内置智能体",
		"Agent is not fully configured. Please set the chat model, and set the rerank model if the knowledge_search tool is enabled in agent settings.": "智能体尚未配置完整。请设置对话模型；若在智能体设置中启用了 knowledge_search 工具，还需设置 rerank 模型",
		"Agent prompts are not configured": "智能体提示词未配置",
		"Failed to update agent":           "更新智能体失败",
		"Failed to search knowledge":       "检索知识失败",
		"Failed to load workspace":         "加载工作空间失败",
		"Failed to get user information":   "获取用户信息失败",
		"Failed to list shares":            "获取共享列表失败",

		// ── API Key 作用域 ──────────────────────────────────────────

		"API key scope does not allow one or more knowledge bases":                                          "API Key 作用域不允许访问一个或多个知识库",
		"API key scope does not allow agents that use all knowledge bases":                                  "API Key 作用域不允许使用覆盖全部知识库的智能体",
		"API key scope does not allow knowledge_ids without a verified knowledge base":                      "API Key 作用域不允许在未验证知识库的情况下使用 knowledge_ids",
		"API key scope does not allow tag_ids without a verified knowledge base":                            "API Key 作用域不允许在未验证知识库的情况下使用 tag_ids",
		"At least one knowledge_base_id, knowledge_base_ids, knowledge_ids, or scoped tag must be provided": "必须提供 knowledge_base_id、knowledge_base_ids、knowledge_ids 或限定标签中的至少一个",
		"Authorization header is required":                                                                  "缺少 Authorization 请求头",
		"Authentication required":                                                                           "需要身份认证",

		// ── 存储 / 沙箱 ─────────────────────────────────────────────

		"Storage provider is not allowed by STORAGE_ALLOW_LIST":        "存储提供方不在 STORAGE_ALLOW_LIST 允许范围内",
		"skill files are not available":                                "技能文件不可用",
		"Choose a sandbox in the agent editor before selecting skills": "选择技能前请先在智能体编辑器中选定沙箱",

		// ── 角色 / 成员 ─────────────────────────────────────────────

		"Cannot request upgrade to same or lower role": "不能申请升级到相同或更低的角色",
		"Chat history configuration is required":       "聊天历史配置为必填",
		"Chat history index binding changed":           "聊天历史索引绑定已变更",
		"Chat history indexes remain; retry clearing":  "聊天历史索引仍存在，请重试清理",
		"Chat history workspace does not match":        "聊天历史工作空间不匹配",

		// ── Wiki / FAQ ─────────────────────────────────────────────

		"Wiki feature is not enabled for this knowledge base": "该知识库未启用 Wiki 功能",
	})
}
