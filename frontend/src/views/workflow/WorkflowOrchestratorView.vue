<template>
  <div class="wf-studio">
    <!-- Top Toolbar -->
    <header class="wf-topbar">
      <div class="wf-topbar-left">
        <t-button variant="outline" size="small" @click="goBackOffice">
          <template #icon><t-icon name="chevron-left" /></template>
          返回办公室
        </t-button>

        <t-button variant="outline" size="small" @click="listDrawerVisible = true">
          <template #icon><t-icon name="view-list" /></template>
          工作流列表 ({{ workflows.length }})
        </t-button>

        <t-button
          variant="outline"
          size="small"
          :disabled="!canEditWorkflow"
          @click="templateDialogVisible = true"
        >
          <template #icon><t-icon name="app" /></template>
          从模板创建
        </t-button>

        <div class="wf-title-wrap">
          <t-input
            v-model="workflowName"
            size="small"
            class="wf-name-input"
            :disabled="!canEditWorkflow"
            placeholder="输入工作流名称..."
          />
          <t-tag size="small" variant="light" theme="primary">v{{ currentVersion }}</t-tag>
          <t-tag
            size="small"
            variant="light"
            :theme="isPublished ? 'success' : 'warning'"
          >
            {{ isPublished ? '已发布' : '草稿' }}
          </t-tag>
          <t-tag v-if="!canEditWorkflow" size="small" variant="light" theme="default">
            只读预览
          </t-tag>
        </div>
      </div>

      <div class="wf-topbar-right">
        <t-tooltip content="撤销 (Undo)">
          <t-button variant="outline" size="small" :disabled="!canEditWorkflow || !canUndo" @click="handleUndo">
            <template #icon><t-icon name="rollback" /></template>
          </t-button>
        </t-tooltip>
        <t-tooltip content="重做 (Redo)">
          <t-button variant="outline" size="small" :disabled="!canEditWorkflow || !canRedo" @click="handleRedo">
            <template #icon><t-icon name="rollfront" /></template>
          </t-button>
        </t-tooltip>
        <t-button variant="outline" size="small" :disabled="!canEditWorkflow" @click="handleAutoLayout">
          <template #icon><t-icon name="view-module" /></template>
          自动布局
        </t-button>
        <t-button variant="outline" size="small" :loading="validating" @click="handleValidate">
          <template #icon><t-icon name="check-circle" /></template>
          校验 DAG
        </t-button>
        <t-tooltip :content="canEditWorkflow ? '保存当前工作流草稿' : '只读成员无法保存或修改工作流'">
          <t-button variant="outline" size="small" :loading="saving" :disabled="!canEditWorkflow" @click="handleSave">
            <template #icon><t-icon name="save" /></template>
            保存
          </t-button>
        </t-tooltip>
        <t-tooltip :content="canAdminWorkflow ? '发布后可被助手与 Webhook 触发' : '仅空间管理员可发布或取消发布工作流'">
          <t-button
            variant="outline"
            size="small"
            :theme="isPublished ? 'default' : 'success'"
            :loading="publishing"
            :disabled="!currentWorkflowId || !canAdminWorkflow"
            @click="handleTogglePublish"
          >
            <template #icon><t-icon :name="isPublished ? 'pause-circle' : 'upload'" /></template>
            {{ isPublished ? '取消发布' : '发布上线' }}
          </t-button>
        </t-tooltip>
        <t-button theme="primary" size="small" @click="runDrawerVisible = true">
          <template #icon><t-icon name="play-circle" /></template>
          {{ canEditWorkflow ? '试运行 / 追踪' : '运行历史' }}
        </t-button>
      </div>
    </header>

    <!-- Validation Error Banner -->
    <div v-if="validationErrors.length > 0" class="wf-val-banner">
      <div class="wf-val-banner-left">
        <t-icon name="error-circle-filled" size="16px" />
        <span>DAG 校验发现 {{ validationErrors.length }} 项问题：{{ validationErrors[0].message }}</span>
      </div>
      <t-button size="small" variant="text" @click="validationErrors = []">关闭</t-button>
    </div>

    <!-- Main 3-column Studio Body -->
    <div class="wf-body">
      <!-- Left: 12-Node Palette -->
      <aside class="wf-palette">
        <div class="wf-palette-head">
          <span class="wf-palette-title">节点组件库 (12)</span>
          <span class="wf-palette-hint">拖拽或点击添加到画布</span>
        </div>
        <div class="wf-palette-scroll">
          <div
            v-for="cat in WORKFLOW_CATEGORY_META"
            :key="cat.key"
            class="wf-cat-group"
          >
            <div class="wf-cat-label">{{ cat.label }}</div>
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
                  <span class="wf-palette-name">{{ spec.label }}</span>
                  <span class="wf-palette-desc">{{ spec.shortDesc }}</span>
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
          @pane-click="selectedNodeId = ''"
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
          <span>最近运行：{{ runStatusLabel(activeRun.status) }}</span>
          <t-button size="small" variant="text" @click.stop="clearRunOverlay">清除高亮</t-button>
        </div>
      </main>

      <!-- Right: Node Inspector OR Workflow Overview -->
      <aside class="wf-right-panel">
        <WorkflowNodeInspector
          v-if="selectedWorkflowNode"
          :node="selectedWorkflowNode"
          :graph="currentGraph"
          :workflow-id="currentWorkflowId"
          :knowledge-bases="knowledgeBases"
          :agents="agents"
          :read-only="!canEditWorkflow"
          @update-node="handleUpdateNode"
          @delete-node="handleDeleteNode"
        />
        <div v-else class="wf-overview-panel">
          <div class="wf-overview-title">工作流概览</div>
          <div class="wf-field">
            <label class="wf-label">工作流说明</label>
            <t-textarea
              v-model="workflowDescription"
              :disabled="!canEditWorkflow"
              :autosize="{ minRows: 3, maxRows: 6 }"
              placeholder="简要描述该工作流的业务目标、触发条件与使用方式..."
            />
          </div>

          <div class="wf-stats-grid">
            <div class="wf-stat-box">
              <div class="wf-stat-val">{{ flowNodes.length }}</div>
              <div class="wf-stat-key">节点数</div>
            </div>
            <div class="wf-stat-box">
              <div class="wf-stat-val">{{ flowEdges.length }}</div>
              <div class="wf-stat-key">连线数</div>
            </div>
          </div>

          <div v-if="currentWorkflowId && isPublished" class="wf-webhook-box">
            <div class="wf-label">发布状态</div>
            <div class="wf-hint-text">
              该工作流已发布：风帆助手可直接通过内置工具 `run_agent_workflow` 发现并调用它。
            </div>
            <div v-if="currentTriggerType === 'webhook'" class="wf-webhook-url">
              <code>POST /api/v1/workflows/{{ currentWorkflowId }}/webhook</code>
              <t-button v-if="canAdminWorkflow" size="small" variant="outline" @click="handleRotateSecret">
                重置 Webhook 密钥
              </t-button>
            </div>
          </div>

          <div class="wf-guide-card">
            <div class="wf-label">编排提示</div>
            <ul class="wf-guide-list">
              <li>点击画布上任意节点即可配置提示词、知识库、条件分支或审批门禁。</li>
              <li>从节点右侧端口拖拽到目标节点左侧端口建立连线；连线自动实时防环。</li>
              <li>点击「试运行 / 追踪」可在画布上实时查看 SSE 节点高亮与人工审批续跑。</li>
            </ul>
          </div>
        </div>
      </aside>
    </div>

    <!-- Workflow List Drawer -->
    <t-drawer
      v-model:visible="listDrawerVisible"
      header="工作区工作流列表"
      size="420px"
      :footer="false"
    >
      <div class="wf-list-drawer">
        <div class="wf-list-actions">
          <t-button theme="primary" size="small" :disabled="!canEditWorkflow" @click="createBlankDraft">
            <template #icon><t-icon name="add" /></template>
            新建空白工作流
          </t-button>
          <t-button variant="outline" size="small" :disabled="!canEditWorkflow" @click="openTemplatePickerFromDrawer">
            从模板新建
          </t-button>
        </div>
        <div v-if="workflows.length === 0" class="wf-empty-list">
          当前工作区还没有保存的工作流，可以从模板快速开始。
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
                {{ wf.is_published ? '已发布' : '草稿' }}
              </t-tag>
            </div>
            <div class="wf-list-card-desc">{{ wf.description || '暂无描述' }}</div>
            <div class="wf-list-card-foot">
              <span>v{{ wf.version }} · {{ wf.trigger_type }} · {{ wf.graph?.nodes?.length || 0 }} 节点</span>
              <t-button
                v-if="canAdminWorkflow"
                size="small"
                theme="danger"
                variant="text"
                @click.stop="handleDeleteWorkflow(wf)"
              >
                删除
              </t-button>
            </div>
          </div>
        </div>
      </div>
    </t-drawer>

    <!-- Starter Templates Dialog -->
    <t-dialog
      v-model:visible="templateDialogVisible"
      header="选择企业工作流模板"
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
            <span class="wf-tpl-nodes">{{ tpl.graph.nodes.length }} 个节点</span>
          </div>
          <div class="wf-tpl-name">{{ tpl.name }}</div>
          <div class="wf-tpl-desc">{{ tpl.description }}</div>
          <t-button theme="primary" size="small" block @click="applyTemplate(tpl)">
            使用此模板创建
          </t-button>
        </div>
      </div>
    </t-dialog>

    <!-- Webhook Secret One-Time Reveal Dialog -->
    <t-dialog
      v-model:visible="secretDialogVisible"
      header="Webhook 密钥（仅展示一次，请妥善保存）"
      width="520px"
      :cancel-btn="null"
      confirm-btn="我已保存"
      @confirm="secretDialogVisible = false"
    >
      <div class="wf-secret-body">
        <p>调用外部 Webhook 触发该工作流时，请携带请求头 <code>X-Workflow-Secret</code>：</p>
        <div class="wf-secret-code">{{ revealedSecret }}</div>
        <t-button size="small" variant="outline" @click="copySecret">复制密钥</t-button>
      </div>
    </t-dialog>

    <!-- Run & Live Trace Drawer -->
    <WorkflowRunDrawer
      :visible="runDrawerVisible"
      :workflow-id="currentWorkflowId"
      :graph="currentGraph"
      :before-run="ensureSavedBeforeRun"
      :read-only="!canEditWorkflow"
      @close="runDrawerVisible = false"
      @run-updated="handleRunUpdated"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, shallowRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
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
  listWorkflowTemplates,
  listWorkflows,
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
import { get } from '@/utils/request'
import { useAuthStore } from '@/stores/auth'
import WorkflowNodeCard from '@/components/workflow/WorkflowNodeCard.vue'
import WorkflowNodeInspector from '@/components/workflow/WorkflowNodeInspector.vue'
import WorkflowRunDrawer from '@/components/workflow/WorkflowRunDrawer.vue'
import {
  WORKFLOW_CATEGORY_META,
  WORKFLOW_NODE_SPECS,
  autoLayoutGraph,
  createStarterBlankGraph,
  createWorkflowNode,
  wouldCreateCycle,
  type WorkflowNodeCategory,
} from '@/components/workflow/workflowModel'

