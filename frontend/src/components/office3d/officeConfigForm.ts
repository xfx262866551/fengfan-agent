import {
  OFFICE_AI_SEAT_LIMIT,
  OFFICE_JOB_CATEGORIES,
  OFFICE_LOGO_MAX_BYTES,
  OFFICE_LOGO_TYPES,
  OFFICE_THEME_PRESETS,
} from '@/api/officeConfig'

export const HEX_COLOR = /^#[0-9a-fA-F]{6}$/

/** 返回第一个配置错误键；空字符串 表示可提交。键由调用方映射为六语言文案。 */
export function validateBrand(input: { slogan?: string; accent_color?: string; theme_preset?: string }): string {
  if ((input.slogan?.length ?? 0) > 48) return 'sloganTooLong'
  if (!HEX_COLOR.test(input.accent_color || '')) return 'invalidAccent'
  if (!OFFICE_THEME_PRESETS.includes(input.theme_preset as (typeof OFFICE_THEME_PRESETS)[number])) return 'invalidTheme'
  return ''
}

export function validateDepartmentSpace(input: {
  name: string
  office_config: { floor_no: number; sort_order: number; zone_color: string }
}): string {
  if (!input.name.trim() || input.name.trim().length > 64) return 'invalidName'
  if (!HEX_COLOR.test(input.office_config.zone_color)) return 'invalidZoneColor'
  if (!Number.isInteger(input.office_config.floor_no) || input.office_config.floor_no < 1 || input.office_config.floor_no > 20) return 'invalidFloor'
  if (!Number.isInteger(input.office_config.sort_order) || input.office_config.sort_order < 0 || input.office_config.sort_order > 999) return 'invalidSortOrder'
  return ''
}

export function validateMemberProfile(input: { job_title: string; job_category: string; seat_index: number }): string {
  if (input.job_title.length > 64) return 'invalidJobTitle'
  if (!OFFICE_JOB_CATEGORIES.includes(input.job_category as (typeof OFFICE_JOB_CATEGORIES)[number])) return 'invalidJobCategory'
  if (!Number.isInteger(input.seat_index) || input.seat_index < 0 || input.seat_index > 999) return 'invalidSeatIndex'
  return ''
}

export function validateLogo(file: { type: string; size: number }): string {
  if (!OFFICE_LOGO_TYPES.includes(file.type)) return 'invalidLogoType'
  if (file.size > OFFICE_LOGO_MAX_BYTES) return 'logoTooLarge'
  return ''
}

/** 只允许后端返回的部门共享实体；private/builtin 永不进入 UI 选择集合。 */
export function eligibleSeatEntities<T extends { visibility?: string }, U extends { status?: string; enabled?: boolean }>(config: {
  agents: T[]
  automations: U[]
}) {
  return {
    // 后端候选已按部门共享白名单查询；若响应显式携带 private 则再次剔除。
    agents: config.agents.filter((agent) => agent.visibility !== 'private' && agent.visibility !== 'builtin'),
    automations: config.automations.filter((automation) => automation.status !== 'disabled' && automation.enabled !== false),
  }
}

export function aiSeatSelection(agents: string[], automations: string[]) {
  return {
    agent_ids: [...new Set(agents)],
    automation_ids: [...new Set(automations)],
    total: new Set([...agents, ...automations]).size,
  }
}

export { OFFICE_AI_SEAT_LIMIT }
