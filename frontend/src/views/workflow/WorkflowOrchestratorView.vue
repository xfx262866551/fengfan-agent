<template>
  <div class="wf-studio">
    <!-- Top Toolbar -->
    <header class="wf-topbar">
      <div class="wf-topbar-left">
        <t-button variant="outline" size="small" @click="goBackOffice">
          <template #icon><t-icon name="chevron-left" /></template>
          {{ copy.topbar.backOffice }}
        </t-button>

        <t-button variant="outline" size="small" @click="listDrawerVisible = true">
          <template #icon><t-icon name="view-list" /></template>
          {{ copy.topbar.workflowList }} ({{ workflows.length }})
        </t-button>

        <t-button
          variant="outline"
          size="small"
          :disabled="!canCreateWorkflow"
          @click="templateDialogVisible = true"
        >
          <template #icon><t-icon name="app" /></template>
          {{ copy.topbar.createFromTemplate }}
        </t-button>

        <div class="wf-title-wrap">
          <t-input
            v-model="workflowName"
            size="small"
            class="wf-name-input"
            :disabled="!canEditWorkflow"
            :placeholder="copy.topbar.namePlaceholder"
          />
          <t-tag size="small" variant="light" theme="primary">v{{ currentVersion }}</t-tag>
          <t-tag
            size="small"
            variant="light"
            :theme="isPublished ? 'success' : 'warning'"
          >
            {{ isPublished ? copy.topbar.published : copy.topbar.draft }}
          </t-tag>
          <t-tag v-if="isDirty" size="small" variant="outline" theme="warning">
            {{ copy.topbar.unsaved }}
          </t-tag>
          <t-tooltip v-if="!canEditWorkflow" :content="copy.topbar.readOnlyOwnerHint">
            <t-tag size="small" variant="light" theme="default">
              {{ copy.topbar.readOnlyBadge }}
            </t-tag>
          </t-tooltip>
        </div>
      </div>

      <div class="wf-topbar-right">
        <t-button
          v-if="selectedEdgeId && canEditWorkflow"
          theme="danger"
          variant="outline"
          size="small"
          @click="handleDeleteSelectedEdge"
        >
          <template #icon><t-icon name="delete" /></template>
          {{ copy.topbar.deleteSelectedEdge }}
        </t-button>
        <t-tooltip :content="copy.topbar.undo">
          <t-button variant="outline" size="small" :disabled="!canEditWorkflow || !canUndo" @click="handleUndo">
            <template #icon><t-icon name="rollback" /></template>
          </t-button>
        </t-tooltip>
        <t-tooltip :content="copy.topbar.redo">
          <t-button variant="outline" size="small" :disabled="!canEditWorkflow || !canRedo" @click="handleRedo">
            <template #icon><t-icon name="rollfront" /></template>
          </t-button>
        </t-tooltip>
        <t-button variant="outline" size="small" :disabled="!canEditWorkflow" @click="handleAutoLayout">
          <template #icon><t-icon name="view-module" /></template>
          {{ copy.topbar.autoLayout }}
        </t-button>
        <t-button variant="outline" size="small" :loading="validating" @click="handleValidate">
          <template #icon><t-icon name="check-circle" /></template>
          {{ copy.topbar.validate }}
        </t-button>
        <t-tooltip :content="canEditWorkflow ? copy.topbar.saveTipEditable : copy.topbar.saveTipReadOnly">
          <t-button variant="outline" size="small" :loading="saving" :disabled="!canEditWorkflow" @click="handleSave()">
            <template #icon><t-icon name="save" /></template>
            {{ copy.topbar.save }}
          </t-button>
        </t-tooltip>
        <t-tag
          v-if="workflowGateVerdict?.gate_enabled && !isPublished"
          size="small"
          variant="light"
          :theme="workflowGateVerdict.passed ? 'success' : workflowGateVerdict.reason === 'missing_eval_run' ? 'warning' : 'danger'"
        >
          {{ formatWorkflowGateBadge(workflowGateVerdict) }}
        </t-tag>
        <t-tooltip :content="canAdminWorkflow ? copy.topbar.publishTipAdmin : copy.topbar.publishTipNonAdmin">
          <t-button
            variant="outline"
            size="small"
            :theme="isPublished ? 'default' : 'success'"
            :loading="publishing"
            :disabled="(!currentWorkflowId && !isDirty) || !canAdminWorkflow"
            @click="handleTogglePublish"
          >
            <template #icon><t-icon :name="isPublished ? 'pause-circle' : 'upload'" /></template>
            {{ isPublished ? copy.topbar.unpublish : copy.topbar.publish }}
          </t-button>
        </t-tooltip>
        <t-button theme="primary" size="small" @click="runDrawerVisible = true">
          <template #icon><t-icon name="play-circle" /></template>
          {{ canCreateWorkflow ? copy.topbar.testRun : copy.topbar.runHistory }}
        </t-button>
      </div>
    </header>

    <!-- Validation Error Banner -->
    <div v-if="validationErrors.length > 0" class="wf-val-banner">
      <div class="wf-val-banner-left">
        <t-icon name="error-circle-filled" size="16px" />
        <span>{{ formatWfText(copy.overview.validationBanner, { count: validationErrors.length, message: validationErrors[0].message }) }}</span>
      </div>
      <t-button size="small" variant="text" @click="validationErrors = []">{{ copy.overview.close }}</t-button>
    </div>

    <!-- Main 3-column Studio Body -->
    <div class="wf-body">
      <!-- Left: 12-Node Palette -->
      <aside class="wf-palette">
        <div class="wf-palette-head">
          <span class="wf-palette-title">{{ copy.overview.paletteTitle }}</span>
        </div>
        <div class="wf-palette-scroll">
          <div
            v-for="cat in localeCategoryMeta"
            :key="cat.key"
            class="wf-cat-group"
          >
            <div class="wf-cat-label">{{ copy.categories[cat.key] || cat.label }}</div>
            <div class="wf-cat-items">
              <button
                v-for="spec in specsByCategory(cat.key)"
                :key="spec.type"
                type="button"
                class="wf-palette-card"
                :draggable="canEditWorkflow"
                :disabled="!canEditWorkflow"
                :style="{ '--wf-accent': spec.accent }"
                @dragstart="onDragStart($event, spec.type)"
                @click="addNodeToCanvas(spec.type)"
              >
                <span class="wf-palette-icon">
                  <t-icon :name="spec.icon" size="15px" />
                </span>
                <span class="wf-palette-text">
                  <span class="wf-palette-name">{{ copy.nodes[spec.type]?.label || spec.label }}</span>
                  <span class="wf-palette-desc">{{ copy.nodes[spec.type]?.shortDesc || spec.shortDesc }}</span>
                </span>
              </button>
            </div>
          </div>
        </div>
      </aside>

      <!-- Center: Vue Flow DAG Canvas -->
      <main
        class="wf-canvas-wrap"
        @dragover.prevent="onDragOver"
        @drop="onDrop"
      >
        <VueFlow
          v-model:nodes="flowNodes"
          v-model:edges="flowEdges"
          :default-viewport="{ x: 20, y: 20, zoom: 0.92 }"
          :min-zoom="0.35"
          :max-zoom="1.8"
          :fit-view-on-init="true"
          class="wf-vue-flow"
          @connect="onConnect"
          @node-click="onNodeClick"
          @edge-click="onEdgeClick"
          @pane-click="onPaneClick"
          @node-drag-stop="pushUndoSnapshot"
        >
          <Background pattern-color="var(--td-component-border)" :gap="22" />
          <Controls position="bottom-left" />
          <MiniMap position="bottom-right" pannable zoomable />

          <template #node-workflowNode="nodeProps">
            <WorkflowNodeCard
              :id="nodeProps.id"
              :data="nodeProps.data"
              :selected="nodeProps.selected"
            />
          </template>
        </VueFlow>

        <!-- Active Run Floating Pill on Canvas -->
        <div v-if="activeRun" class="wf-canvas-run-pill" @click="runDrawerVisible = true">
          <span class="wf-pill-dot" :class="`dot-${activeRun.status}`" />
          <span>{{ copy.overview.latestRun }}：{{ runStatusLabel(activeRun.status) }}</span>
          <t-button size="small" variant="text" @click.stop="clearRunOverlay">{{ copy.overview.clearOverlay }}</t-button>
        </div>
      </main>

      <!-- Right: Node Inspector OR Workflow Overview -->
      <aside class="wf-right-panel">
        <WorkflowNodeInspector
          v-if="selectedWorkflowNode"
          :node="selectedWorkflowNode"
          :graph="currentGraph"
          :workflow-id="currentWorkflowId"
          :before-debug-run="ensureSavedBeforeRun"
          :is-published="isPublished"
          :can-admin-workflow="canAdminWorkflow"
          :knowledge-bases="knowledgeBases"
          :agents="agents"
          :models="chatModels"
          :data-sources="dataSources"
          :members="workspaceMembers"
          :read-only="!canEditWorkflow"
          @update-node="handleUpdateNode"
          @delete-node="handleDeleteNode"
        />
        <div v-else class="wf-overview-panel">
          <div class="wf-overview-title">{{ copy.overview.title }}</div>
          <div class="wf-field">
            <label class="wf-label">{{ copy.overview.descLabel }}</label>
            <t-textarea
              v-model="workflowDescription"
              :disabled="!canEditWorkflow"
              :autosize="{ minRows: 3, maxRows: 6 }"
              :placeholder="copy.overview.descPlaceholder"
            />
          </div>

          <div class="wf-stats-grid">
            <div class="wf-stat-box">
              <div class="wf-stat-val">{{ flowNodes.length }}</div>
              <div class="wf-stat-key">{{ copy.overview.nodeCount }}</div>
            </div>
            <div class="wf-stat-box">
              <div class="wf-stat-val">{{ flowEdges.length }}</div>
              <div class="wf-stat-key">{{ copy.overview.edgeCount }}</div>
            </div>
          </div>

          <div v-if="currentWorkflowId && isPublished" class="wf-webhook-box">
            <div class="wf-label">{{ copy.overview.publishStatus }}</div>
            <div class="wf-hint-text">
              {{ copy.overview.publishedHint }}
            </div>
            <div v-if="currentTriggerType === 'webhook'" class="wf-webhook-url">
              <code>POST /api/v1/workflows/{{ currentWorkflowId }}/webhook</code>
              <t-button v-if="canAdminWorkflow" size="small" variant="outline" @click="handleRotateSecret">
                {{ copy.overview.rotateSecret }}
              </t-button>
            </div>
          </div>

          <div class="wf-guide-card">
            <div class="wf-label">{{ copy.overview.guideTitle }}</div>
            <ul class="wf-guide-list">
              <li v-for="(tip, idx) in copy.overview.guides" :key="idx">{{ tip }}</li>
            </ul>
          </div>
        </div>
      </aside>
    </div>

    <!-- Workflow List Drawer -->
    <t-drawer
      v-model:visible="listDrawerVisible"
      :header="copy.drawers.listHeader"
      size="420px"
      :footer="false"
    >
      <div class="wf-list-drawer">
        <div class="wf-list-actions">
          <t-button theme="primary" size="small" :disabled="!canCreateWorkflow" @click="createBlankDraft()">
            <template #icon><t-icon name="add" /></template>
            {{ copy.drawers.newBlank }}
          </t-button>
          <t-button variant="outline" size="small" :disabled="!canCreateWorkflow" @click="openTemplatePickerFromDrawer">
            {{ copy.drawers.newFromTemplate }}
          </t-button>
        </div>
        <div v-if="workflows.length === 0" class="wf-empty-list">
          {{ copy.drawers.emptyList }}
        </div>
        <div v-else class="wf-list-items">
          <div
            v-for="wf in workflows"
            :key="wf.id"
            class="wf-list-card"
            :class="wf.id === currentWorkflowId ? 'is-active' : ''"
            @click="selectWorkflow(wf.id)"
          >
            <div class="wf-list-card-top">
              <span class="wf-list-card-name">{{ wf.name }}</span>
              <t-tag size="small" :theme="wf.is_published ? 'success' : 'default'">
                {{ wf.is_published ? copy.topbar.published : copy.topbar.draft }}
              </t-tag>
            </div>
            <div class="wf-list-card-desc">{{ wf.description || copy.drawers.noDesc }}</div>
            <div class="wf-list-card-foot">
              <span>v{{ wf.version }} · {{ wf.trigger_type }} · {{ wf.graph?.nodes?.length || 0 }} {{ copy.drawers.nodesUnit }}</span>
              <t-button
                v-if="canDeleteWorkflowItem(wf)"
                size="small"
                theme="danger"
                variant="text"
                @click.stop="handleDeleteWorkflow(wf)"
              >
                {{ copy.drawers.delete }}
              </t-button>
            </div>
          </div>
        </div>
      </div>
    </t-drawer>

    <!-- Starter Templates Dialog -->
    <t-dialog
      v-model:visible="templateDialogVisible"
      :header="copy.drawers.tplHeader"
      width="720px"
      :footer="false"
    >
      <div class="wf-tpl-grid">
        <div
          v-for="tpl in templates"
          :key="tpl.id"
          class="wf-tpl-card"
        >
          <div class="wf-tpl-top">
            <t-tag size="small" theme="primary" variant="light">{{ tpl.category }}</t-tag>
            <span class="wf-tpl-nodes">{{ tpl.graph.nodes.length }} {{ copy.drawers.nodesUnit }}</span>
          </div>
          <div class="wf-tpl-name">{{ tpl.name }}</div>
          <div class="wf-tpl-desc">{{ tpl.description }}</div>
          <t-button theme="primary" size="small" block @click="applyTemplate(tpl)">
            {{ copy.drawers.useTemplate }}
          </t-button>
        </div>
      </div>
    </t-dialog>

    <!-- Webhook Secret One-Time Reveal Dialog -->
    <t-dialog
      v-model:visible="secretDialogVisible"
      :header="copy.drawers.secretHeader"
      width="520px"
      :cancel-btn="null"
      :confirm-btn="copy.drawers.secretConfirm"
      @confirm="secretDialogVisible = false"
    >
      <div class="wf-secret-body">
        <p>{{ copy.drawers.secretHint }}</p>
        <div class="wf-secret-code">{{ revealedSecret }}</div>
        <t-button size="small" variant="outline" @click="copySecret">{{ copy.drawers.copySecret }}</t-button>
      </div>
    </t-dialog>

    <!-- Run & Live Trace Drawer -->
    <WorkflowRunDrawer
      :visible="runDrawerVisible"
      :workflow-id="currentWorkflowId"
      :graph="currentGraph"
      :selected-run-id="deepLinkedRunId"
      :before-run="ensureSavedBeforeRun"
      :read-only="!canCreateWorkflow"
      @close="handleCloseRunDrawer"
      @run-updated="handleRunUpdated"
    />

    <ReleaseGateBlockedDialog
      :visible="Boolean(blockedWorkflowGate)"
      :verdict="blockedWorkflowGate"
      @close="blockedWorkflowGate = null"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { VueFlow, MarkerType, useVueFlow, type Connection, type Edge, type Node } from '@vue-flow/core'
