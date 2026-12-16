<template>
  <aside
    class="office-avatar-preview"
    :aria-label="option.label"
  >
    <div class="office-avatar-preview__bar">
      <div class="office-avatar-preview__badges">
        <span
          class="office-avatar-preview__pill"
          :class="previewSource === 'hover' ? 'is-hover' : 'is-selected'"
        >
          {{ previewSource === 'hover' ? copy.previewing : copy.currentSelected }}
        </span>
        <span
          v-if="isSystemDefault"
          class="office-avatar-preview__pill is-default"
        >
          {{ copy.defaultAssigned }}
        </span>
      </div>
      <button
        type="button"
        class="office-avatar-preview__reset"
        :title="copy.resetView"
        :aria-label="copy.resetView"
        @click="resetView"
      >
        <svg viewBox="0 0 16 16" width="13" height="13" fill="none" aria-hidden="true">
          <path
            d="M13 8a5 5 0 1 1-1.46-3.54M13 3v2.5h-2.5"
            stroke="currentColor"
            stroke-width="1.5"
            stroke-linecap="round"
            stroke-linejoin="round"
          />
        </svg>
        <span>{{ copy.resetView }}</span>
      </button>
    </div>

    <div
      ref="stageRef"
      class="office-avatar-preview__viewport"
      :class="{ 'is-dragging': dragging, 'is-fallback': webglFailed }"
      @pointerdown="onPointerDown"
      @pointermove="onPointerMove"
      @pointerup="onPointerUp"
      @pointercancel="onPointerUp"
      @dblclick="resetView"
    >
      <canvas
        v-if="!webglFailed"
        ref="canvasRef"
        class="office-avatar-preview__canvas"
      />
      <div
        v-else
        class="office-avatar-preview__fallback"
      >
        <img
          v-if="!fallbackImgFailed"
          :src="thumbUrl"
          :alt="option.label"
          class="office-avatar-preview__fallback-img"
          @error="fallbackImgFailed = true"
        />
        <span
          v-else
          class="office-avatar-preview__fallback-badge"
          :style="{ backgroundColor: option.accent }"
        >
          {{ option.badge }}
        </span>
        <p class="office-avatar-preview__fallback-hint">{{ copy.fallbackHint }}</p>
      </div>

      <div
        v-if="!webglFailed && loading && !hasRenderedModel"
        class="office-avatar-preview__loading"
      >
        <img
          v-if="!fallbackImgFailed"
          :src="thumbUrl"
          :alt="option.label"
          class="office-avatar-preview__loading-img"
          @error="fallbackImgFailed = true"
        />
        <span>{{ copy.loading }}</span>
      </div>

      <div
        v-else-if="!webglFailed && loading"
        class="office-avatar-preview__spinner-pill"
      >
        {{ copy.loading }}
      </div>

      <span
        v-if="!webglFailed"
        class="office-avatar-preview__drag-hint"
      >
        {{ copy.dragHint }}
      </span>
    </div>

    <div class="office-avatar-preview__meta">
      <div class="office-avatar-preview__title-row">
        <span
          class="office-avatar-preview__swatch"
          :style="{ backgroundColor: option.accent }"
        />
        <strong class="office-avatar-preview__name">{{ option.label }}</strong>
        <span class="office-avatar-preview__kind">
          {{ option.kind === 'pet' ? copy.kindPet : copy.kindHuman }}
        </span>
      </div>
      <p v-if="option.subtitle" class="office-avatar-preview__subtitle">
        {{ option.subtitle }}
      </p>
    </div>
  </aside>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { OfficeWorkspaceCopy } from '@/i18n/officeWorkspaceCopy'
import {
  resolveOfficeAvatarThumbUrl,
  type OfficeAvatarOption,
} from './officeCampusModel'

const DEFAULT_YAW = 0.36
const AUTO_ROTATE_SPEED = 0.45
const RESUME_AUTO_ROTATE_MS = 1800

