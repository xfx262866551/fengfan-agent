<template>
  <t-dialog :visible="visible" :header="t('knowledgeList.deletePreview.title')" :footer="false"
    width="560px" :close-on-overlay-click="false" :close-on-esc-keydown="!submitting"
    :close-btn="!submitting" @close="handleClose">
    <div v-if="visible" class="delete-preview" :aria-busy="state === 'loading' || submitting">
      <p class="delete-preview-name">{{ preview?.name ?? kb?.name }}</p>
      <div v-if="state === 'loading'" role="status" data-testid="preview-loading">
        <t-loading size="small" /> {{ t('knowledgeList.deletePreview.loading') }}
      </div>
      <div v-else-if="state === 'error'" role="alert" data-testid="preview-error">
        <p>{{ t('knowledgeList.deletePreview.loadFailed') }}</p>
        <p>{{ previewError }}</p>
        <t-button variant="outline" data-testid="retry" @click="loadPreview">
          {{ t('knowledgeList.deletePreview.retry') }}
        </t-button>
      </div>
      <template v-else-if="preview">
        <p class="delete-preview-warning" role="alert">{{ t('knowledgeList.deletePreview.irreversible') }}</p>
        <h4>{{ t('knowledgeList.deletePreview.scope') }}</h4>
        <dl class="delete-preview-scope">
          <div v-for="row in scopeRows" :key="row.label">
            <dt>{{ row.label }}</dt><dd>{{ row.value }}</dd>
          </div>
        </dl>
        <p v-if="preview.vector_index_cleanup" data-testid="vector-cleanup">
          {{ t('knowledgeList.deletePreview.vectorCleanup') }}
        </p>
      </template>
      <p v-if="deleteError" role="alert">{{ deleteError }}</p>
      <div class="delete-preview-actions">
        <t-button variant="outline" :disabled="submitting" data-testid="cancel" @click="handleClose">
          {{ t('common.cancel') }}
        </t-button>
        <t-button theme="danger" :loading="submitting" :disabled="!canDelete" data-testid="confirm" @click="handleDelete">
          {{ t('knowledgeList.deletePreview.confirm') }}
        </t-button>
      </div>
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { MessagePlugin } from 'tdesign-vue-next';
import { deleteKnowledgeBase, getKnowledgeBaseDeletePreview, type KnowledgeBaseDeletePreview } from '@/api/knowledge-base';

const props = defineProps<{ visible: boolean; kb: { id: string; name: string } | null }>();
const emit = defineEmits<{
  (e: 'update:visible', value: boolean): void;
  (e: 'deleted', id: string): void;
}>();
const { t, locale } = useI18n();
const state = ref<'loading' | 'ready' | 'error'>('loading');
const preview = ref<KnowledgeBaseDeletePreview | null>(null);
const previewError = ref('');
const deleteError = ref('');
const submitting = ref(false);
let generation = 0;
let disposed = false;
const canDelete = computed(() => props.visible && state.value === 'ready' &&
  preview.value?.knowledge_base_id === props.kb?.id && !submitting.value);
const scopeRows = computed(() => {
  const p = preview.value;
  if (!p) return [];
  const count = (value: number) => new Intl.NumberFormat(locale.value).format(value);
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'];
  const unit = p.storage_bytes > 0 ? Math.min(Math.floor(Math.log(p.storage_bytes) / Math.log(1024)), units.length - 1) : 0;
  const storage = `${new Intl.NumberFormat(locale.value, { maximumFractionDigits: 2 }).format(p.storage_bytes / 1024 ** unit)} ${units[unit]}`;
  return [
    { label: t('knowledgeList.deletePreview.documents'), value: count(p.document_count) },
    { label: t('knowledgeList.deletePreview.faqEntries'), value: count(p.faq_entry_count) },
    { label: t('knowledgeList.deletePreview.chunks'), value: count(p.chunk_count) },
    { label: t('knowledgeList.deletePreview.wikiPages'), value: count(p.wiki_page_count) },
    { label: t('knowledgeList.deletePreview.wikiFolders'), value: count(p.wiki_folder_count) },
    { label: t('knowledgeList.deletePreview.dataSources'), value: count(p.data_source_count) },
    { label: t('knowledgeList.deletePreview.shares'), value: count(p.share_count) },
    { label: t('knowledgeList.deletePreview.storage'), value: storage },
  ];
});

