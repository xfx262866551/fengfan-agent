import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

/**
 * 任务177/A88：引用卡片的「已过期参考」角标。
 *
 * 后端在 demote 策略下会透传 `is_expired` 与 `expires_at`，前端必须在引用处
 * 显式标注——否则过期文档会被当成现行制度引用，这是本任务的数据正确性要求。
 *
 * 这里断言的是「数据流 + 渲染条件」两段，而不是截图：
 *   1. 分组必须把 is_expired 从任意一条引用冒泡到整组（同一文档有效期相同）；
 *   2. 角标只在 isExpired 为真时渲染，且带可读的完整有效期 tooltip。
 */

const source = readFileSync(new URL('./docInfo.vue', import.meta.url), 'utf8')

test('reference groups bubble the expired flag from any chunk', () => {
  // 分组初始化把 isExpired 置 false，并在合并时按 item.is_expired 冒泡。
  assert.match(source, /isExpired:\s*false/)
  assert.match(source, /if \(item\.is_expired\) group\.isExpired = true/)
  // 有效期同样只补一次，避免被后续空值覆盖。
  assert.match(source, /if \(!group\.expiresAt && item\.expires_at\) group\.expiresAt = item\.expires_at/)
})

test('expired badge renders only for expired groups and explains the date', () => {
  assert.match(source, /<span v-if="group\.isExpired" class="doc-group-expired"/)
  // tooltip 带具体日期；没有日期时退回不带日期的文案。
  assert.match(source, /\$t\('chat\.expiredReferenceHint', \{ date: formatExpiryDate\(group\.expiresAt\) \}\)/)
  assert.match(source, /\$t\('chat\.expiredReference'\)/)
  // 角标必须真的显示文本，而不是空壳。
  assert.doesNotMatch(source, /<span v-if="group\.isExpired"[^>]*>\s*<\/span>/)
})

test('expired badge is styled as a non-blocking amber tag', () => {
  assert.match(source, /\.doc-group-expired \{[\s\S]{0,400}?var\(--td-warning-color\)/)
  assert.match(source, /\.doc-group-expired \{[\s\S]{0,400}?white-space: nowrap/)
  // 不用错误红：过期文档仍有参考价值。
  assert.doesNotMatch(source, /\.doc-group-expired \{[\s\S]{0,300}?--td-error-color/)
})

test('expiry tooltip keys exist in all six locales', () => {
  for (const locale of ['zh-CN', 'zh-TW', 'en-US', 'ja-JP', 'ko-KR', 'ru-RU']) {
    const text = readFileSync(new URL(`../../../i18n/locales/${locale}.ts`, import.meta.url), 'utf8')
    assert.match(text, /expiredReference:\s*'[^']+'/, `${locale} missing expiredReference`)
    assert.match(text, /expiredReferenceHint:\s*'[^']*\{date\}[^']*'/, `${locale} hint must interpolate {date}`)
    // 策略面板的三档词条也必须齐全。
    for (const key of ['remindOnly', 'demote', 'exclude', 'navTitle', 'noDeleteHint']) {
      assert.match(text, new RegExp(`${key}:\\s*'[^']+'`), `${locale} missing expiryPolicy.${key}`)
    }
  }
})
