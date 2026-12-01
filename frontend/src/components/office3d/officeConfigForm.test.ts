import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'

import type * as Form from './officeConfigForm'

// 用与 API 单测一致的隔离加载方式，避免 node 直接解析 Vite 的 @/ 别名。
const source = readFileSync(new URL('./officeConfigForm.ts', import.meta.url), 'utf8')
const compiled = ts.transpileModule(source, {
  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
}).outputText
const exports: Partial<typeof Form> = {}
runInNewContext(compiled, {
  exports,
  require(name: string) {
    if (name === '@/api/officeConfig') {
      return {
        OFFICE_AI_SEAT_LIMIT: 8,
        OFFICE_JOB_CATEGORIES: ['engineering', 'product', 'design', 'ops', 'sales', 'finance_hr', 'executive', 'general'],
        OFFICE_LOGO_MAX_BYTES: 2 * 1024 * 1024,
        OFFICE_LOGO_TYPES: ['image/png', 'image/jpeg', 'image/webp'],
        OFFICE_THEME_PRESETS: ['modern_blue', 'warm_wood', 'slate_minimal'],
      }
    }
    throw new Error(`Unexpected import: ${name}`)
  },
})
const {
  aiSeatSelection, eligibleSeatEntities, OFFICE_AI_SEAT_LIMIT,
  validateBrand, validateDepartmentSpace, validateLogo, validateMemberProfile,
} = exports as typeof Form

test('brand validation enforces slogan and hex/theme allowlists', () => {
  assert.equal(validateBrand({ slogan: 'x'.repeat(48), accent_color: '#aB09fF', theme_preset: 'warm_wood' }), '')
  assert.equal(validateBrand({ slogan: 'x'.repeat(49), accent_color: '#0052D9', theme_preset: 'modern_blue' }), 'sloganTooLong')
  assert.equal(validateBrand({ accent_color: 'red', theme_preset: 'modern_blue' }), 'invalidAccent')
  assert.equal(validateBrand({ accent_color: '#0052D9', theme_preset: 'svg' }), 'invalidTheme')
})

test('department space validation enforces name, floor 1..20 and nonnegative sort', () => {
  const valid = { name: '研发部', office_config: { zone_color: '#0052D9', floor_no: 20, sort_order: 0 } }
  assert.equal(validateDepartmentSpace(valid), '')
  assert.equal(validateDepartmentSpace({ ...valid, name: '' }), 'invalidName')
  assert.equal(validateDepartmentSpace({ ...valid, office_config: { ...valid.office_config, floor_no: 0 } }), 'invalidFloor')
  assert.equal(validateDepartmentSpace({ ...valid, office_config: { ...valid.office_config, floor_no: 21 } }), 'invalidFloor')
  assert.equal(validateDepartmentSpace({ ...valid, office_config: { ...valid.office_config, sort_order: -1 } }), 'invalidSortOrder')
})

test('profile and logo validation enforce the backend allowlists and limits', () => {
  const profile = { job_title: '', job_category: 'engineering', seat_index: 999 }
  assert.equal(validateMemberProfile(profile), '')
  assert.equal(validateMemberProfile({ ...profile, job_category: 'private' }), 'invalidJobCategory')
  assert.equal(validateMemberProfile({ ...profile, seat_index: 1000 }), 'invalidSeatIndex')
  assert.equal(validateLogo({ type: 'image/png', size: 2 * 1024 * 1024 }), '')
  assert.equal(validateLogo({ type: 'image/svg+xml', size: 20 }), 'invalidLogoType')
  assert.equal(validateLogo({ type: 'image/webp', size: 2 * 1024 * 1024 + 1 }), 'logoTooLarge')
})

test('AI seat UI excludes private agents and disabled automations before selection', () => {
  const eligible = eligibleSeatEntities({
    agents: [{ visibility: 'department' }, { visibility: 'private' }, {}],
    automations: [{ status: 'active' }, { status: 'disabled' }, {}],
  })
  assert.deepEqual(eligible.agents, [{ visibility: 'department' }, {}])
  assert.deepEqual(eligible.automations, [{ status: 'active' }, {}])
  assert.equal(OFFICE_AI_SEAT_LIMIT, 8)
})

test('AI seat selection deduplicates entities and exposes total for max-8 guard', () => {
  const selection = aiSeatSelection(['a', 'a'], ['b'])
  assert.deepEqual(JSON.parse(JSON.stringify(selection)), { agent_ids: ['a'], automation_ids: ['b'], total: 2 })
  assert.equal(aiSeatSelection(Array.from({ length: 9 }, (_, i) => `a${i}`), []).total, 9)
})