function errorMessage(error: unknown, fallback: string): string {
  if (typeof error === 'string' && error) return error;
  if (error && typeof error === 'object' && 'message' in error && typeof error.message === 'string' && error.message) return error.message;
  return fallback;
}

// Fail closed for incomplete or mismatched previews.
function validPreview(data: KnowledgeBaseDeletePreview | undefined, id: string): data is KnowledgeBaseDeletePreview {
  if (!data || data.knowledge_base_id !== id || typeof data.name !== 'string' || typeof data.type !== 'string' ||
    typeof data.vector_index_cleanup !== 'boolean' || typeof data.irreversible !== 'boolean') return false;
  return [data.knowledge_count, data.document_count, data.faq_container_count, data.chunk_count,
    data.faq_entry_count, data.wiki_page_count, data.wiki_folder_count, data.data_source_count,
    data.share_count, data.storage_bytes].every(value => Number.isFinite(value) && value >= 0 && Number.isInteger(value));
}

function isCurrent(token: number, id: string) {
  return !disposed && token === generation && props.visible && props.kb?.id === id;
}

async function loadPreview() {
  const token = ++generation;
  const id = props.kb?.id;
  preview.value = null;
  previewError.value = '';
  deleteError.value = '';
  state.value = 'loading';
  if (!props.visible || !id) return;
  try {
    const response = await getKnowledgeBaseDeletePreview(id);
    if (!isCurrent(token, id)) return;
    if (!response.success || !validPreview(response.data, id)) {
      throw new Error(response.message || t('knowledgeList.deletePreview.loadFailed'));
    }
    preview.value = response.data;
    state.value = 'ready';
  } catch (error) {
    if (!isCurrent(token, id)) return;
    previewError.value = errorMessage(error, t('knowledgeList.deletePreview.loadFailed'));
    state.value = 'error';
  }
}

function handleClose() {
  if (submitting.value) return;
  ++generation;
  preview.value = null;
  state.value = 'loading';
  emit('update:visible', false);
}

async function handleDelete() {
  if (!canDelete.value || !props.kb) return;
  const id = props.kb.id;
  const token = generation;
  submitting.value = true;
  deleteError.value = '';
  try {
    const response = await deleteKnowledgeBase(id);
    if (!response.success) throw new Error(response.message || t('knowledgeList.deletePreview.deleteFailed'));
    if (disposed) return;
    MessagePlugin.success(t('knowledgeList.deletePreview.accepted'));
    // Refresh even if the parent changed targets while deletion was being accepted.
    emit('deleted', id);
    if (isCurrent(token, id)) {
      ++generation;
      preview.value = null;
      state.value = 'loading';
      emit('update:visible', false);
    }
  } catch (error) {
    if (isCurrent(token, id)) {
      deleteError.value = errorMessage(error, t('knowledgeList.deletePreview.deleteFailed'));
      MessagePlugin.error(deleteError.value);
    }
  } finally {
    submitting.value = false;
  }
}

watch(() => [props.visible, props.kb?.id] as const, loadPreview, { immediate: true, flush: 'sync' });
onBeforeUnmount(() => { disposed = true; ++generation; });
</script>

<style scoped>
.delete-preview { overflow-wrap: anywhere; }
.delete-preview-name { font-weight: 600; }
.delete-preview-warning { color: var(--td-error-color); }
.delete-preview-scope { margin: 12px 0; }
.delete-preview-scope > div { display: flex; justify-content: space-between; gap: 20px; padding: 6px 0; }
.delete-preview-scope dt { color: var(--td-text-color-secondary); }
.delete-preview-scope dd { margin: 0; text-align: right; flex-shrink: 0; }
.delete-preview-actions { display: flex; justify-content: flex-end; gap: 8px; margin-top: 20px; }
</style>
