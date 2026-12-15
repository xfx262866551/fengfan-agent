<template>
  <Teleport to="body" :disabled="!props.embedded">
    <div
      v-if="panelVisible"
      class="chat-canvas-panel-clip"
      :class="{ 'is-embedded': props.embedded }"
      @click.self="handleEmbeddedBackdropClick"
    >
      <aside
        class="chat-canvas-panel"
        role="complementary"
        :aria-label="t('chat.canvas.panelTitle')"
        :style="{ width: `${canvas.width}px` }"
      >
        <div class="canvas-resizer" role="separator" aria-orientation="vertical"
            :aria-label="t('chat.canvas.resize')"
            @mousedown="startResize" />
        <header class="canvas-header">
            <span class="canvas-header__icon" aria-hidden="true">
              <svg viewBox="0 0 20 20" width="16" height="16" fill="none" xmlns="http://www.w3.org/2000/svg">
                <rect x="1.5" y="1.5" width="17" height="17" rx="3" stroke="currentColor" stroke-width="1.2" />
                <rect x="3.5" y="3.5" width="13" height="9" rx="1.5" stroke="currentColor" stroke-width="1.1" />
                <line x1="6" y1="16" x2="14" y2="16" stroke="currentColor" stroke-width="1.1" stroke-linecap="round" />
              </svg>
            </span>
            <span class="canvas-header__title" :title="title">{{ title || t('chat.canvas.panelTitle') }}</span>
            <!-- 任务122/A69：文本产物展示审批状态或一键提交领导审批。
                 任务124/125 返工 P1-4：数据中台问数推上来的结果也是
                 kind='text'（带 dataView），但它不是公文——顶部绝不能出现
                 「提交审批 / 待审批」状态条，否则用户会把数据透视表当成
                 待批文稿。判定抽到 canvasGate.ts（showWorkflowGate）。 -->
            <template v-if="showWorkflowGate">
              <t-tag v-if="canvas.content?.workflowStatus === 'in_review'" size="small" theme="warning" variant="light">
                {{ canvasCopy.pendingReview }}
              </t-tag>
              <t-tag v-else-if="canvas.content?.workflowStatus === 'approved' || canvas.content?.workflowStatus === 'published'"
                  size="small" theme="success" variant="light">
                {{ canvasCopy.approved }}
              </t-tag>
              <t-button v-else-if="canWriteWorkflow" theme="primary" variant="outline" size="small"
                  :loading="submittingReview" @click="handleSubmitForReview">
                {{ submittingReview ? canvasCopy.submitting : canvasCopy.submitReview }}
              </t-button>
            </template>
            <!-- 任务81/A70：「继续改」按 image2image 能力门控——没声明该能力时
                 禁用并说明原因（配置了也只在图片内容时出现）。 -->
            <t-tooltip v-if="canvas.content?.kind === 'image'" :content="continueEditTitle"
                :disabled="!continueEditDisabled">
              <t-button variant="text" shape="square" size="small"
                  :disabled="continueEditDisabled"
                  :title="continueEditTitle"
                  :aria-label="continueEditTitle" @click="canvas.requestEdit()">
                <template #icon><t-icon name="edit-1" size="16px" /></template>
              </t-button>
            </t-tooltip>
            <!-- 任务126/A69：公文/审批文稿人审门禁——未批准禁下载（防绕过后端 409）。 -->
            <t-tooltip v-if="canvas.content && isDownloadBlockedByGate" :content="downloadGateHint">
              <t-button variant="text" shape="square" size="small" :disabled="true"
                  :title="downloadGateHint" :aria-label="downloadGateHint">
                <template #icon><t-icon name="download" size="16px" /></template>
              </t-button>
            </t-tooltip>
            <t-button v-else-if="canvas.content" variant="text" shape="square" size="small"
                :title="t('chat.canvas.download')" :aria-label="t('chat.canvas.download')" @click="download">
              <template #icon><t-icon name="download" size="16px" /></template>
            </t-button>
            <t-button variant="text" shape="square" size="small" :title="t('chat.canvas.close')"
                :aria-label="t('chat.canvas.close')" @click="canvas.close()">
              <template #icon><t-icon name="close" size="16px" /></template>
            </t-button>
        </header>

        <!-- 任务80/A69③④⑥：版本历史栏。最新在右；cleared 版本只留元数据，
             显示「内容已清理」且不可切换。 -->
        <div v-if="canvas.hasVersions" class="canvas-versions" role="tablist"
            :aria-label="t('chat.canvas.versions.label')">
            <button v-for="(v, idx) in canvas.versions" :key="v.id" type="button" role="tab"
                class="canvas-version"
                :class="{
                    'is-active': canvas.currentVersionId === v.id,
                    'is-cleared': v.contentCleared,
                }"
                :aria-selected="canvas.currentVersionId === v.id"
                :disabled="v.contentCleared"
                :title="versionTitle(v, idx)"
                @click="canvas.switchVersion(v.id)">
                <span class="canvas-version__no">#{{ idx + 1 }}</span>
                <span class="canvas-version__kind">{{ kindLabel(v.kind) }}</span>
                <span class="canvas-version__time">{{ versionTime(v.createdAt) }}</span>
                <span v-if="v.contentCleared" class="canvas-version__cleared">{{ t('chat.canvas.versions.cleared') }}</span>
            </button>
            <button v-if="!isLatestActive" type="button" class="canvas-version canvas-version--latest"
                @click="canvas.switchToLatest()">
                {{ t('chat.canvas.versions.backToLatest') }}
            </button>
        </div>

        <div class="canvas-body">
          <WatermarkOverlay />
          <template v-if="canvas.content">
            <!-- 任务125/A69：数据中台问数透视表（有结构化列时优先渲染）。 -->
            <div v-if="canvas.content.dataView?.columns?.length" class="canvas-dataview">
              <div class="canvas-dataview__meta">
                <span class="canvas-dataview__badge">{{ t('chat.canvas.dataView.badge') }}</span>
                <span v-if="canvas.content.dataView.dataSourceName" class="canvas-dataview__item">
                  {{ t('chat.canvas.dataView.source') }}: {{ canvas.content.dataView.dataSourceName }}
                </span>
                <span v-if="canvas.content.dataView.tables?.length" class="canvas-dataview__item">
                  {{ t('chat.canvas.dataView.tables') }}: {{ canvas.content.dataView.tables.join(', ') }}
                </span>
                <span v-if="canvas.content.dataView.sqlDigest" class="canvas-dataview__item">
                  {{ t('chat.canvas.dataView.digest') }}: <code>{{ canvas.content.dataView.sqlDigest }}</code>
                </span>
                <span class="canvas-dataview__item">
                  {{ t('chat.canvas.dataView.rows') }}: {{ canvas.content.dataView.rows?.length || 0 }}
                </span>
              </div>
              <div class="canvas-dataview__table-wrap">
                <table class="canvas-dataview__table">
                  <thead>
                    <tr>
                      <th v-for="col in canvas.content.dataView.columns" :key="col">{{ col }}</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr v-for="(row, ri) in canvas.content.dataView.rows" :key="ri">
                      <td v-for="(cell, ci) in row" :key="ci">{{ cell }}</td>
                    </tr>
                  </tbody>
                </table>
              </div>
              <t-button size="small" variant="outline" class="canvas-dataview__export"
                  @click="exportDataViewCsv">
                {{ t('chat.canvas.dataView.exportCsv') }}
              </t-button>
            </div>
            <div v-else-if="canvas.content.kind === 'text'" class="canvas-doc-editor-wrap">
              <div v-if="canWriteWorkflow || canShowRevisionDiff" class="canvas-doc-toolbar">
                <div class="canvas-doc-toolbar__left">
                  <t-button
                    v-if="canWriteWorkflow"
                    size="small"
                    :variant="isEditingDoc ? 'base' : 'outline'"
                    :theme="isEditingDoc ? 'primary' : 'default'"
                    @click="toggleDocEdit"
                  >
                    {{ isEditingDoc ? t('officeCollaboration.drawer.knock.canvasEditing') : t('officeCollaboration.drawer.knock.canvasEditBtn') }}
                  </t-button>
                  <t-button
                    v-if="canShowRevisionDiff"
                    size="small"
                    :variant="showRevisionDiff ? 'base' : 'outline'"
                    :theme="showRevisionDiff ? 'primary' : 'default'"
                    @click="showRevisionDiff = !showRevisionDiff"
                  >
                    {{ t('officeCollaboration.drawer.knock.canvasDiffBtn') }}
                  </t-button>
                  <span v-if="showRevisionDiff" class="canvas-diff-stats">
                    <span class="is-add">+{{ revisionDiffStats.added }}</span>
                    <span class="is-del">-{{ revisionDiffStats.deleted }}</span>
                  </span>
                </div>
                <div v-if="isEditingDoc && canWriteWorkflow" class="canvas-doc-toolbar__right">
                  <t-button size="small" variant="text" @click="cancelDocEdit">
                    {{ t('officeCollaboration.drawer.knock.canvasCancelBtn') }}
                  </t-button>
                  <t-button
                    size="small"
                    theme="primary"
                    :loading="savingDocRevision"
                    :disabled="docDraftText === canvas.content.data || savingDocRevision"
                    @click="saveDocRevisionAsNewVersion"
                  >
                    {{ t('officeCollaboration.drawer.knock.canvasSaveVersionBtn') }}
                  </t-button>
                </div>
              </div>

              <div v-if="showRevisionDiff && canShowRevisionDiff" class="canvas-diff-view" role="region" :aria-label="t('officeCollaboration.drawer.knock.canvasDiffBtn')">
                <div
                  v-for="(line, lIdx) in revisionDiffLines"
                  :key="lIdx"
                  class="canvas-diff-line"
                  :class="`is-${line.type}`"
                >
                  <span class="canvas-diff-prefix">{{ line.type === 'add' ? '+' : line.type === 'del' ? '-' : ' ' }}</span>
                  <span class="canvas-diff-content">{{ line.text || ' ' }}</span>
                </div>
              </div>
              <textarea
                v-else-if="isEditingDoc"
                v-model="docDraftText"
                class="canvas-editor-textarea"
                spellcheck="false"
              />
              <pre v-else class="canvas-text">{{ canvas.content.data }}</pre>
            </div>
            <iframe v-else-if="canvas.content.kind === 'webpage'" class="canvas-webpage"
                :src="safeWebpageSrc" :title="canvas.content.title"
                referrerpolicy="no-referrer" sandbox="allow-scripts allow-forms" />
            <div v-else-if="canvas.content.kind === 'image'" class="canvas-image-wrap">
              <img v-if="resolvedImageSrc && !imageLoadFailed" :key="resolvedImageSrc" class="canvas-image"
                  :src="resolvedImageSrc" :alt="canvas.content.title" referrerpolicy="no-referrer"
                  @load="handleImageLoad" @error="handleImageError" />
              <div v-else-if="imageLoadFailed" class="canvas-image-error">
                <t-icon name="error-circle" size="28px" />
                <p>{{ t('agentStream.marketingImage.stale') }}</p>
              </div>
              <t-loading v-if="!imageReady && !imageLoadFailed" size="small" class="canvas-image-loading" />
            </div>
          </template>
          <div v-else class="canvas-empty">
            <t-icon name="view-column" size="32px" />
            <p>{{ t('chat.canvas.empty') }}</p>
            <p class="canvas-empty__hint">{{ t('chat.canvas.emptyHint') }}</p>
            <div class="canvas-empty__samples">
              <t-button size="small" variant="outline" @click="loadSample('text')">
                {{ t('chat.canvas.sampleText') }}
              </t-button>
              <t-button size="small" variant="outline" @click="loadSample('webpage')">
                {{ t('chat.canvas.sampleWebpage') }}
              </t-button>
              <t-button size="small" variant="outline" @click="loadSample('image')">
                {{ t('chat.canvas.sampleImage') }}
              </t-button>
            </div>
          </div>
        </div>
      </aside>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import WatermarkOverlay from '@/components/WatermarkOverlay.vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { useChatCanvasStore, type CanvasPayloadKind } from '@/stores/chatCanvas'
