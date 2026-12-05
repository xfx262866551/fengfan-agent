# 真实天气 API 接入指南

## 概述

`officeRealWeather.ts` 是一个独立的天气数据服务，调用 Open-Meteo 免费 API（无需 API Key）获取真实天气，并将物理数据（温度/湿度/风速/天气代码）转化为 3D 场景视觉参数。

**核心设计：不用文字展示温度湿度，而是通过视觉氛围感知。**

## 视觉映射规则

| 物理数据 | 视觉表达 | 参数名 | 范围 |
|----------|----------|--------|------|
| 温度 | 色温偏移：低温偏冷蓝，高温偏暖橙 | `colorTempShift` | [-1, 1] |
| 湿度 | 雾浓度：高湿浓雾弥漫，低湿通透清亮 | `fogDensityMultiplier` | [0.6, 2.0] |
| 风速 | 粒子速度：风大粒子飘得快 | `particleSpeedMultiplier` | [0.5, 3.0] |
| 降水强度 | 粒子密度：大雨/大雪粒子更密集 | `particleDensityMultiplier` | [0.5, 2.0] |
| 阴天/大雨 | 曝光降低：场景显得沉闷厚重 | `exposureOffset` | [-0.15, +0.1] |
| WMO 天气代码 | 粒子类型：雨丝/雪绒/花瓣/阳光微尘 | `weatherKind` | clear/rain/snow/blossom |

## 接入步骤（在 OfficeCollaborationView.vue 中）

### 1. 引入服务

```typescript
import { fetchRealWeather, defaultWeatherSnapshot, type RealWeatherSnapshot } from '../components/office3d/officeRealWeather'
```

### 2. 添加响应式状态

```typescript
const realWeather = ref<RealWeatherSnapshot>(defaultWeatherSnapshot())
const useRealWeather = ref(true) // 是否使用真实天气（可关闭回退到手动选择）
```

### 3. 在 onMounted 中获取真实天气

```typescript
onMounted(async () => {
  if (useRealWeather.value) {
    const snap = await fetchRealWeather() // 默认北京坐标
    if (snap) {
      realWeather.value = snap
      weatherMode.value = snap.weatherKind // 同步粒子类型
    }
  }
})

// 每 5 分钟刷新
const weatherInterval = setInterval(async () => {
  if (useRealWeather.value) {
    const snap = await fetchRealWeather()
    if (snap) {
      realWeather.value = snap
      weatherMode.value = snap.weatherKind
    }
  }
}, 5 * 60 * 1000)

onUnmounted(() => clearInterval(weatherInterval))
```

### 4. 将视觉参数传入 3D 场景

在 `OfficeIsometricStage.ts` 或 `OfficeLightingPipeline.ts` 的氛围更新中：

```typescript
// 色温偏移：调整半球光色相
const hsl = { h: 0, s: 0, l: 0 }
hemiLight.color.getHSL(hsl)
hsl.h += realWeather.value.colorTempShift * 0.08 // 最多偏移 ±8% 色相
hemiLight.color.setHSL(hsl.h, hsl.s, hsl.l)

// 雾浓度
scene.fog.density = baseFogDensity * realWeather.value.fogDensityMultiplier

// 曝光度
renderer.toneMappingExposure = basePalette.exposure + realWeather.value.exposureOffset
```

在 `OfficeWeatherLayer.ts` 的 `animate` 中：

```typescript
// 粒子速度乘数
const speedMul = realWeather.value.particleSpeedMultiplier
y -= dt * baseSpeed * speedMul
```

### 5. 天气切换按钮升级

在天气选择器中加一个"真实天气"选项（第一项）：

```typescript
{ value: 'auto', icon: '🌍', short: '实况', title: '跟随真实天气（Open-Meteo API）' },
```

选择 `auto` 时 `useRealWeather = true`，选其他手动项时 `useRealWeather = false`。

### 6. Tooltip 增加 aria-label（无障碍）

```html
<button :aria-label="realWeather.description" :title="realWeather.description">
  {{ WEATHER_OPTIONS.find(w => w.value === weatherMode)?.icon }}
</button>
```

`realWeather.description` 类似 "降雨 18°C 湿度82%"，仅出现在辅助技术和鼠标悬停 tooltip 中，不渲染为视觉文字。

## API 详情

- **端点**：`https://api.open-meteo.com/v1/forecast`
- **费用**：免费（非商业用途无需 Key）
- **缓存**：5 分钟
- **超时**：8 秒（超时后降级为默认晴朗）
- **数据来源**：DWD/NOAA/ECMWF 等 15+ 国家气象局模型自动择优
