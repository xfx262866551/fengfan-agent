<template>
  <div class="wf-inspector" v-if="node">
    <div class="wf-insp-head">
      <div class="wf-insp-head-left">
        <span class="wf-insp-icon" :style="{ '--wf-accent': spec.accent }">
          <t-icon :name="spec.icon" size="16px" />
        </span>
        <div>
          <div class="wf-insp-title">{{ spec.label }}</div>
          <div class="wf-insp-id">ID: {{ node.id }}</div>
        </div>
      </div>
      <t-button
        v-if="node.type !== 'trigger' && !readOnly"
        theme="danger"
        variant="text"
        size="small"
        @click="$emit('delete-node', node.id)"
      >
        <template #icon><t-icon name="delete" /></template>
        删除
      </t-button>
    </div>

    <div class="wf-insp-scroll" :class="{ 'is-readonly': readOnly }">
      <div v-if="readOnly" class="wf-readonly-note">
        当前账号为只读权限，节点配置仅可查看。
      </div>
      <div class="wf-field">
        <label class="wf-label">节点名称</label>
        <t-input
          :model-value="node.label"
          placeholder="输入节点名称"
          @update:model-value="(v: any) => emitLabel(String(v))"
        />
      </div>

      <div v-if="variableChips.length > 0 && node.type !== 'trigger'" class="wf-chips-box">
        <div class="wf-chips-title">上游可用变量（点击复制插值表达式）</div>
        <div class="wf-chips-list">
          <button
            v-for="chip in variableChips"
            :key="chip.expr"
            type="button"
            class="wf-var-chip"
            :title="chip.expr"
            @click="copyExpr(chip.expr)"
          >
            {{ chip.label }}
          </button>
        </div>
      </div>

      <!-- 1. TRIGGER -->
      <template v-if="node.type === 'trigger'">
        <div class="wf-field">
          <label class="wf-label">触发方式</label>
          <t-select
            :model-value="cfg.trigger_type || 'manual'"
            :options="triggerTypeOptions"
            @update:model-value="(v: any) => patchConfig('trigger_type', v)"
          />
        </div>
        <template v-if="cfg.trigger_type === 'scheduled'">
          <div class="wf-field">
            <label class="wf-label">Cron 表达式（5 段或 6 段）</label>
            <t-input
              :model-value="cfg.cron || ''"
              placeholder="0 9 * * 1-5"
              @update:model-value="(v: any) => patchConfig('cron', v)"
            />
          </div>
          <div class="wf-field">
            <label class="wf-label">时区</label>
            <t-input
              :model-value="cfg.timezone || 'Asia/Shanghai'"
              placeholder="Asia/Shanghai"
              @update:model-value="(v: any) => patchConfig('timezone', v)"
            />
          </div>
        </template>
        <div v-if="cfg.trigger_type === 'webhook'" class="wf-callout">
          发布工作流后自动生成独立 `X-Workflow-Secret` 密钥，支持外部系统 POST 调用 `/api/v1/workflows/{{ workflowId || ':id' }}/webhook`。
        </div>
        <div class="wf-field">
          <div class="wf-row-head">
            <label class="wf-label">输入参数定义</label>
            <t-button size="small" variant="text" @click="addInputSchemaField">+ 字段</t-button>
          </div>
          <div
            v-for="(item, idx) in inputSchemaList"
            :key="idx"
            class="wf-kv-card"
          >
            <t-input
              size="small"
              :model-value="item.key"
              placeholder="字段键名 (如 query)"
              @update:model-value="(v: any) => updateArrayItem('input_schema', idx, 'key', v)"
            />
            <t-input
              size="small"
              :model-value="item.label"
              placeholder="展示名"
              @update:model-value="(v: any) => updateArrayItem('input_schema', idx, 'label', v)"
            />
            <t-input
              size="small"
              :model-value="String(item.default ?? '')"
              placeholder="试运行默认值"
              @update:model-value="(v: any) => updateArrayItem('input_schema', idx, 'default', v)"
            />
            <t-button size="small" theme="danger" variant="text" @click="removeArrayItem('input_schema', idx)">
              移除
            </t-button>
          </div>
        </div>
      </template>

      <!-- 2. LLM -->
      <template v-else-if="node.type === 'llm'">
        <div class="wf-field">
          <label class="wf-label">指定模型 ID（留空自动跟随工作区默认模型）</label>
          <t-input
            :model-value="cfg.model_id || ''"
            placeholder="留空默认使用公司主模型"
            @update:model-value="(v: any) => patchConfig('model_id', v)"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">系统提示词（System Prompt）</label>
          <t-textarea
            :model-value="cfg.system_prompt || ''"
            :autosize="{ minRows: 2, maxRows: 5 }"
            placeholder="设定角色与输出规范..."
            @update:model-value="(v: any) => patchConfig('system_prompt', v)"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">用户提示词（支持 &#123;&#123;变量&#125;&#125; 插值）</label>
          <t-textarea
            :model-value="cfg.prompt || ''"
            :autosize="{ minRows: 4, maxRows: 8 }"
            placeholder="例如：请结合 {{kb_1.context_text}} 总结 {{input.query}}"
            @update:model-value="(v: any) => patchConfig('prompt', v)"
          />
        </div>
        <div class="wf-field-inline">
          <div class="wf-field">
            <label class="wf-label">温度 (0–2)</label>
            <t-input-number
              :model-value="Number(cfg.temperature ?? 0.3)"
              :min="0"
              :max="2"
              :step="0.1"
              size="small"
              @update:model-value="(v: any) => patchConfig('temperature', Number(v))"
            />
          </div>
          <div class="wf-field">
            <label class="wf-label">JSON 解析模式</label>
            <t-switch
              :model-value="Boolean(cfg.json_mode)"
              @update:model-value="(v: any) => patchConfig('json_mode', Boolean(v))"
            />
          </div>
        </div>
      </template>

      <!-- 3. KB RETRIEVAL -->
      <template v-else-if="node.type === 'kb_retrieval'">
        <div class="wf-field">
          <label class="wf-label">检索词（支持变量插值）</label>
          <t-input
            :model-value="cfg.query || ''"
            placeholder="{{input.query}}"
            @update:model-value="(v: any) => patchConfig('query', v)"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">目标知识库（留空自动在可读库中检索）</label>
          <t-select
            v-if="knowledgeBases.length > 0"
            multiple
            clearable
            :model-value="Array.isArray(cfg.kb_ids) ? cfg.kb_ids : []"
            :options="knowledgeBases.map((kb) => ({ label: kb.name, value: kb.id }))"
            placeholder="选择有权限的知识库"
            @update:model-value="(v: any) => patchConfig('kb_ids', v)"
          />
          <t-input
            v-else
            :model-value="Array.isArray(cfg.kb_ids) ? cfg.kb_ids.join(',') : ''"
            placeholder="逗号分隔知识库 ID（留空自动选择可读库）"
            @update:model-value="(v: any) => patchConfig('kb_ids', String(v).split(',').map((s) => s.trim()).filter(Boolean))"
          />
        </div>
        <div class="wf-field-inline">
          <div class="wf-field">
            <label class="wf-label">Top-K (1–30)</label>
            <t-input-number
              :model-value="Number(cfg.top_k ?? 5)"
              :min="1"
              :max="30"
              size="small"
              @update:model-value="(v: any) => patchConfig('top_k', Number(v))"
            />
          </div>
          <div class="wf-field">
            <label class="wf-label">相似度阈值</label>
            <t-input-number
              :model-value="Number(cfg.threshold ?? 0.25)"
              :min="0"
              :max="1"
              :step="0.05"
              size="small"
              @update:model-value="(v: any) => patchConfig('threshold', Number(v))"
            />
          </div>
        </div>
      </template>

      <!-- 4. EXTERNAL DB -->
      <template v-else-if="node.type === 'external_db'">
        <div class="wf-field">
          <label class="wf-label">数据源 ID（留空自动匹配已启用白名单库）</label>
          <t-input
            :model-value="cfg.datasource_id || ''"
            placeholder="可选，指定外部数据源 ID"
            @update:model-value="(v: any) => patchConfig('datasource_id', v)"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">自然语言查询问题</label>
          <t-textarea
            :model-value="cfg.question || ''"
            :autosize="{ minRows: 3, maxRows: 6 }"
            placeholder="例如：查询本周审批超时的采购单数量"
            @update:model-value="(v: any) => patchConfig('question', v)"
          />
        </div>
        <div class="wf-callout">严格复用平台只读 NL2SQL 安全检查器与表白名单，禁止任何写操作或平台敏感表访问。</div>
      </template>

      <!-- 5. CODE -->
      <template v-else-if="node.type === 'code'">
        <div class="wf-field">
          <label class="wf-label">脚本语言</label>
          <t-select
            :model-value="cfg.language || 'python'"
            :options="[
              { label: 'Python', value: 'python' },
              { label: 'JavaScript', value: 'javascript' },
            ]"
            @update:model-value="(v: any) => patchConfig('language', v)"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">脚本内容</label>
          <t-textarea
            :model-value="cfg.code || ''"
            :autosize="{ minRows: 5, maxRows: 10 }"
            placeholder="在隔离沙箱中执行的清洗脚本..."
            @update:model-value="(v: any) => patchConfig('code', v)"
          />
        </div>
        <div class="wf-callout">安全红线：代码节点仅允许在隔离沙箱执行；未配置沙箱时将明确报错，绝不在宿主机裸跑。</div>
      </template>

      <!-- 6. HTTP REQUEST -->
      <template v-else-if="node.type === 'http_request'">
        <div class="wf-field-inline">
          <div class="wf-field">
            <label class="wf-label">请求方法</label>
            <t-select
              :model-value="cfg.method || 'POST'"
              :options="['GET', 'POST', 'PUT', 'PATCH', 'DELETE'].map((m) => ({ label: m, value: m }))"
              @update:model-value="(v: any) => patchConfig('method', v)"
            />
          </div>
          <div class="wf-field">
            <label class="wf-label">超时（秒，≤30）</label>
            <t-input-number
              :model-value="Number(cfg.timeout_sec ?? 15)"
              :min="1"
              :max="30"
              size="small"
              @update:model-value="(v: any) => patchConfig('timeout_sec', Number(v))"
            />
          </div>
        </div>
        <div class="wf-field">
          <label class="wf-label">目标 URL（支持变量插值，内置 SSRF 拦截）</label>
          <t-input
            :model-value="cfg.url || ''"
            placeholder="https://api.example.com/hook"
            @update:model-value="(v: any) => patchConfig('url', v)"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">请求体（Body）</label>
          <t-textarea
            :model-value="cfg.body || ''"
            :autosize="{ minRows: 3, maxRows: 7 }"
            placeholder='{"message": "{{llm_1.text}}"}'
            @update:model-value="(v: any) => patchConfig('body', v)"
          />
        </div>
      </template>

      <!-- 7. CONDITION -->
      <template v-else-if="node.type === 'condition'">
        <div class="wf-field">
          <label class="wf-label">分支模式</label>
          <t-select
            :model-value="cfg.mode || 'if_else'"
            :options="[
              { label: 'If / Else 二元分支', value: 'if_else' },
              { label: 'Switch 多路分支', value: 'switch' },
            ]"
            @update:model-value="(v: any) => patchConfig('mode', v)"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">左值表达式</label>
          <t-input
            :model-value="cfg.left_expr || ''"
            placeholder="{{vars.risk_level}}"
            @update:model-value="(v: any) => patchConfig('left_expr', v)"
          />
        </div>
        <template v-if="(cfg.mode || 'if_else') === 'if_else'">
          <div class="wf-field">
            <label class="wf-label">比较运算符</label>
            <t-select
              :model-value="cfg.operator || 'not_empty'"
              :options="conditionOperatorOptions"
              @update:model-value="(v: any) => patchConfig('operator', v)"
            />
          </div>
          <div v-if="!['is_empty', 'not_empty'].includes(cfg.operator)" class="wf-field">
            <label class="wf-label">右值对比</label>
            <t-input
              :model-value="cfg.right_expr || ''"
              placeholder="60 或关键字"
              @update:model-value="(v: any) => patchConfig('right_expr', v)"
            />
          </div>
        </template>
        <template v-else>
          <div class="wf-field">
            <div class="wf-row-head">
              <label class="wf-label">Switch 分支项</label>
              <t-button size="small" variant="text" @click="addSwitchCase">+ 分支</t-button>
            </div>
            <div v-for="(item, idx) in switchCases" :key="idx" class="wf-kv-card">
              <t-input
                size="small"
                :model-value="item.value"
                placeholder="匹配值"
                @update:model-value="(v: any) => updateArrayItem('cases', idx, 'value', v)"
              />
              <t-input
                size="small"
                :model-value="item.handle"
                placeholder="端口名 (如 high)"
                @update:model-value="(v: any) => updateArrayItem('cases', idx, 'handle', v)"
              />
              <t-button size="small" theme="danger" variant="text" @click="removeArrayItem('cases', idx)">
                移除
              </t-button>
            </div>
          </div>
        </template>
      </template>

      <!-- 8. LOOP -->
      <template v-else-if="node.type === 'loop'">
        <div class="wf-field-inline">
          <div class="wf-field">
            <label class="wf-label">循环模式</label>
            <t-select
              :model-value="cfg.mode || 'for_each'"
              :options="[
                { label: 'For-Each 遍历数组', value: 'for_each' },
                { label: 'While 条件循环', value: 'while' },
              ]"
              @update:model-value="(v: any) => patchConfig('mode', v)"
            />
          </div>
          <div class="wf-field">
            <label class="wf-label">最大次数（≤50）</label>
            <t-input-number
              :model-value="Number(cfg.max_iterations ?? 10)"
              :min="1"
              :max="50"
              size="small"
              @update:model-value="(v: any) => patchConfig('max_iterations', Math.min(50, Number(v)))"
            />
          </div>
        </div>
        <div v-if="(cfg.mode || 'for_each') === 'for_each'" class="wf-field">
          <label class="wf-label">遍历集合表达式</label>
          <t-input
            :model-value="cfg.items_expr || ''"
            placeholder="{{db_1.rows}} 或 {{input.items}}"
            @update:model-value="(v: any) => patchConfig('items_expr', v)"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">单步执行方式</label>
          <t-select
            :model-value="cfg.step_type || ''"
            :options="[
              { label: '模板字符串渲染（默认）', value: '' },
              { label: '调用子智能体 (sub_agent)', value: 'sub_agent' },
              { label: '调用大模型 (llm)', value: 'llm' },
              { label: '隔离沙箱脚本 (code)', value: 'code' },
              { label: '写入运行变量 (variable)', value: 'variable' },
            ]"
            @update:model-value="(v: any) => patchConfig('step_type', v)"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">单次输出模板（可用 &#123;&#123;vars._loop_index&#125;&#125; / &#123;&#123;vars._loop_item&#125;&#125;）</label>
          <t-textarea
            :model-value="cfg.item_template || ''"
            :autosize="{ minRows: 2, maxRows: 5 }"
            @update:model-value="(v: any) => patchConfig('item_template', v)"
          />
        </div>
      </template>

      <!-- 9. HUMAN APPROVAL -->
      <template v-else-if="node.type === 'human_approval'">
        <div class="wf-field">
          <label class="wf-label">审批单标题</label>
          <t-input
            :model-value="cfg.title || ''"
            placeholder="高风险合同待审批：{{vars.review_title}}"
            @update:model-value="(v: any) => patchConfig('title', v)"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">允许审批的角色（留空默认仅管理员 Admin / Owner）</label>
          <t-select
            multiple
            :model-value="Array.isArray(cfg.approver_roles) ? cfg.approver_roles : []"
            :options="[
              { label: '工作区所有者 (owner)', value: 'owner' },
              { label: '部门/公司管理员 (admin)', value: 'admin' },
              { label: '正式成员 (contributor)', value: 'contributor' },
            ]"
            placeholder="默认仅管理员可审批"
            @update:model-value="(v: any) => patchConfig('approver_roles', v)"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">指定审批人用户 ID（可选，英文逗号分隔，优先级高于角色）</label>
          <t-input
            :model-value="Array.isArray(cfg.approver_ids) ? cfg.approver_ids.join(',') : (cfg.approver_ids || '')"
            placeholder="如 user-legal-1,user-director-2（严禁发起人自审）"
            @update:model-value="(v: any) => patchConfig('approver_ids', String(v).split(',').map((s) => s.trim()).filter(Boolean))"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">审批指引说明</label>
          <t-textarea
            :model-value="cfg.prompt || ''"
            :autosize="{ minRows: 2, maxRows: 5 }"
            @update:model-value="(v: any) => patchConfig('prompt', v)"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">待审材料摘要（支持插值）</label>
          <t-textarea
            :model-value="cfg.summary || ''"
            :autosize="{ minRows: 3, maxRows: 6 }"
            @update:model-value="(v: any) => patchConfig('summary', v)"
          />
        </div>
        <div class="wf-callout">执行到此节点将自动持久化暂停（waiting_approval），审批人点击批准/驳回后自动续跑下游分支。</div>
      </template>

      <!-- 10. SUB AGENT -->
      <template v-else-if="node.type === 'sub_agent'">
        <div class="wf-field">
          <label class="wf-label">目标子智能体（仅限本租户可见）</label>
          <t-select
            v-if="agents.length > 0"
            filterable
            creatable
            :model-value="cfg.agent_id || ''"
            :options="agents.map((a) => ({ label: a.name, value: a.id }))"
            placeholder="选择专属子智能体"
            @update:model-value="(v: any) => patchConfig('agent_id', v)"
          />
          <t-input
            v-else
            :model-value="cfg.agent_id || ''"
            placeholder="输入智能体 ID (如 builtin-smart-reasoning)"
            @update:model-value="(v: any) => patchConfig('agent_id', v)"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">委派任务指令</label>
          <t-textarea
            :model-value="cfg.prompt || ''"
            :autosize="{ minRows: 3, maxRows: 7 }"
            placeholder="请基于 {{input.topic}} 输出专业分析..."
            @update:model-value="(v: any) => patchConfig('prompt', v)"
          />
        </div>
      </template>

      <!-- 11. VARIABLE -->
      <template v-else-if="node.type === 'variable'">
        <div class="wf-field">
          <div class="wf-row-head">
            <label class="wf-label">变量赋值清单（写入 vars.*）</label>
            <t-button size="small" variant="text" @click="addAssignment">+ 变量</t-button>
          </div>
          <div v-for="(item, idx) in assignmentList" :key="idx" class="wf-kv-card">
            <t-input
              size="small"
              :model-value="item.key"
              placeholder="变量名"
              @update:model-value="(v: any) => updateArrayItem('assignments', idx, 'key', v)"
            />
            <t-select
              size="small"
              :model-value="item.mode || 'set'"
              :options="[
                { label: '覆盖 (set)', value: 'set' },
                { label: '拼接 (append)', value: 'append' },
                { label: '累加 (increment)', value: 'increment' },
              ]"
              @update:model-value="(v: any) => updateArrayItem('assignments', idx, 'mode', v)"
            />
            <t-input
              size="small"
              :model-value="item.value_expr"
              placeholder="值或 {{表达式}}"
              @update:model-value="(v: any) => updateArrayItem('assignments', idx, 'value_expr', v)"
            />
            <t-button size="small" theme="danger" variant="text" @click="removeArrayItem('assignments', idx)">
              移除
            </t-button>
          </div>
        </div>
      </template>

      <!-- 12. OUTPUT -->
      <template v-else-if="node.type === 'output'">
        <div class="wf-field">
          <div class="wf-row-head">
            <label class="wf-label">最终输出字段映射</label>
            <t-button size="small" variant="text" @click="addOutputField">+ 字段</t-button>
          </div>
          <div v-for="(item, idx) in outputList" :key="idx" class="wf-kv-card">
            <t-input
              size="small"
              :model-value="item.key"
              placeholder="输出键名"
              @update:model-value="(v: any) => updateArrayItem('outputs', idx, 'key', v)"
            />
            <t-input
              size="small"
              :model-value="item.value_expr"
              placeholder="取值表达式 (如 {{llm_1.text}})"
              @update:model-value="(v: any) => updateArrayItem('outputs', idx, 'value_expr', v)"
            />
            <t-button size="small" theme="danger" variant="text" @click="removeArrayItem('outputs', idx)">
              移除
            </t-button>
          </div>
        </div>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import type { WorkflowGraph, WorkflowNode } from '@/api/agentWorkflow'
