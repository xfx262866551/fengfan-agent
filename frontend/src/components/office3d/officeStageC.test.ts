import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import { diffWikiLines } from '../../utils/wikiLineDiff'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const srcRoot = path.resolve(__dirname, '../..')

test('Stage C (A125): CanvasPanel online revision diff & approval gate reset guard', () => {
  const diff = diffWikiLines('第一条 原文条款\n第二条 保留内容', '第一条 修订后条款\n第二条 保留内容\n第三条 新增附则')
  const added = diff.filter((d) => d.type === 'add')
  const deleted = diff.filter((d) => d.type === 'del')
  assert.equal(added.length, 2)
  assert.equal(deleted.length, 1)

  const canvasVue = fs.readFileSync(path.join(srcRoot, 'components/chat/CanvasPanel.vue'), 'utf8')
  assert.match(canvasVue, /diffWikiLines/, 'CanvasPanel must reuse diffWikiLines for inline revision diff')
  assert.match(
    canvasVue,
    /let nextWorkflowStatus:\s*string\s*\|\s*undefined\s*=\s*hadWorkflow\s*\?\s*'draft'\s*:\s*undefined[\s\S]*saveDocumentDraft\(tenantId,\s*cur\.workflowId[\s\S]*isFrozenOrLocked[\s\S]*nextWorkflowId\s*=\s*undefined/,
    'Saving an inline edit on a workflow document must persist draft revisions on editable workflows and fork frozen approved/published/in_review workflows to draft so human review cannot be bypassed',
  )
})

test('Stage C (A125): WorkflowOrchestratorView keyboard shortcuts & single-node debug-run inspector', () => {
  const wfView = fs.readFileSync(path.join(srcRoot, 'views/workflow/WorkflowOrchestratorView.vue'), 'utf8')
  assert.match(wfView, /isEditableFocusTarget/, 'Workflow shortcuts must ignore INPUT/TEXTAREA/contenteditable focus')
  assert.match(wfView, /MAX_WORKFLOW_UNDO_STEPS\s*=\s*20/, 'Workflow undo stack must be bounded to 20 steps')
  assert.match(wfView, /handleDeleteNode\(selectedNodeId\.value\)/, 'Delete/Backspace must delete selected non-trigger nodes')

  const wfInsp = fs.readFileSync(path.join(srcRoot, 'components/workflow/WorkflowNodeInspector.vue'), 'utf8')
  assert.match(wfInsp, /debugRunWorkflowNode/, 'WorkflowNodeInspector must wire single-node sandbox debug-run')
})

test('Stage C (A126): 3D Digital Office AI progress ring, Knock Huddle & 6-locale parity', () => {
  const stageTs = fs.readFileSync(path.join(srcRoot, 'components/office3d/OfficeIsometricStage.ts'), 'utf8')
  assert.match(stageTs, /office-ai-progress-ring/, 'Active AI employees must render overhead SVG progress ring')

  const officeView = fs.readFileSync(path.join(srcRoot, 'views/platform/OfficeCollaborationView.vue'), 'utf8')
  assert.doesNotMatch(
    officeView,
    /import\s+(?!type\b).*from\s+['"]three['"]/,
    'OfficeCollaborationView.vue must never statically value-import three',
  )
  assert.match(officeView, /sendOfficeKnock/, 'OfficeCollaborationView must wire Knock Huddle creation')
  assert.match(officeView, /listOfficeKnocksInbox/, 'OfficeCollaborationView must poll/display incoming knocks')

  const locales = ['zh-CN.ts', 'zh-TW.ts', 'en-US.ts', 'ja-JP.ts', 'ko-KR.ts', 'ru-RU.ts']
  for (const file of locales) {
    const content = fs.readFileSync(path.join(srcRoot, 'i18n/locales', file), 'utf8')
    assert.match(content, /aiPreviewTitle:/, `${file} missing knock.aiPreviewTitle`)
    assert.match(content, /zeroTrustHint:/, `${file} missing knock.zeroTrustHint`)
  }
})
