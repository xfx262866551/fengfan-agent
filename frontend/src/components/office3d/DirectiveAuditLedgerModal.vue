<template>
  <t-dialog
    :visible="visible"
    :header="t('officeCollaboration.ledger.title')"
    width="980px"
    :footer="false"
    @close="emit('update:visible', false)"
  >
    <div class="ledger">
      <p class="ledger__desc">{{ t('officeCollaboration.ledger.description') }}</p>

      <!-- 多条件检索 -->
      <t-form label-align="top" class="ledger__filters">
        <div class="ledger__filter-row">
          <t-form-item :label="t('officeCollaboration.ledger.sender')">
            <t-select
              v-model="filters.sender_user_id"
              filterable
              clearable
              :placeholder="ui.ledger.allSendersPlaceholder"
            >
              <t-option
                v-for="opt in memberOptions"
                :key="`s-${opt.value}`"
                :value="opt.value"
                :label="opt.label"
              />
            </t-select>
          </t-form-item>
          <t-form-item :label="t('officeCollaboration.ledger.target')">
            <t-select
              v-model="filters.target_user_id"
              filterable
              clearable
              :placeholder="ui.ledger.allTargetsPlaceholder"
            >
              <t-option
                v-for="opt in memberOptions"
                :key="`t-${opt.value}`"
                :value="opt.value"
                :label="opt.label"
              />
            </t-select>
          </t-form-item>
          <t-form-item :label="t('officeCollaboration.ledger.type')">
            <t-select v-model="filters.directive_type" clearable>
              <t-option
                v-for="type in DIRECTIVE_TYPES"
                :key="type"
                :value="type"
                :label="t(`officeCollaboration.drawer.types.${type}`)"
              />
            </t-select>
          </t-form-item>
          <t-form-item :label="t('officeCollaboration.ledger.status')">
            <t-select v-model="filters.status" clearable>
              <t-option
                v-for="status in DIRECTIVE_STATUSES"
                :key="status"
                :value="status"
                :label="t(`officeCollaboration.drawer.statusLabels.${status}`)"
              />
            </t-select>
          </t-form-item>
        </div>
        <div class="ledger__filter-row">
          <t-form-item :label="t('officeCollaboration.ledger.since')">
            <t-date-picker
              v-model="sinceDate"
              clearable
              allow-input
              format="YYYY-MM-DD"
            />
          </t-form-item>
          <t-form-item :label="t('officeCollaboration.ledger.until')">
            <t-date-picker
              v-model="untilDate"
              clearable
              allow-input
              format="YYYY-MM-DD"
            />
          </t-form-item>
          <div class="ledger__filter-actions">
            <t-button theme="primary" size="small" :loading="loading" @click="search">
              {{ t('officeCollaboration.ledger.search') }}
            </t-button>
            <t-button size="small" variant="outline" @click="reset">
              {{ t('officeCollaboration.ledger.reset') }}
            </t-button>
          </div>
        </div>
      </t-form>

      <!-- 导出：CSV 公式注入中和在服务层完成，前端只负责触发下载 -->
      <div class="ledger__toolbar">
        <span class="ledger__total">
          {{ t('officeCollaboration.ledger.total', { total }) }}
        </span>
        <span class="ledger__hint">{{ t('officeCollaboration.ledger.exportHint') }}</span>
        <t-button
          size="small"
          variant="outline"
          :loading="exporting === 'csv'"
          :disabled="exporting !== null"
          @click="exportAs('csv')"
        >
          {{ t('officeCollaboration.ledger.exportCsv') }}
        </t-button>
        <t-button
          size="small"
          variant="outline"
          :loading="exporting === 'jsonl'"
          :disabled="exporting !== null"
          @click="exportAs('jsonl')"
        >
          {{ t('officeCollaboration.ledger.exportJsonl') }}
        </t-button>
      </div>

      <t-table
        row-key="id"
        :data="rows"
        :columns="columns"
        :loading="loading"
        size="small"
        table-layout="auto"
        :max-height="420"
      >
        <template #sender_user_id="{ row }">
          {{ resolveDisplayName(row.sender_user_id) }}
        </template>
        <template #target_user_id="{ row }">
          {{
            row.target_kind && row.target_kind !== 'human'
              ? `[AI] ${resolveDisplayName(row.target_user_id || row.target_entity_id || row.target_kind, true)}`
              : resolveDisplayName(row.target_user_id, false)
          }}
        </template>
        <template #directive_type="{ row }">
          {{ t(`officeCollaboration.drawer.types.${row.directive_type}`) }}
        </template>
        <template #status="{ row }">
          <t-tag size="small" variant="light" :theme="statusTheme(row.status)">
            {{ t(`officeCollaboration.drawer.statusLabels.${row.status}`) }}
          </t-tag>
        </template>
        <template #sent_at="{ row }">{{ formatTime(row.sent_at) }}</template>
      </t-table>

      <p v-if="!loading && !rows.length" class="ledger__empty">
        {{ t('officeCollaboration.ledger.empty') }}
      </p>
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { fmtOfficeUi, getOfficeUiCopy } from '@/i18n/officeUiCopy'
import { MessagePlugin } from 'tdesign-vue-next'

