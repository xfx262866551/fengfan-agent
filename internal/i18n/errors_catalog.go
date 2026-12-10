// Package i18n provides single-exit error message localization for the
// ErrorHandler middleware.  Every file in this package is kept deliberately
// small (< 220 lines) so the write-file tool never truncates content.
package i18n

// ──────────────────────────────────────────────────────────────────────
// exactErrorEN maps every hard-coded Chinese error message that can reach
// ErrorHandler unchanged.  The key is the exact Chinese string; the value
// is its English equivalent.
//
// Sources:
//   - internal/errors/errors.go  (9 default AppError constructors)
//   - internal/types/errors.go   (StorageQuotaExceededError – parameterised,
//     handled separately in patternErrorEN)
//   - High-frequency NewBadRequestError / NewForbiddenError / NewNotFoundError
//     / NewConflictError / NewTooManyRequestsError strings from
//     internal/handler/ and internal/application/service/
// ──────────────────────────────────────────────────────────────────────

// ──────────────────────────────────────────────────────────────────────
// exactErrorZH is the reverse catalog: English literal -> Chinese rendering.
//
// Why it exists: a large share of AppError call sites pass an English literal
// (e.g. NewNotFoundError("knowledge base not found")). Those keys are absent
// from exactErrorEN (which is keyed by Chinese), so before this catalog existed
// zh-CN users saw the English string verbatim.
//
// Populated by RegisterEnglishToChinese from catalog_en_to_zh*.go. Kept
// physically separate from exactErrorEN so the two keyspaces never collide.
// ──────────────────────────────────────────────────────────────────────

var exactErrorZH = map[string]string{}

