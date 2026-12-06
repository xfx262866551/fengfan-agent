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
  if (!availableVersions.includes(draft.control)) {
    return messages?.invalidControl || '请选择有效的对照组版本'
  }
  if (!availableVersions.includes(draft.variant)) {
    return messages?.invalidVariant || '请选择有效的实验组版本'
  }
  if (draft.control === draft.variant) {
    return messages?.sameVersion || '对照组与实验组必须选择不同版本'
  }
  if (Number.isNaN(draft.split) || draft.split <= 0 || draft.split > 0.5) {
    return messages?.invalidSplit || 'A/B 小流量实验分流比例须在 1% 到 50% 之间（100% 全量发布请使用胜出转正或设为生效版本）'
  }
  return null
}
