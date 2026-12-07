<template>
  <div class="reference-source">
    <div class="reference-source__meta">
      <ArtifactFileIcon :file-name="displayName" />
      <div class="reference-source__meta-main">
        <h4 class="reference-source__title" :title="displayTitle">{{ displayTitle }}</h4>
        <p v-if="kbName" class="reference-source__kb" :title="kbName">
          <t-icon name="folder" size="14px" />{{ kbName }}
        </p>
        <!-- 任务178/A89②：任务 177 过期策略透传的「已过期参考」角标。 -->
        <span v-if="target.isExpired" class="reference-source__expired" :title="expiredHint">
          {{ t('chat.expiredReference') }}
        </span>
        <p v-if="statusText" class="reference-source__status" :class="`is-${status}`">{{ statusText }}</p>
      </div>
      <div ref="toolbarSlot" class="reference-source__toolbar" />
      <t-button
        v-if="mode === 'file' && locate"
        theme="default" variant="text" size="small" shape="square"
        :title="t('chat.referenceSourceRelocate')" :aria-label="t('chat.referenceSourceRelocate')"
        @click="relocate"
      >
        <template #icon><t-icon name="location" /></template>
      </t-button>
      <a
        v-if="documentHref && mode !== 'forbidden'"
        class="reference-source__open"
        :href="documentHref"
        target="_blank"
        rel="noopener noreferrer"
        :title="t('chat.navigateToDocument')"
        :aria-label="t('chat.navigateToDocument')"
      >
        <t-icon name="jump" size="16px" />
      </a>
    </div>

    <div v-if="mode === 'loading'" class="reference-source__placeholder">
      <t-loading size="small" />
    </div>

    <!--
      任务178/A89④：无读权限 / 借调已过期（服务端 403）时显式拒绝展示。
      这里**绝不**回退渲染 target.content 快照——历史答案里内嵌的分块正文属于
      越权信息，借调到期后继续展示等于把过期授权当永久授权。
    -->
    <div v-else-if="mode === 'forbidden'" class="reference-source__forbidden">
      <t-icon name="lock-on" size="20px" />
      <p class="reference-source__forbidden-title">{{ t('chat.referenceSourceForbidden') }}</p>
      <p class="reference-source__forbidden-hint">{{ t('chat.referenceSourceForbiddenHint') }}</p>
    </div>

    <DocumentPreview
      v-else-if="mode === 'file'"
      class="reference-source__preview"
      :knowledge-id="target.knowledgeId"
      :file-type="isManual ? 'md' : meta.fileType"
      :file-name="meta.fileName || displayName"
      :active="active"
      source-mode
      fill-height
      :toolbar-target="toolbarSlot"
      :locate="locate"
      @located="onLocated"
    />

    <div v-else-if="mode === 'web'" class="reference-source__web">
      <p class="reference-source__quote">{{ webQuote }}</p>
      <t-button theme="primary" variant="outline" size="small" @click="openWebSource">
        <template #icon><t-icon name="jump" /></template>
        {{ t('chat.referenceSourceOpenWeb') }}
      </t-button>
      <p class="reference-source__url">{{ meta.knowledgeSource }}</p>
    </div>
  </div>
</template>

<script setup lang="ts">
import { sourceImageDigest } from '@/utils/sourceImage'
import { buildProtectedFileRequest, fetchProtectedFile, resolveProtectedFileAccess } from '@/utils/protectedFileAccess'
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import DocumentPreview from '@/components/document-preview.vue'
import ArtifactFileIcon from '@/views/chat/components/ArtifactFileIcon.vue'
import { getChunkByIdOnly, getKnowledgeDetails } from '@/api/knowledge-base/index'
import { useChatResourcesStore } from '@/stores/chatResources'
import { isKnownPreviewableFile } from '@/utils/filePreview'
import type { ReferenceSourceTarget } from '@/utils/referenceSources'
import {
  locatorPages,
  parseSourceLocators,
  selectLocatorsForSentence,
  selectQuoteForSentence,
  sourceQuoteText,
  sourceImageContext,
  quotedSourceExcerpt,
  textFragmentUrl,
  type SourceLocateRequest,
  type SourceLocator,
} from '@/utils/sourceLocator'

const props = defineProps<{
  target: ReferenceSourceTarget
  active: boolean
}>()

const emit = defineEmits<{
  /** The cited document has no original file this view can show. */
  unavailable: []
}>()

