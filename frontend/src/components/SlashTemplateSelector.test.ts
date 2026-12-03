import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import test from 'node:test'

// 任务191/A102 定点返工（P1-C）：`/` 菜单与 `@` 提及的接线断言。
//
// 这里沿仓库既有做法（MentionSelector.test.ts）读源码做结构断言：组件在
// node 环境里无法脱离 Vite/浏览器挂载，而真正需要锁住的是"这些分支和
// 白名单调用**确实存在**"，不是渲染像素。
//
// 复核者实锤的缺陷：空态条件只写了 grouped.length === 0，租户 0 条自定义
// 模板时业务动作分组永远看不见。下面第一条正是那个回归。

const here = dirname(fileURLToPath(import.meta.url))
const read = (relative: string) => readFileSync(join(here, relative), 'utf8')

const slash = read('./SlashTemplateSelector.vue')
const mentionSelector = read('./MentionSelector.vue')
const inputField = read('./Input-field.vue')
const usermsg = read('../views/chat/components/usermsg.vue')
const mentionTypes = read('../types/mention.ts')

test('/ 菜单空态必须同时考虑业务动作（0 模板时仍出分组）', () => {
  assert.match(
    slash,
    /v-if="grouped\.length === 0 && businessActions\.length === 0"/,
    '空态条件必须同时为真才显示「暂无模板」；只判断 grouped 会让业务动作永远看不见',
  )
  assert.doesNotMatch(
    slash,
    /v-if="grouped\.length === 0"\s+class="slash-menu__empty"/,
    '旧的单条件空态不得残留',
  )
  // 列表分支仍然是 v-else，保证有业务动作时走列表而不是空态。
  assert.match(slash, /<div v-else class="slash-menu__list">/)
})

test('/ 业务动作分组按角色过滤并给出可预填的引导词', () => {
  assert.match(slash, /visibleBusinessActions\(/)
  assert.match(slash, /isCompanyAdmin: authStore\.isCompanyAdmin/)
  assert.match(slash, /isDepartmentAdmin: authStore\.isDepartmentAdmin/)
  assert.match(slash, /hasRole:/)
  assert.match(slash, /function selectAction\(action: BusinessAction\)/)
  assert.match(slash, /emit\('select', \{/)
  // 关键词同时筛动作与模板，否则两类混排时无法用同一关键词收窄。
  // 任务191/A102 定点返工（P1-C）：过滤已抽到 utils/slashBusinessActions，
  // 两处共用同一实现（下面单独断言这个依赖）。
  assert.match(slash, /filterBusinessActions\(/)
  assert.match(slash, /from '@\/utils\/slashBusinessActions'/)
})

test('业务动作 emit 的形状与 PromptTemplate 一致（上层无需新分支）', () => {
  // 任务191/A102 定点返工（P1-C）：动作 id 统一由 actionId() 生成，
  // 与 Input-field 扁平序列里的 `action:<key>` 完全一致。
  assert.match(slash, /function actionId\(action: BusinessAction\): string \{/)
  assert.match(slash, /return `action:\$\{action\.key\}`/)
  assert.match(slash, /id: actionId\(action\)/)
  assert.match(slash, /body: prompt/)
  assert.match(slash, /variables: \[\]/)
})

test('菜单高亮由 Input-field 的扁平序列驱动（动作也能被键盘选中）', () => {
  // 缺陷：旧实现用 props.items[activeIndex] 反推高亮，那段索引只覆盖
  // 提示词模板，业务动作永远高亮不了，↑↓/回车也就选不中。
  assert.match(slash, /activeId: string/)
  assert.match(slash, /const activeId = computed\(\(\) => props\.activeId\)/)
  assert.match(slash, /actionId\(action\) === activeId/)
  assert.doesNotMatch(
    slash,
    /const activeId = computed\(\(\) => props\.items\[props\.activeIndex\]\?\.id/,
    '旧的模板索引反推不得残留',
  )
})

test('Input-field 的 @ 候选按权过滤同事与 AI 工位', () => {
  // 数据源必须是既有只读态势快照，而不是新接口。
  assert.match(inputField, /useOfficeCollaborationStore/)
  assert.match(inputField, /officeStore\.items/)
  // 两层门：后端 scope 裁剪 + 前端 canSeeColleague/canSeeAISeat。
  assert.match(inputField, /canSeeColleague\(identity, ownDept\)/)
  assert.match(inputField, /canSeeAISeat\(identity, ownDept\)/)
  assert.match(inputField, /officeScope: officeStore\.scope/)
  // 过滤与去重必须走与单测同一个纯函数。
  assert.match(inputField, /selectAllowedMentions\(candidates\)/)
  // 候选被并入最终列表。
  // 任务193/A104（P2②）：people 之后新增自动化与文档工作流两类实体。
  assert.match(inputField, /\.\.\.peopleItems, \.\.\.automationItems, \.\.\.docWorkflowItems/)
})

test('业务实体提及随消息发送但不污染检索目标', () => {
  // 发送映射里 business 类型（同事 / AI 工位 / 自动化 / 文档工作流）剥掉
  // kb_id/kb_name——它们不是检索目标。
  assert.match(inputField, /kb_id: isPeopleMention\(item\.type\) \? undefined : item\.kbId/)
  assert.match(inputField, /kb_name: isPeopleMention\(item\.type\) \? undefined : item\.kbName/)
  // 类型定义提供判定函数，避免各处重复写字符串比较。
  assert.match(mentionTypes, /export function isPeopleMention/)
  // 任务193 返工（P1-4）：automation / doc_workflow 也必须落进这条分支。
  assert.match(mentionTypes, /type === 'colleague'/)
  assert.match(mentionTypes, /type === 'ai_seat'/)
  assert.match(mentionTypes, /type === 'automation'/)
  assert.match(mentionTypes, /type === 'doc_workflow'/)
})

test('选中后进入芯片、可移除、换会话清空', () => {
  assert.match(inputField, /const peopleMentions = ref<MentionItem\[\]>\(\[\]\)/)
  assert.match(inputField, /function addPeopleMention\(item: MentionItem\)/)
  assert.match(inputField, /function removePeopleMention\(id: string\)/)
  assert.match(inputField, /peopleMentions\.value = \[\]/)
  // 芯片列表最前面就是 people（不被一长串知识库挤掉）。
  assert.match(inputField, /\.\.\.peopleMentions\.value,\s*\n\s*\.\.\.agentConfiguredKbs/)
})

test('MentionSelector 暴露同事 / AI 工位分组与状态标签', () => {
  assert.match(mentionSelector, /type: 'colleague', label: t\('mentionDetail\.colleague'\)/)
  assert.match(mentionSelector, /type: 'ai_seat', label: t\('mentionDetail\.aiSeat'\)/)
  // 候选行只显示白名单状态标签，不请求详情（任何"人"的扩展信息都要另开白名单接口）。
  assert.match(mentionSelector, /item\.type === 'colleague' && \(item\.deptName \|\| item\.jobTitle\)/)
  assert.match(mentionSelector, /item\.statusLabel \|\| item\.jobTitle/)
  assert.match(mentionSelector, /同事\/AI 工位没有详情接口/)
})

test('历史消息里同事 / AI 工位有专用图标', () => {
  assert.match(usermsg, /if \(item\.type === 'colleague'\) return 'user'/)
  assert.match(usermsg, /if \(item\.type === 'ai_seat'\) return 'robot'/)
})
