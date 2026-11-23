import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

// 任务150/A76 改动 G 复验回归：弹层方向必须真的生效，而不是"传了但被翻转抵消"。
//
// 背景：首轮只加了 reasoningMenuPlacement（默认 top-right，新对话页传
// bottom-start），但 @popperjs 默认启用 flip modifier——指定方向空间不足时它
// 会自动翻到另一侧。新对话页输入框在下半页，bottom-start 经常被判"下方不够"
// 而翻回上方，正好压住欢迎标题。所以真正修复必须同时：
//   ① placement 可配；② popperOptions 显式关掉 flip。
//
// 这是源码级断言（与 Input-field.reasoning.test.ts 同一套做法）：行为本身由
// 真机双分辨率截图验证，这里只钉住"这两条配置别被后来的改动删掉"。

const source = readFileSync(new URL('./Input-field.vue', import.meta.url), 'utf8')

test('思考菜单的 placement 来自可配置 prop（不再硬编码 top-right）', () => {
  // 模板里必须是 :placement="reasoningMenuPlacement"，不能是字面量 placement="top-right"
  assert.match(source, /:placement="reasoningMenuPlacement"/,
    'placement 必须绑定到 prop，否则宿主页面无法决定展开方向')
  assert.doesNotMatch(source, /<t-popup[^>]*\splacement="top-right"/,
    '思考菜单不得再硬编码 top-right')
})

test('placement prop 默认值保持 top-right（普通会话页行为不变）', () => {
  assert.match(source, /reasoningMenuPlacement:\s*\{[\s\S]{0,160}default:\s*'top-right'/,
    '默认必须是 top-right：普通会话页输入框贴底，向上展开才不会被裁')
})

test('popperOptions 显式关闭 flip（否则会被自动翻转抵消）', () => {
  assert.match(source, /:popper-options="reasoningPopperOptions"/,
    't-popup 必须接收 popper-options，否则关不掉 flip')
  assert.match(source, /name:\s*'flip',\s*enabled:\s*false/,
    'flip 必须被显式禁用：popper 默认 flip 会覆盖命名 placement')
})

test('新对话页传入 bottom-start', () => {
  const welcome = readFileSync(new URL('../views/creatChat/creatChat.vue', import.meta.url), 'utf8')
  assert.match(welcome, /reasoning-menu-placement="bottom-start"/,
    '新对话页输入框在页面中部、标题紧贴上方，必须向下展开')
})