var exactErrorEN = map[string]string{
	// ── internal/errors/errors.go defaults ──────────────────────────
	"服务器内部错误": "Internal server error",
	"服务暂时不可用": "Service temporarily unavailable",
	"空间不存在":   "Workspace not found",
	"空间已存在":   "Workspace already exists",
	"空间已停用":   "Workspace is inactive",

	"启用Agent模式前，请先选择思考模型":   "Please select a thinking model before enabling Agent mode",
	"至少需要选择一个允许的工具":         "At least one allowed tool must be selected",
	"最大迭代次数须为正整数，或 -1 表示不限制": "Max iterations must be a positive integer, or -1 for unlimited",
	"温度参数必须在0-2之间":           "Temperature must be between 0 and 2",

	// ── handler/initialization.go – knowledge base ──────────────────
	"知识库不存在": "Knowledge base not found",

	// ── handler/faq.go & budget_quota ──────────────────────────────
	"请求参数不合法":  "Invalid request parameters",
	"请求体格式错误":  "Invalid request body format",
	"请求体包含多余的非法字符": "Request body contains extra illegal characters",
	"请求参数格式错误": "Invalid request parameter format",
	"分页参数不合法":  "Invalid pagination parameters",
	"tag_id 必须是整数": "tag_id must be an integer",
	"文本关系提取请求参数错误": "Invalid text relation extraction request parameters",

	// ── handler/audit_log.go ────────────────────────────────────────
	"不支持的导出格式，仅支持 csv 或 jsonl":          "Unsupported export format; only csv and jsonl are supported",
	"仅公司管理员可导出审计日志":                     "Only company administrators can export audit logs",
	"仅公司管理员可执行审计日志保留清理":                 "Only company administrators can perform audit log retention cleanup",
	"保留天数必须在 1-3650 之间":                  "Retention days must be between 1 and 3650",
	"请提供有效的保留天数（1-3650）或配置全局审计保留天数": "Please provide valid retention days (1-3650) or configure global audit retention",

	// ── handler/initialization.go – storage & kb init ───────────────
	"只有知识库所属空间可以修改存储配置":  "Only the owning workspace can modify storage settings",
	"修改共享知识库的设置需要管理员共享权限": "Modifying shared knowledge base settings requires administrator sharing permissions",
	"只有知识库所属空间可以初始化知识库":  "Only the owning workspace can initialise the knowledge base",
	"修改已有模型配置需要空间管理员权限":  "Modifying existing model configuration requires workspace administrator permissions",

	// ── handler/custom_agent.go ─────────────────────────────────────
	"所选沙箱后端配置不存在，请重新选择":       "The selected sandbox backend configuration does not exist; please re-select",
	"仅部门或公司管理员可将智能体共享到部门":     "Only department or company administrators can share an agent to a department",
	"Lite 不支持为智能体绑定沙箱配置":      "Lite edition does not support binding sandbox configuration to an agent",

	// ── handler/model_pool.go & model_default ───────────────────────
	"仅公司管理员可配置容灾模型池":    "Only company administrators can configure disaster recovery model pools",
	"仅公司管理员可配置模型；请联系管理员": "Only company administrators can configure models; please contact an administrator",

	// ── handler/knowledgebase.go ────────────────────────────────────
	"解析引擎配置仅公司管理员可修改": "Only company administrators can modify the parsing engine configuration",

	// ── handler/operations_ops.go & operations_stats.go ─────────────
	"无权查看运营统计":    "No permission to view operations statistics",
	"无权查看该部门统计":   "No permission to view department statistics",
	"无权查看该员工的行为记录": "No permission to view this employee's activity records",
	"无权查看该部门轨迹":   "No permission to view department traces",
	"无权查看该轨迹时间线":  "No permission to view trace timeline",
	"无权查看该部门业务成果":  "No permission to view department business outcomes",
	"无权查看该部门知识盲区":  "No permission to view department knowledge gaps",
	"无权查看部门运营统计":  "No permission to view department operations statistics",

	// ── handler/health_overview.go ──────────────────────────────────
	"仅公司管理员可查看平台健康体检面板": "Only company administrators can view the platform health dashboard",

	// ── handler/knowledge_download.go ───────────────────────────────
	"部分文档不存在或不属于当前知识库，请刷新列表后重试": "Some documents do not exist or do not belong to the current knowledge base; please refresh and retry",
	"当前批量下载过多，请稍后重试":            "Too many batch downloads in progress; please try again later",
	"下载任务不存在":                     "Download task not found",

	// ── session/artifact_download.go ────────────────────────────────
	"文档工作流审批服务不可用，禁止下载未校验文稿":           "Document workflow approval service is unavailable; downloading unverified drafts is prohibited",
	"该文稿尚未审批通过，禁止下载正式产物，请先在文档工作流完成审批": "This draft has not been approved; downloading the official artifact is prohibited. Please complete the approval in the document workflow first",
	"无法确认该文稿的审批状态，已暂停下载":              "Unable to confirm the approval status of this draft; download has been paused",
	"该审批通过版本正文为空，无法导出":                "The approved version body is empty and cannot be exported",

	// ── application/service – budget / KB access / FAQ / tags ───────
	"无权配置其他企业或非部门工作空间的预算":  "No permission to configure budgets for other enterprises or non-department workspaces",
	"无权操作其他企业的预算配额":        "No permission to operate on budgets of other enterprises",
	"无权维护其他部门或非本部门成员的预算配额": "No permission to manage budget quotas of other departments or non-department members",
	"无权写入目标知识库":            "No permission to write to the target knowledge base",
	"无权访问该知识库":             "No permission to access this knowledge base",
	"无权修改该知识库":             "No permission to modify this knowledge base",
	"无权操作该 FAQ 条目":         "No permission to operate on this FAQ entry",
	"无权访问知识质量治理":           "No permission to access knowledge quality governance",
	"无权修改标签":               "No permission to modify tags",
	"无权下载该审批文稿":            "No permission to download this approved draft",

	// ── handler/knowledge_quality.go ────────────────────────────────
	"有效期扫描未接线": "Expiry scan is not wired up",
}
