import assert from 'node:assert/strict'
import test from 'node:test'
import { calcUsagePercent, microsToYuanText, tokensToDisplay, yuanToMicros } from './budgetQuotaFormat.ts'

test('budget-quota formatting and conversion helpers handle edge values safely', () => {
  assert.equal(microsToYuanText(0), '¥0.00')
  assert.equal(microsToYuanText(5000), '¥0.0050')
  assert.equal(microsToYuanText(2_500_000), '¥2.50')
  assert.equal(yuanToMicros(1.25), 1_250_000)
  assert.equal(yuanToMicros(-3), 0)
  assert.equal(tokensToDisplay(123456), '123,456')
  assert.equal(tokensToDisplay(0), '0')
  assert.equal(calcUsagePercent(800, 1000), 80)
  assert.equal(calcUsagePercent(1500, 1000), 150)
  assert.equal(calcUsagePercent(500, 0), 0)
})