import { Background } from '@vue-flow/background'
import { Controls } from '@vue-flow/controls'
import { MiniMap } from '@vue-flow/minimap'
import '@vue-flow/core/dist/style.css'
import '@vue-flow/core/dist/theme-default.css'
import '@vue-flow/controls/dist/style.css'
import '@vue-flow/minimap/dist/style.css'

import {
  createWorkflow,
  deleteWorkflow,
  getWorkflow,
  getWorkflowRun,
  listWorkflowTemplates,
  listWorkflows,
  previewWorkflowReleaseGate,
  publishWorkflow,
  updateWorkflow,
  validateWorkflowGraph,
  type WorkflowDefinition,
  type WorkflowGraph,
  type WorkflowNode,
  type WorkflowNodeExecution,
  type WorkflowNodeType,
  type WorkflowRun,
  type WorkflowTemplate,
  type WorkflowValidationIssue,
} from '@/api/agentWorkflow'
import type { ReleaseGateVerdict } from '@/api/eval'
import ReleaseGateBlockedDialog from '@/components/ReleaseGateBlockedDialog.vue'
import { fmtAgentOps, getAgentOpsCopy } from '@/i18n/agentOpsCopy'
import { listExternalDataSources } from '@/api/external-datasource'
import { fetchAllTenantMembers } from '@/api/tenant/members'
import { formatWfText, getWorkflowStudioCopy } from '@/i18n/workflowStudioCopy'
import { get } from '@/utils/request'
import { useAuthStore } from '@/stores/auth'
import WorkflowNodeCard from '@/components/workflow/WorkflowNodeCard.vue'
import WorkflowNodeInspector from '@/components/workflow/WorkflowNodeInspector.vue'
import WorkflowRunDrawer from '@/components/workflow/WorkflowRunDrawer.vue'
import {
  getWorkflowCategoryMeta,
  getWorkflowNodeSpecs,
  autoLayoutGraph,
  createStarterBlankGraph,
  createWorkflowNode,
  wouldCreateCycle,
  type WorkflowNodeCategory,
} from '@/components/workflow/workflowModel'

