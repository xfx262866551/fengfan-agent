import {
  AUDIT_ACTION_I18N_ROOTS,
  KB_ACTIVITY_DETAIL_VALUES,
  KB_ACTIVITY_I18N_ROOTS,
  KB_ACTIVITY_OUTCOMES,
  REGISTERED_AUDIT_ACTION_ENTRIES,
} from './auditActionRegistry.ts'

/**
 * Canonical English labels for audit / KB-activity runtime keys.
 * Used when locale files or git history lack a registered key during prune/regenerate.
 */
const TENANT_MEMBER_AUDIT_ACTION_LABELS_EN: Record<string, string> = {
  'qa.answered': 'Knowledge question answered',
  'retrieval.performed': 'Knowledge search performed',
  'tool.invoked': 'Agent tool invoked',
  'tool.retry': 'Agent tool retry',
  'mcp.tool_invoked': 'MCP tool invoked',
  'mcp.endpoint_tool_invoked': 'MCP endpoint tool invoked',
  'security.agent_input_filtered': 'Agent input filtered',
  'security.agent_output_guard_hit': 'Sensitive output detected',
  'security.agent_confirm_risky': 'Sensitive action confirmation',
  'kb.access_granted': 'Knowledge base access granted',
  'externaldb.created': 'External data source created',
  'externaldb.updated': 'External data source updated',
  'externaldb.deleted': 'External data source deleted',
  'externaldb.tested': 'External data source tested',
  'externaldb.enabled': 'External data source enabled',
  'externaldb.disabled': 'External data source disabled',
  'externaldb.schema_scanned': 'External data source schema scanned',
  'externaldb.query': 'External database queried',
  'externaldb.query_failed': 'External database query failed',
  'automation.run': 'Automation run',
  'automation.push': 'Automation notification sent',
  'marketing.prompt_enhanced': 'Marketing prompt enhanced',
  'marketing.image_generated': 'Marketing image generated',
  'model.default_changed': 'Default model changed',
  'auth.login_succeeded': 'Login succeeded',
  'auth.login_failed': 'Login failed',
  'auth.sso_denied_inactive': 'Inactive account sign-in denied',
  'im_sync.user_offboarded': 'User offboarded from directory sync',
  'im_sync.triggered': 'Directory sync triggered',
  'im.access_denied': 'IM access denied',
  'rbac.member_added': 'Member added',
  'rbac.member_removed': 'Member removed',
  'rbac.member_role_changed': 'Role changed',
  'rbac.member_left': 'Member left',
  'rbac.access_denied': 'Access denied',
  'rbac.invitation_sent': 'Invitation sent',
  'rbac.invitation_accepted': 'Invitation accepted',
  'rbac.invitation_declined': 'Invitation declined',
  'rbac.invitation_revoked': 'Invitation revoked',
  'rbac.invitation_expired': 'Invitation expired',
  'identity.bound': 'External account bound',
  'identity.unbound': 'External account unbound',
  'finops.budget_quota_created': 'Budget quota created',
  'finops.budget_quota_updated': 'Budget quota updated',
  'finops.budget_quota_deleted': 'Budget quota deleted',
  'org.member_offboarded': 'Member offboarded',
  'org.member_department_transferred': 'Member transferred department',
  'department.join_request_approved': 'Department join request approved',
  'department.join_request_rejected': 'Department join request rejected',
  'department.disabled': 'Department disabled',
  'department.enabled': 'Department enabled',
  'department.updated': 'Department updated',
  'member.profile_updated': 'Member profile updated',
  'office.brand_updated': 'Company brand updated',
  'office.ai_seat_updated': 'AI seat configuration updated',
  'department.manager_set': 'Department manager assigned',
  'department.manager_unset': 'Department manager removed',
  'security.agent_tool_whitelist': 'Agent tool whitelist updated',
  'audit.exported': 'Audit log exported',
  'audit.purged': 'Audit log purged',
  'im.approval_card_acted': 'IM approval card acted',
}

const SYSTEM_GLOBAL_AUDIT_ACTION_LABELS_EN: Record<string, string> = {
  'system.setting_changed': 'System setting changed',
  'system.admin_promoted': 'System admin granted',
  'system.api_key_created': 'Platform API key created',
  'system.api_key_revoked': 'Platform API key revoked',
  'system.admin_revoked': 'System admin revoked',
  'system.user_password_reset': 'User password reset',
  'system.user_created': 'User created',
  'system.queue_task_retried': 'Failed task run again',
  'system.queue_task_deleted': 'Failed task record cleared',
  'system.queue_task_run_now': 'Queue task run now',
  'system.queue_task_cancelled': 'Queue task cancelled',
  'system.queue_archived_purged': 'All failed tasks cleared',
  'audit.exported': 'Audit log exported',
  'audit.purged': 'Audit log purged',
}

