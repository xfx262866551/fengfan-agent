import { watch } from 'vue'
import { createI18n } from 'vue-i18n'
import zhCN from './locales/zh-CN.ts'
import { BUILT_IN_DEFAULT, resolveDefaultLocale } from './resolveDefaultLocale.ts'
import { pluralRules } from './pluralizationRules.ts'
import { applyBrandOverrides } from './brand.ts'
import { applyEnterpriseOverrides } from './enterpriseOverrides.ts'
import { syncDocumentMetaForLocale } from './localProjectCopy.ts'

// 任务214/A120：首屏仅同步打包默认主语种 zh-CN，其余 5 国语言按需异步分块加载（减少 ~1.35 MB 首屏 JS），
// 加载后同样经过 applyEnterpriseOverrides + applyBrandOverrides 双层覆盖。
const messages = applyBrandOverrides(applyEnterpriseOverrides({
  'zh-CN': zhCN,
} as any))

const LOCALE_LOADERS: Record<string, () => Promise<{ default: Record<string, any> }>> = {
  'zh-TW': () => import('./locales/zh-TW.ts'),
  'en-US': () => import('./locales/en-US.ts'),
  'ru-RU': () => import('./locales/ru-RU.ts'),
  'ko-KR': () => import('./locales/ko-KR.ts'),
  'ja-JP': () => import('./locales/ja-JP.ts'),
}

const loadedLocales = new Set<string>(['zh-CN'])
const inflightLoads = new Map<string, Promise<void>>()

// User's explicit past choice wins; otherwise use the deployment default.
const savedLocale = (typeof localStorage !== 'undefined' ? localStorage.getItem('locale') : null) || resolveDefaultLocale(
  typeof window !== 'undefined' ? window.__RUNTIME_CONFIG__?.DEFAULT_LOCALE : undefined,
  import.meta.env?.VITE_DEFAULT_LOCALE,
)

const i18n = createI18n({
  legacy: false,
  locale: savedLocale,
  fallbackLocale: 'zh-CN',
  globalInjection: true,
  pluralRules,
  warnHtmlMessage: false,
  messages,
})

export async function ensureLocaleLoaded(targetLocale: string): Promise<void> {
  const normalized = targetLocale || BUILT_IN_DEFAULT
  if (loadedLocales.has(normalized)) return
  const loader = LOCALE_LOADERS[normalized]
  if (!loader) return
  const existing = inflightLoads.get(normalized)
  if (existing) return existing

  const p = loader()
    .then((mod) => {
      const merged = applyBrandOverrides(
        applyEnterpriseOverrides({ [normalized]: mod.default } as any),
      ) as Record<string, any>
      i18n.global.setLocaleMessage(normalized as any, merged[normalized] || mod.default)
      loadedLocales.add(normalized)
    })
    .catch((err) => {
      // Never white-screen the SPA if a locale chunk fails to fetch; fall back to bundled zh-CN.
      console.warn(`[i18n] Failed to lazy-load locale "${normalized}", falling back to zh-CN:`, err)
    })
    .finally(() => {
      inflightLoads.delete(normalized)
    })
  inflightLoads.set(normalized, p)
  return p
}

// Kick off non-zh-CN initial locale load immediately if needed
if (savedLocale !== 'zh-CN') {
  void ensureLocaleLoaded(savedLocale)
}

// Keep HTML lang, document.title, and meta keywords/description aligned with active locale.
watch(
  () => String(i18n.global.locale.value || BUILT_IN_DEFAULT),
  (nextLocale) => {
    syncDocumentMetaForLocale(nextLocale)
  },
  { immediate: true },
)

export default i18n
