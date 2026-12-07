<template>
  <t-drawer
    :visible="visible"
    :header="copy.runDrawer.header"
    size="520px"
    :footer="false"
    @close="$emit('close')"
  >
    <div class="wf-run-drawer">
      <t-tabs v-model="activeTab" size="medium">
        <t-tab-panel value="run" :label="copy.runDrawer.tabRun">
          <div class="wf-run-section">
            <div class="wf-section-title">{{ copy.runDrawer.inputTitle }}</div>
            <div v-if="inputFields.length > 0" class="wf-input-grid">
              <div v-for="field in inputFields" :key="field.key" class="wf-field">
                <label class="wf-label">{{ field.label || field.key }} ({{ field.key }})</label>
                <t-input
                  v-model="formInputs[field.key]"
                  :placeholder="field.label || field.key"
                />
              </div>
            </div>
            <div v-else class="wf-field">
              <label class="wf-label">{{ copy.runDrawer.jsonInputLabel }}</label>
              <t-textarea
                v-model="rawJsonInput"
                :autosize="{ minRows: 3, maxRows: 6 }"
                placeholder='{"query": "summary"}'
              />
            </div>

            <div v-if="!canRunWorkflow" class="wf-readonly-hint">
              {{ copy.runDrawer.readOnlyHint }}
            </div>
            <div class="wf-run-actions">
              <t-button
                theme="primary"
                :loading="starting"
                :disabled="!workflowId || !canRunWorkflow"
                @click="handleStartRun"
              >
                <template #icon><t-icon name="play" /></template>
                {{ copy.runDrawer.startBtn }}
              </t-button>
              <t-button
                v-if="currentRun && isActiveRun(currentRun.status)"
                theme="danger"
                variant="outline"
                :disabled="!canCancelCurrentRun"
                @click="handleCancel"
              >
                {{ copy.runDrawer.cancelBtn }}
              </t-button>
            </div>
          </div>

          <div v-if="currentRun" class="wf-run-section">
            <div class="wf-run-banner" :class="`banner-${currentRun.status}`">
              <div>
                <div class="wf-banner-status">{{ copy.runDrawer.statusPrefix }}{{ statusLabel(currentRun.status) }}</div>
                <div class="wf-banner-id">Run ID: {{ currentRun.id }}</div>
              </div>
              <t-tag size="small" :theme="statusTheme(currentRun.status)">
                v{{ currentRun.workflow_version }}
              </t-tag>
            </div>

            <div v-if="currentRun.error_message" class="wf-error-box">
              {{ currentRun.error_message }}
            </div>

            <!-- Inline Human Approval Card -->
            <div
              v-for="node in pendingApprovalNodes"
              :key="node.node_id"
              class="wf-approval-card"
            >
              <div class="wf-approval-head">
                <t-icon name="user-checked" size="16px" />
                <span>{{ node.input?.title || node.node_label || copy.runDrawer.approvalFallbackTitle }}</span>
              </div>
              <div class="wf-approval-prompt">{{ node.input?.prompt || copy.runDrawer.approvalFallbackPrompt }}</div>
              <div v-if="node.input?.summary" class="wf-approval-summary">
                {{ node.input.summary }}
              </div>
              <div v-if="isSelfApprovalBlocked" class="wf-readonly-hint">
                {{ copy.runDrawer.selfApprovalBlockedHint }}
              </div>
              <t-input
                v-model="approvalComments[node.node_id]"
                size="small"
                :disabled="isApprovalDisabled"
                :placeholder="copy.runDrawer.commentPlaceholder"
              />
              <div class="wf-approval-btns">
                <t-button
                  theme="primary"
                  size="small"
                  :disabled="isApprovalDisabled"
                  :loading="resolvingNodeId === node.node_id"
                  @click="handleApprove(node.node_id)"
                >
                  {{ copy.runDrawer.approveBtn }}
                </t-button>
                <t-button
                  theme="danger"
                  variant="outline"
                  size="small"
                  :disabled="isApprovalDisabled"
                  :loading="resolvingNodeId === node.node_id"
                  @click="handleReject(node.node_id)"
                >
                  {{ copy.runDrawer.rejectBtn }}
                </t-button>
              </div>
            </div>

            <div class="wf-section-title">{{ copy.runDrawer.traceTitle }} ({{ (currentRun.nodes || []).length }})</div>
            <div class="wf-trace-list">
              <div
                v-for="n in currentRun.nodes || []"
                :key="n.node_id"
                class="wf-trace-item"
              >
                <div class="wf-trace-head">
                  <div class="wf-trace-left">
                    <span class="wf-trace-name">{{ n.node_label || n.node_id }}</span>
                    <span class="wf-trace-type">{{ n.node_type }}</span>
                  </div>
                  <div class="wf-trace-right">
                    <span v-if="n.duration_ms > 0" class="wf-trace-dur">{{ n.duration_ms }}ms</span>
                    <t-tag size="small" :theme="statusTheme(n.status)">{{ statusLabel(n.status) }}</t-tag>
                  </div>
                </div>
                <div v-if="n.error_message" class="wf-trace-err">{{ n.error_message }}</div>
                <details v-if="hasKeys(n.output)" class="wf-trace-details">
                  <summary>{{ copy.runDrawer.viewNodeJson }}</summary>
                  <pre class="wf-json-pre">{{ formatJSON(n.output) }}</pre>
                </details>
              </div>
            </div>

            <div v-if="hasKeys(currentRun.output)" class="wf-output-box">
              <div class="wf-section-title">{{ copy.runDrawer.finalOutputTitle }}</div>
              <pre class="wf-json-pre">{{ formatJSON(currentRun.output) }}</pre>
            </div>
          </div>
        </t-tab-panel>

        <t-tab-panel value="history" :label="copy.runDrawer.tabHistory">
          <div class="wf-history-head">
            <span class="wf-label">{{ copy.runDrawer.recentRuns }} ({{ historyRuns.length }})</span>
            <t-button size="small" variant="text" @click="refreshHistory">{{ copy.runDrawer.refresh }}</t-button>
          </div>
          <div v-if="historyRuns.length === 0" class="wf-empty-hist">
            {{ copy.runDrawer.emptyHistory }}
          </div>
          <div v-else class="wf-history-list">
            <button
              v-for="item in historyRuns"
              :key="item.id"
              type="button"
              class="wf-history-row"
              :class="currentRun?.id === item.id ? 'is-active' : ''"
              @click="selectHistoryRun(item.id)"
            >
              <div class="wf-history-top">
                <span class="wf-history-id">{{ item.id.slice(0, 8) }} · {{ item.trigger_type }}</span>
                <t-tag size="small" :theme="statusTheme(item.status)">{{ statusLabel(item.status) }}</t-tag>
              </div>
              <div class="wf-history-time">{{ formatTime(item.created_at) }}</div>
            </button>
          </div>
        </t-tab-panel>
      </t-tabs>
    </div>
  </t-drawer>
