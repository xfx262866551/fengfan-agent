import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { departmentMembersToCompanyMembers } from './departmentMembers.ts'
import type { TenantMember } from '../../api/tenant/members.ts'

const member = (overrides: Partial<TenantMember> = {}): TenantMember => ({
  user_id: 'u1',
  username: '张三',
  email: 'zhang@example.com',
  role: 'contributor',
  status: 'active',
  joined_at: '2026-01-01T00:00:00Z',
  job_title: '工程师',
  job_category: 'engineering',
  seat_index: 12,
  ...overrides,
})

test('department member mapping binds current tenant and department and preserves profile fields', () => {
  const mapped = departmentMembersToCompanyMembers([member()], 42, '研发部')
  assert.deepEqual(mapped, [{
    user_id: 'u1',
    username: '张三',
    email: 'zhang@example.com',
    role: 'contributor',
    department_id: 42,
    department_name: '研发部',
    job_title: '工程师',
    job_category: 'engineering',
    seat_index: 12,
  }])
})

test('Departments uses tenant members for department admins and preserves the company-admin path', () => {
  const source = readFileSync(new URL('./Departments.vue', import.meta.url), 'utf8')
  assert.match(source, /if \(isCompanyAdmin\.value\)[\s\S]*?listCompanyMembers\(\)/)
  assert.match(source, /if \(isDepartmentAdmin\.value && tenantId\.value > 0\)[\s\S]*?fetchAllTenantMembers\(tenantId\.value\)/)
  assert.match(source, /departmentMembersToCompanyMembers\(members, tenantId\.value, departmentName\)/)
})

test('department member mapping excludes inactive memberships', () => {
  const mapped = departmentMembersToCompanyMembers([
    member(),
    member({ user_id: 'u2', status: 'suspended' }),
    member({ user_id: 'u3', status: 'invited' }),
  ], 42, '研发部')
  assert.deepEqual(mapped.map((item) => item.user_id), ['u1'])
})
