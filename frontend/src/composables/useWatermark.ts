import { reactive } from 'vue'
import { getSecurityWatermark, updateSecurityWatermark } from '@/api/security/watermark'

export const WATERMARK_TTL_MS = 60_000

export interface WatermarkRuntimeState {
  enabled: boolean
  displayName: string
  email: string
  ownerUserId: string
  loadedAt: number
  loaded: boolean
  loading: boolean
}

const watermarkState = reactive<WatermarkRuntimeState>({
  enabled: false,
  displayName: '',
  email: '',
  ownerUserId: '',
  loadedAt: 0,
  loaded: false,
  loading: false,
})

let inflightLoad: Promise<WatermarkRuntimeState> | null = null
let loadEpoch = 0

export async function loadWatermarkSetting(
  force = false,
  expectedUserId = '',
): Promise<WatermarkRuntimeState> {
  if (expectedUserId && watermarkState.ownerUserId && watermarkState.ownerUserId !== expectedUserId) {
    resetWatermarkState()
  }
  const withinTTL = watermarkState.loaded && Date.now() - watermarkState.loadedAt < WATERMARK_TTL_MS
  if (!force && withinTTL) {
    return watermarkState
  }
  if (inflightLoad && !force) {
    return inflightLoad
  }
  const epoch = ++loadEpoch
  watermarkState.loading = true
  inflightLoad = getSecurityWatermark()
    .then((resp) => {
      if (epoch !== loadEpoch) {
        return watermarkState
      }
      if (resp?.success && resp.data) {
        watermarkState.enabled = Boolean(resp.data.enabled)
        watermarkState.displayName = resp.data.display_name || ''
        watermarkState.email = resp.data.email || ''
        watermarkState.ownerUserId = expectedUserId
        watermarkState.loadedAt = Date.now()
        watermarkState.loaded = true
      }
      return watermarkState
    })
    .catch(() => watermarkState)
    .finally(() => {
      if (epoch === loadEpoch) {
        watermarkState.loading = false
        inflightLoad = null
      }
    })
  return inflightLoad
}

export async function setWatermarkEnabled(enabled: boolean): Promise<boolean> {
  const epoch = ++loadEpoch
  const resp = await updateSecurityWatermark(enabled)
  if (!resp?.success) {
    throw new Error(resp?.message || 'Failed to update watermark setting')
  }
  if (epoch === loadEpoch) {
    watermarkState.enabled = Boolean(resp.data?.enabled ?? enabled)
    watermarkState.loadedAt = Date.now()
    watermarkState.loaded = true
  }
  return watermarkState.enabled
}

export function resetWatermarkState(): void {
  loadEpoch++
  watermarkState.enabled = false
  watermarkState.displayName = ''
  watermarkState.email = ''
  watermarkState.ownerUserId = ''
  watermarkState.loadedAt = 0
  watermarkState.loaded = false
  watermarkState.loading = false
  inflightLoad = null
}

export function useWatermark() {
  return {
    state: watermarkState,
    loadWatermarkSetting,
    setWatermarkEnabled,
    resetWatermarkState,
  }
}
