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

export const TIME_MODE_OPTIONS: ReadonlyArray<{
  value: TimeControlMode
  label: string
  icon: string
  hint: string
}> = [
  { value: 'auto', label: '跟随真实时间', icon: 'time', hint: '按当前电脑时钟自动切换晨昏昼夜' },
  { value: 'morning', label: '清晨朝霞', icon: 'sunny', hint: '08:30 柔和晨光与清爽薄雾' },
  { value: 'day', label: '暖阳正午', icon: 'sunny', hint: '14:00 明快通透的陶土暖阳' },
  { value: 'dusk', label: '落日黄昏', icon: 'cloudy-sunny', hint: '18:15 琥珀夕照与初亮暖灯' },
  { value: 'night', label: '静谧夜景', icon: 'moon', hint: '21:30 靛蓝夜色与温馨室内灯火' },
]

export const WEATHER_OPTIONS: ReadonlyArray<{
  value: WeatherKind
  label: string
  badge: string
  hint: string
}> = [
  { value: 'clear', label: '晴朗微风', badge: '☀️', hint: '暖金阳光微尘轻柔漂浮' },
  { value: 'rain', label: '听雨办公', badge: '🌧️', hint: '庭院细雨斜织，室内更显温馨' },
  { value: 'snow', label: '瑞雪纷飞', badge: '❄️', hint: '轻盈雪绒飘落草坪与雨棚' },
  { value: 'blossom', label: '落英微醺', badge: '🌸', hint: '春日粉白花瓣随风掠过树梢' },
]

const WEEKDAYS_ZH = ['周日', '周一', '周二', '周三', '周四', '周五', '周六'] as const

const PHASE_PREVIEW_HM: Record<TimePhase, [number, number]> = {
  morning: [8, 30],
  day: [14, 0],
  dusk: [18, 15],
  night: [21, 30],
}

const PHASE_LABELS: Record<TimePhase, string> = {
  morning: '清晨',
  day: '午后',
  dusk: '黄昏',
  night: '夜晚',
}

const WEATHER_PREFIX: Record<WeatherKind, string> = {
  clear: '晴朗',
  rain: '微雨',
  snow: '飘雪',
  blossom: '花风',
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
): ClockSnapshot {
  const phase = resolveTimePhase(state.timeMode, now)
  const [hours, minutes] =
    state.timeMode === 'auto'
      ? [now.getHours(), now.getMinutes()]
      : PHASE_PREVIEW_HM[state.timeMode]

  const hh = String(hours).padStart(2, '0')
  const mm = String(minutes).padStart(2, '0')
  const weekdayZh = WEEKDAYS_ZH[now.getDay()] ?? '今日'

  const hour12 = (hours % 12) + minutes / 60
  const hourHandRad = -((hour12 / 12) * Math.PI * 2)
  const minuteHandRad = -(((minutes + now.getSeconds() / 60) / 60) * Math.PI * 2)

  return {
    clockText: `${hh}:${mm}`,
    weekdayZh,
    phase,
    summaryLabel: `${WEATHER_PREFIX[state.weather]}${PHASE_LABELS[phase]}`,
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
        bgHex: overcast ? '#e2e6ec' : '#f5efe3',
        fogHex: overcast ? '#dce2ea' : '#f4ede0',
        stageGradient: overcast
          ? 'radial-gradient(circle at 50% 36%, #eef1f5, #d5dce6 86%)'
          : 'radial-gradient(circle at 46% 34%, #fff8ec, #e8decb 86%)',
        hemiSkyHex: overcast ? '#e6eef8' : '#fff6e8',
        hemiGroundHex: '#d5c1a8',
        hemiIntensity: overcast ? 1.38 : 1.55,
        sunHex: overcast ? '#dce6f2' : '#ffe4b8',
        sunIntensity: overcast ? 0.92 : 1.62,
        sunPosition: [26, 26, 22],
        ambientHex: '#fff8f0',
        ambientIntensity: 0.46,
        warmLampIntensity: overcast ? 0.55 : 0.18,
        lampEmissiveIntensity: overcast ? 0.42 : 0.12,
        exposure: 1.1,
        isNightLike: false,
      }
    case 'dusk':
      return {
        phase,
        weather,
        bgHex: overcast ? '#595f75' : '#e6c3aa',
        fogHex: overcast ? '#565c72' : '#e2bca2',
        stageGradient: overcast
          ? 'radial-gradient(circle at 50% 35%, #6d738c, #464c63 88%)'
          : 'radial-gradient(circle at 38% 30%, #f7d6bc, #cfa38e 86%)',
        hemiSkyHex: '#ffb997',
        hemiGroundHex: '#7a5c58',
        hemiIntensity: 1.18,
        sunHex: '#ff8e53',
        sunIntensity: overcast ? 0.78 : 1.52,
        sunPosition: [-30, 17, 24],
        ambientHex: '#ffd8be',
        ambientIntensity: 0.42,
        warmLampIntensity: 1.45,
        lampEmissiveIntensity: 0.95,
        exposure: 1.05,
        isNightLike: true,
      }
    case 'night':
      return {
        phase,
        weather,
        bgHex: '#1d2436',
        fogHex: '#1b2233',
        stageGradient: 'radial-gradient(circle at 50% 35%, #28324b, #151b29 88%)',
        hemiSkyHex: '#637ab8',
        hemiGroundHex: '#2b2838',
        hemiIntensity: 0.78,
        sunHex: '#8fb0ff',
        sunIntensity: 0.58,
        sunPosition: [-18, 32, -16],
        ambientHex: '#4f5f8c',
        ambientIntensity: 0.36,
        warmLampIntensity: 2.35,
        lampEmissiveIntensity: 1.45,
        exposure: 1.02,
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
        hemiIntensity: overcast ? 1.42 : 1.6,
        sunHex: overcast ? '#e2ebf5' : '#fff1d9',
        sunIntensity: overcast ? 0.98 : 1.85,
        sunPosition: [18, 36, 26],
        ambientHex: '#fff9f0',
        ambientIntensity: 0.48,
        warmLampIntensity: overcast ? 0.45 : 0,
        lampEmissiveIntensity: overcast ? 0.32 : 0.06,
        exposure: 1.12,
        isNightLike: false,
      }
  }
}
