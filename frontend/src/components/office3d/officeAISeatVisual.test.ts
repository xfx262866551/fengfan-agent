import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

// 任务187/A98：AI 工位与离线态的规则守卫。
//
// 这批是最容易「看着实现了其实没生效」的东西：
//   - AI 工位必须在场景里真的换成数字助手造型（而不是只有铭牌角标）；
//   - 离线态必须是熄屏微光（而不是沿用在线 idle 的屏保）；
//   - AI 抽屉必须是只读脱敏（不能出现提示词/正文入口）。

const grid = readFileSync(new URL('./OfficeWorkstationGrid.ts', import.meta.url), 'utf8')
const scene = readFileSync(new URL('./OfficeScene.ts', import.meta.url), 'utf8')
const monitor = readFileSync(new URL('./MonitorScreenRenderer.ts', import.meta.url), 'utf8')
const drawer = readFileSync(new URL('./EmployeeActivityDrawer.vue', import.meta.url), 'utf8')
const aiBuilder = readFileSync(new URL('./OfficeAISeatBuilder.ts', import.meta.url), 'utf8')
const brand = readFileSync(new URL('./OfficeBrandRenderer.ts', import.meta.url), 'utf8')

test('AI 工位：场景内换数字助手造型并隐藏人类小人', () => {
  assert.match(grid, /buildOfficeAISeatFigure\(\)/, '必须构建 AI 造型')
  assert.match(grid, /avatar\.group\.visible = false/, 'AI 工位必须隐藏人类小人')
  assert.match(grid, /aiFigures\.push\(aiFigure\)/, 'AI 造型必须纳入动画与释放列表')
  assert.match(aiBuilder, /TorusGeometry/, '必须有全息底座环')
  assert.match(aiBuilder, /AI_SEAT_ACCENT = '#38bdf8'/, '冰蓝全息主色必须为 #38bdf8')
})

test('离线态：熄屏微光独立于在线 idle 屏保', () => {
  assert.match(monitor, /function drawOfflineScreen/, '必须有离线熄屏绘制函数')
  assert.match(
    monitor,
    /current\.onlineState === 'offline'[\s\S]{0,120}drawOfflineScreen/,
    '离线必须走熄屏分支',
  )
  // 离线屏保不能被屏保节拍反复重绘（静态画面）。
  assert.match(monitor, /current\.onlineState === 'offline'\) return/, '离线不参与屏保节拍')
  // 离线必须画「离线」文案，而不是沿用待命中。
  assert.match(monitor, /text\.offlineStandby/, '离线文案必须可本地化')
})

test('离线态：转椅微侧 + 小人离席姿态', () => {
  assert.match(aiBuilder, /OFFLINE_CHAIR_ROTATION/, '必须有离线椅面旋转常量')
  assert.match(grid, /OFFLINE_CHAIR_ROTATION/, '椅面实例必须应用离线旋转')
  assert.match(grid, /createOfflinePose\(avatar\.group\)\.apply\(\)/, '小人必须应用离席姿态')
  assert.match(grid, /instanceMatrix\.needsUpdate = true/, '写入实例矩阵后必须标记更新')
})

test('铭牌：双层姓名+岗位、岗位色条、AI 角标', () => {
  assert.match(grid, /interface NameplateContent/, '铭牌内容必须结构化')
  assert.match(grid, /subtitle: member\.jobTitle \|\| options\.deptNameOf/, '第二行岗位优先')
  assert.match(grid, /categoryColor: JOB_CATEGORY_COLORS/, '必须画岗位色条')
  assert.match(grid, /aiSeat: isAISeat/, 'AI 工位必须带角标')
  // 双层布局：姓名与副标题的 y 偏移必须不同（否则会重叠）。
  assert.match(grid, /height \/ 2 - \(twoLine \? 14 : 0\)/)
  assert.match(grid, /height \/ 2 \+ 20/)
})