const route = useRoute()
const router = useRouter()
const { locale } = useI18n()
const authStore = useAuthStore()
const { screenToFlowCoordinate, fitView } = useVueFlow()

const copy = computed(() => getWorkflowStudioCopy(locale.value))
const opsCopy = computed(() => getAgentOpsCopy(locale.value))
const workflowGateVerdict = ref<ReleaseGateVerdict | null>(null)
const blockedWorkflowGate = ref<ReleaseGateVerdict | null>(null)

function formatWorkflowGateBadge(v: ReleaseGateVerdict): string {
  if (v.passed) return opsCopy.value.gate.badgeReady
  if (v.reason === 'safety_below_100') {
    return fmtAgentOps(opsCopy.value.gate.badgeBlockedSafety, { score: v.safety_score.toFixed(0) })
  }
  if (v.reason === 'case_regressions') {
    return fmtAgentOps(opsCopy.value.gate.badgeBlockedRegressions, { count: v.regressions?.length || 0 })
  }
  return opsCopy.value.gate.badgeMissingEval
}

async function refreshWorkflowGate() {
  if (!currentWorkflowId.value || !canAdminWorkflow.value) {
    workflowGateVerdict.value = null
    return
  }
  try {
    workflowGateVerdict.value = await previewWorkflowReleaseGate(currentWorkflowId.value)
  } catch {
    workflowGateVerdict.value = null
  }
}

const canCreateWorkflow = computed(() => authStore.hasRole('contributor') || authStore.isCompanyAdmin)
const canAdminWorkflow = computed(() => authStore.hasRole('admin') || authStore.isCompanyAdmin)

const workflows = ref<WorkflowDefinition[]>([])
const templates = ref<WorkflowTemplate[]>([])
const knowledgeBases = ref<Array<{ id: string; name: string }>>([])
const agents = ref<Array<{ id: string; name: string }>>([])
const chatModels = ref<Array<{ id: string; name: string }>>([])
const dataSources = ref<Array<{ id: string; name: string; driver?: string }>>([])
const workspaceMembers = ref<Array<{ user_id: string; username: string; email?: string; role?: string }>>([])

const currentWorkflowId = ref('')
const currentCreatedBy = ref('')
const workflowName = ref('')
const workflowDescription = ref('')
const currentVersion = ref(1)

watch([currentWorkflowId, currentVersion], () => {
  void refreshWorkflowGate()
})
const isPublished = ref(false)
const selectedNodeId = ref('')
const selectedEdgeId = ref('')
const savedBaseline = ref('')
const validationErrors = ref<WorkflowValidationIssue[]>([])

const canEditWorkflow = computed(() => {
  if (!canCreateWorkflow.value) return false
  if (!currentWorkflowId.value) return true
  if (canAdminWorkflow.value) return true
  return Boolean(currentCreatedBy.value && currentCreatedBy.value === authStore.currentUserId)
})

