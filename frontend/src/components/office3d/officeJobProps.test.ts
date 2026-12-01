import assert from 'node:assert/strict'
import test from 'node:test'

// 任务187/A98：8 类岗位大类的道具映射。
//
// 断言的是「任何后端值都能落到一个真实存在的道具分支」以及
// 「岗位色条/文案 key 与后端 8 值白名单一致」——这两条一旦漂移，
// 3D 场景里就会出现空桌面或色条错位。

import {
  JOB_CATEGORY_COLORS,
  OFFICE_JOB_CATEGORIES,
  jobCategoryAffectsLayout,
  jobCategoryLabelKey,
  normalizeJobCategory,
} from '../../components/office3d/OfficeJobProps.ts'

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