import { useAuthStore } from '@/stores/auth'
import { getMarketingConfig } from '@/api/marketing'
import {
  createDocumentWorkflow,
  exportDocumentWorkflow,
  saveDocumentDraft,
  submitDocumentWorkflow,
  type DocumentType,
} from '@/api/document-workflow'
import { getEnterpriseCopy } from '@/i18n/enterpriseOverrides'
import { shouldShowWorkflowGate } from '@/utils/canvasGate'
import { refreshWorkflowCanvasPayload } from '@/utils/canvasHistoryRestore'
import { buildCanvasImageTarget, createCanvasImageLoader, isDirectDisplayImageUrl, resolveCanvasImageUrl } from '@/utils/protectedImageLoader'
import { downloadCanvasImage } from '@/utils/canvasDownload'
import { normalizeSafeExternalHttpUrl } from '@/utils/canvasSafeUrl'
import { diffWikiLines } from '@/utils/wikiLineDiff'

const props = withDefaults(defineProps<{
  embedded?: boolean
}>(), {
  embedded: false,
})

const { t, locale } = useI18n()
const canvas = useChatCanvasStore()
const authStore = useAuthStore()
const canvasCopy = computed(() => getEnterpriseCopy(locale.value).canvas)

// 嵌入态（风帆助手侧栏）仅在画布存在实际内容时挂载浮层，避免从历史 localStorage
// 恢复空白画布意外遮住 3D 办公室主界面。
const panelVisible = computed(() =>
  props.embedded ? Boolean(canvas.visible && canvas.content) : canvas.visible,
)

