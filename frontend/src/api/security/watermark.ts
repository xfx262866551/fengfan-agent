import { get, put } from '@/utils/request'

export interface SecurityWatermarkState {
  enabled: boolean
  display_name?: string
  email?: string
}

export interface SecurityWatermarkResponse {
  success: boolean
  data?: SecurityWatermarkState
  message?: string
}

export function getSecurityWatermark(): Promise<SecurityWatermarkResponse> {
  return get('/api/v1/security/watermark')
}

export function updateSecurityWatermark(enabled: boolean): Promise<SecurityWatermarkResponse> {
  return put('/api/v1/security/watermark', { enabled })
}