</template>

<script setup lang="ts">
import { computed, onUnmounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { useAuthStore } from '@/stores/auth'
import { getWorkflowStudioCopy } from '@/i18n/workflowStudioCopy'
import {
  approveWorkflowNode,
  cancelWorkflowRun,
  getWorkflowRun,
  listWorkflowRuns,
  rejectWorkflowNode,
  runWorkflow,
  streamWorkflowRun,
  type WorkflowGraph,
  type WorkflowRun,
  type WorkflowRunEvent,
} from '@/api/agentWorkflow'

const props = defineProps<{
  visible: boolean
  workflowId: string
  graph: WorkflowGraph
  selectedRunId?: string
  beforeRun?: () => Promise<string | null>
  readOnly?: boolean
}>()

const { locale } = useI18n()
const authStore = useAuthStore()
const copy = computed(() => getWorkflowStudioCopy(locale.value))

const canRunWorkflow = computed(() => authStore.hasRole('contributor') || authStore.isCompanyAdmin)
const isSelfApprovalBlocked = computed(() => {
  const run = currentRun.value
  if (!run || !authStore.currentUserId) return false
  const isManualOrTool = !run.trigger_type || run.trigger_type === 'manual' || run.trigger_type === 'agent_tool'
  return isManualOrTool && run.created_by === authStore.currentUserId
})
const isApprovalDisabled = computed(() => !canRunWorkflow.value || isSelfApprovalBlocked.value)
const canCancelCurrentRun = computed(() => {
  const run = currentRun.value
  if (!run) return false
  return authStore.hasRole('admin') || authStore.isCompanyAdmin || run.created_by === authStore.currentUserId
})

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'run-updated', run: WorkflowRun | null): void
}>()

