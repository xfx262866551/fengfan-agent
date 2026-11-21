<template>
  <div class="mk-container">
    <div class="mk-content">
      <div class="mk-header">
        <h2>{{ t('marketing.title') }}</h2>
        <p class="mk-desc">{{ t('marketing.description') }}</p>
      </div>

      <div class="mk-grid">
        <section class="mk-card">
          <h3>{{ t('marketing.stepBrief') }}</h3>
          <div class="mk-field">
            <label>{{ t('marketing.channel') }}</label>
            <t-select v-model="form.channel">
              <t-option v-for="c in CHANNELS" :key="c" :value="c"
                :label="t(`marketing.channels.${c}`)" />
            </t-select>
          </div>
          <div class="mk-field">
            <label>{{ t('marketing.brief') }}</label>
            <t-textarea v-model="form.brief" :autosize="{ minRows: 3, maxRows: 6 }"
              :placeholder="t('marketing.briefPlaceholder')" :maxlength="2000" />
          </div>
          <div class="mk-field">
            <label>{{ t('marketing.style') }}</label>
            <t-input v-model="form.style" :placeholder="t('marketing.stylePlaceholder')" />
          </div>
          <div class="mk-field">
            <label>{{ t('marketing.brandKb') }}</label>
            <t-select v-model="brandKbId" :placeholder="t('marketing.brandKbPlaceholder')">
              <t-option value="" :label="t('marketing.brandKbNone')" />
              <t-option v-for="kb in brandKbs" :key="kb.id" :value="kb.id" :label="kb.name" />
            </t-select>
            <p class="mk-hint">{{ t('marketing.brandKbHint') }}</p>
          </div>
          <div class="mk-field">
            <label>{{ t('marketing.brand') }}</label>
            <t-textarea v-model="form.brand_text" :autosize="{ minRows: 3, maxRows: 8 }"
              :placeholder="t('marketing.brandPlaceholder')" :maxlength="8000" />
            <p class="mk-hint">{{ t('marketing.brandHint') }}</p>
          </div>
          <t-button theme="primary" :loading="enhancing" @click="enhance">
            {{ t('marketing.enhance') }}
          </t-button>
        </section>

        <section class="mk-card">
          <h3>{{ t('marketing.stepPrompt') }}</h3>
          <div class="mk-field">
            <label>{{ t('marketing.prompt') }}</label>
            <t-textarea v-model="prompt" :autosize="{ minRows: 6, maxRows: 14 }"
              :placeholder="t('marketing.promptPlaceholder')" :maxlength="4000" />
          </div>
          <p v-if="rationale" class="mk-hint">{{ rationale }}</p>

          <div class="mk-field mk-row">
            <div class="mk-size">
              <label>{{ t('marketing.size') }}</label>
              <t-select v-model="size">
                <t-option v-for="s in SIZES" :key="s" :value="s" :label="s" />
              </t-select>
            </div>
            <t-button theme="primary" :loading="generating"
              :disabled="!imageEnabled || !prompt.trim()" @click="generate">
              {{ t('marketing.generate') }}
            </t-button>
          </div>
          <p v-if="!imageEnabled" class="mk-warn">{{ t('marketing.imageDisabled') }}</p>

          <div v-if="image" class="mk-preview">
            <img :src="imageSrc" :alt="t('marketing.previewAlt')" />
            <div class="mk-preview-meta">
              <span>{{ image.model }} · {{ image.size }} · {{ image.media_type }}</span>
              <t-button size="small" variant="outline" @click="download">
                {{ t('marketing.download') }}
              </t-button>
            </div>
          </div>
        </section>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { useAuthStore } from '@/stores/auth'
import { listKnowledgeBases } from '@/api/knowledge-base'
import {
  enhanceMarketingPrompt,
  enhanceMarketingPromptFromKB,
  generateMarketingImage,
  getMarketingConfig,
  type MarketingChannel,
  type MarketingImageResult,
} from '@/api/marketing'

const { t } = useI18n()
const authStore = useAuthStore()

const CHANNELS: MarketingChannel[] = ['poster', 'social', 'promo', 'other']
const SIZES = ['1024x1024', '1024x1536', '1536x1024', '512x512']