function handleEmbeddedBackdropClick() {
  if (!props.embedded) return
  if (typeof document !== 'undefined' && !document.documentElement.classList.contains('has-assistant-dock')) {
    canvas.close()
  }
}

// 任务124/125 返工 P1-4：数据中台透视表（dataView 有列）不是公文，
// 顶部不显示「提交审批 / 待审批」。判定与下载门禁同源，抽在 canvasGate.ts。
const showWorkflowGate = computed(() => shouldShowWorkflowGate(canvas.content))
const canWriteWorkflow = computed(() => authStore.hasRole('contributor'))

const submittingReview = ref(false)
const VALID_DOC_TYPES = new Set<DocumentType>(['general', 'gongwen', 'weekly', 'report', 'contract'])

function normalizeDocType(raw?: string): DocumentType {
  if (raw && VALID_DOC_TYPES.has(raw as DocumentType)) return raw as DocumentType
  if (raw === 'official_doc') return 'gongwen'
  return 'gongwen'
}

// 任务126/A69：公文/审批文稿人审门禁。工作流产物（有 workflowId/workflowStatus
// 或 docType）在 approved/published 之前禁止从画布下载——否则员工可直接把
// 未审稿子存成本地文件，绕过后端 ExportDocumentWorkflow 的 409 门禁。
const isWorkflowContent = computed(() => {
  const payload = canvas.content
  if (!payload || payload.kind !== 'text') return false
  return Boolean(payload.workflowId || payload.workflowStatus || payload.docType)
})

const refreshingWorkflow = ref(false)

const isDownloadBlockedByGate = computed(() => {
  const payload = canvas.content
  if (!isWorkflowContent.value) return false
  return refreshingWorkflow.value || (payload?.workflowStatus !== 'approved' && payload?.workflowStatus !== 'published')
})

