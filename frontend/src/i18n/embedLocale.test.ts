import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'

import { createI18n } from 'vue-i18n'

import {
  EMBED_MESSAGES,
  normalizeEmbedLocale,
  SUPPORTED_LOCALES,
} from './embed.ts'
import { LOCALE_BUNDLES, getLocaleValueAtPath } from './localeKeyAudit.ts'

/**
 * E13: keys rendered by shared chat components (AgentStreamDisplay, SearchResults)
 * inside the embed page. Each embed locale must carry its own translation, identical
 * to the main-app authoritative wording (ko-KR / ru-RU are patched over en-US, so a
 * missing patch would silently fall back to English).
 */
const EMBED_SHARED_KEYS = [
  'chat.canvas.viewInCanvas',
  'chat.canvas.defaultTitle',
  'agent.contextCompacted',
  'agent.contextCompactedSummary',
  'agent.contextCompactedDegraded',
  'agentStream.pageAccess.viewed',
  'agentStream.collaboration.waiting',
  'agentStream.collaboration.status.waiting',
  'agentStream.attachmentTarget.list',
  'agentStream.attachmentTarget.file',
  'agentStream.attachmentTarget.images',
  'agentStream.attachmentTarget.imagesUnnamed',
  'agentStream.attachmentTarget.image',
  'agentStream.attachmentTarget.imageUnnamed',
  'agenticRag.correctiveHopBadge',
] as const

const SAMPLE_PARAMS = { before: 1200, after: 300, location: '/docs', name: 'a.pdf', n: 2 }

