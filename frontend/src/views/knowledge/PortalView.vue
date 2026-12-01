<template>
  <div class="portal-view">
    <t-loading :loading="loading" size="large" class="portal-view__loading">
      <!-- 任务179/A90：门控失败统一渲染拒绝态。
           403 有三种成因（部门停用冻结 / 令牌无效 / 无权访问），按成因给出
           对应的 6 语提示——**不直接渲染后端英文 message**（对外门户面向的
           可能是外部访问者，英文原文既不可读也不该外露服务端措辞）。 -->
      <div v-if="denied" class="portal-view__denied">
        <t-icon name="lock-on" size="28px" />
        <h2 class="portal-view__denied-title">{{ $t('portal.deniedTitle') }}</h2>
        <p class="portal-view__denied-hint">{{ deniedHint }}</p>
      </div>

      <template v-else-if="meta">
        <header class="portal-view__header">
          <h1 class="portal-view__title">{{ meta.title || $t('portal.untitled') }}</h1>
          <p v-if="meta.description" class="portal-view__description">{{ meta.description }}</p>
        </header>

        <div class="portal-view__body">
          <aside class="portal-view__catalog">
            <div class="portal-view__search">
              <t-input v-model="query" :placeholder="$t('portal.searchPlaceholder')" clearable
                @enter="runSearch" @clear="searchHits = []" />
            </div>
            <div v-if="searchHits.length" class="portal-view__hits">
              <p class="portal-view__section-label">{{ $t('portal.searchResults') }}</p>
              <button v-for="hit in searchHits" :key="hit.slug" type="button" class="portal-hit"
                @click="openPage(hit.slug)">
                <span class="portal-hit__title">{{ hit.title || hit.slug }}</span>
                <span class="portal-hit__snippet">{{ hit.snippet }}</span>
              </button>
            </div>
            <nav class="portal-view__tree" :aria-label="$t('portal.catalog')">
              <portal-catalog :nodes="meta.catalog" :active="activeSlug" @open="openPage" />            </nav>
          </aside>

          <main class="portal-view__page">
            <div v-if="page" class="portal-page">
              <h2 class="portal-page__title">{{ page.title }}</h2>
              <p v-if="page.category" class="portal-page__category">{{ page.category }}</p>
              <div class="portal-page__content">{{ page.content }}</div>
              <section v-if="page.backlinks && page.backlinks.length" class="portal-page__backlinks">
                <h3 class="portal-page__backlinks-title">{{ $t('portal.backlinks') }}</h3>
                <button v-for="ref in page.backlinks" :key="ref.slug" type="button" class="portal-page__backlink"
                  @click="openPage(ref.slug)">
                  {{ ref.title || ref.slug }}
                </button>
              </section>
            </div>
            <!-- 任务179/A90 返工 P1-B：页面不存在时只提示这一页缺失，
                 目录与其余导航仍可用（不把整页打成拒绝态）。 -->
            <p v-else-if="pageMissing" class="portal-view__empty">{{ $t('portal.pageNotFound') }}</p>
            <p v-else class="portal-view__empty">{{ $t('portal.selectPage') }}</p>
          </main>
        </div>
      </template>
    </t-loading>
  </div>
</template>

<script setup lang="ts">
import { computed, defineComponent, h, onMounted, ref, watch, type PropType } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import {
  fetchPortalMeta,
  fetchPortalPage,
  searchPortal,
  type PortalCatalogNode,
  type PortalPageView,
  type PortalSearchHit,
} from '@/api/knowledge-base/portal'

/** 递归目录树。内联组件避免为一个小结构单开文件。 */
const PortalCatalog = defineComponent({
  name: 'PortalCatalog',
  props: {
    nodes: { type: Array as PropType<PortalCatalogNode[]>, required: true },
    active: { type: String, default: '' },
  },
  emits: ['open'],
  setup(props, { emit }) {
    const render = (nodes: PortalCatalogNode[], depth: number): any[] =>
      nodes.flatMap((node) => {
        const row = h('button', {
          type: 'button',
          class: ['portal-node', { 'is-active': node.slug === props.active }],
          style: { paddingLeft: `${8 + depth * 14}px` },
          onClick: () => emit('open', node.slug),
        }, node.title || node.slug)
        return node.children?.length
          ? [row, ...render(node.children, depth + 1)]
          : [row]
      })
    return () => h('div', { class: 'portal-node-list' }, render(props.nodes, 0))
  },
})

