import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

// 任务186/A97（6d P1-3③ + P1-4）：工位纹理泄漏与增量更新分层。
//
// P1-3③ 缺陷原貌：每台工位的 nameplateTexture 只 track 了材质，纹理本体漏账。
// 每次 rebuild（切部门/翻页/换肤）就漏 24 张 CanvasTexture 常驻显存。
//
// P1-4 缺陷原貌：watch([pagedMembers, ...]) 每次 SSE 都整场 rebuildScene()，
// 画面闪一下并打断正在进行的相机飞行。
//
// 这两条都能用「源码结构守卫」直接钉死——比跑 WebGL 更快更稳。

const grid = readFileSync(new URL('./OfficeWorkstationGrid.ts', import.meta.url), 'utf8')
const scene = readFileSync(new URL('./OfficeScene.ts', import.meta.url), 'utf8')
const view = readFileSync(
  new URL('../../views/platform/OfficeCollaborationView.vue', import.meta.url),
  'utf8',
)

test('铭牌纹理纳入 track()：每次重建都会释放（零 GPU 纹理泄漏）', () => {
  // 必须对 nameplateTexture.texture 调 track。
  assert.match(
    grid,
    /track\(nameplateTexture\.texture\)/,
    'nameplateTexture.texture 必须入 track()',
  )
  // 屏幕纹理由 MonitorScreen.dispose() 释放，且 dispose 会被网格统一调用。
  assert.match(grid, /for \(const screen of screens\) screen\.dispose\(\)/)
})

test('铭牌重绘不新建纹理：状态变化只在原 canvas 上重画', () => {
  const redraw = grid.slice(grid.indexOf('function redrawNameplate'))
  const body = redraw.slice(0, redraw.indexOf('export interface BuildWorkstationOptions'))
  assert.match(body, /texture\.needsUpdate = true/, '重绘必须标记 needsUpdate')
  assert.doesNotMatch(body, /new THREE\.CanvasTexture/, '重绘不得新建纹理（会稳定涨显存）')
})