function canManageWorkflowItem(wf: WorkflowDefinition): boolean {
  if (canAdminWorkflow.value) return true
  return Boolean(wf.created_by && wf.created_by === authStore.currentUserId)
}

function canDeleteWorkflowItem(wf: WorkflowDefinition): boolean {
  if (wf.is_published) return canAdminWorkflow.value
  return canManageWorkflowItem(wf)
}

const flowNodes = shallowRef<Node[]>([])
const flowEdges = shallowRef<Edge[]>([])
const activeRun = ref<WorkflowRun | null>(null)

const saving = ref(false)
const validating = ref(false)
const publishing = ref(false)
const listDrawerVisible = ref(false)
const templateDialogVisible = ref(false)
const runDrawerVisible = ref(false)
const deepLinkedRunId = ref('')
let lastOpenedDeepLinkKey = ''
const secretDialogVisible = ref(false)
const revealedSecret = ref('')

// Undo / Redo snapshot stack
const undoStack = ref<string[]>([])
const redoStack = ref<string[]>([])
const canUndo = computed(() => undoStack.value.length > 1)
const canRedo = computed(() => redoStack.value.length > 0)

const localeCategoryMeta = computed(() => getWorkflowCategoryMeta(locale.value))

function specsByCategory(cat: WorkflowNodeCategory) {
  return getWorkflowNodeSpecs(locale.value).filter((s) => s.category === cat)
}

function toFlowNodes(nodes: WorkflowNode[], run?: WorkflowRun | null): Node[] {
  const execMap = new Map<string, WorkflowNodeExecution>()
  for (const n of run?.nodes || []) {
    execMap.set(n.node_id, n)
  }
  return nodes.map((n) => {
    const exec = execMap.get(n.id)
    return {
      id: n.id,
      type: 'workflowNode',
      position: { x: n.position?.x ?? 80, y: n.position?.y ?? 160 },
      data: {
        nodeType: n.type,
        label: n.label,
        config: n.config ? JSON.parse(JSON.stringify(n.config)) : {},
        execStatus: exec?.status,
        durationMs: exec?.duration_ms,
        execError: exec?.error_message,
      },
    }
  })
}

function toFlowEdges(edges: WorkflowGraph['edges']): Edge[] {
  return edges.map((e, i) => ({
    id: e.id || `edge_${i}_${e.source}_${e.target}`,
    source: e.source,
    target: e.target,
    sourceHandle: e.sourceHandle || 'default',
    targetHandle: e.targetHandle || 'default',
    label: e.label || (e.sourceHandle && e.sourceHandle !== 'default' ? e.sourceHandle : ''),
    animated: false,
    markerEnd: MarkerType.ArrowClosed,
  }))
}

const currentGraph = computed<WorkflowGraph>(() => ({
  nodes: flowNodes.value.map((n) => ({
    id: n.id,
    type: (n.data?.nodeType || 'llm') as WorkflowNodeType,
    label: n.data?.label || '',
    position: { x: Math.round(n.position.x), y: Math.round(n.position.y) },
    config: n.data?.config || {},
  })),
  edges: flowEdges.value.map((e) => ({
    id: e.id,
    source: e.source,
    target: e.target,
    sourceHandle: e.sourceHandle && e.sourceHandle !== 'default' ? e.sourceHandle : undefined,
    targetHandle: e.targetHandle && e.targetHandle !== 'default' ? e.targetHandle : undefined,
    label: typeof e.label === 'string' ? e.label : undefined,
  })),
}))

const currentTriggerType = computed(() => {
  const trig = currentGraph.value.nodes.find((n) => n.type === 'trigger')
  return String(trig?.config?.trigger_type || 'manual')
})

const selectedWorkflowNode = computed<WorkflowNode | null>(() => {
  if (!selectedNodeId.value) return null
  return currentGraph.value.nodes.find((n) => n.id === selectedNodeId.value) || null
})

function serializeGraph(graph: WorkflowGraph): string {
  return JSON.stringify(graph)
}

function computeDraftFingerprint(): string {
  return JSON.stringify({
    name: workflowName.value.trim(),
    description: workflowDescription.value.trim(),
    graph: currentGraph.value,
  })
}

function markCleanBaseline() {
  savedBaseline.value = computeDraftFingerprint()
}

const isDirty = computed(() => {
  if (!canEditWorkflow.value || !savedBaseline.value) return false
  return computeDraftFingerprint() !== savedBaseline.value
})

function confirmDiscardIfDirty(): boolean {
  if (!isDirty.value) return true
  if (typeof window === 'undefined') return true
  return window.confirm(copy.value.drawers.unsavedConfirm)
}

function loadGraphToCanvas(graph: WorkflowGraph, resetHistory = true) {
  flowNodes.value = toFlowNodes(graph.nodes || [], activeRun.value)
  flowEdges.value = toFlowEdges(graph.edges || [])
  selectedEdgeId.value = ''
  if (resetHistory) {
    undoStack.value = [serializeGraph(currentGraph.value)]
    redoStack.value = []
    markCleanBaseline()
  }
  setTimeout(() => {
    void fitView({ padding: 0.2 })
  }, 60)
}

const MAX_WORKFLOW_UNDO_STEPS = 20

function pushUndoSnapshot() {
  const snap = serializeGraph(currentGraph.value)
  if (undoStack.value[undoStack.value.length - 1] === snap) return
  undoStack.value.push(snap)
  if (undoStack.value.length > MAX_WORKFLOW_UNDO_STEPS + 1) undoStack.value.shift()
  redoStack.value = []
}

function handleUndo() {
  if (!canUndo.value) return
  const current = undoStack.value.pop()!
  redoStack.value.push(current)
  const prev = undoStack.value[undoStack.value.length - 1]
  if (prev) {
    loadGraphToCanvas(JSON.parse(prev) as WorkflowGraph, false)
  }
}

function handleRedo() {
  if (!canRedo.value) return
  const next = redoStack.value.pop()!
  undoStack.value.push(next)
  loadGraphToCanvas(JSON.parse(next) as WorkflowGraph, false)
}

function onNodeClick(evt: { node: Node }) {
  selectedNodeId.value = evt.node.id
  selectedEdgeId.value = ''
}

function onEdgeClick(evt: { edge: Edge }) {
  selectedEdgeId.value = evt.edge.id
}

function onPaneClick() {
  selectedNodeId.value = ''
  selectedEdgeId.value = ''
}

function handleDeleteSelectedEdge() {
  if (!canEditWorkflow.value || !selectedEdgeId.value) return
  flowEdges.value = flowEdges.value.filter((e) => e.id !== selectedEdgeId.value)
  selectedEdgeId.value = ''
  pushUndoSnapshot()
  MessagePlugin.success(copy.value.toasts.edgeDeleted)
}

