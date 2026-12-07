<template>
  <div class="search-results">
    <!-- Task 224 / A130: Agentic RAG decomposed sub-queries & 1-hop corrective search badge -->
    <div v-if="hasAgenticRagMeta" class="agentic-rag-meta">
      <div v-if="agenticSubQueries.length > 0" class="agentic-rag-meta__queries">
        <span class="agentic-rag-meta__label">{{ $t('agenticRag.subQueriesLabel') }}:</span>
        <span
          v-for="(sq, idx) in agenticSubQueries"
          :key="`${idx}-${sq}`"
          class="agentic-rag-chip"
        >
          {{ sq }}
        </span>
      </div>
      <div v-if="agenticCorrectiveHop" class="agentic-rag-meta__corrective">
        <span class="agentic-rag-badge">
          {{ $t('agenticRag.correctiveHopBadge') }}
        </span>
        <span v-if="agenticCorrectiveQuery" class="agentic-rag-meta__query">
          {{ agenticCorrectiveQuery }}
        </span>
      </div>
    </div>

    <!-- Search Results List (chunks merged per document) -->
    <div v-if="groupedResults.length > 0" class="results-list">
      <ResultRow
        v-for="(group, idx) in groupedResults"
        :key="group.key"
        :index="idx + 1"
        :title="group.title"
        :meta="$t('agentStream.grepResults.chunkHits', { count: group.chunks.length })"
        :popup-key="group.knowledge_id"
        :chunks="group.chunks"
        :chunk-id="group.chunks.length === 1 ? group.chunks[0].chunk_id : undefined"
        :knowledge-id="group.knowledge_id"
        :highlight="highlightQuery"
      />
    </div>

    <!-- Empty State -->
    <div v-else class="empty-state">
      {{ $t('chat.noSearchResults') }}
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import type { SearchResultsData, SearchResultItem, RelevanceLevel } from '@/types/tool-results';
import { getMatchTypeIcon } from '@/utils/tool-icons';
import ResultRow from './ResultRow.vue';
import { useI18n } from 'vue-i18n';

const props = defineProps<{
  data: SearchResultsData;
  arguments?: Record<string, any> | string;
}>();

const { t } = useI18n();

const results = computed(() => props.data.results || []);
const kbCounts = computed(() => props.data.kb_counts);
const agenticSubQueries = computed(() =>
  Array.isArray(props.data.agentic_rag?.sub_queries)
    ? props.data.agentic_rag!.sub_queries!.map((q) => String(q).trim()).filter(Boolean)
    : [],
);
const agenticCorrectiveHop = computed(() => Boolean(props.data.agentic_rag?.corrective_hop));
const agenticCorrectiveQuery = computed(() =>
  typeof props.data.agentic_rag?.corrective_query === 'string'
    ? props.data.agentic_rag.corrective_query.trim()
    : '',
);
const hasAgenticRagMeta = computed(
  () => agenticSubQueries.value.length > 0 || agenticCorrectiveHop.value,
);

interface GroupedResult {
  key: string;
  knowledge_id: string;
  title: string;
  chunks: { content: string; chunk_id: string; knowledge_id: string }[];
}

// Hybrid retrieval can return several chunks from the same document; collapse
// them into one row so the same file is not listed repeatedly. FAQ entries are
// the exception: they all share the owning document's title, so each entry is
// kept as its own row labelled by its standard question to stay distinguishable.
const groupedResults = computed<GroupedResult[]>(() => {
  const map = new Map<string, GroupedResult>();
  const order: string[] = [];
  for (const r of results.value) {
    const faqQuestion = r.faq_standard_question?.trim();
    const isFaq = !!faqQuestion;
    const key = isFaq ? r.chunk_id : r.knowledge_id || r.chunk_id;
    if (!map.has(key)) {
      map.set(key, {
        key,
        knowledge_id: r.knowledge_id,
        title: (isFaq ? faqQuestion : r.knowledge_title) || r.knowledge_title,
        chunks: [],
      });
      order.push(key);
    }
    map.get(key)!.chunks.push({
      content: r.content,
      chunk_id: r.chunk_id,
      knowledge_id: r.knowledge_id,
    });
  }
  return order.map((k) => map.get(k)!);
});

