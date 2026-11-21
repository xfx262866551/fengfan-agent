import assert from 'node:assert/strict'
import { test } from 'node:test'
import { BRAND_LOCALES } from './brand.ts'
import { applyEnterpriseOverrides, getEnterpriseCopy } from './enterpriseOverrides.ts'
import enUS from './locales/en-US.ts'
import jaJP from './locales/ja-JP.ts'
import koKR from './locales/ko-KR.ts'
import ruRU from './locales/ru-RU.ts'
import zhCN from './locales/zh-CN.ts'
import zhTW from './locales/zh-TW.ts'

const RAW_BUNDLES = {
  'zh-CN': zhCN,
  'zh-TW': zhTW,
  'en-US': enUS,
  'ja-JP': jaJP,
  'ko-KR': koKR,
  'ru-RU': ruRU,
}

test('enterpriseOverrides replaces login & register demo copy across all 6 locales', () => {
  const merged = applyEnterpriseOverrides(RAW_BUNDLES)
  for (const locale of BRAND_LOCALES) {
    const platform = merged[locale].platform as Record<string, any>
    assert.ok(platform?.subtitle, `${locale}: platform.subtitle missing`)
    assert.ok(platform?.independentTenant, `${locale}: platform.independentTenant missing`)
    assert.notEqual(platform.rag, (RAW_BUNDLES[locale].platform as Record<string, any>).rag)
    assert.notEqual(
      platform.independentTenant,
      (RAW_BUNDLES[locale].platform as Record<string, any>).independentTenant,
    )
    const carouselStr = JSON.stringify(platform.carousel)
    assert.ok(!/WeKnora|BM25/i.test(carouselStr), `${locale}: technical demo text in carousel`)
  }
})

test('getEnterpriseCopy provides 4 starter cards and complete sections for every locale', () => {
  for (const locale of BRAND_LOCALES) {
    const copy = getEnterpriseCopy(locale)
    assert.ok(copy.onboarding.title)
    assert.ok(copy.login.dingtalkLogin)
    assert.equal(copy.creatChat.cards.length, 4, `${locale}: expected 4 scenario cards`)
    assert.ok(copy.canvas.submitReview)
    assert.ok(copy.canvas.pendingReview)
  }
})
