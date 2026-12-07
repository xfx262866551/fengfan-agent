import assert from 'node:assert/strict'
import test from 'node:test'

import {
  buildContextualQuickActions,
  buildNewAccountOnboardingDialogue,
  buildSmartBriefing,
  composeGuidedPrompt,
  matchLiveDraftIntent,
  resolveEnterpriseWelcome,
  visiblePromptTemplates,
} from './assistantSmartGuidance.ts'

const adminIdentity = { isCompanyAdmin: true, isDepartmentAdmin: false, isAdmin: true }
const contributorIdentity = { isCompanyAdmin: false, isDepartmentAdmin: false, isAdmin: false, isContributor: true }
const viewerIdentity = { isCompanyAdmin: false, isDepartmentAdmin: false, isAdmin: false }

test('智能态势简报：存在未回复批示时对管理员主动浮出待办督办提醒，普通员工不越权展示督办', () => {
  const adminBrief = buildSmartBriefing({
    identity: adminIdentity,
    isUnassigned: false,
    campusView: 'department',
    deptName: '研发部',
    totalMembers: 4,
    workingMembers: 1,
    pendingMembers: [{ userName: '李四', count: 2 }],
    aiSeatCount: 1,
  })
  assert.equal(adminBrief.tone, 'warning')
  assert.match(adminBrief.badge, /×2/)
  assert.match(adminBrief.summary, /李四/)

  const viewerBrief = buildSmartBriefing({
    identity: viewerIdentity,
    isUnassigned: false,
    campusView: 'department',
    deptName: '研发部',
    totalMembers: 4,
    workingMembers: 1,
    pendingMembers: [{ userName: '李四', count: 2 }],
    aiSeatCount: 1,
  })
  assert.equal(viewerBrief.tone, 'brand')
  assert.equal(viewerBrief.badge, '研发部')
})

test('智能快捷胶囊与结构化模板：严格遵守 RBAC，普通员工绝不出现真人下批示模板，viewer 仅展示只读引导', () => {
  const viewerTemplates = visiblePromptTemplates(viewerIdentity)
  assert.ok(!viewerTemplates.some((t) => t.key === 'office.directive'))
  assert.ok(!viewerTemplates.some((t) => t.key === 'docs.submit'))
  assert.ok(viewerTemplates.some((t) => t.key === 'ai.delegate'))
  assert.ok(viewerTemplates.some((t) => t.key === 'kb.ask'))

  const contributorTemplates = visiblePromptTemplates(contributorIdentity)
  assert.ok(!contributorTemplates.some((t) => t.key === 'office.directive'))
  assert.ok(contributorTemplates.some((t) => t.key === 'docs.submit'))
  assert.ok(contributorTemplates.some((t) => t.key === 'ai.delegate'))

  const viewerChips = buildContextualQuickActions({
    identity: viewerIdentity,
    isUnassigned: false,
    campusView: 'department',
    deptName: '研发部',
    totalMembers: 2,
    workingMembers: 0,
    selectedMention: { id: 'u-2', name: '张三', kind: 'colleague', detail: '研发部' },
    pendingMembers: [],
    aiSeatCount: 0,
  })
  assert.ok(!viewerChips.some((c) => c.templateKey === 'office.directive'))
  assert.ok(viewerChips.some((c) => c.key === 'ctx.colleague_collab'))
})

test('交互式填空槽位拼装与输入实时意图识别准确工作', () => {
  const docPrompt = composeGuidedPrompt(
    'docs.submit',
    { docType: '请示报告', style: '标准公文（GB/T 9704）' },
    '采购两台研发推理服务器',
  )
  assert.match(docPrompt, /【标准公文（GB\/T 9704）】/)
  assert.match(docPrompt, /【请示报告】/)
  assert.match(docPrompt, /采购两台研发推理服务器/)

  const viewerHint = matchLiveDraftIntent('帮我写一份放假通知', viewerIdentity)
  assert.equal(viewerHint?.templateKey, 'kb.ask')
  const contributorHint = matchLiveDraftIntent('帮我写一份放假通知', contributorIdentity)
  assert.equal(contributorHint?.templateKey, 'docs.submit')
  assert.equal(matchLiveDraftIntent('给同事发一条督办批示', viewerIdentity), null)
  assert.equal(matchLiveDraftIntent('给同事发一条督办批示', adminIdentity)?.templateKey, 'office.directive')
})

test('全站企业路由欢迎引导：覆盖办公室聚焦工位及 7 大企业子页面', () => {
  const aiSeatWelcome = resolveEnterpriseWelcome({
    routeName: 'officeCollaboration',
    pageContext: {
      page: 'office_collaboration',
      officeSeatUserId: 'ai-1',
      officeSeatName: '研发智能助手',
      officeSeatKind: 'ai_agent',
    },
    identity: viewerIdentity,
  })
  assert.ok(aiSeatWelcome)
  assert.match(aiSeatWelcome.description, /研发智能助手/)
  assert.equal(aiSeatWelcome.starters.length, 3)

  for (const routeName of [
    'myCollaboration',
    'documentWorkflows',
    'knowledgeQuality',
    'operationsStats',
    'externalDataSources',
    'healthOverview',
    'auditLog',
  ]) {
    const res = resolveEnterpriseWelcome({ routeName, identity: adminIdentity })
    assert.ok(res && res.starters.length >= 3, `${routeName} 必须返回专属智能引导`)
  }
})

test('新账号首轮入驻引导对话：按无部门 / 管理员 / 部门新员工精准分流且文案与动作合规', () => {
  const unassigned = buildNewAccountOnboardingDialogue({
    userName: '张新号',
    isUnassigned: true,
    identity: viewerIdentity,
  })
  assert.equal(unassigned.persona, 'unassigned')
  assert.equal(unassigned.steps.length, 3)
  assert.equal(unassigned.steps[0]?.actionKind, 'navigate')
  assert.equal(unassigned.steps[0]?.targetPath, '/onboarding/workspace')
  assert.match(unassigned.greeting, /张新号/)

  const unassignedWelcome = resolveEnterpriseWelcome({
    routeName: 'officeCollaboration',
    isUnassigned: true,
    identity: viewerIdentity,
  })
  assert.ok(unassignedWelcome)
  assert.match(unassignedWelcome.description, /临时接待工位/)
  assert.ok(!/欢迎回到/.test(unassignedWelcome.description))

  const admin = buildNewAccountOnboardingDialogue({
    userName: '林总',
    deptName: '风帆智造',
    isUnassigned: false,
    identity: adminIdentity,
  })
  assert.equal(admin.persona, 'admin')
  assert.equal(admin.steps.length, 3)
  assert.match(admin.steps[0]?.prompt || '', /模型配置/)

  const employee = buildNewAccountOnboardingDialogue({
    userName: '周实习',
    deptName: '研发中心',
    isUnassigned: false,
    identity: contributorIdentity,
  })
  assert.equal(employee.persona, 'employee')
  assert.equal(employee.steps.length, 3)
  assert.equal(employee.steps[0]?.actionKind, 'avatar')
  assert.match(employee.greeting, /研发中心/)
})
