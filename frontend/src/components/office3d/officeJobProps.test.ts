import assert from 'node:assert/strict'
import test from 'node:test'

import * as THREE from 'three'

// 任务187/A98：8 类岗位大类的道具映射。
//
// 断言的是「任何后端值都能落到一个真实存在的道具分支」以及
// 「岗位色条/文案 key 与后端 8 值白名单一致」——这两条一旦漂移，
// 3D 场景里就会出现空桌面或色条错位。

import {
  JOB_CATEGORY_COLORS,
  OFFICE_JOB_CATEGORIES,
  buildOfficeJobProps,
  disposeOfficeJobProps,
  jobCategoryAffectsLayout,
  jobCategoryLabelKey,
  normalizeJobCategory,
} from '../../components/office3d/OfficeJobProps.ts'

/** 桌面高度（与 OfficeWorkstationGrid.DESK_HEIGHT 一致）。 */
const DESK_HEIGHT = 0.74

test('岗位大类白名单与后端 8 值一致', () => {
  assert.deepEqual([...OFFICE_JOB_CATEGORIES], [
    'engineering',
    'product',
    'design',
    'ops',
    'sales',
    'finance_hr',
    'executive',
    'general',
  ])
})

test('未知/空/大小写混杂的岗位都会归到 general（绝不返回空值）', () => {
  for (const raw of ['', undefined, 'unknown', 'ENGINEERING-ISH', '  ']) {
    assert.equal(normalizeJobCategory(raw), 'general', `输入 ${String(raw)} 应回落 general`)
  }
  // 合法值大小写不敏感。
  assert.equal(normalizeJobCategory('ENGINEERING'), 'engineering')
  assert.equal(normalizeJobCategory(' Finance_HR '), 'finance_hr')
})

test('8 类岗位都有唯一的色条颜色（互不重复）', () => {
  const colors = new Set<string>()
  for (const category of OFFICE_JOB_CATEGORIES) {
    const color = JOB_CATEGORY_COLORS[category]
    assert.match(color, /^#[0-9a-f]{6}$/i, `${category} 的颜色 ${color} 不是 6 位 Hex`)
    colors.add(color.toLowerCase())
  }
  assert.equal(colors.size, OFFICE_JOB_CATEGORIES.length, '岗位色条必须互不重复')
})

test('岗位文案 key 落在 i18n 既有命名空间下', () => {
  for (const category of OFFICE_JOB_CATEGORIES) {
    const key = jobCategoryLabelKey(category)
    assert.equal(key, `officeCollaboration.config.members.categories.${category}`)
  }
  // 未知值同样落到 general 的 key，不会产生死键。
  assert.equal(
    jobCategoryLabelKey('mystery'),
    'officeCollaboration.config.members.categories.general',
  )
})

test('general 不参与布局签名（极简笔记本不值得重建整场）', () => {
  assert.equal(jobCategoryAffectsLayout('general'), false)
  assert.equal(jobCategoryAffectsLayout(''), false)
  for (const category of OFFICE_JOB_CATEGORIES) {
    if (category === 'general') continue
    assert.equal(jobCategoryAffectsLayout(category), true, `${category} 必须参与布局签名`)
  }
})

/**
 * 任务187 复核返工 P1-3：8 类道具必须落在桌面高度上。
 *
 * 缺陷原貌：道具子网格内部已按 y≈0.76..1.06 摆好，OfficeWorkstationGrid 又
 * `props.group.position.set(x, DESK_HEIGHT, z)` 抬了一次，整体悬空 0.74m
 * （:18081 实测全部 8 类道具都飘在桌面上方一人高处）。
 *
 * 这条断言直接把「道具包围盒最低点」钉在桌面高度附近：既不允许悬空，
 * 也不允许沉进桌面里（例如误改成把基座设在 y=0）。
 */
test('8 类岗位道具的包围盒最低点落在桌面高度（不悬空、不陷入桌面）', () => {
  const MIN_Y = 0.72
  const MAX_Y = 0.85
  try {
    for (const category of OFFICE_JOB_CATEGORIES) {
      const props = buildOfficeJobProps(category)
      // 子网格自带桌面高度定位，组本身必须是原点（叠加偏移就是 P1-3 的缺陷）。
      assert.equal(
        props.group.position.y,
        0,
        `${category} 的道具组不得再叠加桌面高度（P1-3 悬空根因）`,
      )
      const box = new THREE.Box3().setFromObject(props.group)
      assert.ok(Number.isFinite(box.min.y), `${category} 的包围盒必须是有限值`)
      assert.ok(
        box.min.y >= MIN_Y && box.min.y <= MAX_Y,
        `${category} 道具 min.y=${box.min.y.toFixed(3)} 必须落在桌面 [${MIN_Y}, ${MAX_Y}]，`
          + `否则就是悬空或陷入桌面（DESK_HEIGHT=${DESK_HEIGHT}）`,
      )
      // 顶面必须高于桌面：道具得看得见，不能整块埋进桌板。
      assert.ok(
        box.max.y > DESK_HEIGHT,
        `${category} 道具必须立在桌面上方（max.y=${box.max.y.toFixed(3)}）`,
      )
    }
  } finally {
    // 共享资源池是模块级的：测试后释放，避免影响同进程内的其他用例。
    disposeOfficeJobProps()
  }
})