import {
  exportDirectivesBlob,
  type DirectiveListQuery,
  type DirectiveStatus,
  type DirectiveType,
  type SupervisorDirective,
} from '@/api/officeCollaboration'
import { listCompanyMembers, type CompanyMember } from '@/api/organization/departments'
import { useOfficeCollaborationStore } from '@/stores/officeCollaboration'

// 任务183/A94（R8.1 第 3 块 / R6.4）：指令追溯台账。
//
// 两件事必须说清楚：
//   1. **台账只读**：本组件没有任何删除/修改按钮，后端也没有对应路由。
//   2. **导出安全**：CSV 走服务端 SanitizeCSVCell 中和公式注入字符；
//      浏览器用带 Bearer / X-Tenant-ID 的 fetch 拉取 Blob，校验 HTTP 状态后
//      创建 object URL 下载，并在延迟后撤销，绝不把鉴权 API 地址直接绑定到下载链接。

const props = defineProps<{
  visible: boolean
  tenantId: number
  /** 从抽屉带入的收件人过滤（可选）。 */
  presetTargetUserId?: string
}>()

const emit = defineEmits<{
  (e: 'update:visible', value: boolean): void
}>()

const { t, locale } = useI18n()
const ui = computed(() => getOfficeUiCopy(locale.value))
const store = useOfficeCollaborationStore()

const DIRECTIVE_TYPES: DirectiveType[] = ['instruct', 'urge', 'assign', 'feedback']
const DIRECTIVE_STATUSES: DirectiveStatus[] = ['sent', 'delivered', 'read', 'replied', 'completed', 'pending_confirmation', 'executing', 'failed']

const filters = reactive({
  sender_user_id: '',
  target_user_id: '',
  directive_type: '' as DirectiveType | '',
  status: '' as DirectiveStatus | '',
})
const sinceDate = ref('')
const untilDate = ref('')

const rows = ref<SupervisorDirective[]>([])
const total = ref(0)
const loading = ref(false)
const exporting = ref<'csv' | 'jsonl' | null>(null)
const extraMembers = ref<CompanyMember[]>([])

const memberNameMap = computed(() => {
  const map = new Map<string, string>()
  for (const cm of extraMembers.value) {
    if (cm.user_id && cm.username) {
      map.set(
        cm.user_id,
        cm.department_name ? `${cm.username} · ${cm.department_name}` : cm.username,
      )
    }
  }
  for (const item of store.items) {
    if (item.user_id) {
      map.set(
        item.user_id,
        item.dept_name ? `${item.user_name} · ${item.dept_name}` : item.user_name,
      )
    }
    if (item.ai_entity_id) {
      map.set(
        item.ai_entity_id,
        item.dept_name ? `${item.user_name} · ${item.dept_name}` : item.user_name,
      )
    }
  }
  return map
})

const memberOptions = computed(() => {
  const seen = new Set<string>()
  const opts: Array<{ value: string; label: string }> = []
  for (const m of store.items) {
    if (!m.user_id || seen.has(m.user_id)) continue
    seen.add(m.user_id)
    opts.push({
      value: m.user_id,
      label: `${m.user_name}${m.dept_name ? `（${m.dept_name}）` : ''}${(m.seat_kind ?? 'human') !== 'human' ? ' · AI' : ''}`,
    })
  }
  for (const cm of extraMembers.value) {
    if (!cm.user_id || seen.has(cm.user_id)) continue
    seen.add(cm.user_id)
    opts.push({
      value: cm.user_id,
      label: `${cm.username || cm.email || cm.user_id}${cm.department_name ? `（${cm.department_name}）` : ''}`,
    })
  }
  return opts
})

function resolveDisplayName(id: string | undefined, isAI = false): string {
  if (!id) return '—'
  const direct = memberNameMap.value.get(id)
  if (direct) return direct
  const stripped = id.replace(/^(ai_agent|ai_automation|ai-agent|ai-automation):/, '')
  const byStripped = memberNameMap.value.get(stripped)
  if (byStripped) return byStripped
  if (/^[0-9a-f]{8}-[0-9a-f-]{27}$/i.test(stripped)) {
    return isAI
      ? fmtOfficeUi(ui.value.ledger.historicalAISeat, { id: stripped.slice(0, 6) })
      : fmtOfficeUi(ui.value.ledger.historicalMember, { id: stripped.slice(0, 6) })
  }
  return id
}

const columns = computed(() => [
  { colKey: 'sent_at', title: t('officeCollaboration.ledger.columns.sentAt'), width: 132 },
  { colKey: 'sender_user_id', title: t('officeCollaboration.ledger.columns.sender'), width: 130 },
  { colKey: 'target_user_id', title: t('officeCollaboration.ledger.columns.target'), width: 130 },
  { colKey: 'directive_type', title: t('officeCollaboration.ledger.columns.type'), width: 110 },
  { colKey: 'status', title: t('officeCollaboration.ledger.columns.status'), width: 100 },
  { colKey: 'title', title: t('officeCollaboration.ledger.columns.title'), ellipsis: true },
])