const props = withDefaults(
  defineProps<{
    option: OfficeAvatarOption
    isSystemDefault?: boolean
    previewSource?: 'hover' | 'selected'
    copy: OfficeWorkspaceCopy['crud']['avatarPreview']
  }>(),
  {
    isSystemDefault: false,
    previewSource: 'selected',
  },
)

const stageRef = ref<HTMLElement | null>(null)
const canvasRef = ref<HTMLCanvasElement | null>(null)
const loading = ref(true)
const hasRenderedModel = ref(false)
const webglFailed = ref(false)
const fallbackImgFailed = ref(false)
const dragging = ref(false)

const thumbUrl = computed(() => resolveOfficeAvatarThumbUrl(props.option))

// 运行时 Three.js 实例仅通过动态 import('three') 懒加载，保持主包零 three 依赖
type ThreeModule = typeof import('three')
type AssetLoaderModule = typeof import('./OfficeAssetLoader')

let threeMod: ThreeModule | null = null
let loaderMod: AssetLoaderModule | null = null
let renderer: import('three').WebGLRenderer | null = null
let scene: import('three').Scene | null = null
let camera: import('three').PerspectiveCamera | null = null
let turntable: import('three').Group | null = null
let pedestalGeo: import('three').BufferGeometry | null = null
let pedestalMat: import('three').Material | null = null
let pedestalRingGeo: import('three').BufferGeometry | null = null
let pedestalRingMat: import('three').Material | null = null

let activeMesh: import('three').Mesh | null = null
let activeOwnMaterial: import('three').Material | null = null
let resizeObserver: ResizeObserver | null = null
let rafId: number | null = null
let resumeTimer: ReturnType<typeof setTimeout> | null = null
let lastFrameTs = 0
let loadSeq = 0
let unmounted = false

let currentYaw = DEFAULT_YAW
let autoRotatePaused = false
let prefersReducedMotion = false
let pointerActiveId: number | null = null
let pointerLastX = 0

function clearResumeTimer() {
  if (resumeTimer !== null) {
    clearTimeout(resumeTimer)
    resumeTimer = null
  }
}

function disposeActiveAvatar() {
  if (activeMesh && turntable) {
    turntable.remove(activeMesh)
  }
  activeMesh = null
  // 只释放 ownMaterial 独立材质；mesh.geometry 来自 OfficeAssetLoader 共享缓存，绝不 dispose
  if (activeOwnMaterial) {
    activeOwnMaterial.dispose()
    activeOwnMaterial = null
  }
}

function syncRendererSize() {
  if (!renderer || !camera || !stageRef.value) return
  const rect = stageRef.value.getBoundingClientRect()
  const width = Math.max(120, Math.round(rect.width))
  const height = Math.max(140, Math.round(rect.height))
  const dpr = Math.min(window.devicePixelRatio || 1, 2)
  renderer.setPixelRatio(dpr)
  renderer.setSize(width, height, false)
  camera.aspect = width / height
  camera.updateProjectionMatrix()
}

function startRenderLoop() {
  if (rafId !== null || !renderer || !scene || !camera) return
  lastFrameTs = performance.now()
  const tick = (now: number) => {
    if (unmounted || !renderer || !scene || !camera) {
      rafId = null
      return
    }
    const dt = Math.min(0.05, Math.max(0, (now - lastFrameTs) / 1000))
    lastFrameTs = now
    if (turntable) {
      if (!dragging.value && !autoRotatePaused && !prefersReducedMotion) {
        currentYaw += AUTO_ROTATE_SPEED * dt
      }
      turntable.rotation.y = currentYaw
    }
    renderer.render(scene, camera)
    rafId = requestAnimationFrame(tick)
  }
  rafId = requestAnimationFrame(tick)
}

