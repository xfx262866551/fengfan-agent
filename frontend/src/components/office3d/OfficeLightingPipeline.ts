/**
 * 全线真实感微缩模型 3D 光影与后处理管线（OfficeLightingPipeline）：
 *
 *   1. 影棚级物理环境光反射（IBL）：通过 `PMREMGenerator` + `RoomEnvironment` 生成柔和立体天光环境贴图，
 *      让玻璃隔断、蜂蜜橡木桌面、陶土雕塑釉面、钟楼铜圈与水景呈现真实高光漫反射与边缘菲涅尔质感；
 *   2. 真实屏幕空间环境光遮蔽（`GTAOPass`）：在墙角、桌底、书柜缝隙与脚垫处实时计算柔和暗部接触体积感，
 *      并通过独立图层（Layer 1）精准排除悬浮门牌与天气粒子，杜绝文字周围产生伪影黑框；
 *   3. 电影级光学辉光（`UnrealBloomPass`）：让电脑亮屏、阳光光束、AI 全息冰蓝光环与夜晚暖黄街灯自然溢光；
 *   4. 4x MSAA 半精度帧缓冲 + `OutputPass`（ACES Filmic 色调映射），兼顾抗锯齿锐度与次世代玩具沙盘光感；
 *   5. 提供共享径向接触软阴影贴图（`getContactShadowTexture`），锚定所有家具与雕塑底部落地厚重感。
 */
import * as THREE from 'three'
import { RoomEnvironment } from 'three/examples/jsm/environments/RoomEnvironment.js'
import { EffectComposer } from 'three/examples/jsm/postprocessing/EffectComposer.js'
import { RenderPass } from 'three/examples/jsm/postprocessing/RenderPass.js'
import { GTAOPass } from 'three/examples/jsm/postprocessing/GTAOPass.js'
import { UnrealBloomPass } from 'three/examples/jsm/postprocessing/UnrealBloomPass.js'
import { OutputPass } from 'three/examples/jsm/postprocessing/OutputPass.js'

import type { AtmosphereLightPalette } from './officeAtmosphere'
import type { CampusViewMode } from './officeCampusModel'

/** 悬浮粒子与蓝图网格所在渲染层：主相机可见，但 GTAO 深度法线通道自动跳过。 */
export const OVERLAY_NO_AO_LAYER = 1

/** 3D 悬浮门牌、椅背铭牌与状态气泡专属高清叠加层：跳过 GTAO、Bloom 与色调映射，保持 100% 锐利对比度。 */
export const SPRITE_HUD_LAYER = 2

export interface OfficeLightingPipelineHandle {
  render: () => void
  setSize: (width: number, height: number, pixelRatio: number) => void
  syncCamera: () => void
  setNightEnvironment: (night: boolean) => void
  applyAtmosphere: (palette: AtmosphereLightPalette, mode: CampusViewMode) => void
  dispose: () => void
}

let sharedContactShadowTex: THREE.CanvasTexture | null = null

/** 生成柔和椭圆形地面接触环境光遮蔽（Contact AO）贴图，零硬边。 */
export function getContactShadowTexture(): THREE.CanvasTexture | null {
  if (typeof document === 'undefined') return null
  if (sharedContactShadowTex) return sharedContactShadowTex
  const canvas = document.createElement('canvas')
  canvas.width = 128
  canvas.height = 128
  const ctx = canvas.getContext('2d')
  if (!ctx) return null

  const grad = ctx.createRadialGradient(64, 64, 6, 64, 64, 60)
  grad.addColorStop(0, 'rgba(42, 24, 10, 0.54)')
  grad.addColorStop(0.45, 'rgba(50, 30, 14, 0.26)')
  grad.addColorStop(0.8, 'rgba(56, 34, 16, 0.08)')
  grad.addColorStop(1, 'rgba(56, 34, 16, 0)')
  ctx.fillStyle = grad
  ctx.fillRect(0, 0, 128, 128)

  const tex = new THREE.CanvasTexture(canvas)
  tex.colorSpace = THREE.SRGBColorSpace
  sharedContactShadowTex = tex
  return tex
}

