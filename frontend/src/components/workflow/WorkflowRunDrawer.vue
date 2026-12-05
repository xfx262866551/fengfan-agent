<template>
  <t-drawer
    :visible="visible"
    header="试运行与执行追踪"
    size="520px"
    :footer="false"
    @close="$emit('close')"
  >
    <div class="wf-run-drawer">
      <t-tabs v-model="activeTab" size="medium">
        <t-tab-panel value="run" label="试运行与实时状态">
          <div class="wf-run-section">
            <div class="wf-section-title">触发入参</div>
            <div v-if="inputFields.length > 0" class="wf-input-grid">
              <div v-for="field in inputFields" :key="field.key" class="wf-field">
                <label class="wf-label">{{ field.label || field.key }} ({{ field.key }})</label>
                <t-input
                  v-model="formInputs[field.key]"
                  :placeholder="`输入 ${field.label || field.key}`"
                />
              </div>
            </div>
            <div v-else class="wf-field">
              <label class="wf-label">JSON 入参</label>
              <t-textarea
                v-model="rawJsonInput"
                :autosize="{ minRows: 3, maxRows: 6 }"
                placeholder='{"query": "请总结最新制度要点"}'
              />
            </div>

            <div v-if="readOnly" class="wf-readonly-hint">
              当前账号为只读成员，仅可查看历史运行与执行轨迹，无法发起运行或执行审批。
            </div>
            <div class="wf-run-actions">
              <t-button
                theme="primary"
                :loading="starting"
                :disabled="!workflowId || readOnly"
                @click="handleStartRun"
              >
                <template #icon><t-icon name="play" /></template>
                立即运行工作流
              </t-button>
              <t-button
                v-if="currentRun && isActiveRun(currentRun.status)"
                theme="danger"
                variant="outline"
                :disabled="readOnly"
                @click="handleCancel"
              >
                取消运行
              </t-button>
            </div>
          </div>

          <div v-if="currentRun" class="wf-run-section">
            <div class="wf-run-banner" :class="`banner-${currentRun.status}`">
              <div>
                <div class="wf-banner-status">状态：{{ statusLabel(currentRun.status) }}</div>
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
                <span>{{ node.input?.title || node.node_label || '人工审批节点' }}</span>
              </div>
              <div class="wf-approval-prompt">{{ node.input?.prompt || '请审批是否继续执行下游节点。' }}</div>
              <div v-if="node.input?.summary" class="wf-approval-summary">
                {{ node.input.summary }}
              </div>
              <t-input
                v-model="approvalComments[node.node_id]"
                size="small"
                :disabled="readOnly"
                placeholder="填写审批意见（选填）"
              />
              <div class="wf-approval-btns">
                <t-button
                  theme="primary"
                  size="small"
                  :disabled="readOnly"
                  :loading="resolvingNodeId === node.node_id"
                  @click="handleApprove(node.node_id)"
                >
                  批准并续跑
                </t-button>
                <t-button
                  theme="danger"
                  variant="outline"
                  size="small"
                  :disabled="readOnly"
                  :loading="resolvingNodeId === node.node_id"
                  @click="handleReject(node.node_id)"
                >
                  驳回
                </t-button>
              </div>
            </div>

            <div class="wf-section-title">节点执行轨迹 ({{ (currentRun.nodes || []).length }})</div>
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
                  <summary>查看节点输出 JSON</summary>
                  <pre class="wf-json-pre">{{ formatJSON(n.output) }}</pre>
                </details>
              </div>
            </div>

            <div v-if="hasKeys(currentRun.output)" class="wf-output-box">
              <div class="wf-section-title">最终输出</div>
              <pre class="wf-json-pre">{{ formatJSON(currentRun.output) }}</pre>
            </div>
          </div>
        </t-tab-panel>

        <t-tab-panel value="history" label="运行历史">
          <div class="wf-history-head">
            <span class="wf-label">最近运行记录 ({{ historyRuns.length }})</span>
            <t-button size="small" variant="text" @click="refreshHistory">刷新</t-button>
          </div>
          <div v-if="historyRuns.length === 0" class="wf-empty-hist">
            暂无运行记录，请先保存并试运行一次。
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
import { MessagePlugin } from 'tdesign-vue-next'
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
  beforeRun?: () => Promise<string | null>
  readOnly?: boolean
}>()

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
const rawJsonInput = ref('{"query": "请汇总本周重点进展"}')
const approvalComments = reactive<Record<string, string>>({})

let stopStream: (() => void) | null = null

const inputFields = computed<Array<{ key: string; label?: string; default?: any }>>(() => {
  const trigger = props.graph.nodes.find((n) => n.type === 'trigger')
  return Array.isArray(trigger?.config?.input_schema) ? trigger.config.input_schema : []
})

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

watch(
  () => props.visible,
  (open) => {
    if (open && props.workflowId) {
      void refreshHistory()
    }
  },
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

function parseInputPayload(): Record<string, any> {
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
  try {
    return JSON.parse(rawJsonInput.value || '{}')
  } catch {
    return {}
  }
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
  starting.value = true
  try {
    let wfId = props.workflowId
    if (props.beforeRun) {
      const savedId = await props.beforeRun()
      if (savedId) wfId = savedId
    }
    if (!wfId) {
      MessagePlugin.warning('请先保存工作流后再试运行')
      return
    }
    const payload = parseInputPayload()
    const run = await runWorkflow(wfId, payload, false)
    currentRun.value = run
    emit('run-updated', run)
    attachStream(run.id)
    void refreshHistory()
  } catch (err: any) {
    MessagePlugin.error(err?.message || '启动工作流运行失败')
  } finally {
    starting.value = false
  }
}

async function handleCancel() {
  if (!currentRun.value) return
  try {
    await cancelWorkflowRun(currentRun.value.id)
    MessagePlugin.success('已发送取消指令')
    const fresh = await getWorkflowRun(currentRun.value.id)
    currentRun.value = fresh
    emit('run-updated', fresh)
  } catch (err: any) {
    MessagePlugin.error(err?.message || '取消失败')
  }
}

async function handleApprove(nodeId: string) {
  if (!currentRun.value) return
  resolvingNodeId.value = nodeId
  try {
    const updated = await approveWorkflowNode(
      currentRun.value.id,
      nodeId,
      approvalComments[nodeId] || '',
      true,
    )
    currentRun.value = updated
    emit('run-updated', updated)
    MessagePlugin.success('已批准并续跑下游节点')
    void refreshHistory()
  } catch (err: any) {
    MessagePlugin.error(err?.message || '审批操作失败')
  } finally {
    resolvingNodeId.value = ''
  }
}

async function handleReject(nodeId: string) {
  if (!currentRun.value) return
  resolvingNodeId.value = nodeId
  try {
    const updated = await rejectWorkflowNode(
      currentRun.value.id,
      nodeId,
      approvalComments[nodeId] || '审批未通过',
      true,
    )
    currentRun.value = updated
    emit('run-updated', updated)
    MessagePlugin.warning('已驳回该审批节点')
    void refreshHistory()
  } catch (err: any) {
    MessagePlugin.error(err?.message || '驳回操作失败')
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
    MessagePlugin.error(err?.message || '加载运行明细失败')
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
  const map: Record<string, string> = {
    pending: '排队中',
    running: '运行中',
    waiting_approval: '等待人工审批',
    completed: '已完成',
    failed: '失败',
    skipped: '已跳过',
    cancelled: '已取消',
  }
  return map[status] || status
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