const activeTab = ref('run')
const starting = ref(false)
const resolvingNodeId = ref('')
const currentRun = ref<WorkflowRun | null>(null)
const historyRuns = ref<WorkflowRun[]>([])
const formInputs = reactive<Record<string, string>>({})
const rawJsonInput = ref('{"query": ""}')
const approvalComments = reactive<Record<string, string>>({})

let stopStream: (() => void) | null = null

const inputFields = computed<Array<{ key: string; label?: string; default?: any }>>(() => {
  const trigger = props.graph.nodes.find((n) => n.type === 'trigger')
  return Array.isArray(trigger?.config?.input_schema) ? trigger.config.input_schema : []
})

function resetFormInputsFromSchema(fields: Array<{ key: string; label?: string; default?: any }>) {
  for (const k of Object.keys(formInputs)) {
    delete formInputs[k]
  }
  for (const f of fields) {
    if (f.key) {
      formInputs[f.key] = f.default !== undefined ? String(f.default) : ''
    }
  }
}

watch(
  inputFields,
  (fields) => {
    for (const f of fields) {
      if (f.key && formInputs[f.key] === undefined) {
        formInputs[f.key] = f.default !== undefined ? String(f.default) : ''
      }
    }
  },
  { immediate: true },
)

// 任务203/R4-#20：切换工作流或新建空白工作流时立即断开旧 SSE 订阅并清空运行态，防止跨工作流画布染色。
watch(
  () => props.workflowId,
  (nextId, prevId) => {
    if (nextId === prevId) return
    closeStream()
    currentRun.value = null
    historyRuns.value = []
    for (const k of Object.keys(approvalComments)) {
      delete approvalComments[k]
    }
    resetFormInputsFromSchema(inputFields.value)
    emit('run-updated', null)
    if (props.visible && nextId) {
      void refreshHistory()
    }
  },
)

watch(
  () => [props.visible, props.workflowId, props.selectedRunId] as const,
  ([open, wfId, targetRunId]) => {
    if (open && wfId) {
      void refreshHistory()
      if (targetRunId && currentRun.value?.id !== targetRunId) {
        void selectHistoryRun(targetRunId)
      }
    }
  },
  { immediate: true },
)

const pendingApprovalNodes = computed(() =>
  (currentRun.value?.nodes || []).filter((n) => n.status === 'waiting_approval'),
)

function closeStream() {
  if (stopStream) {
    stopStream()
    stopStream = null
  }
}

onUnmounted(() => closeStream())

function isActiveRun(status: string): boolean {
  return status === 'pending' || status === 'running' || status === 'waiting_approval'
}

function parseInputPayload(): Record<string, any> | null {
  if (inputFields.value.length > 0) {
    const out: Record<string, any> = {}
    for (const f of inputFields.value) {
      const raw = formInputs[f.key] ?? ''
      if (raw !== '' && !Number.isNaN(Number(raw)) && /^\s*-?\d+(?:\.\d+)?\s*$/.test(raw)) {
        out[f.key] = Number(raw)
      } else {
        out[f.key] = raw
      }
    }
    return out
  }
  const rawText = (rawJsonInput.value || '').trim()
  if (!rawText) return {}
  let parsed: unknown
  try {
    parsed = JSON.parse(rawText)
  } catch {
    MessagePlugin.warning(copy.value.toasts.invalidInputJson)
    return null
  }
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    MessagePlugin.warning(copy.value.toasts.invalidInputJson)
    return null
  }
  return parsed as Record<string, any>
}

function attachStream(runId: string) {
  closeStream()
  stopStream = streamWorkflowRun(runId, {
    onSnapshot(run) {
      currentRun.value = run
      emit('run-updated', run)
    },
    onEvent(evt: WorkflowRunEvent) {
      applyLiveEvent(evt)
    },
    onClose() {
      if (currentRun.value) {
        void getWorkflowRun(currentRun.value.id)
          .then((fresh) => {
            currentRun.value = fresh
            emit('run-updated', fresh)
            void refreshHistory()
          })
          .catch(() => {})
      }
    },
  })
}

