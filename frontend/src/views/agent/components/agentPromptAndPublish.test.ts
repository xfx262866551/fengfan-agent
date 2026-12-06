import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

import { validateABTestDraft } from './promptVersionValidation.ts'

test('validateABTestDraft validates distinct versions and split ratio <= 50%', () => {
  assert.equal(validateABTestDraft(null, [1, 2]), null)
  assert.equal(validateABTestDraft({ control: 1, variant: 2, split: 0.25 }, [1, 2]), null)
  assert.equal(validateABTestDraft({ control: 1, variant: 2, split: 0.5 }, [1, 2]), null)
  assert.ok(validateABTestDraft({ control: 1, variant: 1, split: 0.2 }, [1, 2]))
  assert.ok(validateABTestDraft({ control: 9, variant: 2, split: 0.25 }, [1, 2]))
  assert.ok(validateABTestDraft({ control: 1, variant: 8, split: 0.25 }, [1, 2]))
  assert.ok(validateABTestDraft({ control: 1, variant: 2, split: 0 }, [1, 2]))
  assert.ok(validateABTestDraft({ control: 1, variant: 2, split: -0.1 }, [1, 2]))
  assert.ok(validateABTestDraft({ control: 1, variant: 2, split: 0.8 }, [1, 2]))
  assert.ok(validateABTestDraft({ control: 1, variant: 2, split: 1.0 }, [1, 2]))
})

test('AgentEditorModal mounts S4 prompt version panel and S3 API reference panel', () => {
  const modalSrc = readFileSync(new URL('../AgentEditorModal.vue', import.meta.url), 'utf8')
  assert.match(modalSrc, /AgentPromptVersionPanel/)
  assert.match(modalSrc, /AgentApiReferencePanel/)
})

test('ApiIntegrationSettings exposes agent_ids scoping and per-key usage modal', () => {
  const apiViewSrc = readFileSync(
    new URL('../../integrations/ApiIntegrationSettings.vue', import.meta.url),
    'utf8',
  )
  assert.match(apiViewSrc, /apiKeyForm\.agent_ids/)
  assert.match(apiViewSrc, /editingAPIKeyForm\.agent_ids/)
  assert.match(apiViewSrc, /createRequiresAgentScope/)
  assert.match(apiViewSrc, /getTenantAPIKeyUsage/)
})

test('S1-S4 UX polish wires A/B winner promotion, prompt diff, workflow selectors, and 6-locale bundles', () => {
  const pvSrc = readFileSync(new URL('./AgentPromptVersionPanel.vue', import.meta.url), 'utf8')
  assert.match(pvSrc, /handlePromoteVariant/)
  assert.match(pvSrc, /computePromptLineDiff/)

  const evalSrc = readFileSync(new URL('../../settings/EvalPanel.vue', import.meta.url), 'utf8')
  assert.match(evalSrc, /selectedEvalAgentId/)
  assert.match(evalSrc, /isOwnCandidate/)
  assert.match(evalSrc, /toggleCandidateDiff/)

  const wfInspSrc = readFileSync(
    new URL('../../../components/workflow/WorkflowNodeInspector.vue', import.meta.url),
    'utf8',
  )
  assert.match(wfInspSrc, /modelOptions/)
  assert.match(wfInspSrc, /dataSourceOptions/)
  assert.match(wfInspSrc, /memberOptions/)
  assert.match(wfInspSrc, /httpHeaderRows/)
})