// Revalidate restored/reselected workflows too; ignore responses after a session,
// tenant or version switch. Poll only while this workflow canvas is visible.
watch(
  [() => canvas.visible, () => canvas.currentVersionId, () => canvas.content?.workflowId,
    () => canvas.activeSessionId, () => authStore.effectiveTenantId, () => authStore.currentTenantId] as const,
  ([visible, , workflowId], _previous, onCleanup) => {
    let cancelled = false
    let pending = false
    const refresh = async () => {
      if (cancelled || pending || !visible || !workflowId || canvas.content?.kind !== 'text') return
      pending = true
      refreshingWorkflow.value = true
      try {
        const latest = await refreshWorkflowCanvasPayload({ ...canvas.content }, {
          tenantId: authStore.effectiveTenantId || authStore.currentTenantId || 1,
        })
        if (cancelled) return
        const current = canvas.content
        if (current?.workflowStatus === latest.workflowStatus &&
            current.title === latest.title && current.data === latest.data) return
        canvas.hydrateWorkflowContent(workflowId, {
          workflowStatus: latest.workflowStatus,
          title: latest.title,
          data: latest.data,
        })
      } finally {
        pending = false
        if (!cancelled) refreshingWorkflow.value = false
      }
    }
    refreshingWorkflow.value = false
    void refresh()
    const timer = visible && workflowId ? setInterval(() => void refresh(), 15_000) : undefined
    onCleanup(() => {
      cancelled = true
      if (timer !== undefined) clearInterval(timer)
    })
  },
  { immediate: true, flush: 'sync' },
)

const downloadGateHint = computed(() => {
  const status = canvas.content?.workflowStatus === 'draft' || !canvas.content?.workflowStatus
    ? t('chat.canvas.gate.draft')
    : t('chat.canvas.gate.inReview')
  return `${t('chat.canvas.gate.title')}（${status}）`
})

