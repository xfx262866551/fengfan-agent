/**
 * 数字办公室世界时钟、四时段昼夜光影与四态天气纯逻辑模型。
 *
 * 设计原则（零 Three.js 依赖，支持 Node 单测直跑）：
 *   1. 默认 `auto` 跟随宿主机真实本地时间（清晨 / 正午 / 黄昏 / 静夜自动流转），
 *      同时允许用户在顶部时钟胶囊一键预览任意时段与天气；
 *   2. 指针角度按真实时分计算；手动预览某时段时自动映射到代表性时刻（08:30 / 14:00 / 18:15 / 21:30），
 *      让园区 3D 钟楼指针与天色光影保持物理一致；
 *   3. 雾色、天光、太阳高度角、夜景暖灯强度与曝光度集中由一张调色板纯函数派生。
 */

import { getOfficeUiCopy } from '../../i18n/officeUiCopy.ts'

export type TimePhase = 'morning' | 'day' | 'dusk' | 'night'
export type TimeControlMode = 'auto' | TimePhase
export type WeatherKind = 'clear' | 'rain' | 'snow' | 'blossom'

export interface OfficeAtmosphereState {
  timeMode: TimeControlMode
  weather: WeatherKind
}

export interface ClockSnapshot {
  /** 24 小时制 `HH:MM`。 */
  clockText: string
  /** 中文星期短名，如 `周五`。 */
  weekdayZh: string
  /** 生效的昼夜阶段。 */
  phase: TimePhase
  /** 生效阶段短文案，如 `晴朗午后` / `微雨黄昏` / `瑞雪静夜`。 */
  summaryLabel: string
  /** 3D 钟盘时针 Z 轴旋转弧度（12 点为 0，顺时针为负）。 */
  hourHandRad: number
  /** 3D 钟盘分针 Z 轴旋转弧度。 */
  minuteHandRad: number
}

export interface AtmosphereLightPalette {
  phase: TimePhase
  weather: WeatherKind
  bgHex: string
  fogHex: string
  stageGradient: string
  hemiSkyHex: string
  hemiGroundHex: string
  hemiIntensity: number
  sunHex: string
  sunIntensity: number
  sunPosition: [number, number, number]
  ambientHex: string
  ambientIntensity: number
  /** 黄昏/夜晚室内与庭院暖灯强度（白天为 0，黄昏渐亮，夜晚全亮）。 */
  warmLampIntensity: number
  /** 灯罩/窗户自发光强度。 */
  lampEmissiveIntensity: number
  exposure: number
  isNightLike: boolean
}

export function getTimeModeOptions(locale?: string): ReadonlyArray<{
  value: TimeControlMode
  label: string
  icon: string
  hint: string
}> {
  const opts = getOfficeUiCopy(locale).atmosphere.timeOptions
  return [
    { value: 'auto', label: opts.auto.label, icon: 'time', hint: opts.auto.hint },
    { value: 'morning', label: opts.morning.label, icon: 'sunny', hint: opts.morning.hint },
    { value: 'day', label: opts.day.label, icon: 'sunny', hint: opts.day.hint },
    { value: 'dusk', label: opts.dusk.label, icon: 'cloudy-sunny', hint: opts.dusk.hint },
    { value: 'night', label: opts.night.label, icon: 'moon', hint: opts.night.hint },
  ]
}

export const TIME_MODE_OPTIONS: ReadonlyArray<{
  value: TimeControlMode
  label: string
  icon: string
  hint: string
}> = getTimeModeOptions('zh-CN')

export function getWeatherOptions(locale?: string): ReadonlyArray<{
  value: WeatherKind
  label: string
  badge: string
  hint: string
}> {
  const opts = getOfficeUiCopy(locale).atmosphere.weatherOptions
  return [
    { value: 'clear', label: opts.clear.label, badge: '☀️', hint: opts.clear.hint },
    { value: 'rain', label: opts.rain.label, badge: '🌧️', hint: opts.rain.hint },
    { value: 'snow', label: opts.snow.label, badge: '❄️', hint: opts.snow.hint },
    { value: 'blossom', label: opts.blossom.label, badge: '🌸', hint: opts.blossom.hint },
  ]
}

export const WEATHER_OPTIONS: ReadonlyArray<{
  value: WeatherKind
  label: string
  badge: string
  hint: string
}> = getWeatherOptions('zh-CN')

const PHASE_PREVIEW_HM: Record<TimePhase, [number, number]> = {
  morning: [8, 30],
  day: [14, 0],
  dusk: [18, 15],
  night: [21, 30],
}

/** 根据小时（0..23）判定自然昼夜阶段。 */
export function phaseFromHour(hour: number): TimePhase {
  const h = ((Math.floor(hour) % 24) + 24) % 24
  if (h >= 6 && h <= 10) return 'morning'
  if (h >= 11 && h <= 16) return 'day'
  if (h >= 17 && h <= 19) return 'dusk'
  return 'night'
}

export function resolveTimePhase(mode: TimeControlMode, now: Date = new Date()): TimePhase {
  if (mode !== 'auto') return mode
  return phaseFromHour(now.getHours())
}