/** 把日期（YYYY-MM-DD）转成后端要的 RFC3339。 */
function toRfc3339(date: string, endOfDay: boolean): string {
  if (!date) return ''
  const iso = endOfDay ? `${date}T23:59:59` : `${date}T00:00:00`
  const parsed = new Date(iso)
  return Number.isFinite(parsed.getTime()) ? parsed.toISOString() : ''
}

function parseAITargetFilter(raw: string): {
  target_user_id?: string
  target_kind?: 'ai_agent' | 'ai_automation'
  target_entity_id?: string
} {
  const trimmed = (raw || '').trim()
  if (!trimmed) return {}
  const m = trimmed.match(/^(?:ai:)?(ai_agent|ai_automation|ai-agent|ai-automation):(.+)$/)
  if (m) {
    const kind = m[1]!.replace('-', '_') as 'ai_agent' | 'ai_automation'
    return { target_kind: kind, target_entity_id: m[2]!.trim() }
  }
  return { target_user_id: trimmed }
}

function currentQuery(includeLimit = true): DirectiveListQuery {
  const parsedTarget = parseAITargetFilter(filters.target_user_id)
  return {
    sender_user_id: filters.sender_user_id || undefined,
    ...parsedTarget,
    directive_type: filters.directive_type || undefined,
    status: filters.status || undefined,
    since: toRfc3339(sinceDate.value, false) || undefined,
    until: toRfc3339(untilDate.value, true) || undefined,
    ...(includeLimit ? { limit: 200 } : {}),
  }
}

async function search() {
  loading.value = true
  try {
    const result = await store.searchDirectives(props.tenantId, currentQuery())
    rows.value = result.items
    total.value = result.total
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('officeCollaboration.ledger.empty'))
  } finally {
    loading.value = false
  }
}

function reset() {
  filters.sender_user_id = ''
  filters.target_user_id = ''
  filters.directive_type = ''
  filters.status = ''
  sinceDate.value = ''
  untilDate.value = ''
  void search()
}

/** 拉取受鉴权保护的 Blob，再通过 object URL 触发下载并延迟释放。 */
async function exportAs(format: 'csv' | 'jsonl') {
  if (exporting.value) return
  exporting.value = format
  let objectUrl = ''
  try {
    const blob = await exportDirectivesBlob(props.tenantId, format, currentQuery(false))
    objectUrl = URL.createObjectURL(blob)
    const anchor = document.createElement('a')
    anchor.href = objectUrl
    anchor.download = `directives.${format}`
    anchor.rel = 'noopener'
    document.body.appendChild(anchor)
    try {
      anchor.click()
    } finally {
      anchor.remove()
    }
    MessagePlugin.success(t('officeCollaboration.ledger.exported'))
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('officeCollaboration.ledger.exportFailed'))
  } finally {
    if (objectUrl) {
      window.setTimeout(() => URL.revokeObjectURL(objectUrl), 1000)
    }
    exporting.value = null
  }
}

function statusTheme(status: string) {
  if (status === 'completed') return 'success'
  if (status === 'replied' || status === 'executing') return 'primary'
  if (status === 'read' || status === 'pending_confirmation') return 'warning'
  if (status === 'failed') return 'danger'
  return 'default'
}

function formatTime(iso: string): string {
  const parsed = Date.parse(iso)
  if (!Number.isFinite(parsed)) return ''
  const date = new Date(parsed)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`
}

watch(
  () => props.visible,
  (visible) => {
    if (!visible) return
    filters.target_user_id = props.presetTargetUserId || ''
    listCompanyMembers()
      .then((res) => {
        extraMembers.value = Array.isArray(res?.members) ? res.members : []
      })
      .catch(() => {
        extraMembers.value = []
      })
    void search()
  },
  { immediate: true },
)
</script>

<style scoped>
.ledger {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.ledger__desc {
  margin: 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.ledger__filters {
  padding: 14px 16px 2px;
  border-radius: var(--app-radius-xl);
  border: 1.5px solid #fff9f0;
  background: var(--app-clay-card);
  box-shadow: var(--app-clay-pill-shadow);
}

.ledger__filter-row {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 0 12px;
}

.ledger__filter-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  padding-bottom: 16px;
}

.ledger__toolbar {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  padding: 10px 14px;
  border-radius: var(--app-radius-xl);
  border: 1.5px solid #fff9f0;
  background: var(--app-clay-card);
  box-shadow: var(--app-clay-pill-shadow);
}

.ledger__total {
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.ledger__hint {
  flex: 1;
  min-width: 160px;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.ledger__empty {
  margin: 24px 0;
  text-align: center;
  font-size: var(--app-text-md);
  color: var(--td-text-color-placeholder);
}

@media (max-width: 1280px) {
  .ledger__filter-row {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
