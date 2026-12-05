<template>
  <div
    class="wf-node-card"
    :class="[
      selected ? 'is-selected' : '',
      execStatus ? `status-${execStatus}` : '',
    ]"
    :style="{ '--wf-accent': spec.accent }"
  >
    <Handle
      v-if="nodeType !== 'trigger'"
      id="default"
      type="target"
      :position="Position.Left"
      class="wf-handle wf-handle-target"
    />

    <div class="wf-node-stripe" />

    <div class="wf-node-body">
      <div class="wf-node-header">
        <span class="wf-node-icon">
          <t-icon :name="spec.icon" size="15px" />
        </span>
        <div class="wf-node-titles">
          <div class="wf-node-label" :title="displayLabel">{{ displayLabel }}</div>
          <div class="wf-node-type">{{ nodeSpecCopy.label }} · {{ id }}</div>
        </div>
        <span v-if="execStatus" class="wf-status-pill" :class="`pill-${execStatus}`">
          <t-icon :name="statusIcon" size="12px" />
          <span>{{ statusText }}</span>
        </span>
      </div>

      <div v-if="summaryLine" class="wf-node-summary" :title="summaryLine">
        {{ summaryLine }}
      </div>

      <div v-if="durationMs !== undefined && execStatus === 'completed'" class="wf-node-meta">
        {{ copy.card.durationPrefix }} {{ durationMs }} ms
      </div>
      <div v-else-if="execError && execStatus === 'failed'" class="wf-node-error" :title="execError">
        {{ execError }}
      </div>
    </div>

    <template v-if="nodeType !== 'output'">
      <template v-if="handles.length > 0">
        <div class="wf-branch-handles">
          <div
            v-for="h in handles"
            :key="h.id"
            class="wf-branch-row"
          >
            <span class="wf-branch-label">{{ h.label }}</span>
            <Handle
              :id="h.id"
              type="source"
              :position="Position.Right"
              class="wf-handle wf-handle-branch"
            />
          </div>
        </div>
      </template>
      <Handle
        v-else
        id="default"
        type="source"
        :position="Position.Right"
        class="wf-handle wf-handle-source"
      />
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Handle, Position } from '@vue-flow/core'
import type { WorkflowNodeStatus, WorkflowNodeType } from '@/api/agentWorkflow'
import { getWorkflowStudioCopy } from '@/i18n/workflowStudioCopy'
import { getNodeSpec } from './workflowModel'

interface NodeData {
  nodeType: WorkflowNodeType
  label: string
  config?: Record<string, any>
  execStatus?: WorkflowNodeStatus
  durationMs?: number
  execError?: string
}

const props = defineProps<{
  id: string
  data: NodeData
  selected?: boolean
}>()

const { locale } = useI18n()
const copy = computed(() => getWorkflowStudioCopy(locale.value))

const nodeType = computed<WorkflowNodeType>(() => props.data?.nodeType || 'trigger')
const label = computed(() => props.data?.label || '')
const spec = computed(() => getNodeSpec(nodeType.value))
const nodeSpecCopy = computed(() => copy.value.nodes[nodeType.value] || { label: spec.value.label, shortDesc: spec.value.shortDesc })
const displayLabel = computed(() => label.value || nodeSpecCopy.value.label)
const execStatus = computed(() => props.data?.execStatus)
const durationMs = computed(() => props.data?.durationMs)
const execError = computed(() => props.data?.execError)

const handles = computed(() => {
  const cfg = props.data?.config || {}
  if (nodeType.value === 'condition' && cfg.mode === 'switch') {
    const cases = Array.isArray(cfg.cases) ? cfg.cases : []
    const list = cases
      .filter((c: any) => c && (c.handle || c.value))
      .map((c: any) => ({ id: String(c.handle || c.value), label: String(c.value || c.handle) }))
    list.push({ id: 'default', label: copy.value.card.defaultBranch })
    return list
  }
  if (nodeType.value === 'condition') {
    return [
      { id: 'true', label: copy.value.card.trueHandle },
      { id: 'false', label: copy.value.card.falseHandle },
    ]
  }
  if (nodeType.value === 'human_approval') {
    return [
      { id: 'approved', label: copy.value.card.approveHandle },
      { id: 'rejected', label: copy.value.card.rejectHandle },
    ]
  }
  return spec.value.sourceHandles || []
})

const summaryLine = computed(() => {
  const cfg = props.data?.config || {}
  switch (nodeType.value) {
    case 'trigger':
      if (cfg.trigger_type === 'scheduled') return `Cron: ${cfg.cron || copy.value.card.unconfigured}`
      return copy.value.inspector.triggerOptions[(cfg.trigger_type || 'manual') as 'manual' | 'scheduled' | 'webhook' | 'event'] || nodeSpecCopy.value.shortDesc
    case 'llm':
      return cfg.prompt ? String(cfg.prompt).slice(0, 48) : nodeSpecCopy.value.shortDesc
    case 'kb_retrieval':
      return cfg.query ? String(cfg.query).slice(0, 48) : nodeSpecCopy.value.shortDesc
    case 'external_db':
      return cfg.question ? String(cfg.question).slice(0, 48) : nodeSpecCopy.value.shortDesc
    case 'http_request':
      return `${cfg.method || 'GET'} ${String(cfg.url || '').slice(0, 38)}`
    case 'condition':
      return cfg.mode === 'switch'
        ? `Switch(${cfg.left_expr || ''})`
        : `${cfg.left_expr || '?'} ${cfg.operator || 'not_empty'} ${cfg.right_expr || ''}`
    case 'loop':
      return `${cfg.mode || 'for_each'} · ≤${Math.min(50, Number(cfg.max_iterations || 10))}`
    case 'human_approval':
      return cfg.title ? String(cfg.title).slice(0, 46) : nodeSpecCopy.value.shortDesc
    case 'sub_agent':
      return cfg.agent_id ? `Agent: ${cfg.agent_id}` : nodeSpecCopy.value.shortDesc
    case 'code':
      return `${cfg.language || 'python'} · sandbox`
    case 'variable': {
      const count = Array.isArray(cfg.assignments) ? cfg.assignments.length : 0
      return `vars (${count})`
    }
    case 'output': {
      const count = Array.isArray(cfg.outputs) ? cfg.outputs.length : 0
      return count > 0 ? `outputs (${count})` : nodeSpecCopy.value.shortDesc
    }
    default:
      return nodeSpecCopy.value.shortDesc
  }
})