// 任务179/A90：只读知识门户公开页 /portal/:slug。
//
// 门控全在服务端（ResolvePortalAccess）；这里只负责把 403 渲染成拒绝态。
// 令牌优先取查询串（分享链接的常见形态），其次 localStorage（用户粘贴过一次后复用）。
const route = useRoute()
const router = useRouter()
const { t } = useI18n()

const loading = ref(false)
const denied = ref(false)
/** 拒绝成因分类，用于选 i18n 文案（不存后端原文）。 */
const deniedKind = ref<'forbidden' | 'frozen' | 'token' | 'unknown'>('unknown')
/** 当前页面不存在（404）——区别于权限拒绝。 */
const pageMissing = ref(false)
const meta = ref<{ slug: string; title: string; description: string; access_mode: string; catalog: PortalCatalogNode[] } | null>(null)
const page = ref<PortalPageView | null>(null)
const query = ref('')
const searchHits = ref<PortalSearchHit[]>([])

const slug = computed(() => String(route.params.slug || ''))
const activeSlug = computed(() => String(route.params.pageSlug || ''))

/**
 * 任务179/A90 返工 P2：拒绝态文案全部走 i18n，**不渲染后端 message**。
 * 按成因分三种，其余归到通用「无权访问」。
 */
const deniedHint = computed(() => {
  switch (deniedKind.value) {
    case 'frozen':
      return t('portal.deniedFrozen')
    case 'token':
      return t('portal.deniedToken')
    case 'forbidden':
      return t('portal.deniedForbidden')
    default:
      return t('portal.deniedHint')
  }
})

/** 令牌来源：查询串 > localStorage（按 slug 隔离）。 */
function resolveToken(portalSlug: string): string {
  const fromQuery = String(route.query.token || '').trim()
  if (fromQuery) {
    try { localStorage.setItem(`weknora.portal-token.${portalSlug}`, fromQuery) } catch { /* optional */ }
    return fromQuery
  }
  try {
    return localStorage.getItem(`weknora.portal-token.${portalSlug}`) || ''
  } catch {
    return ''
  }
}

function isForbidden(error: unknown): boolean {
  if (!error || typeof error !== 'object') return false
  const anyError = error as { response?: { status?: number }; status?: number; code?: number }
  return (anyError.response?.status ?? anyError.status ?? anyError.code) === 403
}

/** 把服务端拒绝原因归类（只用于挑文案，原文不外露）。 */
function classifyDenial(error: unknown): 'forbidden' | 'frozen' | 'token' | 'unknown' {
  if (!error || typeof error !== 'object') return 'unknown'
  const anyError = error as { message?: string; response?: { data?: { error?: { message?: string } } } }
  const message = String(
    anyError.response?.data?.error?.message || anyError.message || '',
  ).toLowerCase()
  if (message.includes('frozen') || message.includes('department is disabled')) return 'frozen'
  if (message.includes('token')) return 'token'
  if (message.includes('denied') || message.includes('forbidden')) return 'forbidden'
  return 'unknown'
}

async function loadMeta() {
  if (!slug.value) return
  loading.value = true
  denied.value = false
  deniedKind.value = 'unknown'
  try {
    const res = await fetchPortalMeta(slug.value, resolveToken(slug.value))
    meta.value = res?.data || null
  } catch (e: any) {
    denied.value = true
    deniedKind.value = classifyDenial(e)
    meta.value = null
  } finally {
    loading.value = false
  }
}

async function loadPage(pageSlug: string) {
  if (!slug.value || !pageSlug) return
  pageMissing.value = false
  try {
    const res = await fetchPortalPage(slug.value, pageSlug, resolveToken(slug.value))
    page.value = res?.data || null
  } catch (e: any) {
    if (isForbidden(e)) {
      denied.value = true
      deniedKind.value = classifyDenial(e)
      return
    }
    // 任务179/A90 返工 P1-B：页面不存在（404）不是权限问题——单独提示，
    // 目录与总览仍可用，不该把整页打成拒绝态。
    const status = e?.response?.status ?? e?.status ?? e?.code
    if (status === 404) {
      pageMissing.value = true
      page.value = null
      return
    }
    page.value = null
  }
}

async function openPage(pageSlug: string) {
  if (!slug.value || !pageSlug) return
  await router.push({
    name: 'portalPage',
    params: { slug: slug.value, pageSlug },
    query: route.query.token ? { token: route.query.token } : {},
  })
}

async function runSearch() {
  const q = query.value.trim()
  if (!slug.value || !q) {
    searchHits.value = []
    return
  }
  try {
    const res = await searchPortal(slug.value, q, resolveToken(slug.value))
    searchHits.value = res?.data || []
  } catch {
    searchHits.value = []
  }
}