const { t } = useI18n()
const router = useRouter()
const chatResources = useChatResourcesStore()
// Provenance of the cited document: multi-KB (and cross-tenant shared) answers
// need the source knowledge base visible, not only the document title.
const kbName = ref('')

type Mode = 'loading' | 'file' | 'web' | 'none' | 'forbidden'
type Status = 'idle' | 'locating' | 'found' | 'page' | 'block' | 'ambiguous' | 'stale' | 'missing' | 'partial'

const mode = ref<Mode>('loading')
const toolbarSlot = ref<HTMLElement | null>(null)
const status = ref<Status>('idle')
// 任务178/A89④：服务端 403（无读权限 / 借调已过期）时置真，永久阻断快照回退。
const forbidden = ref(false)
const locatedPage = ref(0)
const locate = ref<SourceLocateRequest | null>(null)
const locators = ref<SourceLocator[]>([])
const chunkContent = ref('')
const chunkType = ref('')
const sourceHash = ref('')
const edited = ref(false)
const imageDigest = ref<string>()
const imageContext = ref<SourceLocateRequest['imageContext']>()
let locateToken = 0
const meta = reactive({ fileName: '', fileType: '', knowledgeSource: '', knowledgeType: '', title: '' })
let loadVersion = 0
/** The knowledge whose file the preview currently shows. */
let shownKnowledgeId = ''

const displayName = computed(() => meta.fileName || props.target.fileName || props.target.title || '')
const displayTitle = computed(() => props.target.title || meta.title || displayName.value)
// The preview endpoint streams manual metadata.content as Markdown, even
// though these entries have file_type="manual" and no physical file path.
const isManual = computed(() => meta.knowledgeSource === 'manual' ||
  (meta.knowledgeType || meta.fileType).toLowerCase() === 'manual')

const documentHref = computed(() => {
  if (!props.target.knowledgeBaseId) return ''
  return router.resolve({
    path: `/platform/knowledge-bases/${props.target.knowledgeBaseId}`,
    query: { knowledge_id: props.target.knowledgeId },
  }).href
})

const statusText = computed(() => {
  switch (status.value) {
    case 'locating':
      return t('chat.referenceSourceLocating')
    case 'found':
      return t('chat.referenceSourceExact')
    case 'partial':
      return t('chat.referenceSourcePartial')
    case 'block':
      return t('chat.referenceSourceBlock')
    case 'ambiguous':
      return t('chat.referenceSourceAmbiguous')
    case 'stale':
      return t('chat.referenceSourceStale')
    case 'page':
      return t('chat.referenceSourceFoundPage', { page: locatedPage.value })
    case 'missing':
      return t('chat.referenceSourceNotFound')
    default:
      return ''
  }
})

const webQuote = computed(() => {
  // 任务178/A89④：403 状态下连网页引用也不展示正文——快照即越权信息。
  if (forbidden.value) return ''
  const quote = locators.value.find((l) => l.quote)?.quote || chunkContent.value || props.target.content || ''
  return quote.replace(/\s+/g, ' ').trim().slice(0, 280)
})

/**
 * 任务178/A89②：过期角标 tooltip。带具体到期日；解析失败时退回原始字符串，
 * 缺失时退回不带日期的文案（与引用卡片 docInfo 的口径一致）。
 */
const expiredHint = computed(() => {
  const raw = props.target.expiresAt
  const hintKey = raw ? 'chat.expiredReferenceHint' : 'chat.expiredReference'
  if (!raw) return t(hintKey)
  const date = new Date(raw)
  const text = Number.isNaN(date.getTime()) ? raw : date.toLocaleDateString()
  return t(hintKey, { date: text })
})

/**
 * 任务178/A89④：判定一个请求错误是否为「服务端拒绝访问」。
 *
 * 只看 403：404 意味着文档确实没了（可以走既有的「无原文件」降级路径），
 * 401 是登录态问题（由全局拦截处理），二者都不该伪装成权限拒绝。
 * 兼容 axios 风格（`error.response.status`）与本仓 `{ code }` 包装。
 */
function isForbiddenError(error: unknown): boolean {
  if (!error || typeof error !== 'object') return false
  const anyError = error as { response?: { status?: number }; status?: number; code?: number }
  const status = anyError.response?.status ?? anyError.status ?? anyError.code
  return status === 403
}

