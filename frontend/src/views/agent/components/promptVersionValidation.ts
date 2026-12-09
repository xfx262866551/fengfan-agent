import { resolveActiveLocale } from '../../../i18n/localProjectCopy.ts'
import { getS2S4PolishCopy } from '../../../i18n/s2s4PolishCopy.ts'

export interface AgentABTestConfig {
  control: number
  variant: number
  split: number
}

export interface ABValidationMessages {
  invalidControl?: string
  invalidVariant?: string
  sameVersion?: string
  invalidSplit?: string
}

export function validateABTestDraft(
  draft: AgentABTestConfig | null,
  availableVersions: number[],
  messages?: ABValidationMessages,
): string | null {
  if (!draft) return null
  const defaults = getS2S4PolishCopy(resolveActiveLocale()).promptVersions
  if (!availableVersions.includes(draft.control)) {
    return messages?.invalidControl || defaults.invalidControl
  }
  if (!availableVersions.includes(draft.variant)) {
    return messages?.invalidVariant || defaults.invalidVariant
  }
  if (draft.control === draft.variant) {
    return messages?.sameVersion || defaults.sameVersion
  }
  if (Number.isNaN(draft.split) || draft.split <= 0 || draft.split > 0.5) {
    return messages?.invalidSplit || defaults.invalidSplit
  }
  return null
}
