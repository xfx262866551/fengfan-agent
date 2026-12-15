package types

import (
	"time"
)

// AuditAction names a single audited action class. Action constants are
// dot-namespaced (`<area>.<event>`) so future PRs can plug in their own
// areas (e.g. `kb.shared`, `agent.copied`) without colliding with the
// RBAC events PR 6 ships.
type AuditAction string

const (
	// AuditActionMemorySubjectsListed 记录管理员分页查看租户主体摘要，仅包含分页和数量。
	AuditActionMemorySubjectsListed AuditAction = "memory.subjects_listed"
	// AuditActionMemorySubjectInspected 记录管理员查看目标主体记忆列表，不包含正文。
	AuditActionMemorySubjectInspected AuditAction = "memory.subject_inspected"
	// AuditActionMemoryItemConfirmed 记录管理员确认待审核记忆。
	AuditActionMemoryItemConfirmed AuditAction = "memory.item_confirmed"
	// AuditActionMemoryItemRejected 记录管理员否决待审核记忆。
	AuditActionMemoryItemRejected AuditAction = "memory.item_rejected"
	// AuditActionMemorySubjectCleared 记录管理员清空主体记忆。
	AuditActionMemorySubjectCleared AuditAction = "memory.subject_cleared"
	// AuditActionMemorySubjectSettingsUpdated 记录管理员修改主体记忆开关。
	AuditActionMemorySubjectSettingsUpdated AuditAction = "memory.subject_settings_updated"

	// AuditActionMemberAdded fires when a tenant Owner / Admin adds a
	// new tenant_members row. The actor is the inviter; the target is
	// the invited user.
	AuditActionMemberAdded AuditAction = "rbac.member_added"
	// AuditActionMemberRemoved fires when an Owner / Admin removes a
	// tenant_members row. Distinct from MemberLeft so an audit reader
	// can tell "kicked out" from "left voluntarily".
	AuditActionMemberRemoved AuditAction = "rbac.member_removed"
	// AuditActionMemberRoleChanged fires for promote/demote operations.
	// The Details payload carries old_role and new_role.
	AuditActionMemberRoleChanged AuditAction = "rbac.member_role_changed"
	// AuditActionMemberLeft fires on POST /tenants/:id/leave — the
	// actor and target are the same user.
	AuditActionMemberLeft AuditAction = "rbac.member_left"
	// AuditActionAccessDenied fires when middleware/rbac.go's
	// RequireRole or RequireOwnershipOrRole rejects a request under
	// EnableRBAC=true. Subject to 1-minute sliding-window dedup so a
	// probing client cannot fill the table.
	AuditActionAccessDenied AuditAction = "rbac.access_denied"
	// AuditActionInvitationSent fires when an Owner issues a new
	// tenant invitation. Actor is the inviter, TargetUserID is the
	// invitee. Note: AuditActionMemberAdded only fires when the
	// invitee actually accepts and the tenant_members row is created.
	AuditActionInvitationSent AuditAction = "rbac.invitation_sent"
	// AuditActionInvitationAccepted fires when the invitee accepts a
	// pending invitation. Actor is the invitee (acting on their own
	// inbox); the matching rbac.member_added is emitted in the same
	// transaction.
	AuditActionInvitationAccepted AuditAction = "rbac.invitation_accepted"
	// AuditActionInvitationDeclined fires when the invitee rejects a
	// pending invitation. Actor and target are the same user.
	AuditActionInvitationDeclined AuditAction = "rbac.invitation_declined"
	// AuditActionInvitationRevoked fires when a tenant Owner cancels
	// a still-pending invitation before the invitee acts. Actor is
	// the Owner; target is the invitee.
	AuditActionInvitationRevoked AuditAction = "rbac.invitation_revoked"
	// AuditActionInvitationExpired fires when the lazy sweep transitions
	// an overdue pending row to expired. Actor is empty (system).
	AuditActionInvitationExpired AuditAction = "rbac.invitation_expired"

	// VectorStore lifecycle actions. Emitted by VectorStoreService.
	// Cover both env-store-derived (__env_*) and DB store create /
	// update / delete paths. Details payload identifies the store_id
	// and the changed key set; secret values (Password, APIKey,
	// connection_config encrypted blob) MUST NOT appear in details.

	// AuditActionVectorStoreCreated fires when a new VectorStore row
	// is committed to the DB (Phase 1 CRUD path). Actor is the tenant
	// user; resource is the VectorStore.
	AuditActionVectorStoreCreated AuditAction = "vector_store.created"
	// AuditActionVectorStoreUpdated fires on UPDATE of any VectorStore
	// mutable field. Details payload carries the changed key set
	// (never the secret values themselves — only the field names).
	AuditActionVectorStoreUpdated AuditAction = "vector_store.updated"
	// AuditActionVectorStoreDeleted fires when a VectorStore is
	// (soft-)deleted. Phase 2's delete guard already prevents deletion
	// of stores with bound KBs; the audit row records the actor and
	// the store_id for forensic traceability.
	AuditActionVectorStoreDeleted AuditAction = "vector_store.deleted"

	// OpenSearch-specific actions emitted by the driver shipped in
	// Phase 3. The OpenSearch index is a derived resource of the
	// VectorStore — these events capture cluster-side side effects
	// (PUT /<index>, DELETE /<index>, POST /_reindex) that operators
	// may need to correlate with VectorStore lifecycle events.

	// AuditActionOpenSearchIndexCreated fires when the OpenSearch
	// driver lazily creates a per-dimension index (the first time a
	// KB with a given embedding dim binds to the store). Details
	// payload: index name, alias name, dimension.
	AuditActionOpenSearchIndexCreated AuditAction = "opensearch.index_created"
	// AuditActionOpenSearchIndexDeleted fires when the OpenSearch
	// driver drops an index (e.g. cascade from VectorStore delete).
	AuditActionOpenSearchIndexDeleted AuditAction = "opensearch.index_deleted"
	// AuditActionOpenSearchReindexExecuted fires when CopyIndices
	// initiates a _reindex (sync or async). Details payload: source
	// KB id, target KB id, sync-or-async, doc count if known.
	AuditActionOpenSearchReindexExecuted AuditAction = "opensearch.reindex_executed"

	// AuditActionSystemSettingChanged fires when a SystemAdmin updates
	// a row in the platform-wide system_settings table via
	// PUT /api/v1/system/admin/settings/:key. Details payload carries
	// {key, value_type, old_value, new_value} — sensitive values are
	// redacted server-side before logging when is_secret=true (P3+;
	// for now no setting is marked secret). Audit rows always have
	// tenant_id=0 because the change is system-scope, not workspace-scoped.
	AuditActionSystemSettingChanged AuditAction = "system.setting_changed"

	// AuditActionSystemAdminPromoted fires when a SystemAdmin grants
	// system-administrator privileges to another user via
	// POST /api/v1/system/admin/promote. ActorUserID is the promoter,
	// TargetUserID is the user being promoted. Details payload carries
	// {target_email, target_username, idempotent} — `idempotent=true`
	// means the user was already a system admin and no row was written
	// (we still emit the row so probing the endpoint leaves a trail).
	// TenantID=0 because the change is system-scope.
	AuditActionSystemAdminPromoted AuditAction = "system.admin_promoted"
	// AuditActionSystemAdminRevoked fires when a SystemAdmin removes
	// system-administrator privileges from another user via
	// POST /api/v1/system/admin/revoke. Details payload carries
	// {target_email, target_username, changed} — `changed=false` covers
	// the idempotent path (target was already not an admin) so an audit
	// reader can distinguish a real revoke from a noop attempt.
	// TenantID=0 because the change is system-scope.
	AuditActionSystemAdminRevoked AuditAction = "system.admin_revoked"

	// AuditActionSystemUserPasswordReset fires when a SystemAdmin replaces
	// another user's local password. Details identify the target and record
	// session revocation, but never contain the old or new password.
	AuditActionSystemUserPasswordReset AuditAction = "system.user_password_reset"

	// AuditActionSystemUserCreated fires when a SystemAdmin provisions a
	// new local user via POST /api/v1/system/admin/users/create. Details
	// carry {target_email, target_username, password_generated, idempotent}
	// password_generated=true only on the create path, idempotent=true
	// marks a no-op hit on an already-existing identity.
	// TenantID=0 (system-scope).
	AuditActionSystemUserCreated   AuditAction = "system.user_created"
	AuditActionSystemAPIKeyCreated AuditAction = "system.api_key_created"
	AuditActionSystemAPIKeyRevoked AuditAction = "system.api_key_revoked"

	// AuditActionUserStorageQuotaUpdated fires when a SystemAdmin changes one
	// user's personal storage cap (A36③). Details carry old/new quota and the
	// current used_bytes; the action never modifies content. TenantID=0
	// (system-scope), TargetUserID identifies the affected user.
	AuditActionUserStorageQuotaUpdated AuditAction = "user.storage_quota_updated"

	// Runtime queue mutations are privileged SystemAdmin actions. Retrying an
	// archived task can repeat its original side effects; deleting one removes
	// the Redis failure record. Both must leave a platform audit trail.
	AuditActionSystemQueueTaskRetried   AuditAction = "system.queue_task_retried"
	AuditActionSystemQueueTaskDeleted   AuditAction = "system.queue_task_deleted"
	AuditActionSystemQueueTaskRunNow    AuditAction = "system.queue_task_run_now"
	AuditActionSystemQueueTaskCancelled AuditAction = "system.queue_task_cancelled"
	// AuditActionSystemQueueArchivedPurged fires when an operator clears every
	// archived (finally-failed) task in one queue in a single action. The
	// detail payload records the queue and how many records were removed.
	AuditActionSystemQueueArchivedPurged AuditAction = "system.queue_archived_purged"

	// Knowledge-base activity actions. These rows use scope_type=knowledge_base
	// and scope_id=<kb id>; TargetType/TargetID identify the concrete child
	// resource when the operation is about a document, tag, data source, or share.
	AuditActionKBCreated        AuditAction = "kb.created"
	AuditActionKBUpdated        AuditAction = "kb.updated"
	AuditActionKBDeleted        AuditAction = "kb.deleted"
	AuditActionKBDuplicated     AuditAction = "kb.duplicated"
	AuditActionKBCloneStarted   AuditAction = "kb.clone_started"
	AuditActionKBCloneCompleted AuditAction = "kb.clone_completed"
	AuditActionKBCloneFailed    AuditAction = "kb.clone_failed"

	AuditActionKnowledgeCreated        AuditAction = "knowledge.created"
	AuditActionKnowledgeUpdated        AuditAction = "knowledge.updated"
	AuditActionKnowledgeDeleted        AuditAction = "knowledge.deleted"
	AuditActionKnowledgeBatchDeleted   AuditAction = "knowledge.batch_deleted"
	AuditActionKnowledgeReparseStarted AuditAction = "knowledge.reparse_started"
	AuditActionKnowledgeParseCanceled  AuditAction = "knowledge.parse_canceled"
	AuditActionKnowledgeMoveStarted    AuditAction = "knowledge.move_started"
	AuditActionKnowledgeMoveCompleted  AuditAction = "knowledge.move_completed"
	AuditActionKnowledgeMoveFailed     AuditAction = "knowledge.move_failed"

	AuditActionTagCreated AuditAction = "tag.created"
	AuditActionTagUpdated AuditAction = "tag.updated"
	AuditActionTagDeleted AuditAction = "tag.deleted"

	AuditActionDataSourceCreated       AuditAction = "datasource.created"
	AuditActionDataSourceUpdated       AuditAction = "datasource.updated"
	AuditActionDataSourceDeleted       AuditAction = "datasource.deleted"
	AuditActionDataSourceSyncStarted   AuditAction = "datasource.sync_started"
	AuditActionDataSourceSyncCompleted AuditAction = "datasource.sync_completed"
	AuditActionDataSourceSyncFailed    AuditAction = "datasource.sync_failed"
	AuditActionDataSourcePaused        AuditAction = "datasource.paused"
	AuditActionDataSourceResumed       AuditAction = "datasource.resumed"

	AuditActionKBShareAdded             AuditAction = "kb.share_added"
	AuditActionKBSharePermissionChanged AuditAction = "kb.share_permission_changed"
	AuditActionKBShareRemoved           AuditAction = "kb.share_removed"
	// AuditActionKBShareDenied 共享请求被服务层拒绝（A31：个人库禁止任何形式
	// 共享）。落审计是为了让被拒尝试可追查，而不是只依赖前端隐藏入口。
	AuditActionKBShareDenied AuditAction = "kb.share_denied"
	// AuditActionKBSharePermissionForced 企业库共享权限被强制改写（A32③：
	// 企业库共享只能是 viewer，任意 editor/admin 输入一律降为只读）。
	AuditActionKBSharePermissionForced AuditAction = "kb.share_permission_forced"

	// 阶段 1d（任务61/A54、A52 冻结审计联动）：组织架构操作落审计。
	AuditActionDepartmentDisabled     AuditAction = "department.disabled"
	AuditActionDepartmentEnabled      AuditAction = "department.enabled"
	AuditActionDepartmentManagerSet   AuditAction = "department.manager_set"
	AuditActionDepartmentManagerUnset AuditAction = "department.manager_unset"
	AuditActionJoinRequestApproved    AuditAction = "department.join_request_approved"
	AuditActionJoinRequestRejected    AuditAction = "department.join_request_rejected"
	// 阶段 7a（任务184/185）：部门空间、品牌、岗位与 AI 工位配置审计。
	AuditActionDepartmentUpdated    AuditAction = "department.updated"
	AuditActionMemberProfileUpdated AuditAction = "member.profile_updated"
	AuditActionOfficeBrandUpdated   AuditAction = "office.brand_updated"
	AuditActionOfficeAISeatUpdated  AuditAction = "office.ai_seat_updated"

	// 阶段 1d（任务63/64，A56/A57/A58）：借调与分享授权落审计。
	AuditActionKBBorrowRequested AuditAction = "kb.borrow_requested"
	AuditActionKBGrantExpired    AuditAction = "kb.grant_expired"
	AuditActionKBBorrowApproved  AuditAction = "kb.borrow_approved"
	AuditActionKBBorrowRejected  AuditAction = "kb.borrow_rejected"
	AuditActionKBGrantAssigned   AuditAction = "kb.grant_assigned"
	AuditActionKBGrantRevoked    AuditAction = "kb.grant_revoked"

	AuditActionWikiContentChanged AuditAction = "wiki.content_changed"

	// 阶段 1d（任务83/A64⑦）：模型「设为默认」落审计。
	// 默认模型决定全公司问答/检索用哪个模型，属于公司级配置变更，
	// 必须能回答「谁在什么时候把哪个模型设成了哪类默认」。
	// Details: {model_name, model_type, purposes, is_default}。
	AuditActionModelDefaultChanged AuditAction = "model.default_changed"

	AuditActionFAQImportStarted   AuditAction = "faq.import_started"
	AuditActionFAQImportCompleted AuditAction = "faq.import_completed"
	AuditActionFAQImportFailed    AuditAction = "faq.import_failed"

	// 任务156/A82：知识质量运营闭环——点踩一键转 FAQ。
	// Details: {feedback_id, source_rating, source_reason, knowledge_base, question_len}。
	// 只记元数据：问题原文已在 message_feedback 里，审计表不复制正文。
	AuditActionFeedbackPromoteFAQ AuditAction = "feedback.promote_faq"

	// 企业平台场景事件（tasks.md 任务20 / A10）。
	//
	// 上游的审计动作覆盖「管理类」变更（RBAC、知识库、配置、数据源），
	// 但设计文档要求的问答 / 检索 / 工具调用 / 授权四类**当时没有任何记录点**。
	// 这四类补齐后，A10 的「事件清单逐类产生记录」才成立。
	//
	// 写入纪律：只记结构化元数据（谁、在哪个 KB/会话、命中多少、耗时），
	// **绝不落问题原文与回答正文** —— 审计要能回答"谁在什么时候动了什么"，
	// 不该成为第二份聊天记录副本。正文取证走会话导出（有独立权限）。

	// AuditActionQAAnswered 一次知识问答完成（成功或失败都记，Outcome 区分）。
	// Details: {session_id, retrieval_hit_count, model}。
	AuditActionQAAnswered AuditAction = "qa.answered"
	// AuditActionRetrievalPerformed 一次知识库检索。
	// Details: {kb_count, hit_count, top_score}。命中 0 条同样记录（排障需要）。
	AuditActionRetrievalPerformed AuditAction = "retrieval.performed"
	// AuditActionToolInvoked 一次 agent 工具调用。
	// Details: {tool, tier, outcome}。tier=read/write 便于事后核对只读约束。
	AuditActionToolInvoked AuditAction = "tool.invoked"
	// AuditActionMCPEndpointToolInvoked records an inbound call made through a published MCP endpoint.
	AuditActionMCPEndpointToolInvoked AuditAction = "mcp.endpoint_tool_invoked"
	// AuditActionToolRetry 任务87/A45：工具失败单轮修正的重试台账事件。
	// Details: {tool, attempt, refused, error}。refused=true 表示该次调用未触达
	// 工具（超限或非重试类封锁）；attempt 是同一「工具+参数」在本轮的次数。
	AuditActionToolRetry AuditAction = "tool.retry"
	// AuditActionAgentInputFiltered 任务44/A40：agent 模式用户输入命中注入
	// 话术被拦截。Details: {rule_id, matched, excerpt, session_id}。
	// 拦截率 = 本事件数 / qa 尝试数；误杀率靠运维抽检误拦的正常提问。
	AuditActionAgentInputFiltered AuditAction = "security.agent_input_filtered"
	// AuditActionAgentOutputGuardHit 任务47/A44：答案落库前命中敏感模式。
	// Details: {kinds, hits, mode, masked, message_id}。mode=record 时只记
	// 不拦（观察期），mode=mask 时已脱敏。误杀率按 kinds 分布抽检。
	AuditActionAgentOutputGuardHit AuditAction = "security.agent_output_guard_hit"
	// AuditActionAgentToolWhitelist 任务45/A41：工具白名单触发。
	// record 模式：Details.would_block 列出「会拦哪些工具」（outcome=success）；
	// enforce 模式：已从注册表裁剪（outcome=denied）。
	// 运维靠本事件的 would_block 观察期统计，再决定切 enforce。
	AuditActionAgentToolWhitelist AuditAction = "security.agent_tool_whitelist"
	// AuditActionAgentConfirmRisky 任务46/A42：敏感操作二次确认的结论。
	// Details: {tool, category, approved, reason, session_id}。
	// approved=false 即用户拒绝，本轮起整个敏感写域被锁。
	AuditActionAgentConfirmRisky AuditAction = "security.agent_confirm_risky"
	// AuditActionKBAccessGranted 跨部门/跨层级知识库访问被批准后实际读取。
	// ScopeType=knowledge_base, ScopeID=kb_id；TargetUserID=申请人。
	AuditActionKBAccessGranted AuditAction = "kb.access_granted"

	// 外部数据源管理与查询（阶段3）。
	// 这些事件的作用：客户 OA 是生产系统，任何接入/改配置/查询都要能追溯到人。
	// 注意：审计只记 host/库名/表名/行数/成败，**不记密码、不记查询结果**。
	AuditActionExternalDBCreated       AuditAction = "externaldb.created"
	AuditActionExternalDBUpdated       AuditAction = "externaldb.updated"
	AuditActionExternalDBDeleted       AuditAction = "externaldb.deleted"
	AuditActionExternalDBTested        AuditAction = "externaldb.tested"
	AuditActionExternalDBEnabled       AuditAction = "externaldb.enabled"
	AuditActionExternalDBDisabled      AuditAction = "externaldb.disabled"
	AuditActionExternalDBSchemaScanned AuditAction = "externaldb.schema_scanned"
	// AuditActionExternalDBQuery 一次外部库查询（追问时可追溯到表与行数）。
	AuditActionExternalDBQuery AuditAction = "externaldb.query"
	// AuditActionExternalDBQueryFailed 查询失败或被静态检查拒绝。
	AuditActionExternalDBQueryFailed AuditAction = "externaldb.query_failed"

	// 流程自动化（阶段3 任务41-43 / A27）。
	// 一次定时执行一条：状态、数据源、表、行数、耗时、阈值是否满足。
	// 不记结果行内容，也不记 webhook 地址（地址里带 token）。
	AuditActionAutomationRun  AuditAction = "automation.run"
	AuditActionAutomationPush AuditAction = "automation.push"

	// 文档工作流（阶段2）：起草/提交/审批/发布。审批动作必须能追到人，
	// 「未审不得下发」才有可核查的证据链。
	AuditActionDocWorkflowCreated AuditAction = "doc.workflow_created"
	AuditActionDocDraftGenerated  AuditAction = "doc.draft_generated"
	AuditActionDocSubmitted       AuditAction = "doc.submitted"
	AuditActionDocApproved        AuditAction = "doc.approved"
	AuditActionDocRejected        AuditAction = "doc.rejected"
	AuditActionDocPublished       AuditAction = "doc.published"
	// AuditActionDocExported 记录每一次「已审批正文被取走」（任务127 返工）：
	// 谁在什么时候导出了哪一版是审计链的最后一环——缺这一条，就无法证明
	// 批过的稿子只在审批范围内流转。
	AuditActionDocExported AuditAction = "doc.exported"

	// 营销工具组（阶段2）：提示词增强与出图。
	// 审计只记渠道/尺寸/模型/长度，不记提示词与品牌规范原文（可能含业务信息）。
	AuditActionMarketingPromptEnhanced AuditAction = "marketing.prompt_enhanced"
	AuditActionMarketingImageGenerated AuditAction = "marketing.image_generated"

	// 登录审计（账号系统 P2）。
	// 此前只有 RBAC 拒绝有审计，登录本身（成功/失败）没有任何记录：
	// 出事时无法回答"谁在什么时候从哪里登录过"。
	// 不记密码、不记 token；失败原因只记分类（no_such_user/bad_password）。
	// 登录失败时还没有工作区上下文，TenantID 记 0（属于系统身份层面）。
	AuditActionLoginSucceeded AuditAction = "auth.login_succeeded"
	AuditActionLoginFailed    AuditAction = "auth.login_failed"

	// 外部账号绑定（任务132）：严格 1 对 1 绑定与解绑审计。
	AuditActionIdentityBound   AuditAction = "identity.bound"
	AuditActionIdentityUnbound AuditAction = "identity.unbound"

	// FinOps 月度预算配额变更审计（任务155/A81）：Details 必含 before / after / operator_user_id。
	AuditActionBudgetQuotaCreated AuditAction = "finops.budget_quota_created"
	AuditActionBudgetQuotaUpdated AuditAction = "finops.budget_quota_updated"
	AuditActionBudgetQuotaDeleted AuditAction = "finops.budget_quota_deleted"

	// 人员离职冻结与跨部门调岗审计（任务157/A83）。
	AuditActionMemberOffboarded            AuditAction = "org.member_offboarded"
	AuditActionMemberDepartmentTransferred AuditAction = "org.member_department_transferred"

	// 审计安全导出与保留清理审计（任务158/A84）。
	AuditActionAuditExported AuditAction = "audit.exported"
	AuditActionAuditPurged   AuditAction = "audit.purged"

	// IM 交互式审批卡片回调处理审计（任务159/A85）。
	AuditActionIMApprovalCardActed AuditAction = "im.approval_card_acted"

	// 阶段 7c（任务188/A99）：三端 IM 统一单点登录的安全事件。
	//
	// AuditActionSSODeniedInactive 记录"已离职/已冻结账号持有效 IM 授权码
	// 仍被拒绝签发 token"。这条是安全红线（requirements R5.2）的可核验形式：
	// 没有它就无法回答"上周那个离职员工有没有试过用 IM 登录进来"。
	// Details: {provider, reason, user_id}；不记授权码、不记 token。
	AuditActionSSODeniedInactive AuditAction = "auth.sso_denied_inactive"

	// 阶段 7c（任务189/A100）：三端 IM 通讯录单向同步。
	//
	// AuditActionIMSyncUserOffboarded 记录"IM 侧离职 → 平台账号即时停用并
	// 吊销旧 JWT"。Details: {reason}；reason 形如 `im_sync:feishu`，
	// 便于按渠道统计"这次同步停用了多少人"。
	AuditActionIMSyncUserOffboarded AuditAction = "im_sync.user_offboarded"
	// AuditActionIMSyncTriggered 记录公司管理员手动触发一次同步。
	// Details: {provider, trigger:"manual"}；不记凭据、不记同步内容。
	AuditActionIMSyncTriggered AuditAction = "im_sync.triggered"

	// 阶段 11a（任务204/A110）：IM 机器人渠道零信任身份门禁拒绝审计。
	// Details: {platform, channel_id, external_user_id, reason}；绝不记录消息正文。
	AuditActionIMAccessDenied AuditAction = "im.access_denied"
)

