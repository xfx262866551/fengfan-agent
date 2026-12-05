import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))

test('EvalPanel.vue 与 api/eval/index.ts 完整接入 S2 四页签评测与候选 Prompt 审核闭环', () => {
  const panel = readFileSync(join(here, 'EvalPanel.vue'), 'utf8')
  const api = readFileSync(join(here, '../../api/eval/index.ts'), 'utf8')

  // 4 tabs present (Stage 2b KB + S2 Quality/Judge/RAGAS + S2 NL2SQL + S2 DSPy Candidates)
  assert.match(panel, /evalPanel\.s2\.tabs\.kb/)
  assert.match(panel, /evalPanel\.s2\.tabs\.quality/)
  assert.match(panel, /evalPanel\.s2\.tabs\.nl2sql/)
  assert.match(panel, /evalPanel\.s2\.tabs\.candidates/)
  assert.match(panel, /triggerDeepSuite\('rag_judge'\)/)
  assert.match(panel, /triggerDeepSuite\('ragas'\)/)
  assert.match(panel, /triggerDeepSuite\('nl2sql'\)/)
  assert.match(panel, /handleReviewCandidate/)

  // API endpoints aligned with backend RegisterEvalConsoleRoutes
  assert.match(api, /\/api\/v1\/eval\/langfuse-templates/)
  assert.match(api, /\/api\/v1\/eval\/ragas\/health/)
  assert.match(api, /\/api\/v1\/eval\/deep-runs/)
  assert.match(api, /\/api\/v1\/eval\/prompt-candidates/)
})
