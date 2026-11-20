import { get, post } from '@/utils/request'

// 营销工具组（阶段2）：提示词增强 + 出图。
// 出图是否可用由服务端 MARKETING_IMAGE_* 配置决定，前端按 /config 隐藏入口。

export type MarketingChannel = 'poster' | 'social' | 'promo' | 'other'

export interface MarketingPromptInput {
  brief: string
  channel: MarketingChannel
  style?: string
  /** 品牌规范原文（从部门知识库复制） */
  brand_text?: string
  model_id?: string
}

export interface MarketingPromptResult {
  prompt: string
  rationale: string
  brand_applied: boolean
  model_id: string
}

export interface MarketingImageInput {
  prompt: string
  size?: string
  model?: string
}

export interface MarketingImageResult {
  image_base64: string
  media_type: string
  model: string
  size: string
  revised_prompt?: string
}

const enc = encodeURIComponent

function base(tenantId: number | string) {
  return `/api/v1/tenants/${enc(String(tenantId))}/marketing`
}

export function getMarketingConfig(tenantId: number | string) {
  return get<{
    success: boolean
    data: {
      image_enabled: boolean
      /** 任务81/A70：能力声明（text2image/image2image/multi_image），画布「继续改」按 image2image 门控。 */
      capabilities?: string[]
    }
  }>(`${base(tenantId)}/config`)
}

export function enhanceMarketingPrompt(tenantId: number | string, input: MarketingPromptInput) {
  return post<{ success: boolean; data: MarketingPromptResult }>(
    `${base(tenantId)}/prompt/enhance`,
    input,
  )
}

/**
 * 品牌规范从部门知识库自动检索。
 *
 * 走 KB 作用域端点：kb_id 只从路径取，服务端据此做 KBAccessRead 授权
 * （可见即可读 / 共享 / 跨部门审批同一套规则），请求体里不接受 brand_kb_id。
 */
export function enhanceMarketingPromptFromKB(
  tenantId: number | string,
  kbId: string,
  input: MarketingPromptInput,
) {
  return post<{ success: boolean; data: MarketingPromptResult }>(
    `/api/v1/tenants/${enc(String(tenantId))}/knowledge-bases/${enc(kbId)}/marketing/prompt/enhance`,
    input,
  )
}

export function generateMarketingImage(tenantId: number | string, input: MarketingImageInput) {
  return post<{ success: boolean; data: MarketingImageResult }>(`${base(tenantId)}/images`, input)
}