function placeholders(value: string): string[] {
  return [...value.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort()
}

const EXPECTED_CONVERSATION_TIME_KEYS = [
  'today',
  'yesterday',
  'thisYear',
  'otherYear',
] as const

const EXPECTED_REFERENCES_DRAWER_KEYS = [
  'referencesDrawerTitle',
  'referencesDrawerTitleWeb',
  'referencesDrawerTitleDocs',
  'referencesDrawerTitleTools',
  'referencesDrawerTitleMixed',
  'referencesDrawerWebSection',
  'referencesDrawerDocsSection',
  'referencesDrawerToolsSection',
  'referencesDrawerEmpty',
] as const

test('supported embed locales include zh-CN, zh-TW, en-US, ko-KR, ja-JP, ru-RU', () => {
  assert.deepEqual([...SUPPORTED_LOCALES].sort(), ['en-US', 'ja-JP', 'ko-KR', 'ru-RU', 'zh-CN', 'zh-TW'].sort())
})

test('every supported locale defines conversationTime and referencesDrawer in chat', () => {
  for (const locale of SUPPORTED_LOCALES) {
    const bundle = EMBED_MESSAGES[locale] as {
      chat?: Record<string, unknown>
      common?: Record<string, unknown>
    }
    assert.ok(bundle, `Locale bundle for ${locale} must exist`)
    assert.ok(bundle.chat, `Locale bundle for ${locale} must have chat section`)

    // conversationTime checks
    const conversationTime = bundle.chat.conversationTime as Record<string, string> | undefined
    assert.ok(
      conversationTime && typeof conversationTime === 'object',
      `Locale ${locale} is missing chat.conversationTime`,
    )
    for (const key of EXPECTED_CONVERSATION_TIME_KEYS) {
      assert.equal(
        typeof conversationTime[key],
        'string',
        `Locale ${locale} is missing chat.conversationTime.${key}`,
      )
      assert.ok(
        conversationTime[key].trim().length > 0,
        `chat.conversationTime.${key} in ${locale} should not be empty`,
      )
      assert.ok(
        conversationTime[key].includes('{time}'),
        `chat.conversationTime.${key} in ${locale} must include {time} placeholder`,
      )
    }

    // referencesDrawer checks
    const chatBag = bundle.chat as Record<string, unknown>
    for (const key of EXPECTED_REFERENCES_DRAWER_KEYS) {
      const val: unknown = chatBag[key]
      assert.equal(
        typeof val,
        'string',
        `Locale ${locale} is missing chat.${key}`,
      )
      assert.ok(
        (val as string).trim().length > 0,
        `chat.${key} in ${locale} should not be empty`,
      )
    }

    // common.close check
    assert.ok(bundle.common, `Locale bundle for ${locale} must have common section`)
    assert.equal(
      typeof bundle.common.close,
      'string',
      `Locale ${locale} is missing common.close`,
    )
    assert.ok(
      (bundle.common.close as string).trim().length > 0,
      `common.close in ${locale} should not be empty`,
    )
  }
})

test('locale-specific translations match expected strings for missing keys', () => {
  // zh-CN
  const zhChat = EMBED_MESSAGES['zh-CN'].chat as Record<string, any>
  const zhCommon = EMBED_MESSAGES['zh-CN'].common as Record<string, any>
  assert.equal(zhChat.conversationTime.today, '今天 {time}')
  assert.equal(zhChat.conversationTime.yesterday, '昨天 {time}')
  assert.equal(zhChat.conversationTime.thisYear, '{month}月{day}日 {time}')
  assert.equal(zhChat.conversationTime.otherYear, '{year}年{month}月{day}日 {time}')
  assert.equal(zhChat.referencesDrawerTitleDocs, '文档来源')
  assert.equal(zhChat.referencesDrawerEmpty, '暂无参考来源')
  assert.equal(zhCommon.close, '关闭')

  // en-US
  const enChat = EMBED_MESSAGES['en-US'].chat as Record<string, any>
  const enCommon = EMBED_MESSAGES['en-US'].common as Record<string, any>
  assert.equal(enChat.conversationTime.today, 'Today {time}')
  assert.equal(enChat.conversationTime.yesterday, 'Yesterday {time}')
  assert.equal(enChat.conversationTime.thisYear, '{month}/{day} {time}')
  assert.equal(enChat.conversationTime.otherYear, '{month}/{day}/{year} {time}')
  assert.equal(enChat.referencesDrawerTitleDocs, 'Document sources')
  assert.equal(enChat.referencesDrawerEmpty, 'No sources available')
  assert.equal(enCommon.close, 'Close')

  // ja-JP
  const jaChat = EMBED_MESSAGES['ja-JP'].chat as Record<string, any>
  const jaCommon = EMBED_MESSAGES['ja-JP'].common as Record<string, any>
  assert.equal(jaChat.conversationTime.today, '今日{time}')
  assert.equal(jaChat.conversationTime.yesterday, '昨日{time}')
  assert.equal(jaChat.referencesDrawerTitleDocs, 'ドキュメントの出典')
  assert.equal(jaChat.referencesDrawerEmpty, '出典はありません')
  assert.equal(jaCommon.close, '閉じる')

  // ko-KR
  const koChat = EMBED_MESSAGES['ko-KR'].chat as Record<string, any>
  const koCommon = EMBED_MESSAGES['ko-KR'].common as Record<string, any>
  assert.equal(koChat.conversationTime.today, '오늘 {time}')
  assert.equal(koChat.conversationTime.yesterday, '어제 {time}')
  assert.equal(koChat.conversationTime.thisYear, '{month}월 {day}일 {time}')
  assert.equal(koChat.conversationTime.otherYear, '{year}년 {month}월 {day}일 {time}')
  assert.equal(koChat.referencesDrawerTitleDocs, '문서 출처')
  assert.equal(koChat.referencesDrawerEmpty, '참고 출처가 없습니다')
  assert.equal(koCommon.close, '닫기')

  // ru-RU
  const ruChat = EMBED_MESSAGES['ru-RU'].chat as Record<string, any>
  const ruCommon = EMBED_MESSAGES['ru-RU'].common as Record<string, any>
  assert.equal(ruChat.conversationTime.today, 'Сегодня {time}')
  assert.equal(ruChat.conversationTime.yesterday, 'Вчера {time}')
  assert.equal(ruChat.conversationTime.thisYear, '{day}.{month} {time}')
  assert.equal(ruChat.conversationTime.otherYear, '{day}.{month}.{year} {time}')
  assert.equal(ruChat.referencesDrawerTitleDocs, 'Документы')
  assert.equal(ruChat.referencesDrawerEmpty, 'Источники отсутствуют')
  assert.equal(ruCommon.close, 'Закрыть')
})

test('normalizeEmbedLocale maps tags accurately with fallback to zh-CN', () => {
  assert.equal(normalizeEmbedLocale('zh-CN'), 'zh-CN')
  assert.equal(normalizeEmbedLocale('zh'), 'zh-CN')
  assert.equal(normalizeEmbedLocale('ZH-cn'), 'zh-CN')
  // 繁中變體不得被通用 'zh' 規則吞掉
  assert.equal(normalizeEmbedLocale('zh-TW'), 'zh-TW')
  assert.equal(normalizeEmbedLocale('zh-tw'), 'zh-TW')
  assert.equal(normalizeEmbedLocale('ZH-TW'), 'zh-TW')
  assert.equal(normalizeEmbedLocale('zh-Hant'), 'zh-TW')
  assert.equal(normalizeEmbedLocale('zh-Hant-TW'), 'zh-TW')
  assert.equal(normalizeEmbedLocale('zh-HK'), 'zh-TW')
  assert.equal(normalizeEmbedLocale('zh-MO'), 'zh-TW')
  assert.equal(normalizeEmbedLocale('en-US'), 'en-US')
  assert.equal(normalizeEmbedLocale('en'), 'en-US')
  assert.equal(normalizeEmbedLocale('EN-gb'), 'en-US')
  assert.equal(normalizeEmbedLocale('ja-JP'), 'ja-JP')
  assert.equal(normalizeEmbedLocale('ja'), 'ja-JP')
  assert.equal(normalizeEmbedLocale('ko-KR'), 'ko-KR')
  assert.equal(normalizeEmbedLocale('ko'), 'ko-KR')
  assert.equal(normalizeEmbedLocale('ru-RU'), 'ru-RU')
  assert.equal(normalizeEmbedLocale('ru'), 'ru-RU')
  assert.equal(normalizeEmbedLocale('unknown-locale'), 'zh-CN')
  assert.equal(normalizeEmbedLocale('   '), 'zh-CN')
})

test('E13: embed shared keys exist in every locale and match main-app authoritative wording', () => {
  const failures: string[] = []
  for (const locale of SUPPORTED_LOCALES) {
    const embedBundle = EMBED_MESSAGES[locale]
    const mainBundle = LOCALE_BUNDLES[locale]
    for (const key of EMBED_SHARED_KEYS) {
      const embedValue = getLocaleValueAtPath(embedBundle, key)
      const mainValue = getLocaleValueAtPath(mainBundle, key)
      if (typeof mainValue !== 'string' || !mainValue.trim()) {
        failures.push(`${locale}: main-app locale lacks authoritative ${key}`)
        continue
      }
      if (typeof embedValue !== 'string' || !embedValue.trim()) {
        failures.push(`${locale}: embed missing ${key}`)
        continue
      }
      if (embedValue !== mainValue) {
        failures.push(`${locale}: embed ${key}=${JSON.stringify(embedValue)} differs from main ${JSON.stringify(mainValue)}`)
      }
      if (placeholders(embedValue).join(',') !== placeholders(mainValue).join(',')) {
        failures.push(`${locale}: placeholder mismatch for ${key}`)
      }
    }
  }
  assert.deepEqual(failures, [], failures.join('\n'))
})

test('E13: non-English embed locales do not fall back to English for shared keys', () => {
  const en = EMBED_MESSAGES['en-US']
  const failures: string[] = []
  for (const locale of SUPPORTED_LOCALES) {
    if (locale === 'en-US') continue
    for (const key of EMBED_SHARED_KEYS) {
      const value = getLocaleValueAtPath(EMBED_MESSAGES[locale], key)
      const enValue = getLocaleValueAtPath(en, key)
      // Pure-placeholder strings like "{before} → {after} tokens" may legitimately coincide;
      // compare against the main app to tell real localisation from English leakage.
      const mainEn = getLocaleValueAtPath(LOCALE_BUNDLES['en-US'], key)
      const mainLocal = getLocaleValueAtPath(LOCALE_BUNDLES[locale], key)
      if (value === enValue && mainLocal !== mainEn) {
        failures.push(`${locale}: ${key} falls back to English ${JSON.stringify(value)}`)
      }
    }
  }
  assert.deepEqual(failures, [], failures.join('\n'))
})

test('E13: vue-i18n t() resolves shared keys in every embed locale without returning the raw key', () => {
  const missingWarnings: string[] = []
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    // No fallback: a key missing from the active locale must surface as the raw key.
    fallbackLocale: false,
    warnHtmlMessage: false,
    missingWarn: false,
    fallbackWarn: false,
    missing: (locale, key) => {
      missingWarnings.push(`${locale}: ${key}`)
    },
    messages: EMBED_MESSAGES,
  })
  const failures: string[] = []
  for (const locale of SUPPORTED_LOCALES) {
    i18n.global.locale.value = locale
    for (const key of EMBED_SHARED_KEYS) {
      const rendered = i18n.global.t(key, SAMPLE_PARAMS)
      if (!rendered || rendered === key || !rendered.trim()) {
        failures.push(`${locale}: t('${key}') returned ${JSON.stringify(rendered)}`)
      } else if (/\{\w+\}/.test(rendered)) {
        failures.push(`${locale}: t('${key}') left unresolved placeholder ${JSON.stringify(rendered)}`)
      }
    }
  }
  assert.deepEqual(failures, [], failures.join('\n'))
  assert.deepEqual(missingWarnings, [], missingWarnings.join('\n'))
})

test('E13: embed page hides the host-less canvas button in AgentStreamDisplay', () => {
  const srcRoot = join(dirname(fileURLToPath(import.meta.url)), '..')
  const vue = readFileSync(join(srcRoot, 'views/chat/components/AgentStreamDisplay.vue'), 'utf8')
  const buttons = [...vue.matchAll(/<t-button\b[^>]*handleViewInCanvas\(event\)[^>]*>/g)].map((m) => m[0])
  assert.ok(buttons.length > 0, 'canvas button with handleViewInCanvas(event) not found')
  for (const tag of buttons) {
    assert.ok(tag.includes('v-if="!embeddedMode"'), `canvas button must be hidden in embedded mode: ${tag}`)
  }
})