const KB_ACTIVITY_ACTION_LABELS_EN: Record<string, string> = {
  'kb.created': 'Knowledge base created',
  'kb.updated': 'Knowledge base updated',
  'kb.deleted': 'Knowledge base deleted',
  'kb.duplicated': 'Knowledge base duplicated',
  'kb.clone_started': 'Clone started',
  'kb.clone_completed': 'Clone completed',
  'kb.clone_failed': 'Clone failed',
  'knowledge.created': 'Knowledge added',
  'knowledge.updated': 'Knowledge updated',
  'knowledge.deleted': 'Knowledge deleted',
  'knowledge.batch_deleted': 'Knowledge batch deleted',
  'knowledge.reparse_started': 'Reparse started',
  'knowledge.parse_canceled': 'Parsing canceled',
  'knowledge.move_started': 'Knowledge move started',
  'knowledge.move_completed': 'Knowledge move completed',
  'knowledge.move_failed': 'Knowledge move failed',
  'tag.created': 'Tag created',
  'tag.updated': 'Tag updated',
  'tag.deleted': 'Tag deleted',
  'feedback.promote_faq': 'Promoted feedback to FAQ',
  'datasource.created': 'Data source created',
  'datasource.updated': 'Data source updated',
  'datasource.deleted': 'Data source deleted',
  'datasource.sync_started': 'Data source sync started',
  'datasource.sync_completed': 'Data source sync completed',
  'datasource.sync_failed': 'Data source sync failed',
  'datasource.paused': 'Data source paused',
  'datasource.resumed': 'Data source resumed',
  'kb.share_added': 'Share added',
  'kb.share_permission_changed': 'Share permission changed',
  'kb.share_permission_forced': 'Share permission forced to read-only',
  'kb.share_removed': 'Share removed',
  'wiki.content_changed': 'Wiki content changed',
  'faq.import_started': 'FAQ import started',
  'faq.import_completed': 'FAQ import completed',
  'faq.import_failed': 'FAQ import failed',
}

const KB_ACTIVITY_OUTCOME_LABELS_EN: Record<string, string> = {
  accepted: 'Accepted',
  success: 'Success',
  failed: 'Failed',
  partial: 'Partial',
  canceled: 'Canceled',
  denied: 'Denied',
}

const KB_ACTIVITY_DETAIL_VALUE_LABELS_EN: Record<string, string> = {
  user: 'User initiated',
  manual: 'Manual',
  schedule: 'Scheduled',
  system: 'System',
  pending: 'Pending',
  completed: 'Completed',
  partial: 'Partially completed',
  canceled: 'Canceled',
  failed: 'Failed',
  enqueue: 'Task submission',
  reuse_vectors: 'Reuse vectors',
  reparse: 'Reparse',
  viewer: 'Read-only',
  editor: 'Can edit',
  admin: 'Manage',
  append: 'Append',
  replace: 'Replace',
}

// 文档工作流审计事件（任务127 返工）：与 internal/types/audit_log.go 的
// AuditActionDoc* 常量对齐，是六个语言包缺键时的英文兜底。
const DOC_WORKFLOW_AUDIT_ACTION_LABELS_EN: Record<string, string> = {
  'doc.workflow_created': 'Document created',
  'doc.draft_generated': 'AI draft generated',
  'doc.submitted': 'Document submitted for review',
  'doc.approved': 'Document approved',
  'doc.rejected': 'Document rejected',
  'doc.published': 'Document published',
  'doc.exported': 'Document exported',
}

function flattenBag(root: string, labels: Record<string, string>): Record<string, string> {
  const flat: Record<string, string> = {}
  for (const [key, value] of Object.entries(labels)) {
    flat[`${root}.${key}`] = value
  }
  return flat
}

export const AUDIT_ACTION_LOCALE_DEFAULTS: Readonly<Record<string, string>> = {
  ...flattenBag(AUDIT_ACTION_I18N_ROOTS.tenantMember, TENANT_MEMBER_AUDIT_ACTION_LABELS_EN),
  ...flattenBag(AUDIT_ACTION_I18N_ROOTS.systemGlobal, SYSTEM_GLOBAL_AUDIT_ACTION_LABELS_EN),
  ...flattenBag(AUDIT_ACTION_I18N_ROOTS.kbActivity, KB_ACTIVITY_ACTION_LABELS_EN),
  ...flattenBag(AUDIT_ACTION_I18N_ROOTS.docWorkflow, DOC_WORKFLOW_AUDIT_ACTION_LABELS_EN),
  ...flattenBag(KB_ACTIVITY_I18N_ROOTS.outcomes, KB_ACTIVITY_OUTCOME_LABELS_EN),
  ...flattenBag(KB_ACTIVITY_I18N_ROOTS.detailValues, KB_ACTIVITY_DETAIL_VALUE_LABELS_EN),
}

export function getAuditActionLocaleDefault(path: string): string | undefined {
  return AUDIT_ACTION_LOCALE_DEFAULTS[path]
}

/** Verify registry lists and baked-in English defaults stay aligned. */
export function findAuditActionDefaultRegistryMismatches(): string[] {
  const failures: string[] = []

  for (const { root, actions } of REGISTERED_AUDIT_ACTION_ENTRIES) {
    for (const action of actions) {
      const path = `${root}.${action}`
      if (!AUDIT_ACTION_LOCALE_DEFAULTS[path]) failures.push(`missing default for ${path}`)
    }
  }
  for (const outcome of KB_ACTIVITY_OUTCOMES) {
    const path = `${KB_ACTIVITY_I18N_ROOTS.outcomes}.${outcome}`
    if (!AUDIT_ACTION_LOCALE_DEFAULTS[path]) failures.push(`missing default for ${path}`)
  }
  for (const value of KB_ACTIVITY_DETAIL_VALUES) {
    const path = `${KB_ACTIVITY_I18N_ROOTS.detailValues}.${value}`
    if (!AUDIT_ACTION_LOCALE_DEFAULTS[path]) failures.push(`missing default for ${path}`)
  }

  return failures
}