function isEditableFocusTarget(target: EventTarget | null): boolean {
  const el = target as HTMLElement | null
  if (!el) return false
  const tag = el.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || el.isContentEditable) {
    return true
  }
  return Boolean(el.closest?.('input, textarea, select, [contenteditable="true"]'))
}

function onKeyDown(evt: KeyboardEvent) {
  if (!canEditWorkflow.value || evt.isComposing) return
  if (
    listDrawerVisible.value ||
    templateDialogVisible.value ||
    runDrawerVisible.value ||
    secretDialogVisible.value ||
    Boolean(blockedWorkflowGate.value)
  ) {
    return
  }
  const mod = evt.ctrlKey || evt.metaKey

  // Ctrl/Cmd + S: save workflow anywhere in studio
  if (mod && evt.key.toLowerCase() === 's') {
    evt.preventDefault()
    if (!saving.value) {
      void handleSave()
    }
    return
  }

  if (isEditableFocusTarget(evt.target)) return

  // Ctrl/Cmd + Z / Ctrl/Cmd + Shift + Z / Ctrl + Y: Undo & Redo
  if (mod && evt.key.toLowerCase() === 'z') {
    evt.preventDefault()
    if (evt.shiftKey) {
      handleRedo()
    } else {
      handleUndo()
    }
    return
  }
  if (mod && evt.key.toLowerCase() === 'y') {
    evt.preventDefault()
    handleRedo()
    return
  }

  // Delete / Backspace: delete selected edge OR selected non-trigger node
  if (evt.key === 'Delete' || evt.key === 'Backspace') {
    if (selectedEdgeId.value) {
      evt.preventDefault()
      handleDeleteSelectedEdge()
      return
    }
    if (selectedNodeId.value && selectedWorkflowNode.value && selectedWorkflowNode.value.type !== 'trigger') {
      evt.preventDefault()
      handleDeleteNode(selectedNodeId.value)
    }
  }
}

function onBeforeUnload(evt: BeforeUnloadEvent) {
  if (!isDirty.value) return
  evt.preventDefault()
  evt.returnValue = ''
}

function onConnect(conn: Connection) {
  if (!canEditWorkflow.value) return
  if (!conn.source || !conn.target) return
  if (wouldCreateCycle(currentGraph.value.edges, conn.source, conn.target)) {
    MessagePlugin.warning(copy.value.toasts.cycleBlocked)
    return
  }
  const sourceHandle = conn.sourceHandle || 'default'
  const targetHandle = conn.targetHandle || 'default'
  const dup = flowEdges.value.some(
    (e) =>
      e.source === conn.source &&
      e.target === conn.target &&
      (e.sourceHandle || 'default') === sourceHandle &&
      (e.targetHandle || 'default') === targetHandle,
  )
  if (dup) return

  flowEdges.value = [
    ...flowEdges.value,
    {
      id: `edge_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`,
      source: conn.source,
      target: conn.target,
      sourceHandle,
      targetHandle,
      label: sourceHandle !== 'default' ? sourceHandle : '',
      markerEnd: MarkerType.ArrowClosed,
    },
  ]
  pushUndoSnapshot()
}

function addNodeToCanvas(type: WorkflowNodeType, pos?: { x: number; y: number }) {
  if (!canEditWorkflow.value) return
  if (type === 'trigger' && currentGraph.value.nodes.some((n) => n.type === 'trigger')) {
    MessagePlugin.warning(copy.value.toasts.singleTrigger)
    return
  }
  const node = createWorkflowNode(type, currentGraph.value.nodes, pos)
  flowNodes.value = [...flowNodes.value, ...toFlowNodes([node], activeRun.value)]
  selectedNodeId.value = node.id
  pushUndoSnapshot()
}

function onDragStart(evt: DragEvent, type: WorkflowNodeType) {
  if (!canEditWorkflow.value) {
    evt.preventDefault()
    return
  }
  evt.dataTransfer?.setData('application/fengfan-workflow-node', type)
  if (evt.dataTransfer) evt.dataTransfer.effectAllowed = 'move'
}

function onDragOver(evt: DragEvent) {
  if (evt.dataTransfer) evt.dataTransfer.dropEffect = 'move'
}

function onDrop(evt: DragEvent) {
  if (!canEditWorkflow.value) return
  const type = evt.dataTransfer?.getData('application/fengfan-workflow-node') as WorkflowNodeType
  if (!type) return
  const coords = screenToFlowCoordinate({ x: evt.clientX, y: evt.clientY })
  addNodeToCanvas(type, { x: Math.round(coords.x - 110), y: Math.round(coords.y - 36) })
}

function handleUpdateNode(nodeId: string, patch: Partial<WorkflowNode>) {
  if (!canEditWorkflow.value) return
  flowNodes.value = flowNodes.value.map((n) => {
    if (n.id !== nodeId) return n
    return {
      ...n,
      data: {
        ...n.data,
        ...(patch.label !== undefined ? { label: patch.label } : {}),
        ...(patch.config !== undefined ? { config: patch.config } : {}),
      },
    }
  })
  pushUndoSnapshot()
}

function handleDeleteNode(nodeId: string) {
  if (!canEditWorkflow.value) return
  flowNodes.value = flowNodes.value.filter((n) => n.id !== nodeId)
  flowEdges.value = flowEdges.value.filter((e) => e.source !== nodeId && e.target !== nodeId)
  if (selectedNodeId.value === nodeId) selectedNodeId.value = ''
  pushUndoSnapshot()
}

function handleAutoLayout() {
  const laidOut = autoLayoutGraph(currentGraph.value)
  loadGraphToCanvas(laidOut, false)
  pushUndoSnapshot()
  MessagePlugin.success(copy.value.toasts.autoLaidOut)
}

async function handleValidate(): Promise<boolean> {
  validating.value = true
  try {
    const res = await validateWorkflowGraph(currentGraph.value)
    if (res.valid) {
      validationErrors.value = []
      MessagePlugin.success(
        formatWfText(copy.value.toasts.validOk, { count: res.topological_order?.length || 0 }),
      )
      return true
    }
    validationErrors.value = res.errors || []
    MessagePlugin.error(res.errors?.[0]?.message || copy.value.toasts.validFailed)
    return false
  } catch (err: any) {
    MessagePlugin.error(err?.message || copy.value.toasts.validFailed)
    return false
  } finally {
    validating.value = false
  }
}

