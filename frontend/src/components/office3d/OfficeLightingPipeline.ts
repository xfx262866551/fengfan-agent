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
import { ShaderPass } from 'three/examples/jsm/postprocessing/ShaderPass.js'

import type { AtmosphereLightPalette } from './officeAtmosphere'
import type { CampusViewMode } from './officeCampusModel'
import {
  AdaptiveQualityGovernor,
  type OfficeQualityPreference,
  type OfficeQualityTier,
} from './officeQualityGovernor'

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
  setQualityPreference: (pref: OfficeQualityPreference) => void
  getQualityTier: () => OfficeQualityTier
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

/**
 * 克制泥塑微缩摄影后处理着色器：
 *   1. 轻微暗角（vignette）：柔和收束四角视觉，不发黑、不压暗主体；
 *   2. 柔和微缩景深（tilt-shift edge softness）：画面中心 65% 绝对清晰，仅上下极边缘做 4-tap 轻柔景深过渡，
 *      兼顾网页与移动端帧率。
 */
const ClayFinishShader = {
  uniforms: {
    tDiffuse: { value: null as THREE.Texture | null },
    uResolution: { value: new THREE.Vector2(1024, 768) },
    uVignetteStrength: { value: 0.14 },
    uDofAmount: { value: 1.35 },
  },
  vertexShader: /* glsl */ `
    varying vec2 vUv;
    void main() {
      vUv = uv;
      gl_Position = projectionMatrix * modelViewMatrix * vec4(position, 1.0);
    }
  `,
  fragmentShader: /* glsl */ `
    uniform sampler2D tDiffuse;
    uniform vec2 uResolution;
    uniform float uVignetteStrength;
    uniform float uDofAmount;
    varying vec2 vUv;

    void main() {
      vec2 texel = 1.0 / max(uResolution, vec2(1.0));
      float edgeBand = smoothstep(0.32, 0.54, abs(vUv.y - 0.5));
      float blurR = edgeBand * uDofAmount;

      vec4 col = texture2D(tDiffuse, vUv);
      if (blurR > 0.08) {
        vec2 o1 = vec2(blurR, blurR * 0.45) * texel;
        vec2 o2 = vec2(-blurR * 0.45, blurR) * texel;
        vec4 acc = col * 0.36;
        acc += texture2D(tDiffuse, vUv + o1) * 0.16;
        acc += texture2D(tDiffuse, vUv - o1) * 0.16;
        acc += texture2D(tDiffuse, vUv + o2) * 0.16;
        acc += texture2D(tDiffuse, vUv - o2) * 0.16;
        col = acc;
      }

      vec2 centered = (vUv - 0.5) * vec2(1.06, 1.0);
      float dist = length(centered);
      float vig = 1.0 - smoothstep(0.38, 0.88, dist) * uVignetteStrength;
      col.rgb *= vig;
      gl_FragColor = col;
    }
  `,
}