async function initScene(): Promise<boolean> {
  if (unmounted || !canvasRef.value) return false
  try {
    const [THREE, assetLoader] = await Promise.all([
      import('three'),
      import('./OfficeAssetLoader'),
    ])
    if (unmounted || !canvasRef.value) return false
    threeMod = THREE
    loaderMod = assetLoader

    const nextRenderer = new THREE.WebGLRenderer({
      canvas: canvasRef.value,
      alpha: true,
      antialias: true,
      powerPreference: 'low-power',
    })
    nextRenderer.outputColorSpace = THREE.SRGBColorSpace
    nextRenderer.toneMapping = THREE.ACESFilmicToneMapping
    nextRenderer.toneMappingExposure = 1.2
    renderer = nextRenderer

    const nextScene = new THREE.Scene()
    scene = nextScene

    const nextCamera = new THREE.PerspectiveCamera(34, 1, 0.05, 40)
    nextCamera.position.set(0, 0.88, 2.65)
    nextCamera.lookAt(0, 0.56, 0)
    camera = nextCamera

    // 柔和暖色三点布光，匹配 Q 版陶土手办材质
    nextScene.add(new THREE.AmbientLight(0xfffaf2, 0.6))
    nextScene.add(new THREE.HemisphereLight(0xfffdf8, 0xd9cfc2, 1.5))

    const key = new THREE.DirectionalLight(0xfff4e2, 1.7)
    key.position.set(2.2, 3.3, 3.2)
    nextScene.add(key)

    const fill = new THREE.DirectionalLight(0xedf4ff, 0.95)
    fill.position.set(-2.4, 1.0, 2.4)
    nextScene.add(fill)

    const rim = new THREE.DirectionalLight(0xffffff, 0.6)
    rim.position.set(0, 2.3, -3.0)
    nextScene.add(rim)

    const nextTurntable = new THREE.Group()
    nextTurntable.rotation.y = currentYaw
    nextScene.add(nextTurntable)
    turntable = nextTurntable

    // 简洁暖白圆形展台底座
    pedestalGeo = new THREE.CylinderGeometry(0.58, 0.64, 0.08, 40)
    pedestalMat = new THREE.MeshStandardMaterial({
      color: 0xf4ece0,
      roughness: 0.78,
      metalness: 0.04,
    })
    const pedestal = new THREE.Mesh(pedestalGeo, pedestalMat)
    pedestal.position.y = -0.04
    nextTurntable.add(pedestal)

    pedestalRingGeo = new THREE.TorusGeometry(0.59, 0.012, 12, 48)
    pedestalRingMat = new THREE.MeshStandardMaterial({
      color: 0xdccbb4,
      roughness: 0.55,
      metalness: 0.08,
    })
    const ring = new THREE.Mesh(pedestalRingGeo, pedestalRingMat)
    ring.rotation.x = Math.PI / 2
    ring.position.y = 0.002
    nextTurntable.add(ring)

    syncRendererSize()
    if (typeof ResizeObserver !== 'undefined' && stageRef.value) {
      resizeObserver = new ResizeObserver(() => {
        syncRendererSize()
      })
      resizeObserver.observe(stageRef.value)
    }

    startRenderLoop()
    return true
  } catch (err) {
    console.warn('[office3d] 3D 形象预览台初始化失败，已降级静态图:', err)
    webglFailed.value = true
    loading.value = false
    return false
  }
}

async function loadAvatarOption(opt: OfficeAvatarOption) {
  const seq = ++loadSeq
  fallbackImgFailed.value = false
  if (webglFailed.value) {
    loading.value = false
    return
  }
  loading.value = true

  if (!loaderMod || !threeMod || !turntable) {
    const ok = await initScene()
    if (!ok || seq !== loadSeq || unmounted) return
  }
  if (!loaderMod || !threeMod || !turntable) return

  try {
    const targetHeight = opt.kind === 'pet' ? 1.02 : 1.18
    const clone = await loaderMod.loadClayModelClone(opt.modelFile, {
      targetHeight,
      ownMaterial: true,
      castShadow: false,
      receiveShadow: false,
    })
    if (seq !== loadSeq || unmounted) {
      if (clone?.ownMaterial) clone.material.dispose()
      return
    }
    if (!clone) {
      webglFailed.value = true
      loading.value = false
      return
    }

    disposeActiveAvatar()

    // 若横向尺寸过宽（如垂耳兔/柯基），额外等比收敛防止裁切
    const maxFootprint = Math.max(clone.worldSize.width, clone.worldSize.depth)
    if (maxFootprint > 0.96) {
      const shrink = 0.96 / maxFootprint
      clone.mesh.scale.multiplyScalar(shrink)
    }

    const box = new threeMod.Box3().setFromObject(clone.mesh)
    const center = new threeMod.Vector3()
    box.getCenter(center)
    clone.mesh.position.set(-center.x, -box.min.y + 0.004, -center.z)

    turntable.add(clone.mesh)
    activeMesh = clone.mesh
    activeOwnMaterial = clone.ownMaterial ? clone.material : null
    hasRenderedModel.value = true
    loading.value = false
  } catch (err) {
    if (seq !== loadSeq || unmounted) return
    console.warn(`[office3d] 预览模型加载异常 (${opt.modelFile}):`, err)
    webglFailed.value = true
    loading.value = false
  }
}

