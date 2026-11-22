<template>
  <div class="marketing-image-result">
    <template v-if="imageSrc">
      <img class="marketing-image" :src="imageSrc" :alt="altText" @click="previewVisible = true" />
      <div class="marketing-image-meta">
        <span v-if="summary" class="meta-badge">{{ summary }}</span>
        <span v-if="isImage2Image" class="meta-badge meta-badge--i2i">{{ t('chat.canvas.marketingImage.image2image') }}</span>
        <span class="meta-badge meta-badge--canvas">{{ t('chat.canvas.marketingImage.pushedToCanvas') }}</span>
        <t-button size="small" variant="outline" class="open-canvas-btn" @click="openInCanvas">
          {{ canvasCopy.openInCanvas }}
        </t-button>
      </div>
      <t-image-viewer :visible="previewVisible" close-on-overlay close-on-esc-keydown
          :images="[imageSrc]" @close="previewVisible = false" />
    </template>
    <div v-else-if="resolving" class="marketing-image-stale">
      <t-loading size="small" />
      <span v-if="summary" class="meta-badge">{{ summary }}</span>
    </div>
    <div v-else class="marketing-image-stale">
      {{ t('agentStream.marketingImage.stale') }}
      <span v-if="summary" class="meta-badge">{{ summary }}</span>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { MarketingImageData } from '@/types/tool-results'
import { useChatCanvasStore } from '@/stores/chatCanvas'
import { getEnterpriseCopy } from '@/i18n/enterpriseOverrides'
import { isDirectDisplayImageUrl, resolveCanvasImageUrl } from '@/utils/protectedImageLoader'

// 任务78/136/A68④：出图结果在对话里的展示——实时流优先用 image_data_uri，
// 历史会话二次打开时通过持久化 image_url（resource:// / local://）或消息 artifact
// 自动拉取受鉴权 Blob 显示图片，并支持一键在右侧画布重新打开。

const props = defineProps<{
  data: MarketingImageData | Record<string, unknown>
}>()

const { t, locale } = useI18n()
const canvas = useChatCanvasStore()
const canvasCopy = computed(() => getEnterpriseCopy(locale.value).canvas)
const previewVisible = ref(false)
const resolvedPersistedSrc = ref('')
const resolving = ref(false)

const record = computed(() => (props.data || {}) as MarketingImageData)

const inlineDataUri = computed(() => {
  const uri = String(record.value.image_data_uri || '').trim()
  return isDirectDisplayImageUrl(uri) ? uri : ''
})

let imageResolveSeq = 0

watch(
  () => [
    record.value.image_data_uri,
    record.value.image_url,
    record.value.session_id,
    record.value.message_id,
    record.value.artifact_index,
  ],
  async () => {
    const seq = ++imageResolveSeq
    if (inlineDataUri.value) {
      resolvedPersistedSrc.value = ''
      resolving.value = false
      return
    }
    const rawUrl = String(record.value.image_url || '').trim()
    const hasArtifact =
      typeof record.value.artifact_index === 'number' && record.value.artifact_index >= 0
    if (!rawUrl && !hasArtifact) {
      resolvedPersistedSrc.value = ''
      resolving.value = false
      return
    }
    if (isDirectDisplayImageUrl(rawUrl)) {
      resolvedPersistedSrc.value = rawUrl
      resolving.value = false
      return
    }
    resolving.value = true
    try {
      const resolved = await resolveCanvasImageUrl(rawUrl, {
        sessionId: record.value.session_id,
        messageId: record.value.message_id,
        artifactIndex: record.value.artifact_index,
      })
      if (seq === imageResolveSeq) {
        resolvedPersistedSrc.value = resolved
      }
    } finally {
      if (seq === imageResolveSeq) {
        resolving.value = false
      }
    }
  },
  { immediate: true },
)

const imageSrc = computed(() => inlineDataUri.value || resolvedPersistedSrc.value)

const summary = computed(() => {
  const parts = [record.value.model, record.value.size, record.value.ratio]
    .filter((v) => typeof v === 'string' && v.trim())
    .map((v) => String(v).trim())
  return parts.join(' · ')
})

const isImage2Image = computed(() => Number(record.value.reference_count) > 0)

const altText = computed(() => {
  const revised = String(record.value.revised_prompt || '').trim()
  return revised || t('agentStream.tools.generateMarketingImage')
})

function openInCanvas() {
  const rawUrl = String(record.value.image_url || '').trim()
  const sessionId = String(record.value.session_id || '').trim() || undefined
  const messageId = String(record.value.message_id || '').trim() || undefined
  const artifactIndex =
    typeof record.value.artifact_index === 'number' &&
    Number.isInteger(record.value.artifact_index) &&
    record.value.artifact_index >= 0
      ? record.value.artifact_index
      : undefined
  const src = imageSrc.value || rawUrl
  if (!src && !(sessionId && messageId && artifactIndex !== undefined)) return
  canvas.openWith({
    kind: 'image',
    title: summary.value || altText.value,
    data: src,
    ...(sessionId || messageId || artifactIndex !== undefined
      ? {
          artifactRef: {
            ...(sessionId ? { sessionId } : {}),
            ...(messageId ? { messageId } : {}),
            ...(artifactIndex !== undefined ? { artifactIndex } : {}),
          },
        }
      : {}),
  })
}
</script>

<style lang="less" scoped>
.marketing-image-result {
  margin: 4px 0;
  min-width: 0;
}

.marketing-image {
  display: block;
  max-width: min(420px, 100%);
  max-height: 320px;
  border-radius: var(--app-radius-sm);
  border: 1px solid var(--td-component-stroke);
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.06);
  cursor: zoom-in;
  background: var(--td-bg-color-secondarycontainer);
}

.marketing-image-meta {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 6px;
  flex-wrap: wrap;
}

.meta-badge {
  display: inline-flex;
  align-items: center;
  padding: 1px 8px;
  border-radius: var(--app-radius-lg);
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
  background: var(--td-bg-color-secondarycontainer);
  border: 1px solid var(--td-component-stroke);

  &--i2i {
    color: var(--td-brand-color);
    border-color: var(--td-brand-color);
    background: var(--td-brand-color-light);
  }

  &--canvas {
    color: var(--td-success-color);
  }
}

.marketing-image-stale {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  padding: 8px 12px;
  border: 1px dashed var(--td-component-stroke);
  border-radius: var(--app-radius-sm);
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}
</style>
