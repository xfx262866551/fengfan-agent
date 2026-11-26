import assert from 'node:assert/strict'
import test, { type TestContext } from 'node:test'
import { ref } from 'vue'
import { createI18n } from 'vue-i18n'
import { auditActionLabel } from '../../i18n/auditActionLabel.ts'
import * as auditActionRegistry from '../../i18n/auditActionRegistry.ts'
import zhCN from '../../i18n/locales/zh-CN.ts'
import { fixture, flush } from '../../test-utils/vueFixture.ts'

test('SystemAuditLog translates tenant-scope audit actions and extended outcomes', async (t: TestContext) => {
  const f = fixture(t)
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': zhCN },
  })

  const { vm, close } = f.component(new URL('./SystemAuditLog.vue', import.meta.url), {
    'vue-i18n': {
      useI18n: () => ({
        t: i18n.global.t,
        tm: i18n.global.tm,
        te: i18n.global.te,
        locale: ref('zh-CN'),
      }),
    },
    'vue-router': {
      useRoute: () => ({ path: '/platform/audit' }),
    },
    'tdesign-vue-next': {
      MessagePlugin: {
        success: () => {},
        error: () => {},
      },
    },
    '@/components/settings/SettingDrawer.vue': {
      default: { template: '<div />' },
    },
    '@/i18n/auditActionRegistry': auditActionRegistry,
    '@/i18n/auditActionLabel': { auditActionLabel },
    '@/stores/auth': {
      useAuthStore: () => ({
        user: { id: 'adm-1', username: '管理员', email: 'adm@x.local' },
        effectiveTenantId: 1,
        currentTenantId: 1,
        isSystemAdmin: false,
        isCompanyAdmin: true,
      }),
    },
    '@/api/tenant/audit-log': {
      listAuditLog: async () => ({ success: true, data: [], next_cursor: 0 }),
      exportTenantAuditLog: async () => new Blob(),
      purgeTenantAuditLog: async () => ({ success: true, data: { retention_days: 90, deleted_count: 0 } }),
    },
    '@/api/system': {
      listSystemAuditLog: async () => ({ success: true, data: [], next_cursor: 0 }),
      exportSystemAuditLog: async () => new Blob(),
      purgeSystemAuditLog: async () => ({ success: true, data: { retention_days: 90, deleted_count: 0 } }),
    },
  })

  await flush()
  assert.equal((vm as any).auditScope, 'tenant')
  assert.equal((vm as any).formatAuditAction('org.member_offboarded'), '员工离职冻结')
  assert.equal((vm as any).formatAuditAction('department.join_request_approved'), '批准入部申请')
  assert.equal((vm as any).formatAuditAction('security.agent_tool_whitelist'), '更新智能体工具白名单')
  assert.equal((vm as any).formatAuditAction('audit.exported'), '导出审计日志')
  assert.equal((vm as any).formatAuditAction('rbac.member_added'), '新增成员')
  assert.equal((vm as any).formatAuditAction('system.setting_changed'), '系统设置变更')
  assert.equal((vm as any).formatAuditOutcome('failed'), '失败')
  assert.equal((vm as any).formatAuditOutcome('accepted'), '已受理')
  close()
})