function resetView() {
  currentYaw = DEFAULT_YAW
  autoRotatePaused = false
  clearResumeTimer()
  if (turntable) {
    turntable.rotation.y = currentYaw
  }
}

function onPointerDown(e: PointerEvent) {
  if (webglFailed.value) return
  pointerActiveId = e.pointerId
  pointerLastX = e.clientX
  dragging.value = true
  autoRotatePaused = true
  clearResumeTimer()
  stageRef.value?.setPointerCapture?.(e.pointerId)
}

function onPointerMove(e: PointerEvent) {
  if (!dragging.value || pointerActiveId !== e.pointerId) return
  const dx = e.clientX - pointerLastX
  pointerLastX = e.clientX
  currentYaw += dx * 0.012
  if (turntable) {
    turntable.rotation.y = currentYaw
  }
}

function onPointerUp(e: PointerEvent) {
  if (pointerActiveId !== e.pointerId) return
  dragging.value = false
  pointerActiveId = null
  try {
    stageRef.value?.releasePointerCapture?.(e.pointerId)
  } catch {
    // 忽略指针已释放
  }
  clearResumeTimer()
  if (!prefersReducedMotion) {
    resumeTimer = setTimeout(() => {
      autoRotatePaused = false
      resumeTimer = null
    }, RESUME_AUTO_ROTATE_MS)
  }
}

watch(
  () => props.option.modelFile,
  () => {
    void loadAvatarOption(props.option)
  },
)

onMounted(() => {
  prefersReducedMotion =
    typeof window !== 'undefined' &&
    typeof window.matchMedia === 'function' &&
    window.matchMedia('(prefers-reduced-motion: reduce)').matches
  void loadAvatarOption(props.option)
})

onBeforeUnmount(() => {
  unmounted = true
  loadSeq += 1
  clearResumeTimer()
  if (rafId !== null) {
    cancelAnimationFrame(rafId)
    rafId = null
  }
  if (resizeObserver) {
    resizeObserver.disconnect()
    resizeObserver = null
  }
  disposeActiveAvatar()
  pedestalGeo?.dispose()
  pedestalMat?.dispose()
  pedestalRingGeo?.dispose()
  pedestalRingMat?.dispose()
  pedestalGeo = null
  pedestalMat = null
  pedestalRingGeo = null
  pedestalRingMat = null
  if (renderer) {
    renderer.dispose()
    renderer = null
  }
  scene = null
  camera = null
  turntable = null
})
</script>

<style scoped>
.office-avatar-preview {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px;
  border-radius: var(--app-radius-lg);
  border: 1px solid rgba(180, 148, 112, 0.32);
  background: linear-gradient(180deg, rgba(255, 253, 248, 0.96) 0%, rgba(246, 236, 222, 0.92) 100%);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.9);
}

.office-avatar-preview__bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  flex-wrap: wrap;
}

.office-avatar-preview__badges {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex-wrap: wrap;
}

.office-avatar-preview__pill {
  display: inline-flex;
  align-items: center;
  padding: 2px 8px;
  border-radius: var(--app-radius-pill);
  font-size: var(--app-text-2xs);
  font-weight: 700;
  line-height: 1.5;
}