function applyLiveEvent(evt: WorkflowRunEvent) {
  if (!currentRun.value || currentRun.value.id !== evt.run_id) return
  const next: WorkflowRun = {
    ...currentRun.value,
    nodes: [...(currentRun.value.nodes || [])],
  }
  if (evt.status) next.status = evt.status
  if (evt.error && evt.type.startsWith('run_')) next.error_message = evt.error
  if (evt.output && evt.type === 'run_completed') next.output = evt.output

  if (evt.node_id) {
    const idx = next.nodes!.findIndex((n) => n.node_id === evt.node_id)
    const updatedNode = {
      id: idx >= 0 ? next.nodes![idx].id : evt.node_id,
      run_id: evt.run_id,
      node_id: evt.node_id,
      node_type: (evt.node_type || (idx >= 0 ? next.nodes![idx].node_type : 'llm')) as any,
      node_label: evt.node_label || (idx >= 0 ? next.nodes![idx].node_label : evt.node_id),
      status: evt.node_status || (idx >= 0 ? next.nodes![idx].status : 'running'),
      attempt: 1,
      input: idx >= 0 ? next.nodes![idx].input : undefined,
      output: evt.output ?? (idx >= 0 ? next.nodes![idx].output : undefined),
      error_message: evt.error ?? (idx >= 0 ? next.nodes![idx].error_message : undefined),
      duration_ms: evt.duration_ms ?? (idx >= 0 ? next.nodes![idx].duration_ms : 0),
    }
    if (evt.type === 'node_waiting_approval' && evt.output) {
      updatedNode.input = evt.output
    }
    if (idx >= 0) next.nodes![idx] = updatedNode
    else next.nodes!.push(updatedNode)
  }

  currentRun.value = next
  emit('run-updated', next)
}

async function handleStartRun() {
  const payload = parseInputPayload()
  if (!payload) return
  starting.value = true
  try {
    let wfId = props.workflowId
    if (props.beforeRun) {
      const savedId = await props.beforeRun()
      if (!savedId) {
        return
      }
      wfId = savedId
    }
    if (!wfId) {
      MessagePlugin.warning(copy.value.toasts.saveFirst)
      return
    }
    const run = await runWorkflow(wfId, payload, false)
    currentRun.value = run
    emit('run-updated', run)
    attachStream(run.id)
    void refreshHistory()
  } catch (err: any) {
    MessagePlugin.error(err?.error || err?.message || copy.value.toasts.runFailed)
  } finally {
    starting.value = false
  }
}

async function handleCancel() {
  if (!currentRun.value) return
  try {
    await cancelWorkflowRun(currentRun.value.id)
    MessagePlugin.success(copy.value.toasts.cancelSent)
    const fresh = await getWorkflowRun(currentRun.value.id)
    currentRun.value = fresh
    emit('run-updated', fresh)
  } catch (err: any) {
    MessagePlugin.error(err?.error || err?.message || copy.value.toasts.actionFailed)
  }
}

async function handleApprove(nodeId: string) {
  if (!currentRun.value || isApprovalDisabled.value) return
  resolvingNodeId.value = nodeId
  try {
    const updated = await approveWorkflowNode(
      currentRun.value.id,
      nodeId,
      approvalComments[nodeId] || '',
      false,
    )
    currentRun.value = updated
    emit('run-updated', updated)
    if (updated.status === 'running') {
      attachStream(updated.id)
    }
    MessagePlugin.success(copy.value.toasts.approvedOk)
    void refreshHistory()
  } catch (err: any) {
    MessagePlugin.error(err?.error || err?.message || copy.value.toasts.actionFailed)
  } finally {
    resolvingNodeId.value = ''
  }
}

async function handleReject(nodeId: string) {
  if (!currentRun.value || isApprovalDisabled.value) return
  resolvingNodeId.value = nodeId
  try {
    const updated = await rejectWorkflowNode(
      currentRun.value.id,
      nodeId,
      approvalComments[nodeId] || copy.value.runDrawer.rejectBtn,
      false,
    )
    currentRun.value = updated
    emit('run-updated', updated)
    if (updated.status === 'running') {
      attachStream(updated.id)
    }
    MessagePlugin.warning(copy.value.toasts.rejectedOk)
    void refreshHistory()
  } catch (err: any) {
    MessagePlugin.error(err?.error || err?.message || copy.value.toasts.actionFailed)
  } finally {
    resolvingNodeId.value = ''
  }
}

async function refreshHistory() {
  if (!props.workflowId) return
  try {
    const res = await listWorkflowRuns(props.workflowId, { page: 1, page_size: 20 })
    historyRuns.value = res.items || []
  } catch {
    historyRuns.value = []
  }
}

async function selectHistoryRun(runId: string) {
  try {
    const full = await getWorkflowRun(runId)
    currentRun.value = full
    emit('run-updated', full)
    activeTab.value = 'run'
    if (isActiveRun(full.status)) {
      attachStream(full.id)
    }
  } catch (err: any) {
    MessagePlugin.error(err?.error || err?.message || copy.value.toasts.loadFailed)
  }
}

