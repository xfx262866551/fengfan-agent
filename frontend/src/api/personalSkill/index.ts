import { get, post, put, patch, del } from '@/utils/request'

// 任务172/A67：纯指令型个人 Skill。
//
// 归属由服务端从令牌推导，所以这里没有任何 tenant/user 参数——前端也
// 不该有。传一个别人的 ID 只会拿到 404，与"不存在"无法区分。

export interface PersonalSkill {
  id: string
  name: string
  description: string
  instructions: string
  enabled: boolean
  created_at: string
  updated_at: string
}

export interface PersonalSkillWrite {
  name: string
  description?: string
  instructions: string
}

// 后端统一包一层 { success, data }；失败时走 HTTP 状态码 + error.message，
// 由 request 层 reject 出来，所以这两个字段在类型上可选。
export interface PersonalSkillEnvelope<T> {
  success?: boolean
  message?: string
  data: T
}

// 我的个人技能列表（含已停用）。
export function listPersonalSkills() {
  return get<PersonalSkillEnvelope<PersonalSkill[]>>('/api/v1/personal-skills')
}

// 单条。他人 ID 与不存在的 ID 同为 404。
export function getPersonalSkill(id: string) {
  return get<PersonalSkillEnvelope<PersonalSkill>>(`/api/v1/personal-skills/${encodeURIComponent(id)}`)
}

export function createPersonalSkill(data: PersonalSkillWrite) {
  return post<PersonalSkillEnvelope<PersonalSkill>>('/api/v1/personal-skills', data)
}

export function updatePersonalSkill(id: string, data: PersonalSkillWrite) {
  return put<PersonalSkillEnvelope<PersonalSkill>>(`/api/v1/personal-skills/${encodeURIComponent(id)}`, data)
}

// 只切启停，不动文本。
export function setPersonalSkillEnabled(id: string, enabled: boolean) {
  return patch<PersonalSkillEnvelope<PersonalSkill>>(`/api/v1/personal-skills/${encodeURIComponent(id)}`, { enabled })
}

export function deletePersonalSkill(id: string) {
  return del<PersonalSkillEnvelope<null>>(`/api/v1/personal-skills/${encodeURIComponent(id)}`)
}

// 粘贴一段 SKILL.md，服务端拆成三个字段返回（不落库）。
export function importPersonalSkillMarkdown(markdown: string) {
  return post<PersonalSkillEnvelope<PersonalSkillWrite>>('/api/v1/personal-skills/import', { markdown })
}
