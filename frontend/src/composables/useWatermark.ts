import { reactive } from 'vue'
import { getSecurityWatermark, updateSecurityWatermark } from '@/api/security/watermark'

export interface WatermarkRuntimeState {
  enabled: boolean
  displayName: string
  email: string
  loaded: boolean
  loading: boolean
}

const watermarkState = reactive<WatermarkRuntimeState>({
  enabled: false,
  displayName: '',
  email: '',
  loaded: false,
  loading: false,
})

let inflightLoad: Promise<WatermarkRuntimeState> | null = null

export async function loadWatermarkSetting(force = false): Promise<WatermarkRuntimeState> {
  if (!force && watermarkState.loaded) {
    return watermarkState
  }
  if (inflightLoad && !force) {
    return inflightLoad
  }
  watermarkState.loading = true
  inflightLoad = getSecurityWatermark()
    .then((resp) => {
      if (resp?.success && resp.data) {
        watermarkState.enabled = Boolean(resp.data.enabled)
        watermarkState.displayName = resp.data.display_name || ''
        watermarkState.email = resp.data.email || ''
        watermarkState.loaded = true
      }
      return watermarkState
    })
    .catch(() => watermarkState)
    .finally(() => {
      watermarkState.loading = false
      inflightLoad = null
    })
  return inflightLoad
}

export async function setWatermarkEnabled(enabled: boolean): Promise<boolean> {
  const resp = await updateSecurityWatermark(enabled)
  if (!resp?.success) {
    throw new Error(resp?.message || 'Failed to update watermark setting')
  }
  watermarkState.enabled = Boolean(resp.data?.enabled ?? enabled)
  watermarkState.loaded = true
  return watermarkState.enabled
}

export function resetWatermarkState(): void {
  watermarkState.enabled = false
  watermarkState.displayName = ''
  watermarkState.email = ''
  watermarkState.loaded = false
  watermarkState.loading = false
}

export function useWatermark() {
  return {
    state: watermarkState,
    loadWatermarkSetting,
    setWatermarkEnabled,
    resetWatermarkState,
  }
}
