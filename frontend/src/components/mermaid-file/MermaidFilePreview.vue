<script setup lang="ts">
import { onMounted, onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { renderMermaidToSvg } from '@/utils/mermaidShared'
import { openMermaidFullscreen } from '@/utils/mermaidViewer'

const props = defineProps<{ source: string; title: string; beforeOpen: () => Promise<void> }>()
const emit = defineEmits<{ fallback: [source: string] }>()
const { t } = useI18n()
const src = ref('')
const img = ref<HTMLImageElement>()
const controller = new AbortController()
let closeViewer: (() => void) | undefined
let timer: ReturnType<typeof setTimeout>
function failed() {
  if (!controller.signal.aborted) emit('fallback', props.source)
}
onMounted(async () => {
  try {
    timer = setTimeout(failed, 15000)
    const svg = await renderMermaidToSvg(props.source, 'mermaid-file-preview')
    if (controller.signal.aborted) return
    if (!svg) {
      failed()
      return
    }
    src.value = 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg)
  } catch {
    failed()
  }
})
function loaded() {
  clearTimeout(timer)
}
async function open() {
  await props.beforeOpen()
  if (img.value && !controller.signal.aborted) closeViewer = openMermaidFullscreen(img.value)
}
onBeforeUnmount(() => {
  controller.abort()
  clearTimeout(timer)
  closeViewer?.()
})
</script>
<template>
  <div class="mermaid-preview">
    <button v-if="src" class="open-diagram" :aria-label="t('preview.fullscreen')" @click="open">
      <img ref="img" :src="src" :alt="title" @load="loaded" @error="failed" />
    </button>
  </div>
</template>
<style scoped>
.mermaid-preview {
  position: relative;
  display: grid;
  place-items: center;
  background: var(--td-bg-color-container);
  height: min(380px, 60vh);
}
iframe {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  border: 0;
  visibility: hidden;
}
button {
  padding: 0;
  border: 0;
  background: transparent;
  cursor: zoom-in;
}
img {
  display: block;
  max-width: 100%;
  max-height: min(380px, 60vh);
}
</style>
