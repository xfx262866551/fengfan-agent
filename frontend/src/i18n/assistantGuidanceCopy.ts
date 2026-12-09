// Assistant smart guidance 6-locale copy facade.
import type { AssistantGuidanceCopy } from './assistantGuidanceTypes.ts'
import type { BrandLocale } from './brand.ts'
import { normalizeBrandLocale, resolveActiveLocale } from './localProjectCopy.ts'
import { ZH_CN, ZH_TW } from './assistantGuidanceZh.ts'
import { EN_US, JA_JP, KO_KR, RU_RU } from './assistantGuidanceEn.ts'

const BUNDLES: Record<BrandLocale, AssistantGuidanceCopy> = {
  'zh-CN': ZH_CN, 'zh-TW': ZH_TW, 'en-US': EN_US,
  'ja-JP': JA_JP, 'ko-KR': KO_KR, 'ru-RU': RU_RU,
}

export function getAssistantGuidanceCopy(locale?: string): AssistantGuidanceCopy {
  return BUNDLES[normalizeBrandLocale(locale ?? resolveActiveLocale())]
}

export function fmtAssistantGuidance(tpl: string, vars: Record<string, string | number>): string {
  return tpl.replace(/\{(\w+)\}/g, (_, k) => String(vars[k] ?? ''))
}