export function buildClockSnapshot(
  state: OfficeAtmosphereState,
  now: Date = new Date(),
  locale?: string,
): ClockSnapshot {
  const atmo = getOfficeUiCopy(locale).atmosphere
  const phase = resolveTimePhase(state.timeMode, now)
  const [hours, minutes] =
    state.timeMode === 'auto'
      ? [now.getHours(), now.getMinutes()]
      : PHASE_PREVIEW_HM[state.timeMode]

  const hh = String(hours).padStart(2, '0')
  const mm = String(minutes).padStart(2, '0')
  const weekdayZh = atmo.weekdays[now.getDay()] ?? atmo.todayFallback

  const hour12 = (hours % 12) + minutes / 60
  const hourHandRad = -((hour12 / 12) * Math.PI * 2)
  const minuteHandRad = -(((minutes + now.getSeconds() / 60) / 60) * Math.PI * 2)
  const sep = atmo.summaryOrder === 'weatherSpacePeriod' ? ' ' : ''

  return {
    clockText: `${hh}:${mm}`,
    weekdayZh,
    phase,
    summaryLabel: `${atmo.weathers[state.weather]}${sep}${atmo.periods[phase]}`,
    hourHandRad,
    minuteHandRad,
  }
}

export function atmospherePaletteFor(
  phase: TimePhase,
  weather: WeatherKind,
): AtmosphereLightPalette {
  const overcast = weather === 'rain' || weather === 'snow'

  switch (phase) {
    case 'morning':
      return {
        phase,
        weather,
        bgHex: overcast ? '#e2e6ec' : '#f3ece0',
        fogHex: overcast ? '#dce2ea' : '#f2eadc',
        stageGradient: overcast
          ? 'radial-gradient(circle at 50% 36%, #eef1f5, #d5dce6 86%)'
          : 'radial-gradient(circle at 46% 34%, #fff8ec, #e8decb 86%)',
        hemiSkyHex: overcast ? '#e6eef8' : '#fff5e6',
        hemiGroundHex: '#cdb69a',
        hemiIntensity: overcast ? 1.05 : 1.18,
        sunHex: overcast ? '#dce6f2' : '#ffe2b0',
        sunIntensity: overcast ? 0.78 : 1.42,
        sunPosition: [26, 26, 22],
        ambientHex: '#fff7ee',
        ambientIntensity: 0.28,
        warmLampIntensity: overcast ? 0.55 : 0.15,
        lampEmissiveIntensity: overcast ? 0.42 : 0.12,
        exposure: 0.96,
        isNightLike: false,
      }
    case 'dusk':
      return {
        phase,
        weather,
        bgHex: overcast ? '#595f75' : '#e0baa0',
        fogHex: overcast ? '#565c72' : '#dcb498',
        stageGradient: overcast
          ? 'radial-gradient(circle at 50% 35%, #6d738c, #464c63 88%)'
          : 'radial-gradient(circle at 38% 30%, #f7d6bc, #cfa38e 86%)',
        hemiSkyHex: '#ffb088',
        hemiGroundHex: '#6e504a',
        hemiIntensity: 0.82,
        sunHex: '#ff8847',
        sunIntensity: overcast ? 0.65 : 1.32,
        sunPosition: [-30, 17, 24],
        ambientHex: '#ffd2b3',
        ambientIntensity: 0.24,
        warmLampIntensity: 1.85,
        lampEmissiveIntensity: 1.25,
        exposure: 0.94,
        isNightLike: true,
      }
    case 'night':
      return {
        phase,
        weather,
        bgHex: '#181f30',
        fogHex: '#161d2d',
        stageGradient: 'radial-gradient(circle at 50% 35%, #242e47, #121826 88%)',
        hemiSkyHex: '#3f568c',
        hemiGroundHex: '#161522',
        hemiIntensity: 0.28,
        sunHex: '#6d8fe8',
        sunIntensity: 0.22,
        sunPosition: [-18, 32, -16],
        ambientHex: '#2a385c',
        ambientIntensity: 0.14,
        warmLampIntensity: 3.4,
        lampEmissiveIntensity: 2.35,
        exposure: 0.92,
        isNightLike: true,
      }
    case 'day':
    default:
      return {
        phase: 'day',
        weather,
        bgHex: overcast ? '#dfe5ec' : '#f2ede6',
        fogHex: overcast ? '#dbe2ea' : '#f2ede6',
        stageGradient: overcast
          ? 'radial-gradient(circle at 50% 38%, #edf1f6, #d3dbe5 85%)'
          : 'radial-gradient(circle at 50% 38%, #f7f0e4, #e5dac9 85%)',
        hemiSkyHex: overcast ? '#e8eff7' : '#fff8ee',
        hemiGroundHex: '#d8be9e',
        hemiIntensity: overcast ? 1.08 : 1.26,
        sunHex: overcast ? '#e2ebf5' : '#fff1d9',
        sunIntensity: overcast ? 0.84 : 1.5,
        sunPosition: [18, 36, 26],
        ambientHex: '#fff9f0',
        ambientIntensity: 0.28,
        warmLampIntensity: overcast ? 0.45 : 0,
        lampEmissiveIntensity: overcast ? 0.32 : 0.06,
        exposure: 0.98,
        isNightLike: false,
      }
  }
}
