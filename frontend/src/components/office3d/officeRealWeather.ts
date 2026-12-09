/**
 * officeRealWeather.ts — 接入 Open-Meteo 免费天气 API 的真实天气服务。
 *
 * 功能：
 *   1. 调用 Open-Meteo API 获取当前真实天气数据（无需 API Key）
 *   2. 将 WMO 天气代码映射为园区 WeatherKind（clear/rain/snow/blossom）
 *   3. 将温度/湿度映射为视觉参数（色温偏移、雾浓度、粒子密度系数），
 *      让用户从光影氛围中"感知"温度和湿度，而非通过文字数字
 *   4. 60 秒缓存防止频繁请求
 *
 * 视觉设计理念（不用文字表达温度/湿度）：
 *   - 温度 → 色温：低温偏冷蓝，高温偏暖橙，改变整个场景主色调
 *   - 湿度 → 雾浓度：高湿度 = 更浓的雾，低湿度 = 通透清亮
 *   - 风速 → 粒子速度系数：风大粒子飘得快
 *   - 天气状况 → WeatherKind 粒子类型（雨/雪/晴/微风花瓣）
 *
 * 零 Three.js 依赖——纯数据层，可在 Node 单测中运行。
 */

import { fmtOfficeUi, getOfficeUiCopy } from '../../i18n/officeUiCopy.ts'
import type { WeatherKind } from './officeAtmosphere'
import type { OfficeWeatherBackendSnapshot } from '@/api/officeConfig'

// ─── 公开类型 ────────────────────────────────────────────────

/** Open-Meteo API 返回的原始当前天气数据 */
export interface RealWeatherRaw {
  temperature_2m: number       // °C
  relative_humidity_2m: number // %
  weather_code: number         // WMO code
  wind_speed_10m: number       // km/h
  is_day: number               // 1=day 0=night
}

/** 解析后的天气快照，供 3D 场景消费 */
export interface RealWeatherSnapshot {
  /** 映射后的粒子天气类型 */
  weatherKind: WeatherKind
  /** 温度 °C */
  temperature: number
  /** 相对湿度 % */
  humidity: number
  /** 风速 km/h */
  windSpeed: number
  /** 是否白天 */
  isDay: boolean
  /** WMO 天气代码（用于调试） */
  wmoCode: number

  // ── 视觉参数（从物理数据派生，驱动 3D 场景氛围） ──

  /**
   * 色温偏移 [-1, 1]。
   * -1 = 极冷蓝调（<-10°C），0 = 中性（15°C），+1 = 极暖橙调（>35°C）。
   * 3D 场景据此偏移半球光和环境光的 HSL 色相。
   */
  colorTempShift: number
  /**
   * 雾浓度乘数 [0.6, 2.0]。
   * 湿度 30% → 0.6（通透），湿度 100% → 2.0（浓雾弥漫）。
   * 乘到 AtmosphereLightPalette 的 fog opacity 上。
   */
  fogDensityMultiplier: number
  /**
   * 粒子速度乘数 [0.5, 3.0]。
   * 风速 0 → 0.5（微漂），风速 50+ → 3.0（急速）。
   * 乘到 OfficeWeatherLayer 的 dt 系数上。
   */
  particleSpeedMultiplier: number
  /**
   * 粒子数量乘数 [0.5, 2.0]。
   * 配合降水强度/雪量控制粒子密度。
   */
  particleDensityMultiplier: number
  /** 曝光度偏移 [-0.15, +0.1]。 */
  exposureOffset: number
  /** 简短天气状况标签（如「晴朗」「少云」「细雨」，供右上角胶囊展示） */
  conditionLabel?: string
  /** 是否为内网季节估算降级数据 */
  degraded?: boolean
  /** 人类可读的天气描述（供 aria-label 和 tooltip 使用） */
  description: string
}

// ─── WMO 天气代码 → WeatherKind 映射 ────────────────────────