function hasKeys(obj?: Record<string, any>): boolean {
  return Boolean(obj && Object.keys(obj).length > 0)
}

function formatJSON(val: any): string {
  try {
    return JSON.stringify(val, null, 2)
  } catch {
    return String(val)
  }
}

function formatTime(iso?: string): string {
  if (!iso) return ''
  return new Date(iso).toLocaleString()
}

function statusLabel(status: string): string {
  return copy.value.runDrawer.statuses[status] || status
}

function statusTheme(status: string): 'default' | 'primary' | 'warning' | 'danger' | 'success' {
  switch (status) {
    case 'completed':
      return 'success'
    case 'running':
      return 'primary'
    case 'waiting_approval':
      return 'warning'
    case 'failed':
      return 'danger'
    default:
      return 'default'
  }
}
</script>

<style scoped>
.wf-run-drawer {
  min-height: 100%;
  display: flex;
  flex-direction: column;
  gap: 12px;
  background: var(--td-bg-color-container);
}

.wf-run-section {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding-top: 12px;
}

.wf-section-title {
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.wf-input-grid {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.wf-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.wf-label {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
  font-weight: 500;
}

.wf-run-actions {
  display: flex;
  align-items: center;
  gap: 10px;
}

.wf-run-banner {
  padding: 10px 12px;
  border-radius: var(--app-radius-md);
  border: 1px solid var(--td-component-border);
  background: var(--td-bg-color-secondarycontainer);
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.wf-banner-status {
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.wf-banner-id {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
  margin-top: 2px;
}

.wf-error-box {
  padding: 10px 12px;
  border-radius: var(--app-radius-md);
  background: color-mix(in srgb, var(--td-error-color) 10%, transparent);
  border: 1px solid color-mix(in srgb, var(--td-error-color) 30%, transparent);
  color: var(--td-error-color);
  font-size: var(--app-text-xs);
}

.wf-approval-card {
  padding: 12px;
  border-radius: var(--app-radius-md);
  background: color-mix(in srgb, var(--td-warning-color) 10%, transparent);
  border: 1.5px solid color-mix(in srgb, var(--td-warning-color) 42%, transparent);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.wf-approval-head {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-warning-color);
}

.wf-approval-prompt {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-primary);
  line-height: 1.5;
}

.wf-approval-summary {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
  background: var(--td-bg-color-container);
  border-radius: var(--app-radius-sm);
  padding: 8px;
  white-space: pre-wrap;
}

.wf-approval-btns {
  display: flex;
  gap: 8px;
}

.wf-trace-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.wf-trace-item {
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  padding: 9px 11px;
  background: var(--td-bg-color-container);
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.wf-trace-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.wf-trace-left {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.wf-trace-name {
  font-size: var(--app-text-xs);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.wf-trace-type {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.wf-trace-right {
  display: flex;
  align-items: center;
  gap: 6px;
}

.wf-trace-dur {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);
}

.wf-trace-err {
  font-size: var(--app-text-xs);
  color: var(--td-error-color);
}

.wf-trace-details summary {
  font-size: var(--app-text-2xs);
  color: var(--td-brand-color);
  cursor: pointer;
}

.wf-json-pre {
  margin: 6px 0 0;
  padding: 8px 10px;
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-secondarycontainer);
  font-size: var(--app-text-2xs);
  line-height: 1.45;
  overflow-x: auto;
  max-height: 220px;
  color: var(--td-text-color-primary);
}

.wf-output-box {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.wf-history-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 12px 0 8px;
}

.wf-empty-hist {
  padding: 24px 0;
  text-align: center;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.wf-history-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.wf-history-row {
  text-align: left;
  border: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-container);
  border-radius: var(--app-radius-md);
  padding: 10px 12px;
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 4px;
  transition: border-color var(--app-motion-fast), background-color var(--app-motion-fast);
}

.wf-history-row:hover,
.wf-history-row.is-active {
  border-color: var(--td-brand-color);
  background: color-mix(in srgb, var(--td-brand-color) 6%, transparent);
}

.wf-history-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.wf-history-id {
  font-size: var(--app-text-xs);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.wf-readonly-hint {
  padding: 8px 10px;
  margin-bottom: 8px;
  border-radius: var(--app-radius-md);
  border: 1px solid var(--app-surface-stroke);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-xs);
}

.wf-history-time {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}
</style>
