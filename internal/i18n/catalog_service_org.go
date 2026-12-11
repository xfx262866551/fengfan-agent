package i18n

// catalog_service_org.go – i18n catalog for service-layer files owned by
// Batch C (settings / org / budget / grants). Part 1: exact entries.

func init() {
	RegisterExact(map[string]string{
		// ── prompt_template_service.go ──────────────────────────────────
		"同级下已存在同名模板":                             "A template with the same name already exists at this level",
		"模板不存在":                                  "Template not found",
		"同级下已存在同名场景卡":                            "A scenario card with the same name already exists at this level",
		"场景卡不存在":                                 "Scenario card not found",
		"缺少有效的工作空间上下文":                           "Missing a valid workspace context",
		"未登录":                                    "Not logged in",
		"作用域必须是 company / department / personal": "Scope must be company / department / personal",
		"模板标题不能为空":                               "Template title must not be empty",
		"模板标题最长 128 个字符":                         "Template title must be at most 128 characters",
		"模板分组最长 64 个字符":                          "Template group must be at most 64 characters",
		"模板正文不能为空":                               "Template body must not be empty",
		"模板正文最长 20000 个字符":                       "Template body must be at most 20000 characters",
		"未找到公司根租户":                               "Company root tenant not found",
		"仅公司管理员可维护公司级模板":                         "Only company administrators can manage company-level templates",
		"部门级模板必须指定部门":                            "Department-level templates must specify a department",
		"仅本部门管理员可维护部门级模板":                        "Only the department administrator can manage department-level templates",
		"场景卡标题不能为空":                              "Scenario card title must not be empty",
		"场景卡标题最长 64 个字符":                         "Scenario card title must be at most 64 characters",
		"场景卡提示词不能为空":                             "Scenario card prompt must not be empty",
		"场景卡提示词最长 20000 个字符":                     "Scenario card prompt must be at most 20000 characters",
		"场景卡图标最长 32 个字符":                         "Scenario card icon must be at most 32 characters",
		"场景卡描述最长 255 个字符":                        "Scenario card description must be at most 255 characters",
		"仅公司管理员可维护公司首页场景卡":                       "Only company administrators can manage company homepage scenario cards",
		"无权操作其他企业的场景卡":                           "No permission to operate on scenario cards of other enterprises",
		"仅本部门管理员可维护本部门场景卡":                       "Only the department administrator can manage department scenario cards",

		// ── kb_grant.go ────────────────────────────────────────────────
		"组织架构未开启":                      "Organization structure is not enabled",
		"只能借调部门知识库":                    "Only department knowledge bases can be borrowed",
		"公司知识库不开放借调":                   "Company knowledge bases are not available for borrowing",
		"该部门已停用，库已冻结":                  "This department is disabled; the knowledge base is frozen",
		"本部门的库无需借调":                    "Knowledge bases in your own department do not need borrowing",
		"借调天数最小 1 天（0 留空表示永久）":         "Borrow duration must be at least 1 day (leave empty or 0 for permanent)",
		"target 只能为 self 或 department": "target must be self or department",
		"请选择要借调的知识库":                   "Please select a knowledge base to borrow",
		"单次最多借调 50 个知识库":               "At most 50 knowledge bases can be borrowed at once",
		"申请理由最长 512 个字符":               "Application reason must be at most 512 characters",
		"该知识库已有待审批的借调申请":               "This knowledge base already has a pending borrow request",
		"仅部门管理者可发起「借到本部门」申请":           "Only department managers can submit a borrow-to-department request",
		"借调申请不存在":                      "Borrow request not found",
		"该申请已处理过":                      "This request has already been processed",
		"仅库所属部门的管理者或公司管理员可审批借调申请":      "Only the owning department manager or a company administrator can review borrow requests",
		"该借调申请已被处理":                    "This borrow request has already been processed",
		"申请人尚未加入任何部门，无法借到部门":           "The applicant has not joined any department and cannot borrow to a department",
		"授权不存在":                        "Grant not found",
		"该授权已失效":                       "This grant has expired or been revoked",
		"只有「借到本部门」的授权可以再分配":            "Only borrow-to-department grants can be reassigned",
		"仅本部门管理者可分配授权":                 "Only the department manager can assign grants",
		"请选择要分配的成员":                    "Please select members to assign",
		"请选择分享对象":                      "Please select a share target",
		"不能分享给自己":                      "You cannot share with yourself",
		"分享对象不存在":                      "Share target does not exist",
		"分享对象不是本公司员工":                  "Share target is not an employee of this company",
		"该用户已拥有此知识库的访问授权":              "This user already has access to this knowledge base",
		"部门知识库通过借调获取，不支持分享":            "Department knowledge bases are obtained through borrowing and cannot be shared",
		"仅知识库创建者可以分享":                  "Only the knowledge base creator can share",
		"仅授权方或公司管理者可取消授权":              "Only the granting party or a company administrator can revoke the grant",

		// ── kb_borrow_outbox.go & kb_grant.go – notification text ──────
		"借调申请已批准":            "Borrow request approved",
		"你申请借调的知识库已获批准。":     "The knowledge base you requested to borrow has been approved.",
		"借调申请被拒绝":            "Borrow request rejected",
		"你申请借调的知识库被部门管理者拒绝。": "Your knowledge base borrow request was rejected by the department manager.",
		"获得知识库访问授权":          "Knowledge base access granted",
		"部门管理者向你分配了知识库访问权限。": "A department manager has assigned knowledge base access to you.",
		"知识库授权已到期":           "Knowledge base authorization has expired",
		"收到知识库分享":            "Knowledge base shared with you",
		"同事向你分享了一个知识库。":      "A colleague has shared a knowledge base with you.",
		"知识库跨部门借调审批":         "Cross-department knowledge base borrow approval",

		// ── kb_hierarchy_gate.go ───────────────────────────────────────
		"hierarchy 只能为 enterprise / department / personal": "hierarchy must be enterprise / department / personal",
		"当前身份无权创建该层级的知识库":                                  "Your current role does not have permission to create a knowledge base at this hierarchy level",

		// ── budget_quota_service.go ────────────────────────────────────
		"该层级下已存在预算配额配置，请直接编辑现有记录": "A budget quota already exists at this level; please edit the existing record",
		"预算配额不存在":                                    "Budget quota not found",
		"预算仓储未初始化":                                   "Budget repository is not initialized",
		"仅公司或部门管理员可配置预算配额":                           "Only company or department administrators can configure budget quotas",
		"作用域必须是 company / department / user":         "Scope must be company / department / user",
		"仅公司管理员可配置全公司预算配额":                           "Only company administrators can configure company-wide budget quotas",
		"部门级配额必须指定有效部门":                              "Department-level quotas must specify a valid department",
		"部门管理员仅可配置自己管理的部门预算":                         "Department administrators can only configure budgets for departments they manage",
		"个人级配额必须指定目标员工":                              "Personal-level quotas must specify a target employee",
		"目标员工不属于本公司组织架构":                             "Target employee does not belong to this company organization",
		"部门管理员仅可配置本部门成员的预算":                          "Department administrators can only configure budgets for members of their own department",
		"预算上限不能为负数":                                  "Budget limit must not be negative",
		"Token 上限与费用上限不能同时为 0，请至少配置一项预算":             "Token limit and cost limit cannot both be 0; please configure at least one budget",
		"预警阈值百分比必须在 1 到 99 之间":                       "Warning threshold percentage must be between 1 and 99",
		"超限策略必须是 warn_only / downgrade_pool / block": "Over-limit action must be warn_only / downgrade_pool / block",
		"选择降级备池策略时必须指定有效的备用模型池":                      "A valid fallback model pool must be specified when using the downgrade_pool action",
		"系统未配置模型池服务，无法校验降级备池":                        "Model pool service is not configured; unable to validate the downgrade pool",
		"所选降级备用模型池不存在或已停用":                           "The selected downgrade model pool does not exist or is disabled",
		"降级备用模型池必须是对话生成（KnowledgeQA）类型":              "The downgrade model pool must be of the KnowledgeQA (chat generation) type",
		"所选降级备用模型池没有可用成员，请先添加启用成员":                   "The selected downgrade model pool has no active members; please add enabled members first",
		"仅公司或部门管理员可维护预算配额":                           "Only company or department administrators can manage budget quotas",
		"仅公司管理员可维护全公司预算配额":                           "Only company administrators can manage company-wide budget quotas",
		"未知预算作用域":                                    "Unknown budget scope",
		"公司月度预算":                                     "Company monthly budget",
		"部门月度预算":                                     "Department monthly budget",
		"个人月度预算":                                     "Personal monthly budget",
		"月度预算":                                       "Monthly budget",
		"仅公司或部门管理员可查看预算配额管理":                         "Only company or department administrators can view budget quota management",
		"仅公司或部门管理员可查看降级模型池":                          "Only company or department administrators can view downgrade model pools",
		"全公司":     "Entire company",
		"本部门":     "This department",
		"个人":      "Personal",
		"工作空间不存在": "Workspace not found",

		// ── org_lifecycle_service.go – audit / auto-close text ─────────
		"员工离职冻结自动关闭": "Automatically closed due to employee departure freeze",

		// ── org_structure.go – default names / approval cards ──────────
		"公司":     "Company",
		"申请加入部门": "Request to join a department",
		"入部申请审批": "Department join request approval",

		// ── personal_kb.go – UI-visible KB metadata ───────────────────
		"我的知识库":     "My Knowledge Base",
		"个人空间默认知识库": "Default knowledge base for personal workspace",

		// ── org_lifecycle_service.go – archived asset suffix ───────────
		" [已归档只读]": " [Archived read-only]",
	})
}
