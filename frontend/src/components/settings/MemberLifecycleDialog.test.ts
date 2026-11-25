import assert from 'node:assert/strict'
import test, { type TestContext } from 'node:test'
import { ref } from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture.ts'

async function mountLifecycleDialog(
  t: TestContext,
  mode: 'offboard' | 'transfer',
  apiOverrides: {
    offboard?: (userId: string, payload: any) => Promise<any>
    transfer?: (userId: string, payload: any) => Promise<any>
  } = {},
) {
  const f = fixture(t)
  const calls: Array<{ kind: string; userId: string; payload: any }> = []
  const emitted: Array<{ event: string; value?: any }> = []
  const errors: string[] = []
  const successes: string[] = []

  const { vm, close } = f.component(new URL('./MemberLifecycleDialog.vue', import.meta.url), {
    'vue-i18n': { useI18n: () => ({ t: (k: string) => k, locale: ref('zh-CN') }) },
    'tdesign-vue-next': {
      MessagePlugin: {
        success: (m: string) => successes.push(m),
        error: (m: string) => errors.push(m),
        warning: (m: string) => errors.push(m),
      },
    },
    '@/api/organization/departments': {
      listCompanyMembers: async () => ({
        data: {
          members: [
            { user_id: 'emp-a', username: '离职员工A', email: 'a@x.local', department_id: 11, department_name: '研发部' },
            { user_id: 'mgr-b', username: '主管李四', email: 'b@x.local', department_id: 12, department_name: '市场部' },
          ],
        },
      }),
      listDepartments: async () => ({
        data: {
          departments: [
            { id: 11, name: '研发部', status: 'active', member_count: 2 },
            { id: 12, name: '市场部', status: 'active', member_count: 1 },
            { id: 13, name: '停用部门', status: 'disabled', member_count: 0 },
          ],
        },
      }),
      offboardCompanyMember: async (userId: string, payload: any) => {
        calls.push({ kind: 'offboard', userId, payload })
        if (apiOverrides.offboard) return apiOverrides.offboard(userId, payload)
        return { success: true, data: {} }
      },
      transferCompanyMemberDepartment: async (userId: string, payload: any) => {
        calls.push({ kind: 'transfer', userId, payload })
        if (apiOverrides.transfer) return apiOverrides.transfer(userId, payload)
        return { success: true, data: {} }
      },
    },
  }, {
    visible: true,
    mode,
    member: {
      user_id: 'emp-a',
      username: '离职员工A',
      email: 'a@x.local',
      department_id: 11,
      department_name: '研发部',
    },
    'onUpdate:visible': (v: boolean) => emitted.push({ event: 'update:visible', value: v }),
    onCompleted: () => emitted.push({ event: 'completed' }),
  })

  await flush()
  return { vm, close, calls, emitted, errors, successes }
}

test('offboard wizard excludes target employee from recipients and runs 2-step transfer', async (t) => {
  const h = await mountLifecycleDialog(t, 'offboard')
  assert.deepEqual(h.vm.recipientOptions.map((o: any) => o.value), ['mgr-b'])
  assert.equal(h.vm.canProceed, false)

  h.vm.targetUserId = 'mgr-b'
  h.vm.reason = '离职交接'
  await flush()
  assert.equal(h.vm.canProceed, true)

  // Step 1 -> Step 2 (确认页)
  await h.vm.handlePrimaryClick()
  assert.equal(h.vm.step, 'confirm')
  assert.equal(h.calls.length, 0)

  // Step 2 -> 调用后端接口
  await h.vm.handlePrimaryClick()
  assert.equal(h.calls.length, 1)
  assert.deepEqual(JSON.parse(JSON.stringify(h.calls[0])), {
    kind: 'offboard',
    userId: 'emp-a',
    payload: {
      asset_strategy: 'transfer',
      target_user_id: 'mgr-b',
      reason: '离职交接',
    },
  })
  assert.ok(h.emitted.some((e) => e.event === 'completed'))
  h.close()
})

test('transfer wizard filters out current/disabled departments and defaults to revoking old grants', async (t) => {
  const h = await mountLifecycleDialog(t, 'transfer')
  assert.deepEqual(h.vm.departmentOptions.map((o: any) => o.value), [12])
  assert.equal(h.vm.keepOldDepartmentGrants, false)

  h.vm.targetDepartmentId = 12
  await h.vm.handlePrimaryClick()
  assert.equal(h.vm.step, 'confirm')
  await h.vm.handlePrimaryClick()

  assert.equal(h.calls.length, 1)
  assert.deepEqual(JSON.parse(JSON.stringify(h.calls[0])), {
    kind: 'transfer',
    userId: 'emp-a',
    payload: {
      target_department_id: 12,
      keep_old_department_grants: false,
      role: 'contributor',
      reason: '',
    },
  })
  h.close()
})