function isWebUrl(value: string) {
  return /^https?:\/\//i.test(value || '')
}

async function loadMeta(version: number) {
  meta.fileName = props.target.fileName || ''
  meta.fileType = ''
  meta.knowledgeSource = props.target.knowledgeSource || ''
  meta.knowledgeType = ''
  meta.title = props.target.title || ''
  sourceHash.value = ''
  kbName.value = ''
  // Non-blocking: the shared keyed cache dedupes concurrent lookups and the
  // same endpoint already serves the KB page this panel's "open document"
  // button links to, so the user's read access is established either way.
  if (props.target.knowledgeBaseId) {
    chatResources
      .fetchKnowledgeBaseById(props.target.knowledgeBaseId)
      .then(kb => { if (version === loadVersion) kbName.value = kb?.name || '' })
      .catch(() => {})
  }
  try {
    const res: any = await getKnowledgeDetails(props.target.knowledgeId)
    if (version !== loadVersion) return
    const data = res?.data || {}
    sourceHash.value = data.file_hash || ''
    meta.fileName = meta.fileName || data.file_name || ''
    meta.fileType = data.file_type || ''
    meta.knowledgeSource = meta.knowledgeSource || data.source || ''
    meta.knowledgeType = data.type || ''
    meta.title = meta.title || data.title || ''
  } catch (error) {
    // 任务178/A89④：文档详情接口 403 同样是无读权限的明确信号。
    // 置 forbidden 后 resolveMode 会给出 'forbidden'，不会走到任何预览/快照。
    if (isForbiddenError(error) && version === loadVersion) forbidden.value = true
    // Without details the file name from the reference decides below.
  }
}

async function loadChunk(version: number) {
  locators.value = parseSourceLocators(props.target.locators)
  chunkContent.value = props.target.content || ''
  edited.value = false
  imageContext.value = undefined
  imageDigest.value = undefined
  chunkType.value = props.target.chunkType || ''
  // Document-only cards have no passage to look up or highlight.
  if (!props.target.chunkId) return

  let loadedCurrent = false
  // Old conversations and agent tool results carry no locators; the chunk
  // itself has them (and its own, unexpanded text for matching).
  try {
    const res: any = await getChunkByIdOnly(props.target.chunkId)
    if (version !== loadVersion) return
    // The current chunk overrides snapshots embedded in historical answers.
    // In particular, an edit must invalidate even previously cached locators.
    const current = res?.data
    if (!current || current.knowledge_id !== props.target.knowledgeId) {
      edited.value = true
      locators.value = []
      return
    }
    loadedCurrent = true
    locators.value = parseSourceLocators(current.source_locators)
    edited.value = (current.content_revision || 0) > 0 && !locators.value.length
    chunkContent.value = String(current.content || '')
    chunkType.value = String(current.chunk_type || '')
    const chunk = res?.data
    if (!edited.value && chunk?.chunk_type?.startsWith('image_')) {
      let info = chunk.image_info
      try { if (typeof info === 'string') info = JSON.parse(info) } catch { info = [] }
      if (Array.isArray(info) && info.length === 1) {
        const digest = info[0].sha256
        if (typeof digest === 'string' && /^[a-f0-9]{64}$/.test(digest)) imageDigest.value = digest
        else {
          const request = buildProtectedFileRequest(info[0].url || '', resolveProtectedFileAccess({ mode: 'knowledgeBase', kbId: props.target.knowledgeBaseId || '' }))
          if (request) {
            try {
              const response = await fetchProtectedFile(request, { credentials: 'include' })
              if (response.ok) {
                const hash = await sourceImageDigest(await response.arrayBuffer())
                if (version !== loadVersion) return
                imageDigest.value = hash
              }
            } catch { /* Existing structural locators may still locate the image. */ }
          }
        }
      }
    }
    // Legacy expanded contexts were cited under a child ID. Only recover a
    // verbatim quotation in its verified parent, never search the whole file
    // for a merely similar answer or silently select a neighbouring chunk.
    if (!edited.value && chunk?.chunk_type === 'text' && chunk.parent_chunk_id &&
        !quotedSourceExcerpt(chunkContent.value, props.target.anchorText || '')) {
      const parent: any = await getChunkByIdOnly(chunk.parent_chunk_id)
      if (version !== loadVersion) return
      const p = parent?.data
      if (p?.knowledge_id === props.target.knowledgeId && p.chunk_type === 'parent_text' && !p.content_revision &&
          quotedSourceExcerpt(p.content || '', props.target.anchorText || '')) {
        const parentLocators = parseSourceLocators(p.source_locators)
        if (parentLocators.length && parentLocators.every(l => l.mapping === 'exact' && l.source_hash)) {
          chunkContent.value = p.content
          locators.value = parentLocators
        }
      }
    }
    if (!edited.value && chunk?.chunk_type?.startsWith('image_') && chunk.parent_chunk_id) {
      const parent: any = await getChunkByIdOnly(chunk.parent_chunk_id)
      if (version !== loadVersion) return
      if (parent?.data?.knowledge_id === props.target.knowledgeId && !parent.data.content_revision) {
        let info = chunk.image_info
        try { if (typeof info === 'string') info = JSON.parse(info) } catch { info = [] }
        const urls = Array.isArray(info) ? info.flatMap(i => [i.url, i.original_url].filter(Boolean)) : []
        imageContext.value = sourceImageContext(parent.data.content || '', urls)
      }
    }
  } catch (error) {
    if (version !== loadVersion) return
    // 任务178/A89④：403 = 无读权限 / 借调已过期。此时必须显式拒绝，
    // **不得**回退到 props.target.content（历史答案内嵌的分块正文快照），
    // 否则借调到期后仍能通过旧对话读到受保护内容。
    if (isForbiddenError(error)) {
      forbidden.value = true
      chunkContent.value = ''
      locators.value = []
      return
    }
    // 非权限错误（网络抖动等）维持既有降级：用引用里自带的正文兜底。
    if (!loadedCurrent) chunkContent.value = props.target.content || ''
  }
}