async function handleSave(opts?: { skipPublishedConfirm?: boolean }): Promise<string | null> {
  if (!canEditWorkflow.value) return currentWorkflowId.value || null
  if (!workflowName.value.trim()) {
    MessagePlugin.warning(copy.value.toasts.nameRequired)
    return null
  }
  const wasPublished = Boolean(currentWorkflowId.value && isPublished.value)
  if (wasPublished && !opts?.skipPublishedConfirm && typeof window !== 'undefined') {
    if (!window.confirm(copy.value.drawers.savePublishedConfirm)) {
      return null
    }
  }
  saving.value = true
  try {
    let saved: WorkflowDefinition
    if (currentWorkflowId.value) {
      saved = await updateWorkflow(currentWorkflowId.value, {
        name: workflowName.value.trim(),
        description: workflowDescription.value.trim(),
        graph: currentGraph.value,
      })
    } else {
      saved = await createWorkflow({
        name: workflowName.value.trim(),
        description: workflowDescription.value.trim(),
        graph: currentGraph.value,
      })
      currentWorkflowId.value = saved.id
      currentCreatedBy.value = saved.created_by || authStore.currentUserId
      void router.replace(`/platform/workflows/${encodeURIComponent(saved.id)}`)
    }
    currentVersion.value = saved.version
    isPublished.value = saved.is_published
    currentCreatedBy.value = saved.created_by || currentCreatedBy.value
    validationErrors.value = []
    markCleanBaseline()
    if (wasPublished && !saved.is_published) {
      MessagePlugin.warning(formatWfText(copy.value.toasts.savedRevertedDraft, { version: saved.version }))
    } else {
      MessagePlugin.success(formatWfText(copy.value.toasts.saved, { version: saved.version }))
    }
    await refreshWorkflowList()
    void refreshWorkflowGate()
    return saved.id
  } catch (err: any) {
    const issues = err?.validation?.errors
    if (Array.isArray(issues)) validationErrors.value = issues
    MessagePlugin.error(err?.error || err?.message || copy.value.toasts.saveFailed)
    return null
  } finally {
    saving.value = false
  }
}

async function ensureSavedBeforeRun(): Promise<string | null> {
  if (!canEditWorkflow.value) return currentWorkflowId.value || null
  if (currentWorkflowId.value && !isDirty.value) return currentWorkflowId.value
  return handleSave()
}

async function handleTogglePublish() {
  if (!currentWorkflowId.value && !isDirty.value) return
  publishing.value = true
  try {
    let wfId = currentWorkflowId.value
    if (isDirty.value || !wfId) {
      const savedId = await handleSave()
      if (!savedId) {
        return
      }
      wfId = savedId
    }
    const target = !isPublished.value
    const res = await publishWorkflow(wfId, target, false)
    isPublished.value = res.workflow.is_published
    if (res.webhook_secret) {
      revealedSecret.value = res.webhook_secret
      secretDialogVisible.value = true
    }
    MessagePlugin.success(target ? copy.value.toasts.publishedOk : copy.value.toasts.unpublishedOk)
    await refreshWorkflowList()
    void refreshWorkflowGate()
  } catch (err: any) {
    if (err?.status === 409 && err?.gate_result) {
      blockedWorkflowGate.value = err.gate_result
      return
    }
    MessagePlugin.error(err?.error || err?.message || copy.value.toasts.publishFailed)
  } finally {
    publishing.value = false
  }
}

async function handleRotateSecret() {
  if (!currentWorkflowId.value) return
  try {
    const res = await publishWorkflow(currentWorkflowId.value, true, true)
    if (res.webhook_secret) {
      revealedSecret.value = res.webhook_secret
      secretDialogVisible.value = true
    }
    MessagePlugin.success(copy.value.toasts.secretRotated)
  } catch (err: any) {
    MessagePlugin.error(err?.error || err?.message || copy.value.toasts.publishFailed)
  }
}

async function copySecret() {
  try {
    await navigator.clipboard.writeText(revealedSecret.value)
    MessagePlugin.success(copy.value.toasts.secretCopied)
  } catch {
    MessagePlugin.info(copy.value.toasts.manualCopy)
  }
}

function handleRunUpdated(run: WorkflowRun | null) {
  activeRun.value = run
  if (!run) return
  const execMap = new Map<string, WorkflowNodeExecution>()
  for (const n of run.nodes || []) {
    execMap.set(n.node_id, n)
  }
  flowNodes.value = flowNodes.value.map((node) => {
    const exec = execMap.get(node.id)
    return {
      ...node,
      data: {
        ...node.data,
        execStatus: exec?.status,
        durationMs: exec?.duration_ms,
        execError: exec?.error_message,
      },
    }
  })
  flowEdges.value = flowEdges.value.map((e) => {
    const srcExec = execMap.get(e.source)
    return {
      ...e,
      animated: srcExec?.status === 'running',
    }
  })
}

function clearRunOverlay() {
  activeRun.value = null
  flowNodes.value = flowNodes.value.map((n) => ({
    ...n,
    data: { ...n.data, execStatus: undefined, durationMs: undefined, execError: undefined },
  }))
  flowEdges.value = flowEdges.value.map((e) => ({ ...e, animated: false }))
}

function createBlankDraft(skipDirtyCheck = false) {
  if (!skipDirtyCheck && !confirmDiscardIfDirty()) return
  currentWorkflowId.value = ''
  currentCreatedBy.value = authStore.currentUserId
  workflowName.value = copy.value.toasts.newWorkflow
  workflowDescription.value = ''
  currentVersion.value = 1
  isPublished.value = false
  selectedNodeId.value = ''
  selectedEdgeId.value = ''
  activeRun.value = null
  validationErrors.value = []
  loadGraphToCanvas(createStarterBlankGraph(), true)
  listDrawerVisible.value = false
  void router.replace('/platform/workflows')
}

function openTemplatePickerFromDrawer() {
  listDrawerVisible.value = false
  templateDialogVisible.value = true
}

function applyTemplate(tpl: WorkflowTemplate, skipDirtyCheck = false) {
  if (!skipDirtyCheck && !confirmDiscardIfDirty()) return
  currentWorkflowId.value = ''
  currentCreatedBy.value = authStore.currentUserId
  workflowName.value = tpl.name
  workflowDescription.value = tpl.description
  currentVersion.value = 1
  isPublished.value = false
  selectedNodeId.value = ''
  selectedEdgeId.value = ''
  activeRun.value = null
  validationErrors.value = []
  loadGraphToCanvas(JSON.parse(JSON.stringify(tpl.graph)), true)
  templateDialogVisible.value = false
  MessagePlugin.success(formatWfText(copy.value.toasts.tplLoaded, { name: tpl.name }))
}

