/**
 * officeRealWeather.test.ts — 真实天气 API 服务单元测试。
 *
 * 覆盖：WMO 代码映射、视觉参数派生边界、缓存机制、API 超时降级。
 */
import assert from 'node:assert/strict'
import { describe, it } from 'node:test'
import {
  fetchRealWeather,
  clearWeatherCache,
  defaultWeatherSnapshot,
  mapWeatherKindToIsometric,
  parseRealWeatherRaw,
  type RealWeatherSnapshot,
} from './officeRealWeather'

describe('officeRealWeather', () => {
  it('defaultWeatherSnapshot returns valid clear snapshot', () => {
    const s = defaultWeatherSnapshot()
    assert.strictEqual(s.weatherKind, 'clear')
    assert.strictEqual(s.temperature, 22)
    assert.strictEqual(s.humidity, 45)
    assert.ok(s.colorTempShift >= -1 && s.colorTempShift <= 1)
    assert.ok(s.fogDensityMultiplier >= 0.6 && s.fogDensityMultiplier <= 2.0)
    assert.ok(s.particleSpeedMultiplier >= 0.5 && s.particleSpeedMultiplier <= 3.0)
    assert.ok(typeof s.description === 'string' && s.description.length > 0)
  })

  it('parseRealWeatherRaw maps WMO codes and physical metrics deterministically offline', () => {
    // 1. Cold clear winter sky -> cool colorTempShift
    const clearCold = parseRealWeatherRaw({
      temperature_2m: 5,
      relative_humidity_2m: 30,
      weather_code: 0,
      wind_speed_10m: 0,
      is_day: 1,
    })
    assert.strictEqual(clearCold.weatherKind, 'clear')
    assert.strictEqual(mapWeatherKindToIsometric(clearCold.weatherKind), 'clear')
    assert.strictEqual(clearCold.colorTempShift, -0.5)
    assert.strictEqual(clearCold.fogDensityMultiplier, 0.6)
    assert.strictEqual(clearCold.particleSpeedMultiplier, 0.5)

    // 2. Mild spring sky (15-28°C) -> blossom -> breeze petals
    const springBlossom = parseRealWeatherRaw({
      temperature_2m: 22,
      relative_humidity_2m: 50,
      weather_code: 2,
      wind_speed_10m: 12,
      is_day: 1,
    })
    assert.strictEqual(springBlossom.weatherKind, 'blossom')
    assert.strictEqual(mapWeatherKindToIsometric(springBlossom.weatherKind), 'breeze')

    // 3. Heavy rain + high humidity + strong wind -> dense fast particles, thick fog, dimmer exposure
    const heavyRain = parseRealWeatherRaw({
      temperature_2m: 18,
      relative_humidity_2m: 90,
      weather_code: 63,
      wind_speed_10m: 40,
      is_day: 1,
    })
    assert.strictEqual(heavyRain.weatherKind, 'rain')
    assert.strictEqual(mapWeatherKindToIsometric(heavyRain.weatherKind), 'rain')
    assert.ok(heavyRain.fogDensityMultiplier > 1.5)
    assert.ok(heavyRain.particleSpeedMultiplier > 2.0)
    assert.strictEqual(heavyRain.particleDensityMultiplier, 1.8)
    assert.strictEqual(heavyRain.exposureOffset, -0.15)

    // 4. Heavy snow at -8°C -> snow + very cool blue shift
    const heavySnow = parseRealWeatherRaw({
      temperature_2m: -8,
      relative_humidity_2m: 85,
      weather_code: 75,
      wind_speed_10m: 20,
      is_day: 0,
    })
    assert.strictEqual(heavySnow.weatherKind, 'snow')
    assert.strictEqual(mapWeatherKindToIsometric(heavySnow.weatherKind), 'snow')
    assert.ok(heavySnow.colorTempShift < -0.8)
    assert.strictEqual(heavySnow.isDay, false)
  })

  it('fetchRealWeather returns a snapshot with valid ranges (live API)', async () => {
    clearWeatherCache()
    const snap = await fetchRealWeather(39.9, 116.4)
    // Open-Meteo may be unreachable in CI — if so, skip gracefully
    if (!snap) {
      console.log('Open-Meteo API unreachable, skipping live test')
      return
    }

    // WeatherKind is one of the valid types
    assert.ok(['clear', 'rain', 'snow', 'blossom'].includes(snap.weatherKind),
      `unexpected weatherKind: ${snap.weatherKind}`)

    // Temperature in a physically plausible range
    assert.ok(snap.temperature >= -60 && snap.temperature <= 60,
      `temperature out of range: ${snap.temperature}`)

    // Humidity 0-100
    assert.ok(snap.humidity >= 0 && snap.humidity <= 100,
      `humidity out of range: ${snap.humidity}`)

    // Visual params in documented ranges
    assert.ok(snap.colorTempShift >= -1 && snap.colorTempShift <= 1,
      `colorTempShift out of range: ${snap.colorTempShift}`)
    assert.ok(snap.fogDensityMultiplier >= 0.6 && snap.fogDensityMultiplier <= 2.0,
      `fogDensityMultiplier out of range: ${snap.fogDensityMultiplier}`)
    assert.ok(snap.particleSpeedMultiplier >= 0.5 && snap.particleSpeedMultiplier <= 3.0,
      `particleSpeedMultiplier out of range: ${snap.particleSpeedMultiplier}`)
    assert.ok(snap.particleDensityMultiplier >= 0.5 && snap.particleDensityMultiplier <= 2.0,
      `particleDensityMultiplier out of range: ${snap.particleDensityMultiplier}`)
    assert.ok(snap.exposureOffset >= -0.15 && snap.exposureOffset <= 0.1,
      `exposureOffset out of range: ${snap.exposureOffset}`)
  })

  it('fetchRealWeather uses cache on second call', async () => {
    clearWeatherCache()
    const first = await fetchRealWeather(39.9, 116.4)
    if (!first) return // API unreachable

    // Second call should return cached (same reference)
    const second = await fetchRealWeather(39.9, 116.4)
    assert.strictEqual(first, second, 'second call should return cached snapshot')
  })

  it('clearWeatherCache forces fresh fetch', async () => {
    clearWeatherCache()
    const first = await fetchRealWeather(39.9, 116.4)
    if (!first) return

    clearWeatherCache()
    const second = await fetchRealWeather(39.9, 116.4)
    // After clearing cache, it should be a new object (different reference)
    assert.notStrictEqual(first, second, 'after cache clear, should be new object')
  })
})