test('AI 抽屉：只读脱敏（无人类批示入口、无原文渲染）', () => {
  assert.match(drawer, /getOfficeAISeatActivity/, '必须调用 AI 摘要端点')
  assert.match(drawer, /loadAIActivity/, '必须有 AI 摘要加载入口')
  // 人类批示表单只在 !isAISeat 的分支里。
  assert.match(drawer, /<template v-if="!isAISeat">/, '人类区块必须被 isAISeat 排除')
  // 不得渲染 activity 的 prompt/answer/content 字段（类型上也没有）。
  assert.doesNotMatch(drawer, /activity\.(prompt|answer|content)/, 'AI 活动不得渲染原文')
  // 隐私说明必须可见。
  assert.match(drawer, /drawer\.aiSeat\.privacy/, '必须有隐私说明')
})

test('AI 摘要：前端 API 不声明任何原文/私密字段', () => {
  const api = readFileSync(new URL('../../api/officeCollaboration.ts', import.meta.url), 'utf8')
  const block = api.slice(
    api.indexOf('export interface OfficeAISeatActivity'),
    api.indexOf('/** 指令类型（4 值）。 */'),
  )
  assert.ok(block.length > 0, '必须存在 OfficeAISeatActivity 类型')
  for (const forbidden of ['prompt', 'answer', 'content', 'personal_kb', 'error']) {
    assert.doesNotMatch(block, new RegExp(`\\b${forbidden}\\b`), `类型里不得有 ${forbidden} 字段`)
  }
})

test('品牌：Logo 必须经鉴权 fetch 且拒绝非位图', () => {
  assert.match(brand, /Authorization: `Bearer \$\{token\}`/, 'Logo 必须带 Bearer 头')
  assert.match(brand, /credentials: 'same-origin'/, 'Logo 必须同源加载（防 canvas 污染）')
  assert.match(brand, /image\\\/\(png\|jpeg\|webp\)/, '必须只接受位图类型')
  assert.match(brand, /createImageBitmap/, '必须转成位图再进 CanvasTexture')
  // 兜底：未配置/失败都画内置帆标，不能白屏。
  assert.match(brand, /drawDefaultSailMark/, '必须有内置帆标兜底')
})

test('品牌：场景层持有品牌层并在总览隐藏、销毁时释放', () => {
  assert.match(scene, /buildOfficeBrandLayer/, '场景必须构建品牌层')
  assert.match(scene, /setBrand\(/, '必须支持品牌热更新')
  assert.match(scene, /brandLayer\.root\.visible = false/, '总览下必须隐藏品牌层（读不出细节）')
  assert.match(scene, /brandLayer\?\.dispose\(\)/, '销毁时必须释放品牌层')
  // 岗位道具的模块级共享资源也必须随场景释放一次。
  assert.match(scene, /disposeOfficeJobProps\(\)/, '整场景销毁必须释放岗位道具共享资源')
})

test('2D 降级同步离线态与 AI 工位标识（与 3D 语义一致）', () => {
  const plan = readFileSync(new URL('./Office2DFloorPlan.vue', import.meta.url), 'utf8')
  assert.match(plan, /member\.online_state === 'offline'/, '2D 必须读取 online_state')
  assert.match(plan, /is-offline/, '2D 必须有离线样式')
  assert.match(plan, /\(member\.seat_kind \?\? 'human'\) !== 'human'/, '2D 必须识别 AI 工位')
  assert.match(plan, /is-ai-seat/, '2D 必须有 AI 工位样式')
  // 离线屏幕必须是熄屏而不是在线屏保。
  assert.match(plan, /is-offline' : `is-saver-/, '离线不得套用在线屏保样式')
})

test('商务待机屏保联动企业主色与公司名', () => {
  assert.match(monitor, /text\.accentColor/, '屏保必须使用企业主色')
  assert.match(monitor, /text\.companyName/, '屏保必须显示公司名')
  // 主色必须来自已规范化的品牌输入（非法值不会进 canvas）。
  const view = readFileSync(
    new URL('../../views/platform/OfficeCollaborationView.vue', import.meta.url),
    'utf8',
  )
  assert.match(view, /accentColor: normalizeAccentColor\(/, '主色必须经规范化')
})