export function createOfficeLightingPipeline(
  renderer: THREE.WebGLRenderer,
  scene: THREE.Scene,
  camera: THREE.Camera,
): OfficeLightingPipelineHandle {
  camera.layers.enable(OVERLAY_NO_AO_LAYER)
  camera.layers.enable(SPRITE_HUD_LAYER)

  // 1. 构建物理影棚 IBL 全局高光反射贴图（严格控制强度并在夜景关闭，杜绝白棚冲淡阴影与夜色）
  let envRT: THREE.WebGLRenderTarget | null = null
  try {
    const pmrem = new THREE.PMREMGenerator(renderer)
    pmrem.compileEquirectangularShader()
    const roomEnv = new RoomEnvironment()
    envRT = pmrem.fromScene(roomEnv, 0.045)
    scene.environment = envRT.texture
    ;(scene as any).environmentIntensity = 0.14
    roomEnv.dispose()
    pmrem.dispose()
  } catch {
    // 极端软件光栅降级时跳过 IBL，不阻断基础渲染
  }

  // 2. 构建 4x MSAA 线性 HDR 后处理管线（RenderPass[NoToneMapping] -> GTAOPass -> UnrealBloomPass -> OutputPass[ACES] -> SpriteHUD）
  let composer: EffectComposer | null = null
  let gtaoPass: GTAOPass | null = null
  let bloomPass: UnrealBloomPass | null = null
  let msaaTarget: THREE.WebGLRenderTarget | null = null

  try {
    const isWebGL2 = Boolean(renderer.capabilities?.isWebGL2)
    const initW = Math.max(2, renderer.domElement.width || 1024)
    const initH = Math.max(2, renderer.domElement.height || 768)

    msaaTarget = new THREE.WebGLRenderTarget(initW, initH, {
      type: THREE.HalfFloatType,
      samples: isWebGL2 ? 4 : 0,
    })
    composer = new EffectComposer(renderer, msaaTarget)

    const renderPass = new RenderPass(scene, camera)
    const origSceneRender = renderPass.render.bind(renderPass)
    renderPass.render = (r, writeBuf, readBuf, deltaTime, maskActive) => {
      // 关键：RenderPass 阶段临时关闭 renderer.toneMapping，输出纯正 1x 线性 HDR，
      // 交由末端 OutputPass 执行唯一一次 ACES 色调映射与 sRGB 转换（根治双重 ACES 泛白雾化）！
      const savedToneMapping = r.toneMapping
      r.toneMapping = THREE.NoToneMapping
      camera.layers.disable(SPRITE_HUD_LAYER)
      try {
        origSceneRender(r, writeBuf, readBuf, deltaTime, maskActive)
      } finally {
        camera.layers.enable(SPRITE_HUD_LAYER)
        r.toneMapping = savedToneMapping
      }
    }
    composer.addPass(renderPass)

    if (isWebGL2) {
      gtaoPass = new GTAOPass(scene, camera, Math.round(initW * 0.75), Math.round(initH * 0.75))
      gtaoPass.output = GTAOPass.OUTPUT.Default
      gtaoPass.blendIntensity = 0.62
      gtaoPass.updateGtaoMaterial({
        radius: 0.48,
        distanceExponent: 1.45,
        thickness: 0.85,
        scale: 1.0,
        samples: 12,
        distanceFallOff: 1.0,
      })
      // 包装 GTAO G-Buffer 渲染：屏蔽粒子与悬浮铭牌层
      const origRender = gtaoPass.render.bind(gtaoPass)
      gtaoPass.render = (r, writeBuf, readBuf, deltaTime, maskActive) => {
        camera.layers.disable(OVERLAY_NO_AO_LAYER)
        camera.layers.disable(SPRITE_HUD_LAYER)
        try {
          origRender(r, writeBuf, readBuf, deltaTime, maskActive)
        } finally {
          camera.layers.enable(OVERLAY_NO_AO_LAYER)
          camera.layers.enable(SPRITE_HUD_LAYER)
        }
      }
      composer.addPass(gtaoPass)
    }

    // 阈值设为 > 1.0：仅对 HDR 自发光灯具、屏幕与全息环产生光学辉光，白桌与浅墙绝不泛白
    bloomPass = new UnrealBloomPass(new THREE.Vector2(initW, initH), 0.08, 0.45, 1.18)
    composer.addPass(bloomPass)

    const outputPass = new OutputPass()
    composer.addPass(outputPass)
  } catch (err) {
    console.warn('[office3d] 后处理管线初始化回退至标准前向渲染:', err)
    composer = null
  }

  return {
    render() {
      if (composer) {
        composer.render()
        // 末端高清叠加渲染 3D 门牌与工位铭牌：临时置空 scene.background 防止 WebGLBackground 清空已渲染 3D 画面！
        const prevAutoClear = renderer.autoClear
        const prevToneMapping = renderer.toneMapping
        const prevBackground = scene.background
        renderer.autoClear = false
        renderer.toneMapping = THREE.NoToneMapping
        scene.background = null
        renderer.setRenderTarget(null)
        renderer.clearDepth()
        camera.layers.set(SPRITE_HUD_LAYER)
        try {
          renderer.render(scene, camera)
        } finally {
          scene.background = prevBackground
          camera.layers.set(0)
          camera.layers.enable(OVERLAY_NO_AO_LAYER)
          camera.layers.enable(SPRITE_HUD_LAYER)
          renderer.toneMapping = prevToneMapping
          renderer.autoClear = prevAutoClear
        }
      } else {
        renderer.render(scene, camera)
      }
    },
    setSize(width: number, height: number, pixelRatio: number) {
      const w = Math.max(2, Math.floor(width))
      const h = Math.max(2, Math.floor(height))
      if (!composer) return
      composer.setPixelRatio(pixelRatio)
      composer.setSize(w, h)
      if (gtaoPass) {
        gtaoPass.setSize(Math.max(2, Math.round(w * pixelRatio * 0.75)), Math.max(2, Math.round(h * pixelRatio * 0.75)))
      }
      if (bloomPass) {
        bloomPass.resolution.set(w * pixelRatio, h * pixelRatio)
      }
    },
    syncCamera() {
      if (!gtaoPass) return
      const gm = (gtaoPass as any).gtaoMaterial
      const pm = (gtaoPass as any).pdMaterial
      if (gm?.uniforms?.cameraProjectionMatrix?.value) {
        gm.uniforms.cameraProjectionMatrix.value.copy(camera.projectionMatrix)
      }
      if (gm?.uniforms?.cameraProjectionMatrixInverse?.value) {
        gm.uniforms.cameraProjectionMatrixInverse.value.copy(camera.projectionMatrixInverse)
      }
      if (pm?.uniforms?.cameraProjectionMatrixInverse?.value) {
        pm.uniforms.cameraProjectionMatrixInverse.value.copy(camera.projectionMatrixInverse)
      }
    },
    setNightEnvironment(night: boolean) {
      if (envRT) {
        scene.environment = night ? null : envRT.texture
        ;(scene as any).environmentIntensity = night ? 0 : 0.12
      }
      if (gtaoPass) {
        gtaoPass.blendIntensity = night ? 0.56 : 0.68
      }
      if (bloomPass) {
        bloomPass.strength = night ? 0.24 : 0.08
        bloomPass.threshold = night ? 0.88 : 1.18
      }
    },
    applyAtmosphere(palette: AtmosphereLightPalette, mode: CampusViewMode) {
      if (envRT) {
        // 夜晚彻底关闭白棚 RoomEnvironment，确保深靛蓝月光与室内暖黄灯池形成真实夜景明暗反差
        scene.environment = palette.phase === 'night' ? null : envRT.texture
      }
      if ('environmentIntensity' in scene) {
        ;(scene as any).environmentIntensity =
          palette.phase === 'night' ? 0 : palette.phase === 'dusk' ? 0.06 : 0.14
      }
      if (gtaoPass) {
        gtaoPass.blendIntensity = palette.phase === 'night' ? 0.45 : 0.64
        gtaoPass.updateGtaoMaterial({
          radius: mode === 'overview' ? 0.68 : 0.36,
          thickness: mode === 'overview' ? 1.15 : 0.72,
        })
      }
      if (bloomPass) {
        bloomPass.strength = palette.phase === 'night' ? 0.32 : palette.phase === 'dusk' ? 0.18 : 0.08
        bloomPass.threshold = palette.phase === 'night' ? 0.92 : palette.phase === 'dusk' ? 1.04 : 1.18
      }
    },
    dispose() {
      if (scene.environment && envRT && scene.environment === envRT.texture) {
        scene.environment = null
      }
      envRT?.dispose()
      gtaoPass?.dispose()
      bloomPass?.dispose()
      composer?.dispose()
      msaaTarget?.dispose()
    },
  }
}