function resolveMode(): Mode {
  // 任务178/A89④：权限拒绝优先于一切——不能因为文件名看起来可预览就渲染。
  if (forbidden.value) return 'forbidden'
  const type = (meta.knowledgeType || meta.fileType || '').toLowerCase()
  if (type === 'faq' || props.target.chunkType === 'faq') return 'none'
  if (isManual.value) return 'file'
  if (meta.fileName && isKnownPreviewableFile(meta.fileName, meta.fileType)) return 'file'
  if (isWebUrl(meta.knowledgeSource)) return 'web'
  return 'none'
}

function buildLocate(): SourceLocateRequest {
  const anchor = props.target.anchorText || ''
  const selected = selectLocatorsForSentence(locators.value, anchor)
  const quotes = chunkContent.value ? selectQuoteForSentence(chunkContent.value, anchor) : []
  // 任务178/A89④：403 时 scope 也不能取 target.content 快照。
  const scope = forbidden.value ? '' : sourceQuoteText(chunkContent.value || props.target.content || '')
  const unavailable = forbidden.value || edited.value || locators.value.some((loc) => loc.source_hash && sourceHash.value && loc.source_hash !== sourceHash.value)
  return { locators: unavailable ? [] : selected, quotes: unavailable ? [] : quotes, token: ++locateToken, sentence: anchor, sourceMarkdown: unavailable ? undefined : chunkContent.value, imageDigest: unavailable ? undefined : imageDigest.value, imageContext: unavailable ? undefined : imageContext.value, scope, unavailable }
}

async function load() {
  const version = ++loadVersion
  status.value = 'idle'
  locatedPage.value = 0
  locate.value = null
  // 任务178/A89④：切到另一条引用时清掉上一次的拒绝态；403 会由本次请求重新置位。
  forbidden.value = false
  // Another citation in the open file: keep the preview mounted and only
  // move the highlight, instead of downloading and rendering the file again.
  const sameFile = mode.value === 'file' && shownKnowledgeId === props.target.knowledgeId
  if (!sameFile) mode.value = 'loading'
  await Promise.all([sameFile ? Promise.resolve() : loadMeta(version), loadChunk(version)])
  if (version !== loadVersion) return
  shownKnowledgeId = props.target.knowledgeId
  const next = resolveMode()
  mode.value = next
  if (next === 'forbidden') {
    // 显式拒绝：不发出 unavailable，避免抽屉退回列表后被误当成「无原文件」。
    return
  }
  if (next === 'none') {
    emit('unavailable')
    return
  }
  // A summary speaks for the whole document: open it without hunting for a passage.
  if (next === 'file' && props.target.chunkId && chunkType.value !== 'summary') {
    locate.value = buildLocate()
    status.value = locate.value.unavailable ? 'stale' : 'locating'
  }
}