/**
 * WMO Weather interpretation codes (WW):
 * https://open-meteo.com/en/docs
 *
 * 0     Clear sky
 * 1-3   Mainly clear / partly cloudy / overcast
 * 45,48 Fog
 * 51-57 Drizzle
 * 61-67 Rain
 * 71-77 Snow
 * 80-82 Rain showers
 * 85-86 Snow showers
 * 95    Thunderstorm
 * 96-99 Thunderstorm with hail
 */
function wmoToWeatherKind(code: number, temp: number): WeatherKind {
  if (code >= 71 && code <= 77) return 'snow'
  if (code >= 85 && code <= 86) return 'snow'
  if (code >= 51 && code <= 67) return 'rain'
  if (code >= 80 && code <= 82) return 'rain'
  if (code >= 95) return 'rain' // thunderstorm → rain particles
  if (code === 45 || code === 48) return 'rain' // fog → rain-like mist

  // 春天晴朗 + 温暖 → 花瓣模式（15-28°C 之间的春日感）
  if (code <= 3 && temp >= 15 && temp <= 28) return 'blossom'

  return 'clear'
}

function wmoDescription(code: number): string {
  const rw = getOfficeUiCopy().realWeather
  if (code === 0) return rw.clear
  if (code <= 3) return rw.partlyCloudy
  if (code === 45 || code === 48) return rw.fog
  if (code >= 51 && code <= 55) return rw.drizzle
  if (code >= 56 && code <= 57) return rw.freezingDrizzle
  if (code >= 61 && code <= 65) return rw.rain
  if (code >= 66 && code <= 67) return rw.freezingRain
  if (code >= 71 && code <= 75) return rw.snow
  if (code === 77) return rw.snowGrains
  if (code >= 80 && code <= 82) return rw.rainShowers
  if (code >= 85 && code <= 86) return rw.snowShowers
  if (code === 95) return rw.thunderstorm
  if (code >= 96) return rw.thunderstormHail
  return rw.unknown
}

// ─── 物理数据 → 视觉参数 派生 ────────────────────────────────

function deriveColorTempShift(tempC: number): number {
  // -10°C → -1, 15°C → 0, 35°C → +1
  return Math.max(-1, Math.min(1, (tempC - 15) / 20))
}

function deriveFogDensity(humidity: number): number {
  // 30% → 0.6, 65% → 1.0, 100% → 2.0
  if (humidity <= 30) return 0.6
  if (humidity <= 65) return 0.6 + (humidity - 30) / 35 * 0.4
  return 1.0 + (humidity - 65) / 35 * 1.0
}

function deriveParticleSpeed(windKmh: number): number {
  // 0 → 0.5, 20 → 1.0, 50+ → 3.0
  if (windKmh <= 0) return 0.5
  if (windKmh <= 20) return 0.5 + windKmh / 20 * 0.5
  return 1.0 + Math.min(windKmh - 20, 30) / 30 * 2.0
}

function deriveParticleDensity(wmoCode: number): number {
  if (wmoCode >= 95) return 2.0  // thunderstorm → heavy
  if (wmoCode >= 63 && wmoCode <= 67) return 1.8  // heavy rain
  if (wmoCode >= 73 && wmoCode <= 77) return 1.6  // heavy snow
  if (wmoCode >= 61) return 1.3  // moderate rain
  if (wmoCode >= 71) return 1.3  // moderate snow
  if (wmoCode >= 51) return 0.9  // drizzle
  if (wmoCode >= 80) return 1.4  // showers
  return 1.0
}

function deriveExposureOffset(wmoCode: number, humidity: number): number {
  const isOvercast = wmoCode >= 45
  if (isOvercast) return humidity > 80 ? -0.15 : -0.08
  return humidity > 70 ? -0.03 : 0.02
}

/** 将 WeatherKind（clear/rain/snow/blossom）映射为等距 3D 舞台粒子模式（blossom → breeze 落英微风）。 */
export function mapWeatherKindToIsometric(kind: WeatherKind): 'clear' | 'breeze' | 'rain' | 'snow' {
  return kind === 'blossom' ? 'breeze' : kind
}