async function selectWorkflow(id: string, skipDirtyCheck = false) {
  if (!skipDirtyCheck && id !== currentWorkflowId.value && !confirmDiscardIfDirty()) return
  try {
    const def = await getWorkflow(id)
    currentWorkflowId.value = def.id
    currentCreatedBy.value = def.created_by || ''
    workflowName.value = def.name
    workflowDescription.value = def.description
    currentVersion.value = def.version
    isPublished.value = def.is_published
    selectedNodeId.value = ''
    selectedEdgeId.value = ''
    activeRun.value = null
    validationErrors.value = []
    loadGraphToCanvas(def.graph, true)
    listDrawerVisible.value = false
    if (route.params.workflowId !== def.id || route.query.id) {
      const preservedQuery: Record<string, any> = { ...route.query }
      delete preservedQuery.id
      void router.replace({
        path: `/platform/workflows/${encodeURIComponent(def.id)}`,
        query: preservedQuery,
      })
    }
  } catch (err: any) {
    MessagePlugin.error(err?.error || err?.message || copy.value.toasts.loadFailed)
  }
}

async function handleDeleteWorkflow(wf: WorkflowDefinition) {
  try {
    await deleteWorkflow(wf.id)
    MessagePlugin.success(formatWfText(copy.value.toasts.deleted, { name: wf.name }))
    if (wf.id === currentWorkflowId.value) {
      createBlankDraft(true)
    }
    await refreshWorkflowList()
  } catch (err: any) {
    MessagePlugin.error(err?.error || err?.message || copy.value.toasts.deleteFailed)
  }
}

async function refreshWorkflowList() {
  try {
    const res = await listWorkflows({ page: 1, page_size: 50 })
    workflows.value = res.items || []
  } catch {
    workflows.value = []
  }
}

async function loadAuxiliaryCatalogs() {
  try {
    const kbRes = await get<{ data?: Array<{ id: string; name: string }> }>('/api/v1/knowledge-bases')
    if (Array.isArray(kbRes.data)) {
      knowledgeBases.value = kbRes.data.map((k) => ({ id: k.id, name: k.name }))
    }
  } catch {
    // Optional helper dropdown
  }
  try {
    const agRes = await get<{ data?: Array<{ id: string; name: string }> }>('/api/v1/agents')
    if (Array.isArray(agRes.data)) {
      agents.value = agRes.data.map((a) => ({ id: a.id, name: a.name }))
    }
  } catch {
    // Optional helper dropdown
  }
  try {
    const modelRes = await get<{ data?: Array<{ id: string; name: string; display_name?: string; type?: string }> }>(
      '/api/v1/models',
    )
    if (Array.isArray(modelRes.data)) {
      chatModels.value = modelRes.data
        .filter((m) => !m.type || m.type === 'KnowledgeQA')
        .map((m) => ({ id: m.id, name: (m.display_name || m.name || m.id).trim() }))
    }
  } catch {
    // Optional helper dropdown
  }
  const tid = authStore.effectiveTenantId
  if (tid) {
    await loadExternalDataSourcesCatalog(tid)
    try {
      const list = await fetchAllTenantMembers(Number(tid))
      const eligibleRoles = new Set(['owner', 'admin', 'contributor'])
      workspaceMembers.value = list
        .filter((m) => m.status === 'active' && eligibleRoles.has(String(m.role || '').toLowerCase()))
        .map((m) => ({
          user_id: m.user_id,
          username: m.username,
          email: m.email,
          role: m.role,
        }))
    } catch {
      // Optional helper dropdown
    }
  }
}

async function loadExternalDataSourcesCatalog(tid: number | string) {
  if (!authStore.hasRole('admin') && !authStore.isCompanyAdmin) {
    dataSources.value = []
    return
  }
  try {
    const useCompanyRootPin =
      !authStore.hasRole('admin') && authStore.isCompanyAdmin && Boolean(authStore.companyRootTenantId)
    const targetTid = useCompanyRootPin ? Number(authStore.companyRootTenantId) : tid
    const reqCfg = useCompanyRootPin
      ? { headers: { 'X-Tenant-ID': String(authStore.companyRootTenantId) } }
      : undefined
    const dsRes = await listExternalDataSources(targetTid, reqCfg)
    if (Array.isArray(dsRes.data)) {
      dataSources.value = dsRes.data
        .filter((d) => d.enabled !== false)
        .map((d) => ({ id: d.id, name: d.name, driver: d.driver }))
    }
  } catch {
    dataSources.value = []
  }
}

function resolveRouteWorkflowId(): string {
  const fromParam = typeof route.params.workflowId === 'string' ? route.params.workflowId.trim() : ''
  if (fromParam) return fromParam
  const fromQuery = typeof route.query.id === 'string' ? route.query.id.trim() : ''
  return fromQuery
}

function resolveRouteRunId(): string {
  return typeof route.query.run_id === 'string' ? route.query.run_id.trim() : ''
}

async function openDeepLinkedRun(runId: string) {
  const cleanRunId = runId.trim()
  if (!cleanRunId) return
  const key = `${currentWorkflowId.value}:${cleanRunId}`
  if (lastOpenedDeepLinkKey === key && runDrawerVisible.value && activeRun.value?.id === cleanRunId) {
    return
  }
  lastOpenedDeepLinkKey = key
  deepLinkedRunId.value = cleanRunId
  runDrawerVisible.value = true
  try {
    const full = await getWorkflowRun(cleanRunId)
    handleRunUpdated(full)
  } catch {
    // WorkflowRunDrawer also handles loading/displaying errors if run is inaccessible
  }
}

function handleCloseRunDrawer() {
  runDrawerVisible.value = false
  deepLinkedRunId.value = ''
  lastOpenedDeepLinkKey = ''
  if (route.query.run_id) {
    const nextQuery: Record<string, any> = { ...route.query }
    delete nextQuery.run_id
    void router.replace({ path: route.path, query: nextQuery })
  }
}

function goBackOffice() {
  void router.push('/platform/office')
}

function runStatusLabel(status: string): string {
  return copy.value.runDrawer.statuses[status] || status
}

onBeforeRouteLeave(() => {
  return confirmDiscardIfDirty()
})

watch(
  () => [route.params.workflowId, route.query.id, route.query.run_id] as const,
  async () => {
    const targetWfId = resolveRouteWorkflowId()
    const targetRunId = resolveRouteRunId()
    if (targetWfId && targetWfId !== currentWorkflowId.value) {
      await selectWorkflow(targetWfId, true)
    }
    if (targetRunId) {
      await openDeepLinkedRun(targetRunId)
    }
  },
)

onMounted(async () => {
  window.addEventListener('keydown', onKeyDown)
  window.addEventListener('beforeunload', onBeforeUnload)
  workflowName.value = copy.value.toasts.untitledWorkflow

  const initialWfId = resolveRouteWorkflowId()
  const initialRunId = resolveRouteRunId()

  const [tplList] = await Promise.all([
    listWorkflowTemplates().catch(() => []),
    refreshWorkflowList(),
    loadAuxiliaryCatalogs(),
  ])
  templates.value = tplList

  if (initialWfId) {
    await selectWorkflow(initialWfId, true)
  } else if (workflows.value.length > 0) {
    await selectWorkflow(workflows.value[0].id, true)
  } else if (templates.value.length > 0) {
    applyTemplate(templates.value[0], true)
  } else {
    createBlankDraft(true)
  }

  if (initialRunId) {
    await openDeepLinkedRun(initialRunId)
  }
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeyDown)
  window.removeEventListener('beforeunload', onBeforeUnload)
})
</script>

