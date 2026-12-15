<template>
  <div class="document-workflow-result">
    <div class="workflow-card">
      <div class="workflow-card__header">
        <span class="workflow-card__title" :title="title">{{ title }}</span>
        <span class="workflow-card__type-badge">{{ docTypeLabel }}</span>
        <t-tag size="small" :theme="statusTheme" variant="light" class="workflow-card__status">
          {{ statusLabel }}
        </t-tag>
      </div>
      <p v-if="summaryText" class="workflow-card__summary">{{ summaryText }}</p>
      <div class="workflow-card__actions">
        <t-button
          size="small"
          theme="primary"
          variant="outline"
          class="workflow-card__btn-canvas"
          :loading="loadingCanvas"
          @click="handleOpenInCanvas"
        >
          {{ loadingCanvas ? canvasCopy.openingCanvas : canvasCopy.openInCanvas }}
        </t-button>
        <t-button
          size="small"
          variant="outline"
          class="workflow-card__btn-approval"
          @click="handleGoToApprovalPage"
        >
          {{ canvasCopy.goToApprovalPage }}
        </t-button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'
import type { DocumentWorkflowResultData } from '@/types/tool-results'
import { useChatCanvasStore } from '@/stores/chatCanvas'
import { useAuthStore } from '@/stores/auth'
import { getDocumentWorkflow } from '@/api/document-workflow'
import { refreshWorkflowCanvasPayload } from '@/utils/canvasHistoryRestore'
import { getEnterpriseCopy } from '@/i18n/enterpriseOverrides'

// 任务136/A69⑦：文档工作流（submit_document_workflow）专属回放卡片。
// 二次打开会话时展示标题、文档类型、当前状态徽标与内容摘要，
// 支持按 workflow_id 拉取最新正文与审批状态推入右侧画布，或一键跳转审批页。

const props = defineProps<{
  data: DocumentWorkflowResultData | Record<string, unknown>
}>()

const { locale } = useI18n()
const router = useRouter()
const canvas = useChatCanvasStore()
const authStore = useAuthStore()
const canvasCopy = computed(() => getEnterpriseCopy(locale.value).canvas)

const record = computed(() => (props.data || {}) as DocumentWorkflowResultData)
const latestStatus = ref('')
const latestContent = ref('')
const latestTitle = ref('')
const loadingCanvas = ref(false)

watch(
  () => record.value.status,
  (val) => {
    if (typeof val === 'string' && val.trim()) {
      latestStatus.value = val.trim()
    }
  },
  { immediate: true },
)

const workflowId = computed(() => String(record.value.workflow_id || '').trim())
const title = computed(() => latestTitle.value || String(record.value.title || '').trim() || canvasCopy.value.defaultDocTitle)
const docType = computed(() => String(record.value.doc_type || 'general').trim())

const docTypeLabel = computed(() => {
  const map = canvasCopy.value.docTypes || {}
  return map[docType.value] || map.general || docType.value
})

const currentStatus = computed(() => latestStatus.value || String(record.value.status || 'draft').trim())

const statusTheme = computed<'default' | 'primary' | 'warning' | 'danger' | 'success'>(() => {
  switch (currentStatus.value) {
    case 'approved':
    case 'published':
      return 'success'
    case 'in_review':
      return 'warning'
    case 'rejected':
      return 'danger'
    default:
      return 'default'
  }
})

const statusLabel = computed(() => {
  switch (currentStatus.value) {
    case 'in_review':
      return canvasCopy.value.pendingReview
    case 'approved':
      return canvasCopy.value.approved
    case 'rejected':
      return canvasCopy.value.rejected
    case 'published':
      return canvasCopy.value.published
    default:
      return canvasCopy.value.draft
  }
})

const summaryText = computed(() => {
  const s = String(record.value.summary || '').trim()
  if (s) return s
  const c = String(latestContent.value || record.value.content || '').trim()
  if (!c) return ''
  return c.length > 160 ? `${c.slice(0, 160)}...` : c
})

function resolveTenantId(): number | string {
  return (
    authStore.effectiveTenantId ||
    authStore.currentTenantId ||
    authStore.tenant?.id ||
    1
  )
}

async function handleOpenInCanvas() {
  if (loadingCanvas.value) return
  let body = String(latestContent.value || record.value.content || '').trim()
  let status = currentStatus.value

  if (workflowId.value) {
    loadingCanvas.value = true
    try {
      const latest = await refreshWorkflowCanvasPayload({
        kind: 'text',
        title: title.value,
        data: body,
        workflowId: workflowId.value,
        workflowStatus: status,
      }, { tenantId: resolveTenantId(), fetchWorkflow: getDocumentWorkflow })
      status = latest.workflowStatus || 'unknown'
      latestStatus.value = status
      latestTitle.value = latest.title
      body = latest.data
      latestContent.value = body
      if (status === 'unknown') MessagePlugin.warning(canvasCopy.value.loadWorkflowFailed)
    } finally {
      loadingCanvas.value = false
    }
  }

  if (!body) {
    body = summaryText.value
  }
  if (!body) return

  canvas.openWith({
    kind: 'text',
    title: title.value,
    data: body,
    workflowId: workflowId.value || undefined,
    workflowStatus: status || undefined,
    docType: docType.value || undefined,
  })
}

function handleGoToApprovalPage() {
  const query = workflowId.value ? { id: workflowId.value } : undefined
  void router.push({ path: '/platform/document-workflows', query })
}
</script>

<style lang="less" scoped>
.document-workflow-result {
  margin: 6px 0;
  min-width: 0;
}

.workflow-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px 14px;
  border-radius: var(--app-radius-md);
  border: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-secondarycontainer);
}

.workflow-card__header {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.workflow-card__title {
  flex: 1;
  min-width: 140px;
  font-size: var(--app-text-base);
  font-weight: 600;
  color: var(--td-text-color-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.workflow-card__type-badge {
  display: inline-flex;
  align-items: center;
  padding: 1px 8px;
  border-radius: var(--app-radius-lg);
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
  background: var(--td-bg-color-container);
  border: 1px solid var(--td-component-stroke);
}

.workflow-card__summary {
  margin: 0;
  font-size: var(--app-text-sm);
  line-height: 1.6;
  color: var(--td-text-color-secondary);
  display: -webkit-box;
  -webkit-line-clamp: 3;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.workflow-card__actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  margin-top: 2px;
}
</style>
