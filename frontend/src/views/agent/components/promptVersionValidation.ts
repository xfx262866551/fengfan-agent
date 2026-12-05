export interface AgentABTestConfig {
  control: number
  variant: number
  split: number
}

export function validateABTestDraft(
  draft: AgentABTestConfig | null,
  availableVersions: number[],
): string | null {
  if (!draft) return null
  if (!availableVersions.includes(draft.control)) return '请选择有效的对照组版本'
  if (!availableVersions.includes(draft.variant)) return '请选择有效的实验组版本'
  if (Number.isNaN(draft.split) || draft.split < 0 || draft.split > 1) {
    return '分流比例必须在 0% 到 100% 之间'
  }
  return null
}