const route = useRoute()
const router = useRouter()
const authStore = useAuthStore()
const { screenToFlowCoordinate, fitView } = useVueFlow()

const canEditWorkflow = computed(() => authStore.hasRole('contributor') || authStore.isCompanyAdmin)
const canAdminWorkflow = computed(() => authStore.hasRole('admin') || authStore.isCompanyAdmin)

const workflows = ref<WorkflowDefinition[]>([])
const templates = ref<WorkflowTemplate[]>([])
const knowledgeBases = ref<Array<{ id: string; name: string }>>([])
const agents = ref<Array<{ id: string; name: string }>>([])

const currentWorkflowId = ref('')
const workflowName = ref('未命名工作流')
const workflowDescription = ref('')
const currentVersion = ref(1)
const isPublished = ref(false)
const selectedNodeId = ref('')
const validationErrors = ref<WorkflowValidationIssue[]>([])

const flowNodes = shallowRef<Node[]>([])
const flowEdges = shallowRef<Edge[]>([])
const activeRun = ref<WorkflowRun | null>(null)

const saving = ref(false)
const validating = ref(false)
const publishing = ref(false)
const listDrawerVisible = ref(false)
const templateDialogVisible = ref(false)
const runDrawerVisible = ref(false)
const secretDialogVisible = ref(false)
const revealedSecret = ref('')