/** 将 Open-Meteo 原始字段纯函数解析为 3D 场景视觉天气快照（零副作用，便于单测）。 */
export function parseRealWeatherRaw(c: RealWeatherRaw): RealWeatherSnapshot {
  const temp = c.temperature_2m ?? 20
  const humidity = c.relative_humidity_2m ?? 50
  const wmo = c.weather_code ?? 0
  const wind = c.wind_speed_10m ?? 0
  const isDay = (c.is_day ?? 1) === 1

  return {
    weatherKind: wmoToWeatherKind(wmo, temp),
    temperature: temp,
    humidity,
    windSpeed: wind,
    isDay,
    wmoCode: wmo,

    colorTempShift: deriveColorTempShift(temp),
    fogDensityMultiplier: deriveFogDensity(humidity),
    particleSpeedMultiplier: deriveParticleSpeed(wind),
    particleDensityMultiplier: deriveParticleDensity(wmo),
    exposureOffset: deriveExposureOffset(wmo, humidity),
    description: fmtOfficeUi(getOfficeUiCopy().realWeather.humidityFormat, {
      desc: wmoDescription(wmo),
      temp: Math.round(temp),
      humidity: Math.round(humidity),
    }),
  }
}

// ─── API 调用与缓存 ──────────────────────────────────────────

const CACHE_TTL_MS = 5 * 60 * 1000 // 5 分钟缓存
let cachedSnapshot: RealWeatherSnapshot | null = null
let cacheTimestamp = 0

/** 默认坐标（华东上海园区，与服务端默认气象网格一致） */
const DEFAULT_LAT = 31.23
const DEFAULT_LON = 121.47

/**
 * fetchRealWeather 从 Open-Meteo 获取当前真实天气。
 *
 * - 无需 API Key
 * - 5 分钟缓存防频繁请求
 * - 失败时返回 null（调用方应降级到默认 'clear'）
 *
 * @param lat 纬度（默认北京 39.9）
 * @param lon 经度（默认北京 116.4）
 */
let lastFailureAt = 0
const NEGATIVE_CACHE_TTL_MS = 5 * 60 * 1000

const VALID_BACKEND_SCENE_WEATHERS = new Set(['clear', 'breeze', 'blossom', 'rain', 'snow'])

/** 将服务端返回的 scene_weather 校验并对齐到前端四态 WeatherKind（breeze 对应落英微风 blossom）。 */
export function normalizeBackendSceneWeather(sceneWeather?: string | null): WeatherKind | null {
  if (!sceneWeather || !VALID_BACKEND_SCENE_WEATHERS.has(sceneWeather)) return null
  if (sceneWeather === 'breeze') return 'blossom'
  return sceneWeather as WeatherKind
}