export function createOfficeLightingPipeline(
  renderer: THREE.WebGLRenderer,
  scene: THREE.Scene,
  camera: THREE.Camera,
): OfficeLightingPipelineHandle {
  camera.layers.enable(OVERLAY_NO_AO_LAYER)
  camera.layers.enable(SPRITE_HUD_LAYER)

  // 1. 柔和泥塑棚拍漫反射 IBL（极低强度包裹曲面，杜绝强反光与金属感）
  let envRT: THREE.WebGLRenderTarget | null = null
  try {
    const pmrem = new THREE.PMREMGenerator(renderer)
    pmrem.compileEquirectangularShader()
    const roomEnv = new RoomEnvironment()
    envRT = pmrem.fromScene(roomEnv, 0.06)
    scene.environment = envRT.texture
    ;(scene as any).environmentIntensity = 0.16
    roomEnv.dispose()
    pmrem.dispose()
  } catch {
    // 极端软件光栅降级时跳过 IBL，不阻断基础渲染
  }

  // 2. 4x MSAA 线性 HDR 后处理管线：RenderPass -> GTAOPass -> 极淡边缘 Bloom -> OutputPass(ACES) -> 轻微暗角与柔和景深
  let composer: EffectComposer | null = null
  let gtaoPass: GTAOPass | null = null
  let bloomPass: UnrealBloomPass | null = null
  let clayFinishPass: ShaderPass | null = null
  let msaaTarget: THREE.WebGLRenderTarget | null = null
  const governor = new AdaptiveQualityGovernor()
  let lastWidth = Math.max(2, renderer.domElement.width || 1024)
  let lastHeight = Math.max(2, renderer.domElement.height || 768)
  let requestedPixelRatio = 1
  let baseDofAmount = 1.35

  const applyQualitySpec = () => {
    const spec = governor.getSpec()
    const effectivePR = Math.min(requestedPixelRatio, spec.maxPixelRatio)
    renderer.setPixelRatio(effectivePR)
    if (!composer) return
    composer.setPixelRatio(effectivePR)
    composer.setSize(lastWidth, lastHeight)
    if (gtaoPass) {
      gtaoPass.enabled = spec.gtaoEnabled
      if (spec.gtaoEnabled) {
        gtaoPass.setSize(
          Math.max(2, Math.round(lastWidth * effectivePR * spec.gtaoScale)),
          Math.max(2, Math.round(lastHeight * effectivePR * spec.gtaoScale)),
        )
        gtaoPass.updateGtaoMaterial({ samples: spec.gtaoSamples })
      }
    }
    if (bloomPass) {
      bloomPass.resolution.set(lastWidth * effectivePR, lastHeight * effectivePR)
    }
    if (clayFinishPass) {
      clayFinishPass.uniforms.uResolution.value.set(lastWidth * effectivePR, lastHeight * effectivePR)
      clayFinishPass.uniforms.uDofAmount.value = baseDofAmount * spec.dofScale
    }
  }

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
      gtaoPass.blendIntensity = 0.72
      gtaoPass.updateGtaoMaterial({
        radius: 0.56,
        distanceExponent: 1.4,
        thickness: 0.92,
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

    // 极淡边缘 Bloom：阈值 > 1.15，日常哑光陶土零泛白，仅暖灯与极亮边缘泛起微弱柔光
    bloomPass = new UnrealBloomPass(new THREE.Vector2(initW, initH), 0.06, 0.55, 1.16)
    composer.addPass(bloomPass)

    const outputPass = new OutputPass()
    composer.addPass(outputPass)

    // 轻微暗角 + 柔和边缘景深（克制使用，保留泥塑主体绝对锐利干净）
    clayFinishPass = new ShaderPass(ClayFinishShader)
    clayFinishPass.uniforms.uResolution.value.set(initW, initH)
    composer.addPass(clayFinishPass)
  } catch (err) {
    console.warn('[office3d] 后处理管线初始化回退至标准前向渲染:', err)
    composer = null
  }

  return {
    render() {
      const nowMs = typeof performance !== 'undefined' ? performance.now() : Date.now()
      if (governor.recordFrame(nowMs)) {
        applyQualitySpec()
      }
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
      lastWidth = Math.max(2, Math.floor(width))
      lastHeight = Math.max(2, Math.floor(height))
      requestedPixelRatio = Math.max(0.75, pixelRatio)
      applyQualitySpec()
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
        scene.environment = envRT.texture
        ;(scene as any).environmentIntensity = night ? 0.12 : 0.16
      }
      if (gtaoPass) {
        gtaoPass.blendIntensity = night ? 0.42 : 0.72
      }
      if (bloomPass) {
        bloomPass.strength = night ? 0.14 : 0.06
        bloomPass.threshold = night ? 0.96 : 1.16
      }
      if (clayFinishPass) {
        baseDofAmount = night ? 1.18 : 1.35
        clayFinishPass.uniforms.uVignetteStrength.value = night ? 0.12 : 0.13
        clayFinishPass.uniforms.uDofAmount.value = baseDofAmount * governor.getSpec().dofScale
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
    setQualityPreference(pref: OfficeQualityPreference) {
      if (governor.setPreference(pref)) {
        applyQualitySpec()
      }
    },
    getQualityTier() {
      return governor.getTier()
    },
    dispose() {
      if (scene.environment && envRT && scene.environment === envRT.texture) {
        scene.environment = null
      }
      envRT?.dispose()
      gtaoPass?.dispose()
      bloomPass?.dispose()
      clayFinishPass?.dispose()
      composer?.dispose()
      msaaTarget?.dispose()
    },
  }
}