// AuditOutcome separates asynchronous acceptance from terminal business
// results and middleware-level rejections. The UI can therefore avoid
// presenting a queued operation as already completed.
type AuditOutcome string

const (
	AuditOutcomeSuccess AuditOutcome = "success"
	// Accepted means the durable request was created and asynchronous work was
	// submitted, but the background operation has not reached a terminal state.
	AuditOutcomeAccepted    AuditOutcome = "accepted"
	AuditOutcomeDenied      AuditOutcome = "denied"
	AuditOutcomeFailed      AuditOutcome = "failed"
	AuditOutcomePartial     AuditOutcome = "partial"
	AuditOutcomeCanceled    AuditOutcome = "canceled"
	AuditOutcomeRateLimited AuditOutcome = "rate_limited"
)

// AuditLog is a single immutable audit event. The schema is intentionally
// generic: PR 6 wires only RBAC events, but TargetType / TargetID /
// Details are set up to absorb KB / agent / datasource events in
// follow-up PRs without another migration. Knowledge-base task events use a
// bounded convention inside Details: task_id, trigger, processing_status,
// source/target ids, aggregate counts, and operation-specific mode/attempt.
//
// Rows are append-only — no UpdatedAt, no soft-delete column. The
// monotonic ID acts as both primary key and pagination cursor (newest-
// first is `WHERE id < AfterID ORDER BY id DESC`).
type AuditLog struct {
	ID            uint64       `json:"id"             gorm:"primaryKey;autoIncrement;index:idx_audit_logs_tenant_scope_desc,priority:4,sort:desc" extensions:"x-agent=event_id"`
	TenantID      uint64       `json:"tenant_id"      gorm:"not null;index:idx_audit_logs_tenant_id_desc,priority:1;index:idx_audit_logs_tenant_action,priority:1;index:idx_audit_logs_tenant_scope_desc,priority:1"`
	ActorUserID   string       `json:"actor_user_id"  gorm:"type:varchar(64);default:'';index:idx_audit_logs_actor"`
	ActorRole     string       `json:"actor_role"     gorm:"type:varchar(32);default:''" extensions:"x-agent"`
	Action        AuditAction  `json:"action"         gorm:"type:varchar(64);not null;index:idx_audit_logs_tenant_action,priority:2" extensions:"x-agent"`
	ScopeType     string       `json:"scope_type"     gorm:"type:varchar(32);default:'';index:idx_audit_logs_tenant_scope_desc,priority:2"`
	ScopeID       string       `json:"scope_id"       gorm:"type:varchar(64);default:'';index:idx_audit_logs_tenant_scope_desc,priority:3"`
	TargetType    string       `json:"target_type"    gorm:"type:varchar(32);default:''" extensions:"x-agent"`
	TargetID      string       `json:"target_id"      gorm:"type:varchar(64);default:''"`
	TargetUserID  string       `json:"target_user_id" gorm:"type:varchar(36);default:''"`
	RequestPath   string       `json:"request_path"   gorm:"type:varchar(512);default:''"`
	RequestMethod string       `json:"request_method" gorm:"type:varchar(16);default:''"`
	Outcome       AuditOutcome `json:"outcome"        gorm:"type:varchar(16);default:success" extensions:"x-agent"`
	Details       JSON         `json:"details"        gorm:"type:jsonb;default:'{}'" extensions:"x-agent,x-agent-keys=title|trigger|via|processing_status"`
	CreatedAt     time.Time    `json:"created_at"     gorm:"index:idx_audit_logs_tenant_id_desc,priority:2,sort:desc" extensions:"x-agent"`
}

// TableName pins the table name even if a future GORM convention
// pluralisation refactor would otherwise rename it.
func (AuditLog) TableName() string { return "audit_logs" }
