import assert from 'node:assert/strict'
import test from 'node:test'

import {
  atmospherePaletteFor,
  buildClockSnapshot,
  phaseFromHour,
  resolveTimePhase,
} from './officeAtmosphere.ts'

test('自然时间四阶段映射：清晨 / 正午 / 黄昏 / 夜晚边界准确', () => {
  assert.equal(phaseFromHour(7), 'morning')
  assert.equal(phaseFromHour(14), 'day')
  assert.equal(phaseFromHour(18), 'dusk')
  assert.equal(phaseFromHour(22), 'night')
  assert.equal(phaseFromHour(2), 'night')
})

test('世界时钟快照：auto 跟随真实时间，手动预览时段同步校准 3D 钟盘指针与标签', () => {
  const sampleDate = new Date(2026, 11, 4, 15, 42, 0)
  const autoSnap = buildClockSnapshot({ timeMode: 'auto', weather: 'clear' }, sampleDate)
  assert.equal(autoSnap.clockText, '15:42')
  assert.equal(autoSnap.phase, 'day')
  assert.equal(autoSnap.summaryLabel, '晴朗午后')

  const nightSnow = buildClockSnapshot({ timeMode: 'night', weather: 'snow' }, sampleDate)
  assert.equal(resolveTimePhase('night', sampleDate), 'night')
  assert.equal(nightSnow.clockText, '21:30')
  assert.equal(nightSnow.summaryLabel, '飘雪夜晚')
  assert.ok(nightSnow.hourHandRad < 0 && nightSnow.minuteHandRad < 0)
})

test('昼夜与天气光影调色板：夜晚自动开启暖灯池，阴雨降低直射光并补柔光', () => {
  const sunnyDay = atmospherePaletteFor('day', 'clear')
  const rainyDay = atmospherePaletteFor('day', 'rain')
  const clearNight = atmospherePaletteFor('night', 'clear')

  assert.equal(sunnyDay.warmLampIntensity, 0)
  assert.ok(rainyDay.sunIntensity < sunnyDay.sunIntensity)
  assert.ok(clearNight.warmLampIntensity > 2.0)
  assert.equal(clearNight.isNightLike, true)
})