<style scoped>
.wf-studio {
  height: 100%;
  min-height: 0;
  overflow: hidden;
  display: flex;
  flex-direction: column;
  background: var(--td-bg-color-page);
  color: var(--td-text-color-primary);
}

.wf-topbar {
  height: 54px;
  padding: 0 14px;
  background: var(--td-bg-color-container);
  border-bottom: 1px solid var(--td-component-stroke);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-shrink: 0;
}

.wf-topbar-left,
.wf-topbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.wf-title-wrap {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-left: 4px;
}

.wf-name-input {
  width: 210px;
}

.wf-val-banner {
  padding: 8px 16px;
  background: color-mix(in srgb, var(--td-error-color) 11%, transparent);
  border-bottom: 1px solid color-mix(in srgb, var(--td-error-color) 28%, transparent);
  color: var(--td-error-color);
  font-size: var(--app-text-xs);
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.wf-val-banner-left {
  display: flex;
  align-items: center;
  gap: 8px;
}

.wf-body {
  flex: 1;
  min-height: 0;
  display: grid;
  grid-template-columns: 248px 1fr 330px;
}

.wf-palette {
  border-right: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-container);
  display: flex;
  flex-direction: column;
  min-height: 0;
}

.wf-palette-head {
  padding: 12px 14px;
  border-bottom: 1px solid var(--td-component-stroke);
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.wf-palette-title {
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.wf-palette-hint {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.wf-palette-scroll {
  flex: 1;
  overflow-y: auto;
  padding: 12px 10px 20px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.wf-cat-group {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.wf-cat-label {
  font-size: var(--app-text-2xs);
  font-weight: 600;
  color: var(--td-text-color-placeholder);
  padding: 0 4px;
}

.wf-cat-items {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.wf-palette-card {
  width: 100%;
  text-align: left;
  border: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-secondarycontainer);
  border-radius: var(--app-radius-md);
  padding: 8px 9px;
  display: flex;
  align-items: center;
  gap: 9px;
  cursor: grab;
  transition: border-color var(--app-motion-fast), background-color var(--app-motion-fast), transform var(--app-motion-fast);
}

.wf-palette-card:hover {
  border-color: var(--wf-accent);
  background: var(--td-bg-color-container);
  transform: translateY(-1px);
}

.wf-palette-icon {
  width: 28px;
  height: 28px;
  border-radius: var(--app-radius-sm);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--wf-accent);
  background: color-mix(in srgb, var(--wf-accent) 14%, transparent);
  flex-shrink: 0;
}

.wf-palette-text {
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.wf-palette-name {
  font-size: var(--app-text-xs);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.wf-palette-desc {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.wf-canvas-wrap {
  position: relative;
  min-width: 0;
  min-height: 0;
  background: var(--td-bg-color-page);
}

.wf-vue-flow {
  width: 100%;
  height: 100%;
}

.wf-canvas-run-pill {
  position: absolute;
  top: 14px;
  left: 50%;
  transform: translateX(-50%);
  z-index: 6;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 6px 12px;
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-container);
  border: 1px solid var(--td-component-border);
  box-shadow: 0 6px 18px color-mix(in srgb, var(--td-text-color-primary) 12%, transparent);
  font-size: var(--app-text-xs);
  cursor: pointer;
}

.wf-pill-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--td-brand-color);
}

.dot-completed {
  background: var(--td-success-color);
}

.dot-waiting_approval {
  background: var(--td-warning-color);
}

.dot-failed {
  background: var(--td-error-color);
}

.wf-right-panel {
  border-left: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-container);
  min-height: 0;
  overflow: hidden;
}

.wf-overview-panel {
  height: 100%;
  overflow-y: auto;
  padding: 16px 16px 72px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.wf-overview-title {
  font-size: var(--app-text-base);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.wf-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.wf-label {
  font-size: var(--app-text-xs);
  font-weight: 600;
  color: var(--td-text-color-secondary);
}

.wf-stats-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
}

.wf-stat-box {
  background: var(--td-bg-color-secondarycontainer);
  border-radius: var(--app-radius-md);
  padding: 12px;
  text-align: center;
}

.wf-stat-val {
  font-size: var(--app-text-xl);
  font-weight: 700;
  color: var(--td-brand-color);
}

.wf-stat-key {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);
  margin-top: 2px;
}

.wf-webhook-box,
.wf-guide-card {
  background: var(--td-bg-color-secondarycontainer);
  border-radius: var(--app-radius-md);
  padding: 12px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.wf-hint-text {
  font-size: var(--app-text-xs);
  line-height: 1.5;
  color: var(--td-text-color-secondary);
}

.wf-webhook-url {
  display: flex;
  flex-direction: column;
  gap: 8px;
  font-size: var(--app-text-2xs);
  word-break: break-all;
}

.wf-guide-list {
  margin: 0;
  padding-left: 16px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: var(--app-text-xs);
  line-height: 1.5;
  color: var(--td-text-color-secondary);
}

.wf-list-drawer {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.wf-list-actions {
  display: flex;
  gap: 8px;
}

.wf-empty-list {
  padding: 28px 0;
  text-align: center;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.wf-list-items {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.wf-list-card {
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  padding: 12px;
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 6px;
  transition: border-color var(--app-motion-fast), background-color var(--app-motion-fast);
}

.wf-list-card:hover,
.wf-list-card.is-active {
  border-color: var(--td-brand-color);
  background: color-mix(in srgb, var(--td-brand-color) 6%, transparent);
}

.wf-list-card-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.wf-list-card-name {
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.wf-list-card-desc {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.wf-list-card-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.wf-tpl-grid {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 12px;
}

.wf-tpl-card {
  border: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-secondarycontainer);
  border-radius: var(--app-radius-lg);
  padding: 14px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.wf-tpl-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.wf-tpl-nodes {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.wf-tpl-name {
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.wf-tpl-desc {
  flex: 1;
  font-size: var(--app-text-xs);
  line-height: 1.5;
  color: var(--td-text-color-secondary);
}

.wf-secret-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
  font-size: var(--app-text-sm);
}

.wf-secret-code {
  padding: 10px 12px;
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-secondarycontainer);
  border: 1px solid var(--td-component-border);
  font-family: monospace;
  word-break: break-all;
}

.wf-palette-card:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}
</style>
