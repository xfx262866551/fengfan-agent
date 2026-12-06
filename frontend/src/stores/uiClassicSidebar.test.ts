/**
 * 任务207/A113（阶段 9a）：经典左栏正式退役守护测试。
 *
 * 数字办公室 + 顶部导航 + 百宝箱/个人控制台 + 悬浮迷你窗 + ⌘K 已 100% 承载全站入口，
 * classicSidebarVisible 永久收敛为 false，且不再从 localStorage 恢复遗留旧菜单。
 */
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))

function readUiStoreSource(): string {
  return readFileSync(join(here, 'ui.ts'), 'utf8')
}

test('classicSidebarVisible 永久退役为 false，不再读取遗留 localStorage 开关', () => {
  const source = readUiStoreSource()
  const line = source
    .split('\n')
    .find((row) => row.includes('classicSidebarVisible:'))
  assert.ok(line, 'ui.ts 必须保留 classicSidebarVisible 兼容字段')
  assert.ok(
    line!.includes('classicSidebarVisible: false'),
    `classicSidebarVisible 必须恒为 false，实际：${line!.trim()}`,
  )
})

test('setClassicSidebarVisible 保持无副作用兼容并清理历史存储键', () => {
  const source = readUiStoreSource()
  const action = source.slice(source.indexOf('setClassicSidebarVisible'))
  assert.ok(action.length > 0, '保留 setClassicSidebarVisible 兼容动作')
  assert.ok(action.includes('this.classicSidebarVisible = false'))
  assert.ok(action.includes("localStorage.removeItem('office_classic_sidebar')"))
})