.office-avatar-preview__pill.is-selected {
  background: rgba(47, 93, 98, 0.14);
  color: #2f5d62;
}

.office-avatar-preview__pill.is-hover {
  background: rgba(217, 119, 6, 0.16);
  color: #b45309;
}

.office-avatar-preview__pill.is-default {
  background: rgba(100, 116, 139, 0.14);
  color: #475569;
}

.office-avatar-preview__reset {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 8px;
  border-radius: var(--app-radius-pill);
  border: 1px solid rgba(148, 163, 184, 0.36);
  background: rgba(255, 255, 255, 0.85);
  color: #475569;
  font-family: inherit;
  font-size: var(--app-text-2xs);
  font-weight: 600;
  cursor: pointer;
  transition: border-color var(--app-motion-fast) ease, color var(--app-motion-fast) ease;
}

.office-avatar-preview__reset:hover {
  border-color: #2f5d62;
  color: #2f5d62;
}

.office-avatar-preview__viewport {
  position: relative;
  width: 100%;
  height: 224px;
  border-radius: var(--app-radius-md);
  background: radial-gradient(circle at 50% 42%, rgba(255, 255, 255, 0.94) 0%, rgba(239, 228, 212, 0.76) 72%, rgba(226, 210, 188, 0.62) 100%);
  border: 1px solid rgba(180, 148, 112, 0.24);
  overflow: hidden;
  cursor: grab;
  user-select: none;
  touch-action: none;
}

.office-avatar-preview__viewport.is-dragging {
  cursor: grabbing;
}

.office-avatar-preview__viewport.is-fallback {
  cursor: default;
}

.office-avatar-preview__canvas {
  display: block;
  width: 100%;
  height: 100%;
}

.office-avatar-preview__loading,
.office-avatar-preview__fallback {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
  padding: 12px;
  text-align: center;
}

.office-avatar-preview__loading-img,
.office-avatar-preview__fallback-img {
  width: 148px;
  height: 148px;
  object-fit: contain;
  pointer-events: none;
}

.office-avatar-preview__loading span,
.office-avatar-preview__fallback-hint {
  margin: 0;
  font-size: var(--app-text-2xs);
  color: #64748b;
  line-height: 1.4;
}

.office-avatar-preview__fallback-badge {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 8px 14px;
  border-radius: var(--app-radius-md);
  color: #ffffff;
  font-size: var(--app-text-sm);
  font-weight: 700;
}

.office-avatar-preview__spinner-pill {
  position: absolute;
  top: 8px;
  right: 8px;
  padding: 2px 8px;
  border-radius: var(--app-radius-pill);
  background: rgba(255, 255, 255, 0.88);
  color: #475569;
  font-size: var(--app-text-2xs);
  font-weight: 600;
  pointer-events: none;
}

.office-avatar-preview__drag-hint {
  position: absolute;
  left: 50%;
  bottom: 8px;
  transform: translateX(-50%);
  padding: 2px 10px;
  border-radius: var(--app-radius-pill);
  background: rgba(255, 255, 255, 0.78);
  color: #64748b;
  font-size: var(--app-text-2xs);
  white-space: nowrap;
  pointer-events: none;
}

.office-avatar-preview__meta {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.office-avatar-preview__title-row {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.office-avatar-preview__swatch {
  flex: 0 0 auto;
  width: 10px;
  height: 10px;
  border-radius: var(--app-radius-pill);
  border: 1px solid rgba(15, 23, 42, 0.16);
}

.office-avatar-preview__name {
  min-width: 0;
  flex: 1 1 auto;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: var(--app-text-sm);
  color: #0f172a;
}

.office-avatar-preview__kind {
  flex: 0 0 auto;
  padding: 1px 6px;
  border-radius: var(--app-radius-xs);
  background: rgba(148, 163, 184, 0.18);
  color: #475569;
  font-size: var(--app-text-2xs);
  font-weight: 600;
}

.office-avatar-preview__subtitle {
  margin: 0;
  font-size: var(--app-text-2xs);
  color: #64748b;
  line-height: 1.45;
}
</style>