export async function fetchRealWeather(
  lat?: number,
  lon?: number,
  proxyFetcher?: (
    lat: number,
    lon: number,
  ) => Promise<{ data?: Partial<OfficeWeatherBackendSnapshot> } | null>,
): Promise<RealWeatherSnapshot | null> {
  const now = Date.now()
  if (cachedSnapshot && now - cacheTimestamp < CACHE_TTL_MS) {
    return cachedSnapshot
  }
  // 任务203/R5-#27：无外网/隔离内网失败后写入 5 分钟负缓存冷却，避免每次进页挂起 8 秒超时。
  if (lastFailureAt > 0 && now - lastFailureAt < NEGATIVE_CACHE_TTL_MS) {
    return null
  }

  const runtimeCfg =
    typeof window !== 'undefined' ? (window as any).__RUNTIME_CONFIG__ : undefined
  const effLat = Number.isFinite(Number(lat))
    ? Number(lat)
    : Number.isFinite(Number(runtimeCfg?.WEATHER_LAT))
      ? Number(runtimeCfg.WEATHER_LAT)
      : DEFAULT_LAT
  const effLon = Number.isFinite(Number(lon))
    ? Number(lon)
    : Number.isFinite(Number(runtimeCfg?.WEATHER_LON))
      ? Number(runtimeCfg.WEATHER_LON)
      : DEFAULT_LON

  try {
    // 优先走同源后端带缓存代理 getOfficeWeather（兼容子路径部署 getApiBaseUrl()、X-Tenant-ID 与 401 自动刷新）
    const roundedLat = Number(effLat.toFixed(2))
    const roundedLon = Number(effLon.toFixed(2))
    let envelope: { data?: Partial<OfficeWeatherBackendSnapshot> } | null = null
    if (proxyFetcher) {
      envelope = await proxyFetcher(roundedLat, roundedLon)
    } else if (typeof window !== 'undefined' && typeof localStorage !== 'undefined') {
      const token = localStorage.getItem('weknora_token')
      if (token) {
        try {
          const { getOfficeWeather } = await import('@/api/officeConfig')
          envelope = await getOfficeWeather(roundedLat, roundedLon)
        } catch {
          envelope = null
        }
      }
    }
    const d = envelope?.data
    if (d && typeof d.temperature_c === 'number') {
      const curHour = new Date().getHours()
      const snapshot = parseRealWeatherRaw({
        temperature_2m: d.temperature_c,
        relative_humidity_2m: typeof d.humidity_pct === 'number' ? d.humidity_pct : 55,
        weather_code: typeof d.weather_code === 'number' ? d.weather_code : 0,
        wind_speed_10m: typeof d.wind_speed_kmh === 'number' ? d.wind_speed_kmh : 10,
        is_day: curHour >= 6 && curHour < 19 ? 1 : 0,
      })
      const validSceneWeather = normalizeBackendSceneWeather(d.scene_weather)
      if (validSceneWeather) {
        snapshot.weatherKind = validSceneWeather
      }
      snapshot.conditionLabel = d.condition_label || wmoDescription(snapshot.wmoCode)
      snapshot.degraded = Boolean(d.degraded)
      cachedSnapshot = snapshot
      cacheTimestamp = now
      lastFailureAt = 0
      return snapshot
    }

    const url = `https://api.open-meteo.com/v1/forecast?latitude=${effLat}&longitude=${effLon}&current=temperature_2m,relative_humidity_2m,weather_code,wind_speed_10m,is_day&timezone=auto`

    const resp = await fetch(url, { signal: AbortSignal.timeout(5000) })
    if (!resp.ok) {
      lastFailureAt = now
      return null
    }

    const data = await resp.json()
    const c = data?.current as RealWeatherRaw | undefined
    if (!c) {
      lastFailureAt = now
      return null
    }

    const snapshot = parseRealWeatherRaw(c)
    snapshot.conditionLabel = wmoDescription(snapshot.wmoCode)

    cachedSnapshot = snapshot
    cacheTimestamp = now
    lastFailureAt = 0
    return snapshot
  } catch {
    lastFailureAt = now
    return null
  }
}

/** 清除缓存（用于测试或手动刷新） */
export function clearWeatherCache(): void {
  cachedSnapshot = null
  cacheTimestamp = 0
  lastFailureAt = 0
}

/** 生成一个默认的晴朗快照（API 不可用时的降级值） */
export function defaultWeatherSnapshot(): RealWeatherSnapshot {
  return {
    weatherKind: 'clear',
    temperature: 22,
    humidity: 45,
    windSpeed: 8,
    isDay: true,
    wmoCode: 0,
    colorTempShift: 0.35,
    fogDensityMultiplier: 0.8,
    particleSpeedMultiplier: 0.7,
    particleDensityMultiplier: 1.0,
    exposureOffset: 0.02,
    description: fmtOfficeUi(getOfficeUiCopy().realWeather.humidityFormat, {
      desc: getOfficeUiCopy().realWeather.clear,
      temp: 22,
      humidity: 45,
    }),
  }
}
