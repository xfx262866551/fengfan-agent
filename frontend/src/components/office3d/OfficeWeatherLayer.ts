/**
 * 3D 动态天气粒子与双点式建筑蓝图网格层（OfficeWeatherLayer）。
 *
 * 覆盖两项核心模拟经营体验：
 *   1. 四态天气粒子（晴朗暖金微尘 / 微雨斜丝 / 瑞雪绒球 / 春樱花瓣），
 *      自适应 L1 园区大尺度体积与 L2 室内窗前取景体积；
 *   2. 双点医院式「区域编排蓝图网格（Blueprint Mode）」：开启编排模式时，
 *      在地面浮现清爽的青蓝工程测绘网格线，直观传达"正在规划区域/排布工位"。
 */
import * as THREE from 'three'

import { OVERLAY_NO_AO_LAYER } from './OfficeLightingPipeline'
import type { WeatherKind } from './officeAtmosphere'
import type { CampusViewMode } from './officeCampusModel'

export interface OfficeWeatherLayerHandle {
  root: THREE.Group
  blueprintGroup: THREE.Group
  setWeather: (weather: WeatherKind, mode: CampusViewMode) => void
  setBlueprintMode: (enabled: boolean, mode: CampusViewMode) => void
  animate: (elapsedSec: number, deltaSec: number) => void
  dispose: () => void
}

const PARTICLE_COUNT = 260

function createSoftParticleTexture(): THREE.CanvasTexture | null {
  if (typeof document === 'undefined') return null
  const canvas = document.createElement('canvas')
  canvas.width = 64
  canvas.height = 64
  const ctx = canvas.getContext('2d')
  if (!ctx) return null
  const grad = ctx.createRadialGradient(32, 32, 2, 32, 32, 30)
  grad.addColorStop(0, 'rgba(255, 255, 255, 1)')
  grad.addColorStop(0.55, 'rgba(255, 255, 255, 0.72)')
  grad.addColorStop(1, 'rgba(255, 255, 255, 0)')
  ctx.fillStyle = grad
  ctx.fillRect(0, 0, 64, 64)
  const tex = new THREE.CanvasTexture(canvas)
  tex.colorSpace = THREE.SRGBColorSpace
  return tex
}