// Undo / Redo snapshot stack
const undoStack = ref<string[]>([])
const redoStack = ref<string[]>([])
const canUndo = computed(() => undoStack.value.length > 1)
const canRedo = computed(() => redoStack.value.length > 0)

function specsByCategory(cat: WorkflowNodeCategory) {
  return WORKFLOW_NODE_SPECS.filter((s) => s.category === cat)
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

function loadGraphToCanvas(graph: WorkflowGraph, resetHistory = true) {
  flowNodes.value = toFlowNodes(graph.nodes || [], activeRun.value)
  flowEdges.value = toFlowEdges(graph.edges || [])
  if (resetHistory) {
    undoStack.value = [serializeGraph(currentGraph.value)]
    redoStack.value = []
  }
  setTimeout(() => {
    void fitView({ padding: 0.2 })
  }, 60)
}

function pushUndoSnapshot() {
  const snap = serializeGraph(currentGraph.value)
  if (undoStack.value[undoStack.value.length - 1] === snap) return
  undoStack.value.push(snap)
  if (undoStack.value.length > 40) undoStack.value.shift()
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
}

function onConnect(conn: Connection) {
  if (!canEditWorkflow.value) return
  if (!conn.source || !conn.target) return
  if (wouldCreateCycle(currentGraph.value.edges, conn.source, conn.target)) {
    MessagePlugin.warning('检测到回环依赖，已自动拦截该连线（DAG 不允许成环）')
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
    MessagePlugin.warning('每个工作流仅允许包含 1 个触发器节点')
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
  MessagePlugin.success('已按 DAG 拓扑层级自动排版')
}

async function handleValidate(): Promise<boolean> {
  validating.value = true
  try {
    const res = await validateWorkflowGraph(currentGraph.value)
    if (res.valid) {
      validationErrors.value = []
      MessagePlugin.success(`DAG 校验通过（共 ${res.topological_order?.length || 0} 个节点，无环路）`)
      return true
    }
    validationErrors.value = res.errors || []
    MessagePlugin.error(res.errors?.[0]?.message || '工作流 DAG 校验未通过')
    return false
  } catch (err: any) {
    MessagePlugin.error(err?.message || '校验失败')
    return false
  } finally {
    validating.value = false
  }
}

async function handleSave(): Promise<string | null> {
  if (!workflowName.value.trim()) {
    MessagePlugin.warning('请填写工作流名称')
    return null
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
      void router.replace(`/platform/workflows/${encodeURIComponent(saved.id)}`)
    }
    currentVersion.value = saved.version
    isPublished.value = saved.is_published
    validationErrors.value = []
    MessagePlugin.success(`已保存工作流（v${saved.version}）`)
    await refreshWorkflowList()
    return saved.id
  } catch (err: any) {
    const issues = err?.validation?.errors
    if (Array.isArray(issues)) validationErrors.value = issues
    MessagePlugin.error(err?.error || err?.message || '保存工作流失败')
    return null
  } finally {
    saving.value = false
  }
}

async function ensureSavedBeforeRun(): Promise<string | null> {
  return handleSave()
}

async function handleTogglePublish() {
  if (!currentWorkflowId.value) return
  publishing.value = true
  try {
    const target = !isPublished.value
    const res = await publishWorkflow(currentWorkflowId.value, target, false)
    isPublished.value = res.workflow.is_published
    if (res.webhook_secret) {
      revealedSecret.value = res.webhook_secret
      secretDialogVisible.value = true
    }
    MessagePlugin.success(target ? '工作流已发布上线' : '工作流已取消发布')
    await refreshWorkflowList()
  } catch (err: any) {
    MessagePlugin.error(err?.error || err?.message || '更新发布状态失败')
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
    MessagePlugin.success('已重新生成 Webhook 密钥')
  } catch (err: any) {
    MessagePlugin.error(err?.error || err?.message || '重置密钥失败')
  }
}

async function copySecret() {
  try {
    await navigator.clipboard.writeText(revealedSecret.value)
    MessagePlugin.success('密钥已复制到剪贴板')
  } catch {
    MessagePlugin.info('请手动选中复制')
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

function createBlankDraft() {
  currentWorkflowId.value = ''
  workflowName.value = '新 Agent 工作流'
  workflowDescription.value = ''
  currentVersion.value = 1
  isPublished.value = false
  selectedNodeId.value = ''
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

function applyTemplate(tpl: WorkflowTemplate) {
  currentWorkflowId.value = ''
  workflowName.value = tpl.name
  workflowDescription.value = tpl.description
  currentVersion.value = 1
  isPublished.value = false
  selectedNodeId.value = ''
  activeRun.value = null
  validationErrors.value = []
  loadGraphToCanvas(JSON.parse(JSON.stringify(tpl.graph)), true)
  templateDialogVisible.value = false
  MessagePlugin.success(`已载入模板「${tpl.name}」，可直接保存或试运行`)
}

async function selectWorkflow(id: string) {
  try {
    const def = await getWorkflow(id)
    currentWorkflowId.value = def.id
    workflowName.value = def.name
    workflowDescription.value = def.description
    currentVersion.value = def.version
    isPublished.value = def.is_published
    selectedNodeId.value = ''
    activeRun.value = null
    validationErrors.value = []
    loadGraphToCanvas(def.graph, true)
    listDrawerVisible.value = false
    if (route.params.workflowId !== def.id) {
      void router.replace(`/platform/workflows/${encodeURIComponent(def.id)}`)
    }
  } catch (err: any) {
    MessagePlugin.error(err?.error || err?.message || '加载工作流失败')
  }
}

async function handleDeleteWorkflow(wf: WorkflowDefinition) {
  try {
    await deleteWorkflow(wf.id)
    MessagePlugin.success(`已删除「${wf.name}」`)
    if (wf.id === currentWorkflowId.value) {
      createBlankDraft()
    }
    await refreshWorkflowList()
  } catch (err: any) {
    MessagePlugin.error(err?.error || err?.message || '删除工作流失败（需要管理员权限）')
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
}

function goBackOffice() {
  void router.push('/platform/office')
}

function runStatusLabel(status: string): string {
  const map: Record<string, string> = {
    pending: '排队中',
    running: '运行中',
    waiting_approval: '待人工审批',
    completed: '已完成',
    failed: '执行失败',
    cancelled: '已取消',
  }
  return map[status] || status
}

watch(
  () => route.params.workflowId,
  (wfId) => {
    if (typeof wfId === 'string' && wfId && wfId !== currentWorkflowId.value) {
      void selectWorkflow(wfId)
    }
  },
)

onMounted(async () => {
  const [tplList] = await Promise.all([
    listWorkflowTemplates().catch(() => []),
    refreshWorkflowList(),
    loadAuxiliaryCatalogs(),
  ])
  templates.value = tplList

  const paramId = typeof route.params.workflowId === 'string' ? route.params.workflowId : ''
  if (paramId) {
    await selectWorkflow(paramId)
  } else if (workflows.value.length > 0) {
    await selectWorkflow(workflows.value[0].id)
  } else if (templates.value.length > 0) {
    applyTemplate(templates.value[0])
  } else {
    createBlankDraft()
  }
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
