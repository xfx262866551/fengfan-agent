package i18n

// catalog_service_org2.go – i18n catalog for service-layer files owned by
// Batch C. Part 2: tenant_member, tenant, tag, org_structure, org_lifecycle + patterns.

func init() {
	RegisterExact(map[string]string{
		// ── tenant_member.go ───────────────────────────────────────────
		"目标空间不合法":              "Invalid target workspace",
		"目标空间不存在或已停用":          "Target workspace does not exist or is disabled",
		"目标空间不属于本公司":           "Target workspace does not belong to this company",
		"没有需要更新的成员岗位字段":        "No member profile fields to update",
		"个人 3D 形象仅限员工本人修改":     "Personal 3D avatar can only be modified by the employee themselves",
		"3D 角色形象不在白名单内":        "3D avatar variant is not in the allowlist",
		"岗位称谓最长 64 个字符":        "Job title must be at most 64 characters",
		"岗位大类不在白名单内":           "Job category is not in the allowlist",
		"工位号必须在 0..999 之间":     "Seat index must be between 0 and 999",
		"无法解析成员所属公司范围":         "Unable to resolve the member company scope",
		"成员所属空间不存在或已停用":        "The member workspace does not exist or is disabled",
		"仅可修改本公司成员":            "Only members of this company can be modified",
		"仅公司管理员或本部门管理员可修改成员岗位": "Only company or department administrators can modify member profiles",
		"部门管理员仅可修改本部门成员":       "Department administrators can only modify members of their own department",
		"仅可修改本部门活跃成员":          "Only active members of your department can be modified",

		// ── tenant.go ──────────────────────────────────────────────────
		"部门不可改名，只能停用": "Departments cannot be renamed; they can only be disabled",
		"部门不可删除，只能停用": "Departments cannot be deleted; they can only be disabled",

		// ── tag.go & tag_access.go ─────────────────────────────────────
		"知识库ID不能为空":           "Knowledge base ID must not be empty",
		"知识库ID和标签名称不能为空":      "Knowledge base ID and tag name must not be empty",
		"标签名称已存在":             "Tag name already exists",
		"标签ID不能为空":            "Tag ID must not be empty",
		"标签名称不能为空":            "Tag name must not be empty",
		"标签仍有知识或FAQ条目引用，无法删除": "Tag still has knowledge or FAQ entries referencing it and cannot be deleted",
		"删除标签下的数据失败":          "Failed to delete data under the tag",
		"获取标签下的文档失败":          "Failed to get documents under the tag",
		"删除标签下的文档失败":          "Failed to delete documents under the tag",
		"标签不存在":               "Tag not found",
		"标签不属于当前知识库":          "Tag does not belong to the current knowledge base",
		"仅 FAQ 条目删除支持排除条目":    "Only FAQ entry deletion supports exclusion",
		"排除条目不属于当前知识库":        "Excluded entries do not belong to the current knowledge base",
		"排除条目不存在":             "Excluded entries not found",

		// ── org_structure.go ───────────────────────────────────────────
		"仅公司管理者可执行此操作":                 "Only company administrators can perform this operation",
		"部门名称不能为空":                     "Department name must not be empty",
		"部门名称最长 64 个字符":                "Department name must be at most 64 characters",
		"部门不存在":                        "Department not found",
		"该工作区不是部门":                     "This workspace is not a department",
		"status 只能为 active 或 disabled": "status must be active or disabled",
		"用户 ID 不能为空":                   "User ID must not be empty",
		"用户不存在":                        "User not found",
		"该用户不是本公司员工":                   "This user is not an employee of this company",
		"该用户不是此部门成员":                   "This user is not a member of this department",
		"该用户不是部门管理者":                   "This user is not a department manager",
		"仅公司或本部门管理者可查看":                "Only company or department managers can view this",
		"仅本公司员工可查看":                    "Only employees of this company can view this",
		"该部门已停用，暂停接受加入申请":              "This department is disabled and is not accepting join requests",
		"你已属于某个部门，不能重复申请":              "You already belong to a department and cannot apply again",
		"已提交过申请，等待审批中":                 "An application has already been submitted and is awaiting approval",
		"申请不存在":                        "Application not found",
		"目标工作区不是部门":                    "Target workspace is not a department",
		"部门已停用，无法批准；可先恢复部门再审批":         "Department is disabled and cannot approve; restore the department first",
		"申请人已加入其他部门，无法重复批准":            "Applicant has already joined another department and cannot be approved again",

		// ── org_structure_office.go ────────────────────────────────────
		"没有需要更新的部门字段":                            "No department fields to update",
		"仅可修改本公司的部门":                             "Only departments of this company can be modified",
		"部门名称不能为空且最长 64 个字符":                     "Department name must not be empty and at most 64 characters",
		"同公司已存在同名活跃部门":                           "An active department with the same name already exists in this company",
		"分区配色必须是 #RRGGBB 格式":                     "Zone color must be in #RRGGBB format",
		"楼层必须在 1..20 之间":                         "Floor number must be between 1 and 20",
		"分区排序必须在 0..999 之间":                      "Zone sort order must be between 0 and 999",
		"分区风格标识最长 32 个字符":                        "Zone style identifier must be at most 32 characters",
		"空间额定人数必须在 0..99 之间":                     "Space capacity must be between 0 and 99",
		"部门空间简介最长 200 个字符":                       "Department space description must be at most 200 characters",
		"仅公司管理员或本部门管理员可添加部门成员":                   "Only company or department administrators can add department members",
		"仅公司管理员可向总公司空间添加成员":                      "Only company administrators can add members to the headquarters workspace",
		"总公司空间已停用":                               "The headquarters workspace is disabled",
		"仅可向本公司的下属部门添加成员":                        "Members can only be added to subordinate departments of this company",
		"目标部门已停用，请先恢复启用部门后再添加成员":                 "Target department is disabled; please restore the department before adding members",
		"部门成员角色仅支持 contributor / viewer / admin": "Department member role must be contributor, viewer, or admin",
		"部门管理员仅可添加普通成员或只读成员，任免部门管理员须由公司管理员操作": "Department administrators can only add contributor or viewer members; appointing department administrators requires a company administrator",
		"岗位头衔最长 64 个字符":                    "Job title must be at most 64 characters",
		"岗位职业分类不合法":                        "Job category is invalid",
		"企业登录邮箱不能为空":                       "Company login email must not be empty",
		"仅公司管理员可直接新建系统员工账号":                "Only company administrators can directly create new system employee accounts",
		"员工真实姓名长度须在 2–50 个字符之间":            "Employee real name must be between 2 and 50 characters",
		"该邮箱或姓名已存在系统账号，请切换「邀请已有注册账号」模式拉入":  "An account with this email or name already exists; please use the invite existing account mode",
		"该邮箱尚未注册系统账号，请由公司管理员新建账号或让员工先完成注册": "This email has not been registered; please have a company administrator create the account or have the employee register first",
		"未找到该邮箱对应的系统账号":                    "No system account found for this email",
		"该员工账号处于停用或离职冻结状态，无法入驻部门":          "This employee account is disabled or frozen and cannot join a department",
		"该用户不属于本公司":                        "This user does not belong to this company",
		"该员工已在目标部门中":                       "This employee is already in the target department",
		"用户服务未配置":                          "User service is not configured",

		// ── org_lifecycle_service.go ───────────────────────────────────
		"组织生命周期服务未初始化":                          "Organization lifecycle service is not initialized",
		"公司根租户不存在，仅公司管理员可执行此操作":                 "Company root tenant does not exist; only company administrators can perform this operation",
		"仅公司管理员可执行此操作":                          "Only company administrators can perform this operation",
		"目标用户不属于本公司":                            "Target user does not belong to this company",
		"资产接收人不存在":                              "Asset recipient does not exist",
		"资产接收人必须是活跃在职员工":                        "Asset recipient must be an active employee",
		"资产接收人必须是本公司活跃员工":                       "Asset recipient must be an active employee of this company",
		"资产接收人尚未加入公司任何部门或根租户":                   "Asset recipient has not joined any company department or root tenant",
		"目标用户 ID 不能为空":                          "Target user ID must not be empty",
		"不能对自己执行离职冻结":                           "You cannot freeze your own account",
		"请求参数不能为空":                              "Request parameters must not be empty",
		"asset_strategy 只能为 transfer 或 archive": "asset_strategy must be transfer or archive",
		"选择移交策略时必须指定资产接收人":                      "An asset recipient must be specified when using the transfer strategy",
		"资产接收人不能是被离职员工本人":                       "Asset recipient cannot be the departing employee themselves",
		"操作备注最长 512 个字符":                        "Operation remark must be at most 512 characters",
		"目标员工不存在":                               "Target employee not found",
		"不能停用最后一个公司根租户所有者":                      "Cannot disable the last company root tenant owner",
		"不能停用最后一个系统管理员":                         "Cannot disable the last system administrator",
		"仅公司根租户所有者可执行根租户所有者的离职冻结":               "Only a company root tenant owner can freeze another root tenant owner",
		"仅系统管理员可执行系统管理员账号的离职冻结":                 "Only a system administrator can freeze another system administrator account",
		"目标部门 ID 不能为空":                          "Target department ID must not be empty",
		"调岗原因最长 512 个字符":                        "Transfer reason must be at most 512 characters",
		"调岗目标角色只能为 viewer、contributor 或 admin":  "Transfer target role must be viewer, contributor, or admin",
		"目标部门不存在或不属于本公司":                        "Target department does not exist or does not belong to this company",
		"目标部门已停用，无法调入":                          "Target department is disabled and cannot accept transfers",
		"目标员工已停用，无法跨部门调岗":                       "Target employee is disabled and cannot be transferred across departments",
		"员工离职冻结自动关闭":                            "Automatically closed due to employee departure freeze",
	})

	// ── prompt_template_service.go – dynamic-action patterns ───────
	RegisterPattern(`^无权(.+?)其他企业的公司级模板$`, "No permission to $1 company-level templates of other enterprises")
	RegisterPattern(`^仅公司管理员可(.+?)公司级模板$`, "Only company administrators can $1 company-level templates")
	RegisterPattern(`^部门级模板缺少部门归属，拒绝(.+?)$`, "Department-level template has no department affiliation; $1 denied")
	RegisterPattern(`^仅本部门管理员可(.+?)部门级模板$`, "Only the department administrator can $1 department-level templates")
	RegisterPattern(`^只能(.+?)自己的个人模板$`, "You can only $1 your own personal templates")
	RegisterPattern(`^模板作用域未知，拒绝(.+?)$`, "Unknown template scope; $1 denied")
	RegisterPattern(`^仅公司管理员可(.+?)公司首页场景卡$`, "Only company administrators can $1 company homepage scenario cards")
	RegisterPattern(`^无权(.+?)其他企业的场景卡$`, "No permission to $1 scenario cards of other enterprises")
	RegisterPattern(`^仅本部门管理员可(.+?)本部门场景卡$`, "Only the department administrator can $1 department scenario cards")

	// ── kb_grant.go – validation & notification patterns ───────────
	RegisterPattern(`^成员不存在: (.+)$`, "Member not found: $1")
	RegisterPattern(`^目标用户不是本部门成员: (.+)$`, "Target user is not a member of this department: $1")
	RegisterPattern(`^申请借调知识库 (.+)$`, "Request to borrow knowledge base $1")
	RegisterPattern(
		`^你对「(.+?)」的访问授权已到期，如需继续使用请重新申请。$`,
		"Your access authorization for \"$1\" has expired; please reapply if you need continued access.",
	)

	// ── budget_quota_service.go – hierarchy cap patterns ───────────
	RegisterPattern(`^公司级预算已设置月度 Token 上限，下级配额不能设为不限额$`, "Company-level budget has a monthly Token limit set; subordinate quotas cannot be set to unlimited")
	RegisterPattern(`^月度 Token 上限 \((\d+)\) 不得超过公司级预算上限 \((\d+)\)$`, "Monthly Token limit ($1) must not exceed the company-level budget limit ($2)")
	RegisterPattern(`^公司级预算已设置月度费用上限，下级配额不能设为不限额$`, "Company-level budget has a monthly cost limit set; subordinate quotas cannot be set to unlimited")
	RegisterPattern(`^月度费用上限 \((\d+) 微元\) 不得超过公司级预算上限 \((\d+) 微元\)$`, "Monthly cost limit ($1 micro-yuan) must not exceed the company-level budget limit ($2 micro-yuan)")
	RegisterPattern(`^所属部门预算已设置月度 Token 上限，下级配额不能设为不限额$`, "Department budget has a monthly Token limit set; subordinate quotas cannot be set to unlimited")
	RegisterPattern(`^月度 Token 上限 \((\d+)\) 不得超过所属部门预算上限 \((\d+)\)$`, "Monthly Token limit ($1) must not exceed the department budget limit ($2)")
	RegisterPattern(`^所属部门预算已设置月度费用上限，下级配额不能设为不限额$`, "Department budget has a monthly cost limit set; subordinate quotas cannot be set to unlimited")
	RegisterPattern(`^月度费用上限 \((\d+) 微元\) 不得超过所属部门预算上限 \((\d+) 微元\)$`, "Monthly cost limit ($1 micro-yuan) must not exceed the department budget limit ($2 micro-yuan)")

	// ── budget_quota_service.go – Evaluate decision + alert patterns
	RegisterPattern(`^当月 (.+?) 已达到或超出配额上限（当前使用率 (\d+)%），已触发预算阻断策略，暂无法继续发起问答，请联系管理员调整月度预算。$`, "The current month $1 has reached or exceeded the quota limit (current usage $2%); the budget blocking policy has been triggered and Q&A cannot continue. Please contact an administrator to adjust the monthly budget.")
	RegisterPattern(`^当月 (.+?) 已达 (\d+)%，已自动切换至轻量备用模型池继续服务。$`, "The current month $1 has reached $2%; service has automatically switched to the lightweight fallback model pool.")
	RegisterPattern(`^当月 (.+?) 已达 (\d+)%（仅告警放行），请注意控制用量。$`, "The current month $1 has reached $2% (warning only; requests are still allowed). Please watch your usage.")
	RegisterPattern(`^FinOps 月度预算预警（(.+?) 达 (\d+)%）$`, "FinOps monthly budget warning ($1 at $2%)")
	RegisterPattern(`^(\d{4}-\d{2}) (.+?) 本月用量已达到预警线（阈值 (\d+)%，当前 (\d+)%）。Token：(\d+) / (\d+)，费用：(\d+) / (\d+) 微元。超限策略：(.+?)。$`, "$1 $2 this month's usage has reached the warning threshold ($3%, currently $4%). Tokens: $5 / $6, cost: $7 / $8 micro-yuan. Over-limit action: $9.")

	// ── tenant.go – storage bucket pattern ─────────────────────────
	RegisterPattern(`^存储桶名称「(.+?)」已被其他空间使用，为保证数据隔离，请使用其他名称$`, "The storage bucket name \"$1\" is already used by another workspace. To ensure data isolation, please use a different name.")

	// ── org_structure_office.go – cross-department pattern ──────────
	RegisterPattern(`^该员工已归属部门「(.+?)」，如需调动请使用跨部门调岗功能$`, "This employee already belongs to department \"$1\"; please use the cross-department transfer function to reassign.")

	// ── budget_quota_service.go – fallback scope name pattern ──────
	RegisterPattern(`^部门 #(\d+)$`, "Department #$1")

	// ── org_lifecycle_service.go – auto-close summary pattern ──────
	RegisterPattern(`^\[系统自动结案：(.+?)\]$`, "[System auto-closed: $1]")
}
