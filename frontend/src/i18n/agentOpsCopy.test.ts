import assert from 'node:assert/strict'
import test from 'node:test'
import { AGENT_OPS_ALL_LOCALES, fmtAgentOps, getAgentOpsCopy } from './agentOpsCopy.ts'
import { BRAND_LOCALES } from './brand.ts'

function flattenStrings(obj: unknown, prefix = ''): Record<string, string> {
  const out: Record<string, string> = {}
  if (!obj || typeof obj !== 'object') return out
  for (const [k, v] of Object.entries(obj as Record<string, unknown>)) {
    const path = prefix ? `${prefix}.${k}` : k
    if (typeof v === 'string') {
      out[path] = v
    } else if (v && typeof v === 'object') {
      Object.assign(out, flattenStrings(v, path))
    }
  }
  return out
}

test('agentOpsCopy covers all 6 locales with identical keys and non-empty strings', () => {
  const baseKeys = Object.keys(flattenStrings(AGENT_OPS_ALL_LOCALES['zh-CN'])).sort()
  assert.ok(baseKeys.length >= 60, `expected >= 60 AgentOps copy keys, got ${baseKeys.length}`)

  for (const loc of BRAND_LOCALES) {
    const flat = flattenStrings(getAgentOpsCopy(loc))
    const keys = Object.keys(flat).sort()
    assert.deepEqual(keys, baseKeys, `locale ${loc} key set mismatch`)
    for (const [k, v] of Object.entries(flat)) {
      assert.ok(v.trim().length > 0, `locale ${loc} key ${k} must be non-empty`)
    }
  }

  assert.equal(fmtAgentOps('安全分 {score} (<100)', { score: '50.0' }), '安全分 50.0 (<100)')
})
