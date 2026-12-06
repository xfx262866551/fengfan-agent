/**
 * 任务193/A104 二轮返工（R2-P1-1 / P1-2 / P1-3）：办公室面板与迷你窗的行为守护。
 *
 * 三个上一轮漏掉的真实缺陷，各锁一条：
 *   1. 左栏默认隐藏后，非办公室的 platform 页没有任何回办公室入口（页面被困）；
 *   2. 「我的协同」面板点批示进只读台账，普通员工看不到已读/回复按钮；
 *   3. 公司管理员的「文档工作流」面板与 @ 候选漏掉下属部门待审公文。
 *
 * 组件在 Node 里无法挂载，因此这里读源码断言**分支与调用形态**确实存在——
 * 与仓库既有做法（MentionSelector.test.ts / SlashTemplateSelector.test.ts）一致。
 */
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const read = (relative: string) => readFileSync(join(here, relative), 'utf8')

const platformIndex = read('./index.vue')
const officeView = read('./OfficeCollaborationView.vue')
const inputField = read('../../components/Input-field.vue')

test('左栏隐藏时，非办公室 platform 页必现「返回办公室」迷你窗', () => {
  // 渲染条件必须是「非办公室页 && (重型页 || 左栏隐藏)」。
  assert.match(platformIndex, /<OfficeMiniPiP v-if="showOfficeMiniPiP" \/>/)
  const computed = platformIndex.slice(platformIndex.indexOf('const showOfficeMiniPiP'))
  assert.match(computed.slice(0, 400), /route\.name === 'officeCollaboration'/)
  assert.match(computed.slice(0, 400), /isHeavyManagementRoute\.value/)
  assert.match(computed.slice(0, 400), /!uiStore\.classicSidebarVisible/)
  // 不得回退成只看 heavyManagement（那样 my-collaboration / chat 会被困住）。
  assert.doesNotMatch(platformIndex, /<OfficeMiniPiP v-if="isHeavyManagementRoute" \/>/)
})

test('「我的协同」面板点批示跳到可已读/回复的深链，而不是只读台账', () => {
  const fn = officeView.slice(officeView.indexOf('function openBusinessItem'))
  const body = fn.slice(0, 900)
  assert.match(
    body,
    /%2Fplatform%2Fmy-collaboration|platform\/my-collaboration\?directive_id=/,
    '必须跳 /platform/my-collaboration?directive_id=…',
  )
  // 不得再把普通员工丢进只读台账。
  assert.doesNotMatch(
    body,
    /ledgerVisible\.value = true/,
    '不要再打开只读台账——员工在那里没有已读/回复按钮',
  )
})

test('公司管理员的文档工作流面板走 scope=all 聚合下属部门', () => {
  const fn = officeView.slice(officeView.indexOf('async function loadBusinessPanelItems'))
  const body = fn.slice(0, 3000)
  assert.match(body, /authStore\.isCompanyAdmin \? 0 : tenant/)
  assert.match(body, /listDocumentWorkflowsForScope\(scopeTenant, 20\)/)
})

test('公司管理员的 @ 文档工作流候选同口径走 scope=all，且无租户仍 0 请求', () => {
  const fn = inputField.slice(inputField.indexOf('canLoadBusinessMentions'))
  const body = fn.slice(0, 1600)
  assert.match(body, /listDocumentWorkflowsForScope\(mentionAuth\.isCompanyAdmin \? 0 : mentionTenantId\)/)
  // 三重租户守卫保持不变。
  assert.match(body, /mentionTenantId > 0 && mentionAuth\.hasValidTenant && officeStore\.scope !== 'unassigned'/)
})

test('3D 场景异步创建后立刻套用当前暂停状态（避免初态空跑帧）', () => {
  const fn = officeView.slice(officeView.indexOf('async function mountIsometricStage'))
  const body = fn.slice(0, 2200)
  assert.match(
    body,
    /isoStage\.value = createOfficeIsometricStage\([\s\S]{0,1200}isoStage\.value\.setPaused\(sceneOccluded\.value \|\| pageHidden\.value\)/,
    'createOfficeIsometricStage 之后必须立刻 setPaused',
  )
})