import { collectUpstreamVariableChips, getNodeSpec } from './workflowModel'

const props = defineProps<{
  node: WorkflowNode | null
  graph: WorkflowGraph
  workflowId?: string
  knowledgeBases: Array<{ id: string; name: string }>
  agents: Array<{ id: string; name: string }>
  readOnly?: boolean
}>()

const emit = defineEmits<{
  (e: 'update-node', nodeId: string, patch: Partial<WorkflowNode>): void
  (e: 'delete-node', nodeId: string): void
}>()

const spec = computed(() => getNodeSpec(props.node?.type || 'trigger'))
const cfg = computed<Record<string, any>>(() => props.node?.config || {})
const variableChips = computed(() =>
  props.node ? collectUpstreamVariableChips(props.graph, props.node.id) : [],
)

const triggerTypeOptions = [
  { label: '手动 / 助手触发 (manual)', value: 'manual' },
  { label: '定时计划 (scheduled Cron)', value: 'scheduled' },
  { label: '外部 Webhook 触发 (webhook)', value: 'webhook' },
  { label: '事件驱动 (event)', value: 'event' },
]

const conditionOperatorOptions = [
  { label: '非空 (not_empty)', value: 'not_empty' },
  { label: '为空 (is_empty)', value: 'is_empty' },
  { label: '等于 (eq)', value: 'eq' },
  { label: '不等于 (neq)', value: 'neq' },
  { label: '包含 (contains)', value: 'contains' },
  { label: '不包含 (not_contains)', value: 'not_contains' },
  { label: '大于 (gt)', value: 'gt' },
  { label: '大于等于 (gte)', value: 'gte' },
  { label: '小于 (lt)', value: 'lt' },
  { label: '小于等于 (lte)', value: 'lte' },
  { label: '正则匹配 (regex)', value: 'regex' },
]

