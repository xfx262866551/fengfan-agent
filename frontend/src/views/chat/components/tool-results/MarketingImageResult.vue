<template>
  <div class="marketing-image-result">
    <template v-if="imageSrc">
      <img class="marketing-image" :src="imageSrc" :alt="altText" @click="previewVisible = true" />
      <div class="marketing-image-meta">
        <span class="meta-badge">{{ summary }}</span>
        <span v-if="isImage2Image" class="meta-badge meta-badge--i2i">{{ t('chat.canvas.marketingImage.image2image') }}</span>
        <span class="meta-badge meta-badge--canvas">{{ t('chat.canvas.marketingImage.pushedToCanvas') }}</span>
      </div>
      <t-image-viewer :visible="previewVisible" close-on-overlay close-on-esc-keydown
          :images="[imageSrc]" @close="previewVisible = false" />
    </template>
    <div v-else class="marketing-image-stale">
      {{ t('agentStream.marketingImage.stale') }}
      <span v-if="summary" class="meta-badge">{{ summary }}</span>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { MarketingImageData } from '@/types/tool-results'

// 任务78/A68④：出图结果在对话里的展示——图直接渲染，画布推送由
// useChatStreamHandler 在收到 tool_result 时完成（这里只负责展示）。
// 历史消息（重载后）不带 image_data_uri（落库时清理大 blob），给文字说明。

const props = defineProps<{
  data: MarketingImageData | Record<string, unknown>
}>()

const { t } = useI18n()
const previewVisible = ref(false)

const record = computed(() => (props.data || {}) as MarketingImageData)

const imageSrc = computed(() => {
  const uri = String(record.value.image_data_uri || '')
  return uri.startsWith('data:image/') ? uri : ''
})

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