function relocate() {
  if (!locate.value) return
  status.value = 'locating'
  locate.value = { ...locate.value, token: ++locateToken }
}

function onLocated(result: { found: boolean; precise: boolean; page?: number; granularity?: string; reason?: string }) {
  if (locate.value?.unavailable) { status.value = 'stale'; return }
  locatedPage.value = result.page || locatorPages(locate.value?.locators || [])[0] || 0
  if (result.reason === 'ambiguous') status.value = 'ambiguous'
  else if (result.reason === 'partial' && result.found) status.value = 'partial'
  else if (result.reason) status.value = 'missing'
  else if (!result.found) status.value = 'missing'
  else if (result.granularity === 'block') status.value = 'block'
  else if (!result.precise && locatedPage.value) status.value = 'page'
  else status.value = 'found'
}

function openWebSource() {
  const url = textFragmentUrl(meta.knowledgeSource, webQuote.value.slice(0, 120))
  window.open(url, '_blank', 'noopener,noreferrer')
}

watch(
  () => [props.target.chunkId, props.target.knowledgeId, props.target.anchorText],
  () => void load(),
  { immediate: true },
)
</script>

<style scoped lang="less">
.reference-source {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}

.reference-source__meta {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  padding: 8px 12px;
  border-bottom: 1px solid var(--td-component-stroke);
  flex-shrink: 0;
}

.reference-source__meta-main {
  flex: 1;
  min-width: 0;
}

.reference-source__title {
  margin: 0;
  font-size: var(--app-text-base);
  font-weight: 500;
  line-height: 20px;
  color: var(--td-text-color-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.reference-source__kb {
  display: flex;
  align-items: center;
  gap: 4px;
  margin: 2px 0 0;
  font-size: var(--app-text-sm);
  line-height: 1.4;
  color: var(--td-text-color-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;

  .t-icon {
    flex-shrink: 0;
    color: var(--td-text-color-placeholder);
  }
}

.reference-source__status {
  margin: 2px 0 0;
  font-size: var(--app-text-sm);
  line-height: 1.4;
  color: var(--td-text-color-placeholder);

  &.is-missing {
    color: var(--td-warning-color);
  }
}

.reference-source__toolbar {
  display: flex;
  align-items: center;
}

.reference-source__open {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  border-radius: var(--app-radius-md);
  color: var(--td-text-color-placeholder);

  &:hover {
    color: var(--td-text-color-primary);
    background: var(--td-bg-color-container-hover);
  }
}

.reference-source__placeholder {
  display: flex;
  justify-content: center;
  padding: 32px 0;
}

// 任务178/A89④：403 无权限态。只说明「无法展示」，不回显任何片段。
.reference-source__forbidden {
  display: flex;
  flex: 1;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 32px 24px;
  color: var(--td-text-color-placeholder);
  text-align: center;

  .t-icon {
    color: var(--td-warning-color);
  }
}

.reference-source__forbidden-title {
  margin: 0;
  font-size: var(--app-text-base);
  font-weight: 500;
  color: var(--td-text-color-primary);
}

.reference-source__forbidden-hint {
  margin: 0;
  font-size: var(--app-text-sm);
  line-height: 1.6;
  color: var(--td-text-color-placeholder);
}

// 任务178/A89②：顶栏「已过期参考」角标。警示色，与引用卡片口径一致。
.reference-source__expired {
  display: inline-block;
  margin: 2px 0 0;
  padding: 0 6px;
  border-radius: var(--app-radius-pill);
  background: color-mix(in srgb, var(--td-warning-color) 14%, transparent);
  color: var(--td-warning-color);
  font-size: var(--app-text-xs);
  line-height: 18px;
  white-space: nowrap;
}

.reference-source__preview {
  flex: 1;
  min-height: 0;
}

.reference-source__web {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 12px;
  padding: 16px 12px;
}

.reference-source__quote {
  margin: 0;
  padding: 10px 12px;
  border-left: 2px solid var(--app-source-highlight-border);
  background: var(--app-source-highlight-soft-bg);
  font-size: var(--app-text-md);
  line-height: 1.6;
  color: var(--td-text-color-primary);
  white-space: pre-wrap;
  word-break: break-word;
}

.reference-source__url {
  margin: 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
  word-break: break-all;
}
</style>