export function createOfficeWeatherLayer(): OfficeWeatherLayerHandle {
  const root = new THREE.Group()
  root.name = 'office-weather-layer'

  const positions = new Float32Array(PARTICLE_COUNT * 3)
  const phases = new Float32Array(PARTICLE_COUNT)
  for (let i = 0; i < PARTICLE_COUNT; i += 1) {
    phases[i] = (i * 0.61803398875) % 1
  }

  const geometry = new THREE.BufferGeometry()
  geometry.setAttribute('position', new THREE.BufferAttribute(positions, 3))

  const spriteTex = createSoftParticleTexture()
  const material = new THREE.PointsMaterial({
    color: '#ffe9a8',
    size: 0.42,
    map: spriteTex ?? undefined,
    transparent: true,
    opacity: 0.58,
    depthWrite: false,
    blending: THREE.NormalBlending,
  })

  const points = new THREE.Points(geometry, material)
  points.frustumCulled = false
  points.layers.set(OVERLAY_NO_AO_LAYER)
  root.add(points)

  // 双点医院式建筑测绘蓝图网格（默认隐藏，进入「区域与人员编排」模式时点亮）
  const blueprintGroup = new THREE.Group()
  blueprintGroup.name = 'office-blueprint-grid'
  blueprintGroup.visible = false
  blueprintGroup.layers.set(OVERLAY_NO_AO_LAYER)

  const overviewGrid = new THREE.GridHelper(78, 39, '#0ea5e9', '#38bdf8')
  overviewGrid.layers.set(OVERLAY_NO_AO_LAYER)
  overviewGrid.position.set(0, 0.045, -4)
  ;(overviewGrid.material as THREE.Material).transparent = true
  ;(overviewGrid.material as THREE.Material).opacity = 0.34

  const deptGrid = new THREE.GridHelper(13.2, 22, '#0ea5e9', '#38bdf8')
  deptGrid.layers.set(OVERLAY_NO_AO_LAYER)
  deptGrid.position.set(0, 0.025, 0)
  ;(deptGrid.material as THREE.Material).transparent = true
  ;(deptGrid.material as THREE.Material).opacity = 0.36

  blueprintGroup.add(overviewGrid, deptGrid)
  root.add(blueprintGroup)

  let currentWeather: WeatherKind = 'clear'
  let currentMode: CampusViewMode = 'overview'
  let blueprintEnabled = false

  function volumeBounds() {
    if (currentMode === 'overview') {
      return { spanX: 74, spanZ: 54, minY: 0.4, maxY: 22, centerZ: -4 }
    }
    return { spanX: 15, spanZ: 12, minY: 0.3, maxY: 5.2, centerZ: 0 }
  }

  function reseedParticles() {
    const b = volumeBounds()
    const posAttr = geometry.getAttribute('position') as THREE.BufferAttribute
    for (let i = 0; i < PARTICLE_COUNT; i += 1) {
      const s1 = ((i * 73 + 19) % 257) / 257
      const s2 = ((i * 137 + 53) % 263) / 263
      const s3 = phases[i] ?? 0.5
      posAttr.setXYZ(
        i,
        (s1 - 0.5) * b.spanX,
        b.minY + s3 * (b.maxY - b.minY),
        b.centerZ + (s2 - 0.5) * b.spanZ,
      )
    }
    posAttr.needsUpdate = true

    const scale = currentMode === 'overview' ? 1.0 : 0.36
    switch (currentWeather) {
      case 'rain':
        material.color.set('#93c5fd')
        material.size = 0.46 * scale + 0.12
        material.opacity = 0.68
        break
      case 'snow':
        material.color.set('#ffffff')
        material.size = 0.68 * scale + 0.16
        material.opacity = 0.88
        break
      case 'blossom':
        material.color.set('#fda4af')
        material.size = 0.62 * scale + 0.15
        material.opacity = 0.84
        break
      case 'clear':
      default:
        material.color.set('#fde68a')
        material.size = 0.38 * scale + 0.1
        material.opacity = 0.48
        break
    }
  }

  function syncBlueprintVisibility() {
    blueprintGroup.visible = blueprintEnabled
    overviewGrid.visible = blueprintEnabled && currentMode === 'overview'
    deptGrid.visible = blueprintEnabled && currentMode === 'department'
  }

  reseedParticles()

  return {
    root,
    blueprintGroup,
    setWeather(weather: WeatherKind, mode: CampusViewMode) {
      if (currentWeather === weather && currentMode === mode) return
      currentWeather = weather
      currentMode = mode
      reseedParticles()
      syncBlueprintVisibility()
    },
    setBlueprintMode(enabled: boolean, mode: CampusViewMode) {
      blueprintEnabled = enabled
      currentMode = mode
      syncBlueprintVisibility()
    },
    animate(elapsedSec: number, deltaSec: number) {
      const dt = Math.min(Math.max(deltaSec, 0.004), 0.08)
      const b = volumeBounds()
      const posAttr = geometry.getAttribute('position') as THREE.BufferAttribute
      const halfX = b.spanX / 2
      const halfZ = b.spanZ / 2

      for (let i = 0; i < PARTICLE_COUNT; i += 1) {
        let x = posAttr.getX(i)
        let y = posAttr.getY(i)
        let z = posAttr.getZ(i)
        const ph = (phases[i] ?? 0) * Math.PI * 2

        if (currentWeather === 'rain') {
          y -= dt * (currentMode === 'overview' ? 22.0 : 8.5)
          x -= dt * 3.2
        } else if (currentWeather === 'snow') {
          y -= dt * (currentMode === 'overview' ? 3.8 : 1.35)
          x += Math.sin(elapsedSec * 1.4 + ph) * dt * 1.3
          z += Math.cos(elapsedSec * 1.1 + ph) * dt * 0.9
        } else if (currentWeather === 'blossom') {
          y -= dt * (currentMode === 'overview' ? 2.9 : 1.1)
          x += (Math.sin(elapsedSec * 1.7 + ph) + 0.65) * dt * 1.8
          z += Math.cos(elapsedSec * 1.3 + ph) * dt * 1.1
        } else {
          // 晴朗微尘：轻柔上升与呼吸摇曳
          y += dt * (currentMode === 'overview' ? 0.65 : 0.25)
          x += Math.sin(elapsedSec * 0.8 + ph) * dt * 0.35
        }

        if (y < b.minY) y = b.maxY
        if (y > b.maxY) y = b.minY
        if (x < -halfX) x += b.spanX
        if (x > halfX) x -= b.spanX
        if (z < b.centerZ - halfZ) z += b.spanZ
        if (z > b.centerZ + halfZ) z -= b.spanZ

        posAttr.setXYZ(i, x, y, z)
      }
      posAttr.needsUpdate = true
    },
    dispose() {
      geometry.dispose()
      material.dispose()
      spriteTex?.dispose()
      overviewGrid.geometry.dispose()
      ;(overviewGrid.material as THREE.Material).dispose()
      deptGrid.geometry.dispose()
      ;(deptGrid.material as THREE.Material).dispose()
    },
  }
}
