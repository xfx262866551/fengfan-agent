<template>
  <div class="external-db-result">
    <div class="external-db-card">
      <div class="external-db-card__header">
        <span class="external-db-card__badge">{{ externalDbCopy.badge }}</span>
        <span v-if="dataSourceName" class="external-db-card__source" :title="dataSourceName">
          {{ dataSourceName }}
        </span>
        <t-tag size="small" theme="primary" variant="light" class="external-db-card__count">
          {{ externalDbCopy.rowCountLabel }}: {{ displayRowCount }} {{ externalDbCopy.rowCountUnit }}
        </t-tag>
        <t-tag v-if="isTruncated" size="small" theme="warning" variant="light">
          {{ externalDbCopy.truncatedHint }}
        </t-tag>
      </div>

      <div v-if="tables.length > 0 || sqlDigest" class="external-db-card__meta">
        <span v-if="tables.length > 0" class="external-db-card__meta-item">
          {{ externalDbCopy.tablesLabel }}: <strong>{{ tables.join(', ') }}</strong>
        </span>
        <span v-if="sqlDigest" class="external-db-card__meta-item">
          {{ externalDbCopy.sqlDigestLabel }}:
          <code class="external-db-card__digest">{{ sqlDigest }}</code>
        </span>
      </div>

      <div v-if="columns.length > 0 && previewRows.length > 0" class="external-db-card__table-wrap">
        <table class="external-db-card__table">
          <thead>
            <tr>
              <th v-for="col in columns" :key="col">{{ col }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(row, rowIdx) in previewRows" :key="rowIdx">
              <td v-for="(_, colIdx) in columns" :key="colIdx">
                {{ formatCell(row[colIdx]) }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-else-if="columns.length > 0 || displayRowCount === 0" class="external-db-card__empty">
        {{ externalDbCopy.emptyRows }}
      </div>

      <div v-if="hasMoreRows || canOpenInCanvas" class="external-db-card__footer">
        <span v-if="hasMoreRows" class="external-db-card__hint">
          {{ previewHintText }}
        </span>
        <t-button
          v-if="canOpenInCanvas"
          size="small"
          theme="primary"
          variant="outline"
          class="external-db-card__btn-canvas"
          @click="handleOpenInCanvas"
        >
          {{ externalDbCopy.openPivotCanvas }}
        </t-button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ExternalDBQueryData } from '@/types/tool-results'
import { useChatCanvasStore } from '@/stores/chatCanvas'
import { getEnterpriseCopy } from '@/i18n/enterpriseOverrides'
import { buildExternalDBPayload } from '@/utils/canvasHistoryRestore'

// 任务141/A69：数据中台问数（query_external_db）专属结果卡片。
// 展示数据源 badge、命中白名单表、行数/截断提示、前几行表格轻量预览、SQL 审计指纹摘要，
// 并支持一键打开右侧画布透视表（共享 buildExternalDBPayload 契约）。

const PREVIEW_ROW_LIMIT = 5

const props = defineProps<{
  data: ExternalDBQueryData | Record<string, unknown>
}>()

const { locale } = useI18n()
const canvas = useChatCanvasStore()
const externalDbCopy = computed(() => getEnterpriseCopy(locale.value).externalDb)

const record = computed(() => (props.data || {}) as ExternalDBQueryData)

const dataSourceName = computed(() => String(record.value.data_source_name || '').trim())
const tables = computed(() =>
  Array.isArray(record.value.tables)
    ? record.value.tables.map((item) => String(item || '').trim()).filter(Boolean)
    : [],
)
const sqlDigest = computed(() => String(record.value.sql_digest || '').trim())
const columns = computed(() =>
  Array.isArray(record.value.columns) ? record.value.columns.map(String) : [],
)
const allRows = computed(() =>
  Array.isArray(record.value.rows)
    ? record.value.rows.map((r) => (Array.isArray(r) ? r : []))
    : [],
)
const previewRows = computed(() => allRows.value.slice(0, PREVIEW_ROW_LIMIT))
const displayRowCount = computed(() => {
  const count = Number(record.value.row_count)
  if (Number.isFinite(count) && count >= 0) return count
  return allRows.value.length
})
const isTruncated = computed(() => Boolean(record.value.truncated))
const hasMoreRows = computed(
  () => allRows.value.length > PREVIEW_ROW_LIMIT || displayRowCount.value > previewRows.value.length,
)
const previewHintText = computed(() =>
  externalDbCopy.value.previewHint
    .replace('{count}', String(previewRows.value.length))
    .replace('{total}', String(Math.max(displayRowCount.value, allRows.value.length))),
)

const canvasPayload = computed(() => buildExternalDBPayload(props.data))
const canOpenInCanvas = computed(() => Boolean(canvasPayload.value))

function formatCell(cell: unknown): string {
  if (cell === null || cell === undefined) return ''
  return String(cell)
}

function handleOpenInCanvas() {
  const payload = canvasPayload.value
  if (!payload) return
  canvas.openWith({
    kind: payload.kind,
    title: payload.title,
    data: payload.data,
    dataView: payload.dataView,
  })
}
</script>

<style lang="less" scoped>
.external-db-result {
  margin: 6px 0;
  min-width: 0;
}

.external-db-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px 14px;
  border-radius: var(--app-radius-md);
  border: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-secondarycontainer);
}

.external-db-card__header {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.external-db-card__badge {
  display: inline-flex;
  align-items: center;
  padding: 2px 8px;
  border-radius: var(--app-radius-lg);
  font-size: var(--app-text-xs);
  font-weight: 600;
  color: var(--td-brand-color);
  background: var(--td-brand-color-light);
}

.external-db-card__source {
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
  max-width: 240px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.external-db-card__meta {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.external-db-card__digest {
  padding: 1px 6px;
  border-radius: var(--app-radius-xs);
  background: var(--td-bg-color-container);
  border: 1px solid var(--td-component-stroke);
  font-family: var(--td-font-family-code, monospace);
  font-size: var(--app-text-xs);
  color: var(--td-text-color-primary);
}

.external-db-card__table-wrap {
  width: 100%;
  overflow-x: auto;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-container);
}

.external-db-card__table {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-primary);

  th,
  td {
    padding: 6px 10px;
    text-align: left;
    border-bottom: 1px solid var(--td-component-stroke);
    white-space: nowrap;
  }

  th {
    font-weight: 600;
    color: var(--td-text-color-secondary);
    background: var(--td-bg-color-secondarycontainer);
  }

  tbody tr:last-child td {
    border-bottom: 0;
  }
}

.external-db-card__empty {
  padding: 8px 10px;
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-container);
  border: 1px dashed var(--td-component-stroke);
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.external-db-card__footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.external-db-card__hint {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}
</style>