const tenantId = computed(() => authStore.currentTenantId || 0)
const form = reactive({
  channel: 'poster' as MarketingChannel,
  brief: '',
  style: '',
  brand_text: '',
})
const prompt = ref('')
const rationale = ref('')
const size = ref('1024x1024')
const image = ref<MarketingImageResult | null>(null)
const imageEnabled = ref(false)
const enhancing = ref(false)
const generating = ref(false)
/** 选中的品牌知识库；空串表示不指定，只用下面手动填写/粘贴的品牌文本。 */
const brandKbId = ref('')
const brandKbs = ref<Array<{ id: string; name: string }>>([])

const imageSrc = computed(() =>
  image.value ? `data:${image.value.media_type};base64,${image.value.image_base64}` : '',
)

onMounted(async () => {
  if (!tenantId.value) return
  try {
    const resp = await getMarketingConfig(tenantId.value)
    imageEnabled.value = Boolean(resp.data?.image_enabled)
  } catch {
    imageEnabled.value = false
  }
  // 品牌库列表失败不影响出图/增强，只是没有可选品牌库。
  try {
    const resp: any = await listKnowledgeBases()
    const rows = resp?.data && Array.isArray(resp.data) ? resp.data : []
    brandKbs.value = rows
      .filter((kb: any) => kb && kb.id && kb.name)
      .map((kb: any) => ({ id: String(kb.id), name: String(kb.name) }))
  } catch {
    brandKbs.value = []
  }
})

async function enhance() {
  if (!form.brief.trim()) {
    MessagePlugin.warning(t('marketing.briefRequired'))
    return
  }
  enhancing.value = true
  try {
    const payload = {
      brief: form.brief.trim(),
      channel: form.channel,
      style: form.style.trim(),
      brand_text: form.brand_text,
    }
    // 选了品牌库就走 KB 作用域端点：授权与审计都按知识库归属走。
    const resp = brandKbId.value
      ? await enhanceMarketingPromptFromKB(tenantId.value, brandKbId.value, payload)
      : await enhanceMarketingPrompt(tenantId.value, payload)
    prompt.value = resp.data.prompt
    rationale.value = resp.data.rationale || ''
    image.value = null
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('marketing.actionFailed'))
  } finally {
    enhancing.value = false
  }
}

async function generate() {
  if (!prompt.value.trim()) return
  generating.value = true
  try {
    const resp = await generateMarketingImage(tenantId.value, {
      prompt: prompt.value.trim(),
      size: size.value,
    })
    image.value = resp.data
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('marketing.actionFailed'))
  } finally {
    generating.value = false
  }
}

function download() {
  if (!image.value) return
  const ext = image.value.media_type === 'image/jpeg' ? 'jpg' : image.value.media_type === 'image/webp' ? 'webp' : 'png'
  const link = document.createElement('a')
  link.href = imageSrc.value
  link.download = `marketing-${Date.now()}.${ext}`
  link.click()
}
</script>

<style scoped>
.mk-container {
  height: 100%;
  overflow-y: auto;
  padding: 24px 32px;
  box-sizing: border-box;
}

.mk-content {
  max-width: 1180px;
  margin: 0 auto;
}

.mk-header h2 {
  margin: 0 0 6px;
  font-size: 22px;
}

.mk-desc {
  margin: 0 0 20px;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-md);
}

.mk-grid {
  display: grid;
  grid-template-columns: minmax(320px, 1fr) minmax(360px, 1.2fr);
  gap: 20px;
}

@media (max-width: 980px) {
  .mk-grid {
    grid-template-columns: 1fr;
  }
}

.mk-card {
  padding: 18px 20px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-container);
}

.mk-card h3 {
  margin: 0 0 14px;
  font-size: var(--app-text-lg);
}

.mk-field {
  margin-bottom: 14px;
}

.mk-field label {
  display: block;
  margin-bottom: 6px;
  font-size: var(--app-text-md);
  color: var(--td-text-color-primary);
}

.mk-hint {
  margin: 6px 0 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}

.mk-warn {
  margin: 10px 0 0;
  font-size: var(--app-text-sm);
  color: var(--td-warning-color);
}

.mk-row {
  display: flex;
  align-items: flex-end;
  gap: 12px;
}

.mk-size {
  flex: 1;
}

.mk-size label {
  display: block;
  margin-bottom: 6px;
  font-size: var(--app-text-md);
}

.mk-preview {
  margin-top: 16px;
}

.mk-preview img {
  width: 100%;
  max-height: 460px;
  object-fit: contain;
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-component);
}

.mk-preview-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-top: 8px;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}
</style>
