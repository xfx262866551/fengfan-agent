import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

const drawer = readFileSync(new URL('./OfficeConfigDrawer.vue', import.meta.url), 'utf8')
const hud = readFileSync(new URL('./OfficeHudBar.vue', import.meta.url), 'utf8')
const view = readFileSync(new URL('../../views/platform/OfficeCollaborationView.vue', import.meta.url), 'utf8')

test('drawer renders only eligible department-shared agents and enabled automations', () => {
  assert.match(drawer, /eligibleSeatEntities\(seats\.value\)/)
  assert.match(drawer, /v-for="agent in eligible\.agents"/)
  assert.match(drawer, /v-for="automation in eligible\.automations"/)
  const form = readFileSync(new URL('./officeConfigForm.ts', import.meta.url), 'utf8')
  assert.match(form, /visibility !== 'private'/)
  assert.match(drawer, /privateForbidden/)
})

test('drawer guards the eight-seat limit on selection, checkbox disabling and save', () => {
  assert.match(drawer, /OFFICE_AI_SEAT_LIMIT/)
  assert.match(drawer, /selection\.total > OFFICE_AI_SEAT_LIMIT/)
  assert.match(drawer, /selectedCount >= OFFICE_AI_SEAT_LIMIT/)
  assert.match(drawer, /limitReached/)
})

test('logo object URLs are revoked on replacement, absent logos and unmount', () => {
  assert.match(drawer, /function replaceLogoSrc[\s\S]*?URL\.revokeObjectURL\(logoSrc\.value\)/)
  assert.match(drawer, /replaceLogoSrc\(''\)/)
  assert.match(drawer, /replaceLogoSrc\(URL\.createObjectURL\(blob\)\)/)
  assert.match(drawer, /onBeforeUnmount\([\s\S]*?URL\.revokeObjectURL\(logoSrc\.value\)/)
})

test('quick config is administrator-only and reaches the drawer without eager three imports', () => {
  assert.match(hud, /v-if="canManage"[\s\S]*?emit\('open-config'\)/)
  assert.match(view, /:can-manage="canAudit"/)
  assert.match(view, /@open-config="configVisible = true"/)
  assert.match(view, /<OfficeConfigDrawer/)
  assert.match(view, /import\('@\/components\/office3d\/(?:OfficeScene|webglDetect)'\)/)
  assert.doesNotMatch(view, /^import (?!type)[^\n]*OfficeScene/m)
  assert.doesNotMatch(view, /^import (?!type)[^\n]*OfficeIsometricStage/m)
})