// Parse arguments if it's a string
const parsedArguments = computed(() => {
  const args = props.arguments;
  if (!args) return null;
  
  // If it's already an object, return it
  if (typeof args === 'object' && !Array.isArray(args)) {
    return args;
  }
  
  // If it's a string, try to parse it
  if (typeof args === 'string') {
    try {
      return JSON.parse(args);
    } catch (e) {
      console.warn('Failed to parse arguments:', e);
      return null;
    }
  }
  
  return null;
});

// Highlight terms for the content popup: the natural-language query plus any
// explicit sub-queries passed to the search tool.
const highlightQuery = computed(() => {
  const parts: string[] = [];
  const args = parsedArguments.value;
  if (args && typeof args === 'object') {
    if (typeof args.query === 'string') parts.push(args.query);
    if (Array.isArray(args.queries)) {
      parts.push(...args.queries.filter((q: unknown): q is string => typeof q === 'string'));
    }
  }
  if (parts.length === 0 && props.data.query) parts.push(props.data.query);
  if (agenticSubQueries.value.length > 0) parts.push(...agenticSubQueries.value);
  if (agenticCorrectiveQuery.value) parts.push(agenticCorrectiveQuery.value);
  return parts.join(' ');
});

// Check if there are search parameters to display (excluding query parameters which are in title)
const hasSearchParams = computed(() => {
  const args = parsedArguments.value;
  if (!args || typeof args !== 'object') return false;
  
  return !!(
    (Array.isArray(args.knowledge_base_ids) && args.knowledge_base_ids.length > 0) ||
    args.top_k || args.vector_threshold || args.keyword_threshold || args.min_score);
});

const hasOtherParams = computed(() => {
  const args = parsedArguments.value;
  if (!args || typeof args !== 'object') return false;
  return !!(args.top_k || args.vector_threshold || args.keyword_threshold || args.min_score);
});


const getRelevanceClass = (level: RelevanceLevel): string => {
  const classMap: Record<RelevanceLevel, string> = {
    'High Relevance': 'high',
    'Medium Relevance': 'medium',
    'Low Relevance': 'low',
    'Weak Relevance': 'weak',
  };
  return classMap[level] || 'weak';
};

const getRelevanceLabel = (level: RelevanceLevel): string => {
  const labelMap: Record<RelevanceLevel, string> = {
    'High Relevance': t('chat.relevanceHigh'),
    'Medium Relevance': t('chat.relevanceMedium'),
    'Low Relevance': t('chat.relevanceLow'),
    'Weak Relevance': t('chat.relevanceWeak'),
  };
  return labelMap[level] || level;
};
</script>

<style lang="less" scoped>
@import './tool-results.less';

.search-results {
  display: flex;
  flex-direction: column;
  padding: 0 0 0 12px;
  gap: 3px;
}

.results-list {
  display: flex;
  flex-direction: column;
  gap: 3px;
  max-height: 200px;
  overflow-y: auto;
}

.agentic-rag-meta {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 4px 0 6px;
}

.agentic-rag-meta__queries,
.agentic-rag-meta__corrective {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.agentic-rag-meta__label {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.agentic-rag-chip {
  display: inline-flex;
  align-items: center;
  padding: 1px 7px;
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-primary);
  font-size: var(--app-text-xs);
}

.agentic-rag-badge {
  display: inline-flex;
  align-items: center;
  padding: 1px 7px;
  border-radius: var(--app-radius-pill);
  background: color-mix(in srgb, var(--td-brand-color) 12%, transparent);
  color: var(--td-brand-color);
  font-size: var(--app-text-xs);
  font-weight: 500;
}

.agentic-rag-meta__query {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}
</style>


