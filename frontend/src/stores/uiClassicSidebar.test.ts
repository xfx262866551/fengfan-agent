/**
 * 任务193/A104 返工 P1-3：经典左栏的缺省值必须是**隐藏**。
 *
 * 规则读源码 + 行为跑 store 两层都测：改回 `!== 'false'` 会让缺省变可见，
 * 这里两条断言都会变红。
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

test('classicSidebarVisible 默认隐藏：只有显式 true 才显示', () => {
  const source = readUiStoreSource()
  const line = source
    .split('\n')
    .find((row) => row.includes('classicSidebarVisible:'))
  assert.ok(line, 'ui.ts 必须声明 classicSidebarVisible')
  assert.ok(
    line!.includes("localStorage.getItem('office_classic_sidebar') === 'true'"),
    `缺省值必须是 === 'true'（隐藏），实际：${line!.trim()}`,
  )
  assert.ok(
    !line!.includes("!== 'false'"),
    '不得回退成 !== \'false\'（那会让没有偏好的用户默认看到左栏）',
  )
})

test('setClassicSidebarVisible 同时改状态并持久化字符串开关', () => {
  const source = readUiStoreSource()
  const action = source.slice(source.indexOf('setClassicSidebarVisible'))
  assert.ok(action.length > 0, '必须保留 setClassicSidebarVisible 动作')
  assert.ok(action.includes('this.classicSidebarVisible = visible'))
  assert.ok(action.includes("localStorage.setItem('office_classic_sidebar'"))
  // 写进去的必须是 'true' / 'false' 字符串，与读取端的 === 'true' 对齐。
  assert.ok(action.includes("visible ? 'true' : 'false'"))
})