onMounted(async () => {
  await loadMeta()
  if (!denied.value && activeSlug.value) await loadPage(activeSlug.value)
})

watch(
  () => [route.params.slug, route.params.pageSlug, route.query.token],
  async ([nextSlug, nextPage, nextToken], [prevSlug, prevPage, prevToken]) => {
    // 任务179/A90 返工 P2-1：令牌变化也要重新取数据——切令牌后目录与正文
    // 可能落在不同的可见集合里；只比 slug 会让页面停留在上一份令牌的结果上。
    if (nextSlug !== prevSlug || nextToken !== prevToken) {
      await loadMeta()
    }
    if (!denied.value && (nextPage !== prevPage || nextToken !== prevToken) && nextPage) {
      await loadPage(String(nextPage))
    }
  },
)
</script>

<style scoped lang="less">
.portal-view {
  min-height: 100vh;
  padding: 24px;
  background: var(--td-bg-color-page);

  &__loading {
    max-width: 1200px;
    margin: 0 auto;
  }

  &__header {
    margin-bottom: 20px;
    padding-bottom: 16px;
    border-bottom: 1px solid var(--td-component-stroke);
  }

  &__title {
    margin: 0;
    font-size: var(--app-text-2xl);
    font-weight: 600;
  }

  &__description {
    margin: 6px 0 0;
    color: var(--td-text-color-secondary);
    font-size: var(--app-text-base);
  }

  &__body {
    display: flex;
    gap: 24px;
    align-items: flex-start;
  }

  &__catalog {
    flex: 0 0 260px;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }

  &__section-label {
    margin: 0 0 6px;
    color: var(--td-text-color-placeholder);
    font-size: var(--app-text-xs);
  }

  &__tree {
    display: flex;
    flex-direction: column;
  }

  &__page {
    flex: 1;
    min-width: 0;
    padding: 20px;
    border-radius: var(--app-radius-lg);
    background: var(--td-bg-color-container);
  }

  &__empty {
    margin: 0;
    color: var(--td-text-color-placeholder);
  }

  &__denied {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 10px;
    padding: 80px 24px;
    text-align: center;
    color: var(--td-text-color-placeholder);

    .t-icon {
      color: var(--td-warning-color);
    }
  }

  &__denied-title {
    margin: 0;
    font-size: var(--app-text-xl);
    color: var(--td-text-color-primary);
  }

  &__denied-hint {
    margin: 0;
    font-size: var(--app-text-sm);
  }
}

.portal-node {
  display: block;
  width: 100%;
  padding: 6px 8px;
  border: 0;
  border-radius: var(--app-radius-sm);
  background: transparent;
  color: var(--td-text-color-primary);
  font-size: var(--app-text-sm);
  text-align: left;
  cursor: pointer;

  &:hover {
    background: var(--td-bg-color-container-hover);
  }

  &.is-active {
    background: var(--td-brand-color-light);
    color: var(--td-brand-color);
  }
}

.portal-hit {
  display: flex;
  flex-direction: column;
  gap: 2px;
  width: 100%;
  padding: 8px;
  border: 0;
  border-radius: var(--app-radius-sm);
  background: transparent;
  text-align: left;
  cursor: pointer;

  &:hover {
    background: var(--td-bg-color-container-hover);
  }

  &__title {
    font-size: var(--app-text-sm);
    color: var(--td-text-color-primary);
  }

  &__snippet {
    font-size: var(--app-text-xs);
    color: var(--td-text-color-placeholder);
  }
}

.portal-page {
  &__title {
    margin: 0 0 4px;
    font-size: var(--app-text-xl);
    font-weight: 600;
  }

  &__category {
    margin: 0 0 12px;
    color: var(--td-text-color-placeholder);
    font-size: var(--app-text-sm);
  }

  &__content {
    font-size: var(--app-text-base);
    line-height: 1.8;
    white-space: pre-wrap;
    word-break: break-word;
  }

  &__backlinks {
    margin-top: 24px;
    padding-top: 16px;
    border-top: 1px solid var(--td-component-stroke);
  }

  &__backlinks-title {
    margin: 0 0 8px;
    font-size: var(--app-text-sm);
    color: var(--td-text-color-secondary);
  }

  &__backlink {
    display: inline-block;
    margin: 0 8px 8px 0;
    padding: 2px 8px;
    border: 0;
    border-radius: var(--app-radius-sm);
    background: var(--td-bg-color-secondarycontainer);
    color: var(--td-text-color-primary);
    font-size: var(--app-text-sm);
    cursor: pointer;

    &:hover {
      background: var(--td-bg-color-container-hover);
    }
  }
}
</style>
