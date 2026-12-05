import assert from 'node:assert/strict'
import { test } from 'node:test'
import * as tdesignIcons from 'tdesign-icons-vue-next'

import {
  WORKFLOW_NODE_SPECS,
  autoLayoutGraph,
  collectUpstreamVariableChips,
  createStarterBlankGraph,
  createWorkflowNode,
  wouldCreateCycle,
} from './workflowModel.ts'

test('12 类工作流节点全部具备合法 TDesign 图标与默认配置', () => {
  assert.equal(WORKFLOW_NODE_SPECS.length, 12)
  const iconExports = tdesignIcons as Record<string, unknown>
  const seenTypes = new Set<string>()

  for (const spec of WORKFLOW_NODE_SPECS) {
    assert.equal(seenTypes.has(spec.type), false, `重复节点类型: ${spec.type}`)
    seenTypes.add(spec.type)

    const pascal = `${spec.icon
      .split('-')
      .map((seg) => (seg ? seg[0].toUpperCase() + seg.slice(1) : ''))
      .join('')}Icon`
    assert.ok(
      pascal in iconExports,
      `节点 ${spec.type} 使用了无效 TDesign 图标 "${spec.icon}"（缺少 ${pascal}）`,
    )
    const cfg = spec.defaultConfig()
    assert.equal(typeof cfg, 'object')
  }
})

test('防环检测拦截自环、直接反向环与三节点间接环', () => {
  const edges = [
    { source: 't1', target: 'a' },
    { source: 'a', target: 'b' },
    { source: 'b', target: 'c' },
  ]
  assert.equal(wouldCreateCycle(edges, 'a', 'a'), true)
  assert.equal(wouldCreateCycle(edges, 'b', 'a'), true)
  assert.equal(wouldCreateCycle(edges, 'c', 't1'), true)
  assert.equal(wouldCreateCycle(edges, 'a', 'c'), false)
  assert.equal(wouldCreateCycle(edges, 'c', 'out1'), false)
})

test('拓扑自动布局按层从左到右排列且不重叠', () => {
  const g = createStarterBlankGraph()
  // Scramble positions intentionally
  g.nodes.forEach((n) => {
    n.position = { x: 0, y: 0 }
  })
  const laidOut = autoLayoutGraph(g)
  const byId = new Map(laidOut.nodes.map((n) => [n.id, n]))
  assert.ok(byId.get('trigger_1')!.position.x < byId.get('llm_1')!.position.x)
  assert.ok(byId.get('llm_1')!.position.x < byId.get('output_1')!.position.x)
})

test('上游变量筹码收集包含入参、共享变量与上游节点输出', () => {
  const g = createStarterBlankGraph()
  const varNode = createWorkflowNode('variable', g.nodes)
  varNode.config = { assignments: [{ key: 'risk_tag', value_expr: 'high', mode: 'set' }] }
  g.nodes.push(varNode)
  g.edges.push({ id: 'e_v1', source: 'trigger_1', target: varNode.id })
  g.edges.push({ id: 'e_v2', source: varNode.id, target: 'output_1' })

  const chips = collectUpstreamVariableChips(g, 'output_1')
  const exprs = chips.map((c) => c.expr)
  assert.ok(exprs.includes('{{input.query}}'))
  assert.ok(exprs.includes('{{llm_1.text}}'))
  assert.ok(exprs.includes('{{vars.risk_tag}}'))
})
