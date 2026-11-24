import assert from 'node:assert/strict'
import { describe, it } from 'node:test'
import { ref } from 'vue'

import {
  detectSlashCommand,
  extractVariables,
  filterTemplates,
  groupTemplates,
  renderTemplate,
  useSlashTemplates,
} from './slashTemplates'
import type { PromptTemplate } from '@/api/prompt-template'

function tpl(over: Partial<PromptTemplate> = {}): PromptTemplate {
  return {
    id: 't1',
    tenant_id: 1,
    scope: 'company',
    title: '标题',
    body: '正文',
    variables: [],
    sort_order: 100,
    enabled: true,
    created_by_user_id: 'u',
    created_at: '',
    updated_at: '',
    ...over,
  }
}

describe('detectSlashCommand', () => {
  it('行首单个 / 触发', () => {
    assert.deepEqual(detectSlashCommand('/', 1), { start: 0, query: '' })
  })

  it('空白后的 / 触发', () => {
    assert.deepEqual(detectSlashCommand('请用 /合同', 6), { start: 3, query: '合同' })
  })

  it('行首 / 加关键词触发', () => {
    assert.deepEqual(detectSlashCommand('/周报', 3), { start: 0, query: '周报' })
  })

  // 负对照：这些日常输入绝不能弹模板菜单。
  it('URL 里的 / 不触发', () => {
    assert.equal(detectSlashCommand('http://example.com', 19), null)
  })

  it('日期里的 / 不触发', () => {
    assert.equal(detectSlashCommand('2026/11/24', 10), null)
  })

  it('分数不触发', () => {
    assert.equal(detectSlashCommand('1/2', 3), null)
  })

  // 打了空格说明在写正文，菜单该收起来。
  it('/ 之后有空格则不触发', () => {
    assert.equal(detectSlashCommand('/ 合同', 4), null)
  })

  it('没有 / 返回 null', () => {
    assert.equal(detectSlashCommand('普通文本', 4), null)
  })

  it('光标越界返回 null', () => {
    assert.equal(detectSlashCommand('/a', 99), null)
    assert.equal(detectSlashCommand('/a', -1), null)
  })
})

describe('extractVariables', () => {
  it('识别中文变量并保序', () => {
    assert.deepEqual(extractVariables('为 {{部门}} 起草关于 {{事由}} 的通知'), ['部门', '事由'])
  })

  it('同名只留一次', () => {
    assert.deepEqual(extractVariables('{{a}} 和 {{b}} 和 {{a}}'), ['a', 'b'])
  })

  it('带空格的写法也识别', () => {
    assert.deepEqual(extractVariables('{{ 部门 }}'), ['部门'])
  })

  it('没有变量返回空数组', () => {
    assert.deepEqual(extractVariables('没有占位'), [])
    assert.deepEqual(extractVariables('单花括号 {name}'), [])
    assert.deepEqual(extractVariables('空变量 {{}}'), [])
  })
})

describe('renderTemplate', () => {
  it('提供值就替换', () => {
    assert.equal(
      renderTemplate('为 {{部门}} 起草', { 部门: '研发部' }),
      '为 研发部 起草',
    )
  })

  // 负对照：未提供的变量必须原样保留，方便用户发现漏填。
  it('未提供的变量原样保留', () => {
    assert.equal(
      renderTemplate('{{部门}} 关于 {{事由}}', { 部门: '市场部' }),
      '市场部 关于 {{事由}}',
    )
  })

  it('空取值表时原样返回', () => {
    assert.equal(renderTemplate('{{a}}', {}), '{{a}}')
  })

  it('空串取值会被真的替换成空', () => {
    assert.equal(renderTemplate('[{{a}}]', { a: '' }), '[]')
  })

  it('带空格写法可替换', () => {
    assert.equal(renderTemplate('{{ 部门 }}', { 部门: '财务部' }), '财务部')
  })
})

describe('filterTemplates', () => {
  const list = [
    tpl({ id: '1', title: '合同审查', body: '审查 {{合同}}' }),
    tpl({ id: '2', title: '周报', body: '写周报', group_name: '例行' }),
  ]

  it('空查询返回全部', () => {
    assert.equal(filterTemplates(list, '').length, 2)
    assert.equal(filterTemplates(list, '   ').length, 2)
  })

  it('按标题匹配', () => {
    assert.deepEqual(filterTemplates(list, '合同').map((t) => t.id), ['1'])
  })

  it('按分组匹配', () => {
    assert.deepEqual(filterTemplates(list, '例行').map((t) => t.id), ['2'])
  })

  it('按正文匹配', () => {
    assert.deepEqual(filterTemplates(list, '写周报').map((t) => t.id), ['2'])
  })

  it('大小写不敏感', () => {
    const en = [tpl({ id: 'x', title: 'Contract Review' })]
    assert.equal(filterTemplates(en, 'contract').length, 1)
    assert.equal(filterTemplates(en, 'CONTRACT').length, 1)
  })

  it('无匹配返回空', () => {
    assert.deepEqual(filterTemplates(list, '不存在'), [])
  })
})

describe('groupTemplates', () => {
  it('按 company → department → personal 排序', () => {
    const list = [
      tpl({ id: 'p', scope: 'personal' }),
      tpl({ id: 'c', scope: 'company' }),
      tpl({ id: 'd', scope: 'department' }),
    ]
    const groups = groupTemplates(list)
    assert.deepEqual(groups.map((g) => g.scope), ['company', 'department', 'personal'])
    assert.deepEqual(groups.map((g) => g.items[0]?.id), ['c', 'd', 'p'])
  })

  it('空分组被跳过', () => {
    const groups = groupTemplates([tpl({ id: 'c', scope: 'company' })])
    assert.deepEqual(groups.map((g) => g.scope), ['company'])
  })

  it('同作用域内保持输入顺序', () => {
    const groups = groupTemplates([
      tpl({ id: 'a', scope: 'company' }),
      tpl({ id: 'b', scope: 'company' }),
    ])
    assert.deepEqual(groups[0].items.map((t) => t.id), ['a', 'b'])
  })
})

describe('useSlashTemplates', () => {
  it('filtered 顺序与 company → department → personal 分组展示完全一致', () => {
    const list = ref([
      tpl({ id: 'p1', scope: 'personal', title: '个人' }),
      tpl({ id: 'c1', scope: 'company', title: '公司' }),
      tpl({ id: 'd1', scope: 'department', title: '部门' }),
    ])
    const slash = useSlashTemplates(list)
    slash.openAt(0, '')
    assert.deepEqual(
      slash.filtered.value.map((t) => t.id),
      slash.groups.value.flatMap((g) => g.items).map((t) => t.id),
    )
    assert.deepEqual(slash.filtered.value.map((t) => t.id), ['c1', 'd1', 'p1'])

    slash.move(1)
    assert.equal(slash.activeIndex.value, 1)
    slash.openAt(0, '部门')
    assert.equal(slash.activeIndex.value, 0)
    assert.deepEqual(slash.filtered.value.map((t) => t.id), ['d1'])

    slash.openAt(0, '不存在')
    assert.equal(slash.filtered.value.length, 0)
    slash.move(1)
    assert.equal(slash.activeIndex.value, 0)
  })
})
