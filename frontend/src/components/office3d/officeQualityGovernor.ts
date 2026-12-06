/**
 * Adaptive 3D Quality Governor for Integrated GPUs & Low-Power Laptops (Task 214 / A120).
 *
 * Monitors a sliding window of frame intervals during active rendering:
 * - If average FPS drops below 35 FPS for two consecutive windows, steps quality down
 *   (`high` -> `balanced` -> `saver`) with a cooldown to prevent oscillation:
 *     * `high`:     75% res GTAO (12 samples), full DPR (up to caller cap), edge DoF enabled
 *     * `balanced`: 50% res GTAO (6 samples), DPR capped at 1.25, edge DoF reduced
 *     * `saver`:    GTAO disabled, DPR capped at 1.0, edge DoF bypassed (`uDofAmount = 0`)
 * - Supports explicit user/test mode lock (`auto` | `high` | `balanced` | `saver`).
 */

export type OfficeQualityTier = 'high' | 'balanced' | 'saver'
export type OfficeQualityPreference = 'auto' | OfficeQualityTier

export interface QualityTierParams {
  tier: OfficeQualityTier
  gtaoEnabled: boolean
  gtaoScale: number
  gtaoSamples: number
  maxPixelRatio: number
  dofScale: number
}

export const QUALITY_TIER_SPECS: Record<OfficeQualityTier, QualityTierParams> = {
  high: {
    tier: 'high',
    gtaoEnabled: true,
    gtaoScale: 0.75,
    gtaoSamples: 12,
    maxPixelRatio: 2.0,
    dofScale: 1.0,
  },
  balanced: {
    tier: 'balanced',
    gtaoEnabled: true,
    gtaoScale: 0.5,
    gtaoSamples: 6,
    maxPixelRatio: 1.25,
    dofScale: 0.55,
  },
  saver: {
    tier: 'saver',
    gtaoEnabled: false,
    gtaoScale: 0.5,
    gtaoSamples: 4,
    maxPixelRatio: 1.0,
    dofScale: 0.0,
  },
}

export class AdaptiveQualityGovernor {
  private preference: OfficeQualityPreference
  private currentTier: OfficeQualityTier
  private readonly windowSize: number
  private readonly lowFpsThreshold: number
  private readonly highFpsRecoveryThreshold: number
  private readonly cooldownMs: number

  private lastFrameMs: number | null = null
  private sampleSumMs = 0
  private sampleCount = 0
  private consecutiveLowWindows = 0
  private consecutiveHighWindows = 0
  private lastTransitionMs = -Infinity
  private lastMeasuredFps = 60

  constructor(options?: {
    preference?: OfficeQualityPreference
    initialTier?: OfficeQualityTier
    windowSize?: number
    lowFpsThreshold?: number
    highFpsRecoveryThreshold?: number
    cooldownMs?: number
  }) {
    this.preference = options?.preference ?? 'auto'
    this.currentTier =
      this.preference === 'auto' ? (options?.initialTier ?? 'high') : this.preference
    this.windowSize = Math.max(6, options?.windowSize ?? 18)
    this.lowFpsThreshold = options?.lowFpsThreshold ?? 35
    this.highFpsRecoveryThreshold = options?.highFpsRecoveryThreshold ?? 57
    this.cooldownMs = options?.cooldownMs ?? 8000
  }

  getTier(): OfficeQualityTier {
    return this.currentTier
  }

  getPreference(): OfficeQualityPreference {
    return this.preference
  }

  getMeasuredFps(): number {
    return this.lastMeasuredFps
  }

  getSpec(): QualityTierParams {
    return QUALITY_TIER_SPECS[this.currentTier]
  }

  setPreference(pref: OfficeQualityPreference): boolean {
    this.preference = pref
    this.resetWindow()
    if (pref !== 'auto' && pref !== this.currentTier) {
      this.currentTier = pref
      return true
    }
    return false
  }

  resetWindow(): void {
    this.lastFrameMs = null
    this.sampleSumMs = 0
    this.sampleCount = 0
    this.consecutiveLowWindows = 0
    this.consecutiveHighWindows = 0
  }

  /**
   * Record a rendered frame timestamp (`performance.now()` in ms).
   * Returns `true` when the active quality tier changed and pipeline passes should reconfigure.
   */
  recordFrame(nowMs: number): boolean {
    if (this.lastFrameMs === null) {
      this.lastFrameMs = nowMs
      return false
    }
    const dt = nowMs - this.lastFrameMs
    this.lastFrameMs = nowMs

    // Ignore tab-background pauses or paused render loops (> 250ms gap)
    if (dt <= 0 || dt > 250) {
      this.sampleSumMs = 0
      this.sampleCount = 0
      return false
    }

    this.sampleSumMs += dt
    this.sampleCount += 1
    if (this.sampleCount < this.windowSize) {
      return false
    }

    const avgMs = this.sampleSumMs / this.sampleCount
    this.sampleSumMs = 0
    this.sampleCount = 0
    const fps = 1000 / Math.max(1, avgMs)
    this.lastMeasuredFps = Math.round(fps * 10) / 10

    if (this.preference !== 'auto') {
      return false
    }

    if (fps < this.lowFpsThreshold) {
      this.consecutiveLowWindows += 1
      this.consecutiveHighWindows = 0
      if (
        this.consecutiveLowWindows >= 2 &&
        nowMs - this.lastTransitionMs >= this.cooldownMs
      ) {
        this.consecutiveLowWindows = 0
        const next = this.stepDown(this.currentTier)
        if (next !== this.currentTier) {
          this.currentTier = next
          this.lastTransitionMs = nowMs
          return true
        }
      }
    } else if (fps >= this.highFpsRecoveryThreshold) {
      this.consecutiveHighWindows += 1
      this.consecutiveLowWindows = 0
      // Conservative recovery: require 6 consecutive rock-solid windows and 2x cooldown
      if (
        this.consecutiveHighWindows >= 6 &&
        nowMs - this.lastTransitionMs >= this.cooldownMs * 2
      ) {
        this.consecutiveHighWindows = 0
        const next = this.stepUp(this.currentTier)
        if (next !== this.currentTier) {
          this.currentTier = next
          this.lastTransitionMs = nowMs
          return true
        }
      }
    } else {
      this.consecutiveLowWindows = 0
      this.consecutiveHighWindows = 0
    }

    return false
  }

  private stepDown(tier: OfficeQualityTier): OfficeQualityTier {
    if (tier === 'high') return 'balanced'
    if (tier === 'balanced') return 'saver'
    return 'saver'
  }

  private stepUp(tier: OfficeQualityTier): OfficeQualityTier {
    if (tier === 'saver') return 'balanced'
    if (tier === 'balanced') return 'high'
    return tier
  }
}