// 任务125/A69：数据中台问数结果导出 CSV（UTF-8 BOM，Excel 直开不乱码）。
function exportDataViewCsv() {
  const view = canvas.content?.dataView
  if (!view?.columns?.length) return
  const escapeCell = (cell: string): string => {
    if (/[",\n]/.test(cell)) return `"${cell.replace(/"/g, '""')}"`
    return cell
  }
  const lines = [view.columns.map(escapeCell).join(',')]
  for (const row of view.rows || []) {
    lines.push(row.map(escapeCell).join(','))
  }
  const bom = String.fromCharCode(0xfeff)
  const blob = new Blob([bom + lines.join('\r\n')], {
    type: 'text/csv;charset=utf-8',
  })
  saveBlob(blob, safeFileName(canvas.content?.title || 'datacenter', 'csv'))
}

async function handleSubmitForReview() {
  const payload = canvas.content
  if (!canWriteWorkflow.value || submittingReview.value || !payload || payload.kind !== 'text') return
  const tenantId = Number(authStore.effectiveTenantId || authStore.currentTenantId || authStore.tenant?.id || 0)
  if (!tenantId) {
    MessagePlugin.error(canvasCopy.value.submitFailed)
    return
  }
  submittingReview.value = true
  try {
    let workflowId = payload.workflowId
    if (!workflowId) {
      const created = await createDocumentWorkflow(tenantId, {
        doc_type: normalizeDocType(payload.docType),
        title: payload.title || canvasCopy.value.defaultDocTitle,
        requirements: canvasCopy.value.defaultDocRequirements,
        content: payload.data,
      })
      workflowId = created?.data?.workflow?.id
      if (!workflowId) {
        throw new Error(canvasCopy.value.submitFailed)
      }
    }
    await submitDocumentWorkflow(tenantId, workflowId)
    canvas.updateWorkflowMeta(workflowId, 'in_review')
    MessagePlugin.success(canvasCopy.value.submitSuccess)
  } catch (err: any) {
    MessagePlugin.error(err?.message || canvasCopy.value.submitFailed)
  } finally {
    submittingReview.value = false
  }
}

// ---- 任务81/A70：画布「继续改」按 image2image 能力门控 ----
// null = 还没查到能力声明（此时按禁用处理，不给错误承诺）。
const image2imageReady = ref<boolean | null>(null)
let capabilitiesFetchedForTenant = 0

async function fetchImageCapabilities() {
  const tenantId = Number(authStore.effectiveTenantId || authStore.currentTenantId || authStore.tenant?.id || 0)
  if (!tenantId) return
  if (capabilitiesFetchedForTenant === tenantId) return
  try {
    const resp = await getMarketingConfig(tenantId)
    const caps: string[] = resp.data?.capabilities || []
    image2imageReady.value = caps.includes('image2image')
    capabilitiesFetchedForTenant = tenantId
  } catch {
    // 配置接口失败按「能力未知 → 禁用 + 提示」处理，且重置租户缓存以便后续重试。
    capabilitiesFetchedForTenant = 0
    image2imageReady.value = false
  }
}

watch(
  () => [canvas.visible, canvas.content?.kind, authStore.effectiveTenantId] as const,
  ([visible, kind, activeTid], prev) => {
    if (prev && activeTid !== prev[2]) {
      capabilitiesFetchedForTenant = 0
      image2imageReady.value = null
    }
    if (visible && kind === 'image') void fetchImageCapabilities()
  },
  { immediate: true },
)

const continueEditDisabled = computed(() => image2imageReady.value !== true)
const continueEditTitle = computed(() =>
  continueEditDisabled.value
    ? t('chat.canvas.continueEditDisabled')
    : t('chat.canvas.continueEdit'),
)

const imageReady = ref(false)
const imageLoadFailed = ref(false)
const resolvedImageSrc = ref('')
const imageLoader = createCanvasImageLoader(resolveCanvasImageUrl, (state) => {
  resolvedImageSrc.value = state.resolvedSrc
  imageReady.value = !state.loading && !state.error && Boolean(state.resolvedSrc)
  imageLoadFailed.value = state.error
})

watch(
  () => [
    canvas.visible,
    canvas.content?.kind,
    canvas.content?.data,
    canvas.content?.artifactRef?.sessionId,
    canvas.content?.artifactRef?.messageId,
    canvas.content?.artifactRef?.artifactIndex,
    canvas.activeSessionId,
  ],
  async ([visible, _kind, _rawData, _refSessionId, _refMessageId, _refArtifactIndex, activeSessionId]) => {
    const target = buildCanvasImageTarget(
      Boolean(visible),
      canvas.content,
      typeof activeSessionId === 'string' ? activeSessionId : undefined,
    )
    await imageLoader.load(target)
  },
  { immediate: true },
)

function handleImageLoad() {
  imageLoader.markLoaded()
}

function handleImageError() {
  imageLoader.markError()
}

const title = computed(() => canvas.content?.title ?? '')

// ---- 任务219/A125：公文/Markdown 产物在线修订与行级差异对比（复用 diffWikiLines） ----
const isEditingDoc = ref(false)
const savingDocRevision = ref(false)
const showRevisionDiff = ref(false)
const docDraftText = ref('')

watch(
  () => [canvas.currentVersionId, canvas.content?.data, canvas.content?.kind] as const,
  ([_verId, data, kind]) => {
    isEditingDoc.value = false
    showRevisionDiff.value = false
    docDraftText.value = kind === 'text' ? String(data ?? '') : ''
  },
  { immediate: true },
)

const previousComparableText = computed<string | null>(() => {
  if (canvas.content?.kind !== 'text') return null
  if (isEditingDoc.value) {
    return canvas.content.data
  }
  const validTextVersions = canvas.versions.filter((v) => v.kind === 'text' && !v.contentCleared)
  if (validTextVersions.length < 2) return null
  const activeIdx = canvas.currentVersionId
    ? validTextVersions.findIndex((v) => v.id === canvas.currentVersionId)
    : validTextVersions.length - 1
  if (activeIdx <= 0) return null
  return validTextVersions[activeIdx - 1].data
})

const canShowRevisionDiff = computed(() => previousComparableText.value !== null)

const revisionDiffLines = computed(() => {
  const base = previousComparableText.value
  if (base === null || canvas.content?.kind !== 'text') return []
  const target = isEditingDoc.value ? docDraftText.value : canvas.content.data
  return diffWikiLines(base, target)
})

const revisionDiffStats = computed(() => {
  let added = 0
  let deleted = 0
  for (const row of revisionDiffLines.value) {
    if (row.type === 'add') added++
    else if (row.type === 'del') deleted++
  }
  return { added, deleted }
})

function toggleDocEdit() {
  if (!canWriteWorkflow.value || !canvas.content || canvas.content.kind !== 'text') return
  if (isEditingDoc.value) {
    cancelDocEdit()
    return
  }
  docDraftText.value = canvas.content.data
  isEditingDoc.value = true
}

function cancelDocEdit() {
  docDraftText.value = canvas.content?.data ?? ''
  isEditingDoc.value = false
  showRevisionDiff.value = false
}

async function saveDocRevisionAsNewVersion() {
  const cur = canvas.content
  if (!canWriteWorkflow.value || !cur || cur.kind !== 'text' || savingDocRevision.value) return
  const revisedText = docDraftText.value
  if (revisedText === cur.data) {
    isEditingDoc.value = false
    return
  }
  const tenantId = Number(authStore.effectiveTenantId || authStore.currentTenantId || authStore.tenant?.id || 0)
  const hadWorkflow = Boolean(cur.workflowId || cur.workflowStatus || cur.docType)
  const isFrozenOrLocked =
    cur.workflowStatus === 'approved' ||
    cur.workflowStatus === 'published' ||
    cur.workflowStatus === 'in_review'

  let nextWorkflowId: string | undefined = cur.workflowId
  let nextWorkflowStatus: string | undefined = hadWorkflow ? 'draft' : undefined

  savingDocRevision.value = true
  try {
    if (cur.workflowId && !isFrozenOrLocked && tenantId > 0) {
      // P1-02：草稿/驳回态直接写入同一 workflowId 的新版本，避免后续提审产生孤儿工作流。
      const saved = await saveDocumentDraft(tenantId, cur.workflowId, {
        title: cur.title || canvasCopy.value.defaultDocTitle,
        doc_type: normalizeDocType(cur.docType),
        content: revisedText,
        note: 'canvas revision',
      })
      nextWorkflowId = saved?.data?.workflow?.id || cur.workflowId
      nextWorkflowStatus = saved?.data?.workflow?.status || 'draft'
    } else if (cur.workflowId && isFrozenOrLocked) {
      // 已审批/已下发/审核中锁定态：严禁篡改原已审记录，分叉为独立新草稿并落库。
      nextWorkflowId = undefined
      nextWorkflowStatus = 'draft'
      if (tenantId > 0) {
        const forked = await createDocumentWorkflow(tenantId, {
          doc_type: normalizeDocType(cur.docType),
          title: cur.title || canvasCopy.value.defaultDocTitle,
          requirements: canvasCopy.value.defaultDocRequirements,
          content: revisedText,
          note: 'forked canvas revision',
        })
        if (forked?.data?.workflow?.id) {
          nextWorkflowId = forked.data.workflow.id
          nextWorkflowStatus = forked.data.workflow.status || 'draft'
        }
      }
    } else if (!cur.workflowId && hadWorkflow && tenantId > 0) {
      const created = await createDocumentWorkflow(tenantId, {
        doc_type: normalizeDocType(cur.docType),
        title: cur.title || canvasCopy.value.defaultDocTitle,
        requirements: canvasCopy.value.defaultDocRequirements,
        content: revisedText,
        note: 'canvas revision',
      })
      if (created?.data?.workflow?.id) {
        nextWorkflowId = created.data.workflow.id
        nextWorkflowStatus = created.data.workflow.status || 'draft'
      }
    }

    canvas.saveManualRevision({
      kind: 'text',
      title: cur.title,
      data: revisedText,
      docType: cur.docType,
      workflowId: nextWorkflowId,
      workflowStatus: nextWorkflowStatus,
    })
    isEditingDoc.value = false
    showRevisionDiff.value = false
    MessagePlugin.success(t('officeCollaboration.drawer.knock.canvasSavedToast'))
  } catch (err: any) {
    MessagePlugin.error(err?.message || canvasCopy.value.submitFailed)
  } finally {
    savingDocRevision.value = false
  }
}

/** 版本回看中 = 当前激活版本不是最新一个。 */
const isLatestActive = computed(() => {
  const active = canvas.versions.filter((v) => !v.contentCleared)
  const latest = active[active.length - 1]
  return !latest || canvas.currentVersionId === null || canvas.currentVersionId === latest.id
})

function kindLabel(kind: CanvasPayloadKind): string {
  return t(`chat.canvas.kind.${kind}`)
}

function versionTime(ts: number): string {
  const d = new Date(ts)
  if (Number.isNaN(d.getTime())) return ''
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

function versionTitle(v: { title: string; contentCleared: boolean }, idx: number): string {
  if (v.contentCleared) return `#${idx + 1} · ${t('chat.canvas.versions.cleared')}`
  return `#${idx + 1} · ${v.title}`
}

/** 示例内容：出图未配置前，画布渲染与下载用公开资源即可验证（验收②）。 */
const SAMPLES: Record<CanvasPayloadKind, { title: Record<string, string>; data: string }> = {
  text: {
    title: {},
    data: '',
  },
  webpage: {
    title: {},
    data: 'https://example.com',
  },
  image: {
    title: {},
    data: 'https://www.w3.org/MarkUp/Test/xhtml-print/pngBear.png',
  },
}

const SAMPLE_TEXT = `风帆营销方案草稿（画布示例）

一、目标人群
  · 新能源车主，30-45 岁，注重智能化配置
二、主视觉方向
  · 星空蓝渐变底 + 车灯轮廓光
三、投放渠道
  · 朋友圈信息流 / 汽车垂直媒体
`

function loadSample(kind: CanvasPayloadKind) {
  if (kind === 'text') {
    canvas.openWith({ kind: 'text', title: t('chat.canvas.sampleTextTitle'), data: SAMPLE_TEXT })
    return
  }
  const sample = SAMPLES[kind]
  canvas.openWith({
    kind,
    title: t(`chat.canvas.sample${kind === 'webpage' ? 'Webpage' : 'Image'}Title`),
    data: sample.data,
  })
}

function extFor(kind: CanvasPayloadKind): string {
  if (kind === 'text') return 'txt'
  if (kind === 'image') return 'png'
  return 'url'
}

function safeFileName(title: string, ext?: string): string {
  const base = (title || 'canvas').replace(/[\\/:*?"<>|\s]+/g, '_').replace(/\.+$/, '').slice(0, 60)
  const finalExt = ext ?? extFor(canvas.content?.kind ?? 'text')
  const cleanBase = base || 'canvas'
  if (finalExt && cleanBase.toLowerCase().endsWith(`.${finalExt.toLowerCase()}`)) {
    return cleanBase
  }
  return `${cleanBase}.${finalExt}`
}

function saveBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  try {
    saveUrl(url, filename)
  } finally {
    setTimeout(() => URL.revokeObjectURL(url), 0)
  }
}

function saveUrl(url: string, filename: string) {
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
}

async function download() {
  const payload = canvas.content
  if (!payload) return
  // 任务126/A69：人审门禁——未批准的公文/审批文稿禁止导出下发。
  if (isDownloadBlockedByGate.value) {
    MessagePlugin.warning(downloadGateHint.value)
    return
  }
  // 已批准的工作流产物走后端导出接口：审批通过后的正式下发由后端记导出审计。
  if (isWorkflowContent.value && payload.workflowId) {
    try {
      const tenantId = authStore.effectiveTenantId || authStore.currentTenantId || 'default'
      const exported = await exportDocumentWorkflow(tenantId, payload.workflowId)
      const version = exported?.data
      if (!exported?.success || typeof version?.content !== 'string') {
        throw new Error('workflow export unavailable')
      }
      const exportedBody = version.content
      saveBlob(
        new Blob([String(exportedBody)], { type: 'text/plain;charset=utf-8' }),
        safeFileName(payload.title),
      )
      return
    } catch (error) {
      // A 409 or network failure must revoke stale approval, never export a local draft.
      canvas.hydrateWorkflowContent(payload.workflowId, { workflowStatus: 'unknown' })
      MessagePlugin.warning(t('chat.canvas.downloadFallback'))
      return
    }
  }
  const filename = safeFileName(payload.title)
  try {
    if (payload.kind === 'text') {
      saveBlob(new Blob([payload.data], { type: 'text/plain;charset=utf-8' }), filename)
      return
    }
    if (payload.kind === 'image') {
      // 图片优先取真实字节（跨域或未解析完成时补传 artifactRef 拉取，失败后不直接跳转非 HTTP 协议地址）。
      const fallbackSessionId = payload.artifactRef?.sessionId || canvas.activeSessionId || undefined
      const targetUrl =
        resolvedImageSrc.value ||
        (await resolveCanvasImageUrl(payload.data, {
          sessionId: fallbackSessionId,
          messageId: payload.artifactRef?.messageId,
          artifactIndex: payload.artifactRef?.artifactIndex,
        }))
      if (!targetUrl) throw new Error('image unavailable')
      await downloadCanvasImage(targetUrl, filename, {
        origin: window.location.origin,
        fetchImage: (url) => fetch(url, { mode: 'cors' }),
        saveUrl,
        saveBlob,
      })
      return
    }
    // 网页产物跨域无法抓取正文，仅对严格绝对 http(s) URL 存一个可回放的 .url 快捷方式（阻断相对路径、// 与 UNC NTLM 泄露）。
    const safeUrl = normalizeSafeExternalHttpUrl(payload.data)
    if (!safeUrl) {
      MessagePlugin.warning(t('chat.canvas.downloadFallback'))
      return
    }
    saveBlob(
      new Blob([`[InternetShortcut]\nURL=${safeUrl}\n`], { type: 'text/plain' }),
      filename,
    )
  } catch (error) {
    MessagePlugin.warning(t('chat.canvas.downloadFallback'))
    const safeFallbackUrl = normalizeSafeExternalHttpUrl(payload.data)
    if (
      safeFallbackUrl &&
      (payload.kind === 'webpage' || (payload.kind === 'image' && isDirectDisplayImageUrl(payload.data)))
    ) {
      window.open(safeFallbackUrl, '_blank', 'noopener,noreferrer')
    }
  }
}

const safeWebpageSrc = computed(() => {
  const raw = canvas.content?.kind === 'webpage' ? canvas.content.data : ''
  if (!raw) return 'about:blank'
  if (raw.startsWith('blob:')) return raw
  return normalizeSafeExternalHttpUrl(raw) ?? 'about:blank'
})

let resizing: { startX: number; startWidth: number } | null = null
function startResize(e: MouseEvent) {
  resizing = { startX: e.clientX, startWidth: canvas.width }
  window.addEventListener('mousemove', onResize)
  window.addEventListener('mouseup', stopResize)
  document.body.style.cursor = 'col-resize'
  document.body.style.userSelect = 'none'
}
function onResize(e: MouseEvent) {
  if (!resizing) return
  // 面板贴右侧，向左拖 = 变宽
  canvas.setWidth(resizing.startWidth + (resizing.startX - e.clientX))
}
function stopResize() {
  resizing = null
  window.removeEventListener('mousemove', onResize)
  window.removeEventListener('mouseup', stopResize)
  document.body.style.cursor = ''
  document.body.style.userSelect = ''
}

onBeforeUnmount(() => {
  stopResize()
})
</script>

<style lang="less" scoped>
.chat-canvas-panel-clip {
  position: fixed;
  inset: 0 var(--assistant-dock-width, 0px) 0 0;
  z-index: 1195;
  overflow: hidden;
  pointer-events: none;
}

.chat-canvas-panel {
  pointer-events: auto;
  position: absolute;
  top: 0;
  right: 0;
  bottom: 0;
  display: flex;
  flex-direction: column;
  background: var(--td-bg-color-container);
  border-left: 1px solid var(--td-component-stroke);
  box-shadow: -8px 0 24px rgba(0, 0, 0, 0.06);
}

.canvas-resizer {
  position: absolute;
  left: -3px;
  top: 0;
  bottom: 0;
  width: 6px;
  cursor: col-resize;
  z-index: 2;
  &:hover { background: var(--td-brand-color-light); }
}

.canvas-header {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 10px 12px;
  border-bottom: 1px solid var(--td-component-stroke);
  flex-shrink: 0;
}

.canvas-versions {
  display: flex;
  gap: 6px;
  padding: 8px 12px;
  overflow-x: auto;
  border-bottom: 1px solid var(--td-component-stroke);
  flex-shrink: 0;
  scrollbar-width: thin;
}

.canvas-version {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 9px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-xl);
  background: var(--td-bg-color-secondarycontainer);
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
  cursor: pointer;
  white-space: nowrap;
  flex-shrink: 0;

  &:hover:not(:disabled) { color: var(--td-text-color-primary); }
  &.is-active {
    border-color: var(--td-brand-color);
    color: var(--td-brand-color);
    background: var(--td-brand-color-light);
  }
  &.is-cleared {
    cursor: not-allowed;
    opacity: 0.55;
  }
  &--latest {
    border-style: dashed;
  }
}

.canvas-version__no { font-weight: 600; }
.canvas-version__kind { color: var(--td-text-color-primary); }
.canvas-version__time { color: var(--td-text-color-placeholder); font-variant-numeric: tabular-nums; }
.canvas-version__cleared { color: var(--td-text-color-placeholder); font-style: italic; }

.canvas-header__icon { color: var(--td-text-color-secondary); display: inline-flex; }

.canvas-header__title {
  flex: 1;
  min-width: 0;
  font-size: var(--app-text-base);
  font-weight: 600;
  color: var(--td-text-color-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.canvas-body {
  position: relative;
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.canvas-text {
  flex: 1;
  margin: 0;
  padding: 14px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-word;
  font-size: var(--app-text-md);
  line-height: 1.7;
  font-family: inherit;
  color: var(--td-text-color-primary);
}

.canvas-dataview {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px 14px;
  overflow: hidden;
}

.canvas-dataview__meta {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px 12px;
  padding: 8px 10px;
  border-radius: var(--app-radius-sm);
  border: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-secondarycontainer);
  font-size: var(--app-text-xs);
  line-height: 1.5;
  color: var(--td-text-color-secondary);
}

.canvas-dataview__badge {
  display: inline-flex;
  align-items: center;
  padding: 2px 8px;
  border-radius: var(--app-radius-lg);
  font-size: var(--app-text-xs);
  font-weight: 600;
  color: var(--td-brand-color);
  background: var(--td-brand-color-light);
}

.canvas-dataview__item {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  max-width: 100%;
  word-break: break-word;

  code {
    padding: 1px 6px;
    border-radius: var(--app-radius-xs);
    background: var(--td-bg-color-container);
    border: 1px solid var(--td-component-stroke);
    font-family: var(--td-font-family-code, monospace);
    font-size: var(--app-text-xs);
    color: var(--td-text-color-primary);
  }
}

.canvas-dataview__table-wrap {
  flex: 1;
  min-height: 0;
  overflow: auto;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-container);
}

.canvas-dataview__table {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-primary);

  th,
  td {
    padding: 7px 10px;
    text-align: left;
    border-bottom: 1px solid var(--td-component-stroke);
    white-space: nowrap;
  }

  th {
    position: sticky;
    top: 0;
    z-index: 1;
    font-weight: 600;
    color: var(--td-text-color-secondary);
    background: var(--td-bg-color-secondarycontainer);
  }

  tbody tr:hover td {
    background: var(--td-bg-color-container-hover);
  }

  tbody tr:last-child td {
    border-bottom: 0;
  }
}

.canvas-dataview__export {
  align-self: flex-start;
  flex-shrink: 0;
}

.canvas-webpage {
  flex: 1;
  width: 100%;
  border: 0;
  background: #fff;
}

.canvas-doc-editor-wrap {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}

.canvas-doc-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 12px;
  border-bottom: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-secondarycontainer);
  flex-shrink: 0;

  &__left,
  &__right {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
}

.canvas-diff-stats {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: var(--app-text-xs);
  font-weight: 600;

  .is-add { color: var(--td-success-color); }
  .is-del { color: var(--td-error-color); }
}

.canvas-editor-textarea {
  flex: 1;
  width: 100%;
  min-height: 260px;
  padding: 14px 16px;
  border: 0;
  outline: none;
  resize: none;
  font-family: var(--td-font-family-code, monospace);
  font-size: var(--app-text-sm);
  line-height: 1.65;
  color: var(--td-text-color-primary);
  background: var(--td-bg-color-container);
}

.canvas-diff-view {
  flex: 1;
  overflow: auto;
  padding: 8px 0;
  font-family: var(--td-font-family-code, monospace);
  font-size: var(--app-text-xs);
  line-height: 1.6;
  background: var(--td-bg-color-container);
}

.canvas-diff-line {
  display: flex;
  padding: 1px 12px;
  white-space: pre-wrap;
  word-break: break-word;

  &.is-add {
    background: rgba(43, 164, 113, 0.12);
    color: var(--td-text-color-primary);
  }
  &.is-del {
    background: rgba(213, 73, 65, 0.12);
    color: var(--td-text-color-secondary);
    text-decoration: line-through;
  }
}

.canvas-diff-prefix {
  width: 18px;
  flex-shrink: 0;
  user-select: none;
  font-weight: 600;
}

.canvas-diff-content {
  flex: 1;
  min-width: 0;
}

.canvas-image-wrap {
  flex: 1;
  overflow: auto;
  display: flex;
  align-items: flex-start;
  justify-content: center;
  background: var(--td-bg-color-secondarycontainer);
  padding: 12px;
}

.canvas-image {
  max-width: 100%;
  height: auto;
  border-radius: var(--app-radius-xs);
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.08);
}

.canvas-image-loading { margin: 24px auto; }

.canvas-image-error {
  margin: auto;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 24px;
  max-width: 320px;
  text-align: center;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);

  p { margin: 0; }
}

.canvas-empty {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 24px;
  color: var(--td-text-color-placeholder);
  text-align: center;

  p { margin: 0; font-size: var(--app-text-md); }

  &__hint { font-size: var(--app-text-sm); }

  &__samples {
    display: flex;
    gap: 8px;
    margin-top: 12px;
    flex-wrap: wrap;
    justify-content: center;
  }
}
</style>

<style lang="less">
// 嵌入态（风帆助手）在悬浮布局下未设置 --assistant-dock-width：将画布浮层置于
// 悬浮助手（2400）之上、TDesign 抽屉/弹窗（2500）与提示层（3000）之下，
// 停靠态仍保持 1195 并紧贴助手左侧并排展示。
html:not(.has-assistant-dock) .chat-canvas-panel-clip.is-embedded {
  z-index: 2450;
  pointer-events: auto;
  background: rgba(15, 23, 42, 0.24);
}
</style>