const inputSchemaList = computed<any[]>(() =>
  Array.isArray(cfg.value.input_schema) ? cfg.value.input_schema : [],
)
const switchCases = computed<any[]>(() =>
  Array.isArray(cfg.value.cases) ? cfg.value.cases : [],
)
const assignmentList = computed<any[]>(() =>
  Array.isArray(cfg.value.assignments) ? cfg.value.assignments : [],
)
const outputList = computed<any[]>(() =>
  Array.isArray(cfg.value.outputs) ? cfg.value.outputs : [],
)

function emitLabel(label: string) {
  if (!props.node || props.readOnly) return
  emit('update-node', props.node.id, { label })
}

function patchConfig(key: string, value: any) {
  if (!props.node || props.readOnly) return
  emit('update-node', props.node.id, {
    config: { ...(props.node.config || {}), [key]: value },
  })
}

function updateArrayItem(listKey: string, idx: number, field: string, value: any) {
  if (!props.node) return
  const list = Array.isArray(cfg.value[listKey]) ? cfg.value[listKey].map((x: any) => ({ ...x })) : []
  if (!list[idx]) return
  list[idx][field] = value
  patchConfig(listKey, list)
}

function removeArrayItem(listKey: string, idx: number) {
  if (!props.node) return
  const list = Array.isArray(cfg.value[listKey]) ? cfg.value[listKey].filter((_: any, i: number) => i !== idx) : []
  patchConfig(listKey, list)
}