test('所有 Canvas2D 颜色都先经解析：不存在裸 toneColorToken 直传 fillStyle', () => {
  // 场景层必须用 resolveStatusDotColor / resolveCssVarColor 包装。
  assert.match(scene, /resolveCssVarColor\(toneColorToken\(/, '状态点色必须经 resolveCssVarColor 解析')
  assert.match(scene, /function resolveStatusDotColor/, '必须有统一的圆点色解析入口')
  // 旧缺陷写法：把 token 直接当 dotColor 传进网格构建。
  assert.doesNotMatch(
    scene,
    /dotColorOf: \(userId\) => \{\s*const member[\s\S]{0,200}?return member \? toneColorToken\(/,
    'dotColorOf 不得直接把令牌交给 Canvas2D',
  )
})

test('视图按 layoutSignature 分层：结构变化才重建，状态帧只走 updateMember', () => {
  // 必须存在结构签名。
  assert.match(view, /campusLayoutSignature\(/, '必须用结构签名驱动重建')
  // 状态增量入口必须调用 updateMember。
  assert.match(view, /scene\.value\.updateMember\(toScreenState\(member\)\)/)
  // 结构重建与状态刷新必须是两个独立函数。
  assert.match(view, /function syncSceneStructure/)
  assert.match(view, /function syncSceneStates/)
  // 禁止再出现「watch(pagedMembers) 直接 rebuild」的旧写法。
  assert.doesNotMatch(
    view,
    /watch\(\[pagedMembers, avatarSkin\]/,
    '不得再用 watch([pagedMembers, avatarSkin]) 触发整场重建',
  )
  assert.doesNotMatch(view, /function rebuildScene\(/, '旧的整场 rebuildScene 入口必须移除')
})

test('结构签名不含状态字段：status/topic/pending 变化不得触发重建', () => {
  const model = readFileSync(new URL('./officeCampusModel.ts', import.meta.url), 'utf8')
  const fn = model.slice(model.indexOf('export function campusLayoutSignature'))
  const body = fn.slice(0, fn.indexOf('\n}\n'))
  assert.doesNotMatch(body, /status/, '签名不得包含 status')
  assert.doesNotMatch(body, /topic_label/, '签名不得包含 topic_label')
  assert.doesNotMatch(body, /pending_directive_count/, '签名不得包含批示计数')
  assert.match(body, /seat_index|slots/, '签名必须包含工位槽位')
})

test('视图不再按页切片原始数组：按稳定槽位分页', () => {
  // 旧实现 items.slice(start, start+24) 会因离职导致全员前移。
  assert.doesNotMatch(view, /items\.value\.slice\(start, start \+ pageSize\)/)
  assert.match(view, /campusPageOfSlot/, '分页必须由槽位决定')
  assert.match(view, /assignCampusSeats/, '必须按稳定槽位落座')
})

test('园区总览走 showOverview、单部门走 showDepartment（双视图句柄）', () => {
  assert.match(scene, /showOverview\(/, '场景必须提供总览入口')
  assert.match(scene, /showDepartment\(/, '场景必须提供单部门入口')
  assert.match(scene, /onPickRoom/, '总览必须支持点击房间飞入')
})

test('相机飞行不被打断：状态刷新路径不重置 flight', () => {
  const updateMember = scene.slice(scene.indexOf('updateMember(member: MonitorScreenState)'))
  const body = updateMember.slice(0, updateMember.indexOf('setScreenSaver('))
  assert.doesNotMatch(body, /flight = null/, 'updateMember 不得清掉正在进行的相机飞行')
})

test('绿色回执：acknowledged 信标把铭牌闪成成功色并带到期回落', () => {
  assert.match(scene, /acknowledgedUntil/, '必须有绿色脉冲的到期时间')
  assert.match(scene, /var\(--td-success-color\)/, '绿色回执必须用成功色令牌（经解析）')
})

test('返回总览必须还原全公司数据范围（否则总览只剩一个部门）', () => {
  // 实测缺陷：L2 下钻会把 deptTenantId 收窄到单部门，若"返回总览"只切视图模式，
  // 总览里的部门芯片会从 3 个掉到 1 个。
  const back = view.slice(view.indexOf('function backToOverview'))
  const body = back.slice(0, back.indexOf('/** 初始化 3D 场景'))
  assert.match(body, /campusViewState\.value = 'overview'/, '必须切回总览')
  assert.match(body, /deptTenantId\.value = 0/, '必须把数据范围还原为全公司')
})

test('人机同场：AI 工位（1000+ 序号）必须保留在 L2 分页里而不是被过滤', () => {
  // 后端给 AI 工位分配 seat_index = 1000 + n；若前端把上限设成 240，
  // 这些序号会被判越界退回自动分配，AI 工位就会被挤到和人类抢槽，
  // 或者更糟——被 L2 的类型过滤整段丢掉（实测就是这样）。
  assert.doesNotMatch(
    view,
    /item\.seat_kind \?\? 'human'\) === 'human' && item\.dept_tenant_id/,
    'L2 不得只保留人类工位',
  )
  const model = readFileSync(new URL('./officeCampusModel.ts', import.meta.url), 'utf8')
  assert.match(model, /CAMPUS_MAX_SEATS = 10\d\d/, '工位上限必须覆盖 AI 的 1000+ 段')
  assert.match(model, /CAMPUS_AI_SEAT_BASE = 1000/, '必须显式声明 AI 序号起点')
})

test('视图模式切换走 computed setter，避免绕过还原逻辑', () => {
  // HUD 面包屑直接 emit update:campusView；若直连 ref 会跳过 backToOverview。
  assert.match(view, /const campusView = computed<CampusViewMode>\(\{/, '必须用 computed 包装')
  assert.match(view, /if \(value === 'overview'\) \{[\s\S]{0,80}backToOverview\(\)/, 'setter 必须委托 backToOverview')
})
