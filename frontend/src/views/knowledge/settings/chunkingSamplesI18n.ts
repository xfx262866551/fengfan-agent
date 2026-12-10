// Locale-aware chunking sample resolver.
// Each locale module lives in its own file to stay under 220 lines.
import type { ChunkingSample } from './chunkingSamples'
import type { BrandLocale } from '../../../i18n/brand'
import { normalizeBrandLocale, resolveActiveLocale } from '../../../i18n/localProjectCopy'
import { CHUNKING_SAMPLES_ZH_CN, CHUNKING_SAMPLES_ZH_TW } from './chunkingSamplesI18nZh'
import { CHUNKING_SAMPLES_EN_US } from './chunkingSamplesI18nEn'
import { CHUNKING_SAMPLES_JA_JP } from './chunkingSamplesI18nJa'
import { CHUNKING_SAMPLES_KO_KR } from './chunkingSamplesI18nKo'
import { CHUNKING_SAMPLES_RU_RU } from './chunkingSamplesI18nRu'

const SAMPLES_BY_LOCALE: Record<BrandLocale, ChunkingSample[]> = {
  'zh-CN': CHUNKING_SAMPLES_ZH_CN,
  'zh-TW': CHUNKING_SAMPLES_ZH_TW,
  'en-US': CHUNKING_SAMPLES_EN_US,
  'ja-JP': CHUNKING_SAMPLES_JA_JP,
  'ko-KR': CHUNKING_SAMPLES_KO_KR,
  'ru-RU': CHUNKING_SAMPLES_RU_RU,
}

/**
 * Return chunking sample texts for the given locale.
 * Falls back to zh-CN when no locale is supplied (backward compatible).
 */
export function getChunkingSamples(locale?: string): ChunkingSample[] {
  const resolved = locale ? normalizeBrandLocale(locale) : resolveActiveLocale()
  return SAMPLES_BY_LOCALE[resolved]
}