function addInputSchemaField() {
  patchConfig('input_schema', [
    ...inputSchemaList.value,
    { key: `param_${inputSchemaList.value.length + 1}`, label: '新字段', default: '' },
  ])
}

function addSwitchCase() {
  const n = switchCases.value.length + 1
  patchConfig('cases', [...switchCases.value, { value: `case_${n}`, handle: `branch_${n}` }])
}

function addAssignment() {
  patchConfig('assignments', [
    ...assignmentList.value,
    { key: `var_${assignmentList.value.length + 1}`, mode: 'set', value_expr: '' },
  ])
}

function addOutputField() {
  patchConfig('outputs', [
    ...outputList.value,
    { key: `field_${outputList.value.length + 1}`, value_expr: '' },
  ])
}

async function copyExpr(expr: string) {
  try {
    await navigator.clipboard.writeText(expr)
    MessagePlugin.success(`已复制变量 ${expr}`)
  } catch {
    MessagePlugin.info(`变量表达式：${expr}`)
  }
}
</script>

<style scoped>
.wf-inspector {
  height: 100%;
  display: flex;
  flex-direction: column;
  background: var(--td-bg-color-container);
}

.wf-insp-head {
  padding: 14px 16px;
  border-bottom: 1px solid var(--td-component-stroke);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.wf-insp-head-left {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.wf-insp-icon {
  width: 32px;
  height: 32px;
  border-radius: var(--app-radius-md);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--wf-accent);
  background: color-mix(in srgb, var(--wf-accent) 14%, transparent);
  flex-shrink: 0;
}

.wf-insp-title {
  font-size: var(--app-text-base);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.wf-insp-id {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.wf-insp-scroll {
  flex: 1;
  overflow-y: auto;
  padding: 14px 16px 72px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.wf-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.wf-field-inline {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
}

.wf-label {
  font-size: var(--app-text-xs);
  font-weight: 600;
  color: var(--td-text-color-secondary);
}

.wf-row-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.wf-chips-box {
  background: var(--td-bg-color-secondarycontainer);
  border-radius: var(--app-radius-md);
  padding: 10px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.wf-chips-title {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);
  font-weight: 600;
}

.wf-chips-list {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.wf-var-chip {
  border: 1px solid var(--td-component-border);
  background: var(--td-bg-color-container);
  color: var(--td-brand-color);
  border-radius: var(--app-radius-pill);
  padding: 2px 8px;
  font-size: var(--app-text-2xs);
  cursor: pointer;
  transition: background-color var(--app-motion-fast), border-color var(--app-motion-fast);
}

.wf-var-chip:hover {
  border-color: var(--td-brand-color);
  background: color-mix(in srgb, var(--td-brand-color) 10%, transparent);
}

.wf-kv-card {
  border: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-secondarycontainer);
  border-radius: var(--app-radius-md);
  padding: 8px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.wf-callout {
  font-size: var(--app-text-xs);
  line-height: 1.5;
  color: var(--td-text-color-secondary);
  background: color-mix(in srgb, var(--td-brand-color) 8%, transparent);
  border: 1px solid color-mix(in srgb, var(--td-brand-color) 22%, transparent);
  border-radius: var(--app-radius-md);
  padding: 8px 10px;
}

.wf-readonly-note {
  padding: 8px 10px;
  border-radius: var(--app-radius-md);
  border: 1px solid var(--app-surface-stroke);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-xs);
}

.wf-insp-scroll.is-readonly .wf-field {
  opacity: 0.78;
}
</style>