const statusIcon = computed(() => {
  switch (execStatus.value) {
    case 'running':
      return 'loading'
    case 'completed':
      return 'check-circle-filled'
    case 'waiting_approval':
      return 'time-filled'
    case 'failed':
      return 'close-circle-filled'
    case 'skipped':
      return 'minus-circle'
    default:
      return 'circle'
  }
})

const statusText = computed(() => {
  const s = execStatus.value || 'pending'
  return copy.value.card.statuses[s] || copy.value.card.statuses.pending
})
</script>

<style scoped>
.wf-node-card {
  position: relative;
  width: 244px;
  background: var(--td-bg-color-container);
  border: 1.5px solid var(--td-component-border);
  border-radius: var(--app-radius-lg);
  box-shadow: 0 4px 14px color-mix(in srgb, var(--td-text-color-primary) 7%, transparent);
  overflow: visible;
  transition: border-color var(--app-motion-fast), box-shadow var(--app-motion-fast), transform var(--app-motion-fast);
}

.wf-node-card:hover {
  border-color: var(--wf-accent);
  box-shadow: 0 8px 22px color-mix(in srgb, var(--td-text-color-primary) 11%, transparent);
}

.wf-node-card.is-selected {
  border-color: var(--wf-accent);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--wf-accent) 22%, transparent);
}

.wf-node-card.status-running {
  border-color: var(--td-brand-color);
  box-shadow: 0 0 0 4px color-mix(in srgb, var(--td-brand-color) 24%, transparent);
}

.wf-node-card.status-completed {
  border-color: var(--td-success-color);
}

.wf-node-card.status-waiting_approval {
  border-color: var(--td-warning-color);
  box-shadow: 0 0 0 4px color-mix(in srgb, var(--td-warning-color) 24%, transparent);
}

.wf-node-card.status-failed {
  border-color: var(--td-error-color);
}

.wf-node-card.status-skipped {
  opacity: 0.56;
  border-style: dashed;
}

.wf-node-stripe {
  height: 4px;
  background: var(--wf-accent);
  border-top-left-radius: var(--app-radius-md);
  border-top-right-radius: var(--app-radius-md);
}

.wf-node-body {
  padding: 10px 12px 11px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.wf-node-header {
  display: flex;
  align-items: flex-start;
  gap: 8px;
}

.wf-node-icon {
  width: 28px;
  height: 28px;
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: var(--app-radius-md);
  color: var(--wf-accent);
  background: color-mix(in srgb, var(--wf-accent) 13%, transparent);
}

.wf-node-titles {
  min-width: 0;
  flex: 1;
}

.wf-node-label {
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.wf-node-type {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
  margin-top: 1px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.wf-node-summary {
  font-size: var(--app-text-xs);
  line-height: 1.45;
  color: var(--td-text-color-secondary);
  background: var(--td-bg-color-secondarycontainer);
  border-radius: var(--app-radius-sm);
  padding: 5px 8px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.wf-node-meta {
  font-size: var(--app-text-2xs);
  color: var(--td-success-color);
  font-weight: 500;
}

.wf-node-error {
  font-size: var(--app-text-2xs);
  color: var(--td-error-color);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.wf-status-pill {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 2px 6px;
  border-radius: var(--app-radius-pill);
  font-size: var(--app-text-2xs);
  font-weight: 600;
  flex-shrink: 0;
}

.pill-running {
  background: color-mix(in srgb, var(--td-brand-color) 16%, transparent);
  color: var(--td-brand-color);
}

.pill-completed {
  background: color-mix(in srgb, var(--td-success-color) 16%, transparent);
  color: var(--td-success-color);
}

.pill-waiting_approval {
  background: color-mix(in srgb, var(--td-warning-color) 18%, transparent);
  color: var(--td-warning-color);
}

.pill-failed {
  background: color-mix(in srgb, var(--td-error-color) 16%, transparent);
  color: var(--td-error-color);
}

.pill-skipped,
.pill-cancelled {
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-placeholder);
}

.wf-branch-handles {
  border-top: 1px dashed var(--td-component-stroke);
  padding: 6px 12px 8px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.wf-branch-row {
  position: relative;
  display: flex;
  align-items: center;
  justify-content: flex-end;
  padding-right: 4px;
}

.wf-branch-label {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);
  font-weight: 500;
}

.wf-handle {
  width: 11px;
  height: 11px;
  border: 2px solid var(--td-bg-color-container);
  background: var(--wf-accent);
  border-radius: 50%;
}

.wf-handle-branch {
  right: -18px;
  top: 50%;
}
</style>
