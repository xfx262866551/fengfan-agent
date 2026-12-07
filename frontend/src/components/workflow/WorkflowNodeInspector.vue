<template>
  <div class="wf-inspector" v-if="node">
    <div class="wf-insp-head">
      <div class="wf-insp-head-left">
        <span class="wf-insp-icon" :style="{ '--wf-accent': spec.accent }">
          <t-icon :name="spec.icon" size="16px" />
        </span>
        <div>
          <div class="wf-insp-title">{{ nodeSpecCopy.label }}</div>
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
        {{ copy.inspector.deleteNode }}
      </t-button>
    </div>

    <div class="wf-insp-scroll" :class="{ 'is-readonly': readOnly }">
      <div v-if="readOnly" class="wf-readonly-note">
        {{ copy.inspector.readOnlyNote }}
      </div>
      <div class="wf-field">
        <label class="wf-label">{{ copy.inspector.nodeName }}</label>
        <t-input
          :model-value="node.label"
          :disabled="readOnly"
          :placeholder="copy.inspector.nodeNamePlaceholder"
          @update:model-value="(v: any) => emitLabel(String(v))"
        />
      </div>

      <div v-if="variableChips.length > 0 && node.type !== 'trigger'" class="wf-chips-box">
        <div class="wf-chips-title">{{ copy.inspector.upstreamVars }}</div>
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
          <label class="wf-label">{{ copy.inspector.triggerMode }}</label>
          <t-select
            :disabled="readOnly"
            :model-value="cfg.trigger_type || 'manual'"
            :options="triggerTypeOptions"
            @update:model-value="(v: any) => patchConfig('trigger_type', v)"
          />
        </div>
        <template v-if="cfg.trigger_type === 'scheduled'">
          <div class="wf-field">
            <label class="wf-label">{{ copy.inspector.cronLabel }}</label>
            <t-input
              :disabled="readOnly"
              :model-value="cfg.cron || ''"
              placeholder="0 9 * * 1-5"
              @update:model-value="(v: any) => patchConfig('cron', v)"
            />
          </div>
          <div class="wf-field">
            <label class="wf-label">{{ copy.inspector.timezoneLabel }}</label>
            <t-input
              :disabled="readOnly"
              :model-value="cfg.timezone || 'Asia/Shanghai'"
              placeholder="Asia/Shanghai"
              @update:model-value="(v: any) => patchConfig('timezone', v)"
            />
          </div>
        </template>
        <div v-if="cfg.trigger_type === 'webhook'" class="wf-callout">
          {{ copy.inspector.webhookCallout }}
        </div>
        <div class="wf-field">
          <div class="wf-row-head">
            <label class="wf-label">{{ copy.inspector.inputSchema }}</label>
            <t-button size="small" variant="text" :disabled="readOnly" @click="addInputSchemaField">
              {{ copy.inspector.addField }}
            </t-button>
          </div>
          <div
            v-for="(item, idx) in inputSchemaList"
            :key="idx"
            class="wf-kv-card"
          >
            <t-input
              size="small"
              :disabled="readOnly"
              :model-value="item.key"
              :placeholder="copy.inspector.keyPlaceholder"
              @update:model-value="(v: any) => updateArrayItem('input_schema', idx, 'key', v)"
            />
            <t-input
              size="small"
              :disabled="readOnly"
              :model-value="item.label"
              :placeholder="copy.inspector.labelPlaceholder"
              @update:model-value="(v: any) => updateArrayItem('input_schema', idx, 'label', v)"
            />
            <t-input
              size="small"
              :disabled="readOnly"
              :model-value="String(item.default ?? '')"
              :placeholder="copy.inspector.defaultPlaceholder"
              @update:model-value="(v: any) => updateArrayItem('input_schema', idx, 'default', v)"
            />
            <t-button size="small" theme="danger" variant="text" :disabled="readOnly" @click="removeArrayItem('input_schema', idx)">
              {{ copy.inspector.remove }}
            </t-button>
          </div>
        </div>
      </template>

      <!-- 2. LLM -->
      <template v-else-if="node.type === 'llm'">
        <div class="wf-field">
          <label class="wf-label">{{ copy.inspector.modelLabel }}</label>
          <t-select
            v-if="modelOptions.length > 0"
            clearable
            filterable
            creatable
            :disabled="readOnly"
            :model-value="cfg.model_id || ''"
            :options="modelOptions"
            :placeholder="copy.inspector.modelPlaceholder"
            @update:model-value="(v: any) => patchConfig('model_id', v || '')"
          />
          <t-input
            v-else
            :disabled="readOnly"
            :model-value="cfg.model_id || ''"
            :placeholder="copy.inspector.modelPlaceholder"
            @update:model-value="(v: any) => patchConfig('model_id', v)"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">{{ copy.inspector.sysPromptLabel }}</label>
          <t-textarea
            :disabled="readOnly"
            :model-value="cfg.system_prompt || ''"
            :autosize="{ minRows: 2, maxRows: 5 }"
            :placeholder="copy.inspector.sysPromptPlaceholder"
            @update:model-value="(v: any) => patchConfig('system_prompt', v)"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">{{ copy.inspector.userPromptLabel }}</label>
          <t-textarea
            :disabled="readOnly"
            :model-value="cfg.prompt || ''"
            :autosize="{ minRows: 4, maxRows: 8 }"
            :placeholder="copy.inspector.userPromptPlaceholder"
            @update:model-value="(v: any) => patchConfig('prompt', v)"
          />
        </div>
        <div class="wf-field-inline">
          <div class="wf-field">
            <label class="wf-label">{{ copy.inspector.temperatureLabel }}</label>
            <t-input-number
              :disabled="readOnly"
              :model-value="Number(cfg.temperature ?? 0.3)"
              :min="0"
              :max="2"
              :step="0.1"
              size="small"
              @update:model-value="(v: any) => patchConfig('temperature', Number(v))"
            />
          </div>
          <div class="wf-field">
            <label class="wf-label">{{ copy.inspector.jsonModeLabel }}</label>
            <t-switch
              :disabled="readOnly"
              :model-value="Boolean(cfg.json_mode)"
              @update:model-value="(v: any) => patchConfig('json_mode', Boolean(v))"
            />
          </div>
        </div>
      </template>

      <!-- 3. KB RETRIEVAL -->
      <template v-else-if="node.type === 'kb_retrieval'">
        <div class="wf-field">
          <label class="wf-label">{{ copy.inspector.queryLabel }}</label>
          <t-input
            :disabled="readOnly"
            :model-value="cfg.query || ''"
            placeholder="{{input.query}}"
            @update:model-value="(v: any) => patchConfig('query', v)"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">{{ copy.inspector.targetKbLabel }}</label>
          <t-select
            v-if="knowledgeBases.length > 0"
            multiple
            clearable
            filterable
            :disabled="readOnly"
            :model-value="Array.isArray(cfg.kb_ids) ? cfg.kb_ids : []"
            :options="knowledgeBases.map((kb) => ({ label: kb.name, value: kb.id }))"
            :placeholder="copy.inspector.targetKbPlaceholder"
            @update:model-value="(v: any) => patchConfig('kb_ids', v)"
          />
          <t-input
            v-else
            :disabled="readOnly"
            :model-value="Array.isArray(cfg.kb_ids) ? cfg.kb_ids.join(',') : ''"
            :placeholder="copy.inspector.targetKbPlaceholder"
            @update:model-value="(v: any) => patchConfig('kb_ids', String(v).split(',').map((s) => s.trim()).filter(Boolean))"
          />
        </div>
        <div class="wf-field-inline">
          <div class="wf-field">
            <label class="wf-label">{{ copy.inspector.topKLabel }}</label>
            <t-input-number
              :disabled="readOnly"
              :model-value="Number(cfg.top_k ?? 5)"
              :min="1"
              :max="30"
              size="small"
              @update:model-value="(v: any) => patchConfig('top_k', Number(v))"
            />
          </div>
          <div class="wf-field">
            <label class="wf-label">{{ copy.inspector.thresholdLabel }}</label>
            <t-input-number
              :disabled="readOnly"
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
          <label class="wf-label">{{ copy.inspector.datasourceLabel }}</label>
          <t-select
            v-if="dataSourceOptions.length > 0"
            clearable
            filterable
            creatable
            :disabled="readOnly"
            :model-value="cfg.datasource_id || ''"
            :options="dataSourceOptions"
            :placeholder="copy.inspector.datasourcePlaceholder"
            @update:model-value="(v: any) => patchConfig('datasource_id', v || '')"
          />
          <t-input
            v-else
            :disabled="readOnly"
            :model-value="cfg.datasource_id || ''"
            :placeholder="copy.inspector.datasourcePlaceholder"
            @update:model-value="(v: any) => patchConfig('datasource_id', v)"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">{{ copy.inspector.nlQuestionLabel }}</label>
          <t-textarea
            :disabled="readOnly"
            :model-value="cfg.question || ''"
            :autosize="{ minRows: 3, maxRows: 6 }"
            :placeholder="copy.inspector.nlQuestionPlaceholder"
            @update:model-value="(v: any) => patchConfig('question', v)"
          />
        </div>
        <div class="wf-callout">{{ copy.inspector.externalDbCallout }}</div>
      </template>

      <!-- 5. CODE -->
      <template v-else-if="node.type === 'code'">
        <div class="wf-field">
          <label class="wf-label">{{ copy.inspector.scriptLangLabel }}</label>
          <t-select
            :disabled="readOnly"
            :model-value="cfg.language || 'python'"
            :options="[
              { label: 'Python', value: 'python' },
              { label: 'JavaScript', value: 'javascript' },
            ]"
            @update:model-value="(v: any) => patchConfig('language', v)"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">{{ copy.inspector.scriptContentLabel }}</label>
          <t-textarea
            :disabled="readOnly"
            :model-value="cfg.code || ''"
            :autosize="{ minRows: 5, maxRows: 10 }"
            :placeholder="copy.inspector.scriptPlaceholder"
            @update:model-value="(v: any) => patchConfig('code', v)"
          />
        </div>
        <div class="wf-callout">{{ copy.inspector.codeCallout }}</div>
      </template>

      <!-- 6. HTTP REQUEST -->
      <template v-else-if="node.type === 'http_request'">
        <div class="wf-field-inline">
          <div class="wf-field">
            <label class="wf-label">{{ copy.inspector.httpMethodLabel }}</label>
            <t-select
              :disabled="readOnly"
              :model-value="cfg.method || 'POST'"
              :options="['GET', 'POST', 'PUT', 'PATCH', 'DELETE'].map((m) => ({ label: m, value: m }))"
              @update:model-value="(v: any) => patchConfig('method', v)"
            />
          </div>
          <div class="wf-field">
            <label class="wf-label">{{ copy.inspector.httpTimeoutLabel }}</label>
            <t-input-number
              :disabled="readOnly"
              :model-value="Number(cfg.timeout_sec ?? 15)"
              :min="1"
              :max="30"
              size="small"
              @update:model-value="(v: any) => patchConfig('timeout_sec', Number(v))"
            />
          </div>
        </div>
        <div class="wf-field">
          <label class="wf-label">{{ copy.inspector.httpUrlLabel }}</label>
          <t-input
            :disabled="readOnly"
            :model-value="cfg.url || ''"
            placeholder="https://api.example.com/hook"
            @update:model-value="(v: any) => patchConfig('url', v)"
          />
        </div>
        <div class="wf-field">
          <div class="wf-row-head">
            <label class="wf-label">{{ copy.inspector.httpHeadersLabel }}</label>
            <t-button size="small" variant="text" :disabled="readOnly" @click="addHttpHeader">
              {{ copy.inspector.addHeader }}
            </t-button>
          </div>
          <div v-for="(hItem, idx) in httpHeaderRows" :key="idx" class="wf-kv-card">
            <t-input
              size="small"
              :disabled="readOnly"
              :model-value="hItem.key"
              :placeholder="copy.inspector.headerKeyPlaceholder"
              @update:model-value="(v: any) => updateHttpHeaderRow(idx, 'key', String(v))"
            />
            <t-input
              size="small"
              :disabled="readOnly"
              :model-value="hItem.value"
              :placeholder="copy.inspector.headerValPlaceholder"
              @update:model-value="(v: any) => updateHttpHeaderRow(idx, 'value', String(v))"
            />
            <t-button size="small" theme="danger" variant="text" :disabled="readOnly" @click="removeHttpHeaderRow(idx)">
              {{ copy.inspector.remove }}
            </t-button>
          </div>
        </div>
        <div class="wf-field">
          <label class="wf-label">{{ copy.inspector.httpBodyLabel }}</label>
          <t-textarea
            :disabled="readOnly"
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
          <label class="wf-label">{{ copy.inspector.branchModeLabel }}</label>
          <t-select
            :disabled="readOnly"
            :model-value="cfg.mode || 'if_else'"
            :options="[
              { label: copy.inspector.ifElseOption, value: 'if_else' },
              { label: copy.inspector.switchOption, value: 'switch' },
            ]"
            @update:model-value="(v: any) => patchConfig('mode', v)"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">{{ copy.inspector.leftExprLabel }}</label>
          <t-input
            :disabled="readOnly"
            :model-value="cfg.left_expr || ''"
            placeholder="{{vars.risk_level}}"
            @update:model-value="(v: any) => patchConfig('left_expr', v)"
          />
        </div>
        <template v-if="(cfg.mode || 'if_else') === 'if_else'">
          <div class="wf-field">
            <label class="wf-label">{{ copy.inspector.operatorLabel }}</label>
            <t-select
              :disabled="readOnly"
              :model-value="cfg.operator || 'not_empty'"
              :options="conditionOperatorOptions"
              @update:model-value="(v: any) => patchConfig('operator', v)"
            />
          </div>
          <div v-if="!['is_empty', 'not_empty'].includes(cfg.operator)" class="wf-field">
            <label class="wf-label">{{ copy.inspector.rightExprLabel }}</label>
            <t-input
              :disabled="readOnly"
              :model-value="cfg.right_expr || ''"
              placeholder="60"
              @update:model-value="(v: any) => patchConfig('right_expr', v)"
            />
          </div>
        </template>
        <template v-else>
          <div class="wf-field">
            <div class="wf-row-head">
              <label class="wf-label">{{ copy.inspector.switchCasesLabel }}</label>
              <t-button size="small" variant="text" :disabled="readOnly" @click="addSwitchCase">
                {{ copy.inspector.addBranch }}
              </t-button>
            </div>
            <div v-for="(item, idx) in switchCases" :key="idx" class="wf-kv-card">
              <t-input
                size="small"
                :disabled="readOnly"
                :model-value="item.value"
                :placeholder="copy.inspector.matchValPlaceholder"
                @update:model-value="(v: any) => updateArrayItem('cases', idx, 'value', v)"
              />
              <t-input
                size="small"
                :disabled="readOnly"
                :model-value="item.handle"
                :placeholder="copy.inspector.handlePlaceholder"
                @update:model-value="(v: any) => updateArrayItem('cases', idx, 'handle', v)"
              />
              <t-button size="small" theme="danger" variant="text" :disabled="readOnly" @click="removeArrayItem('cases', idx)">
                {{ copy.inspector.remove }}
              </t-button>
            </div>
          </div>
        </template>
      </template>

      <!-- 8. LOOP -->
      <template v-else-if="node.type === 'loop'">
        <div class="wf-field-inline">
          <div class="wf-field">
            <label class="wf-label">{{ copy.inspector.loopModeLabel }}</label>
            <t-select
              :disabled="readOnly"
              :model-value="cfg.mode || 'for_each'"
              :options="[
                { label: copy.inspector.forEachOption, value: 'for_each' },
                { label: copy.inspector.whileOption, value: 'while' },
              ]"
              @update:model-value="(v: any) => patchConfig('mode', v)"
            />
          </div>
          <div class="wf-field">
            <label class="wf-label">{{ copy.inspector.maxIterLabel }}</label>
            <t-input-number
              :disabled="readOnly"
              :model-value="Number(cfg.max_iterations ?? 10)"
              :min="1"
              :max="50"
              size="small"
              @update:model-value="(v: any) => patchConfig('max_iterations', Math.min(50, Number(v)))"
            />
          </div>
        </div>
        <div v-if="(cfg.mode || 'for_each') === 'for_each'" class="wf-field">
          <label class="wf-label">{{ copy.inspector.itemsExprLabel }}</label>
          <t-input
            :disabled="readOnly"
            :model-value="cfg.items_expr || ''"
            placeholder="{{db_1.rows}}"
            @update:model-value="(v: any) => patchConfig('items_expr', v)"
          />
        </div>
        <template v-else-if="cfg.mode === 'while'">
          <div class="wf-field">
            <label class="wf-label">{{ copy.inspector.leftExprLabel }}</label>
            <t-input
              :disabled="readOnly"
              :model-value="cfg.left_expr || ''"
              placeholder="{{vars._loop_index}}"
              @update:model-value="(v: any) => patchConfig('left_expr', v)"
            />
          </div>
          <div class="wf-field">
            <label class="wf-label">{{ copy.inspector.operatorLabel }}</label>
            <t-select
              :disabled="readOnly"
              :model-value="normalizedLoopWhileOperator"
              :options="loopWhileOperatorOptions"
              @update:model-value="(v: any) => patchConfig('operator', v)"
            />
          </div>
          <div v-if="!['is_empty', 'not_empty'].includes(cfg.operator)" class="wf-field">
            <label class="wf-label">{{ copy.inspector.rightExprLabel }}</label>
            <t-input
              :disabled="readOnly"
              :model-value="cfg.right_expr ?? '5'"
              placeholder="5"
              @update:model-value="(v: any) => patchConfig('right_expr', v)"
            />
          </div>
        </template>
        <div class="wf-field">
          <label class="wf-label">{{ copy.inspector.stepTypeLabel }}</label>
          <t-select
            :disabled="readOnly"
            :model-value="effectiveLoopStepType"
            :options="[
              { label: copy.inspector.stepTypes.tpl, value: '' },
              { label: copy.inspector.stepTypes.sub_agent, value: 'sub_agent' },
              { label: copy.inspector.stepTypes.llm, value: 'llm' },
              { label: copy.inspector.stepTypes.code, value: 'code' },
              { label: copy.inspector.stepTypes.variable, value: 'variable' },
            ]"
            @update:model-value="(v: any) => patchLoopStepType(String(v || ''))"
          />
        </div>
        <template v-if="effectiveLoopStepType === 'llm'">
          <div class="wf-field">
            <label class="wf-label">{{ copy.inspector.modelLabel }}</label>
            <t-select
              v-if="modelOptions.length > 0"
              clearable
              filterable
              creatable
              :disabled="readOnly"
              :model-value="readLoopStepField('model_id', '')"
              :options="modelOptions"
              :placeholder="copy.inspector.modelPlaceholder"
              @update:model-value="(v: any) => patchLoopStepField('model_id', v || '')"
            />
            <t-input
              v-else
              :disabled="readOnly"
              :model-value="readLoopStepField('model_id', '')"
              :placeholder="copy.inspector.modelPlaceholder"
              @update:model-value="(v: any) => patchLoopStepField('model_id', v)"
            />
          </div>
          <div class="wf-field">
            <label class="wf-label">{{ copy.inspector.userPromptLabel }}</label>
            <t-textarea
              :disabled="readOnly"
              :model-value="readLoopStepField('prompt', '')"
              :autosize="{ minRows: 3, maxRows: 6 }"
              :placeholder="copy.inspector.userPromptPlaceholder"
              @update:model-value="(v: any) => patchLoopStepField('prompt', v)"
            />
          </div>
        </template>
        <template v-else-if="effectiveLoopStepType === 'sub_agent'">
          <div class="wf-field">
            <label class="wf-label">{{ copy.inspector.subAgentLabel }}</label>
            <t-select
              v-if="agents.length > 0"
              filterable
              creatable
              :disabled="readOnly"
              :model-value="readLoopStepField('agent_id', '')"
              :options="agents.map((a) => ({ label: a.name, value: a.id }))"
              :placeholder="copy.inspector.subAgentPlaceholder"
              @update:model-value="(v: any) => patchLoopStepField('agent_id', v)"
            />
            <t-input
              v-else
              :disabled="readOnly"
              :model-value="readLoopStepField('agent_id', '')"
              placeholder="builtin-smart-reasoning"
              @update:model-value="(v: any) => patchLoopStepField('agent_id', v)"
            />
          </div>
          <div class="wf-field">
            <label class="wf-label">{{ copy.inspector.subAgentPromptLabel }}</label>
            <t-textarea
              :disabled="readOnly"
              :model-value="readLoopStepField('prompt', '')"
              :autosize="{ minRows: 3, maxRows: 6 }"
              placeholder="{{vars._loop_item}}"
              @update:model-value="(v: any) => patchLoopStepField('prompt', v)"
            />
          </div>
        </template>
        <template v-else-if="effectiveLoopStepType === 'code'">
          <div class="wf-field">
            <label class="wf-label">{{ copy.inspector.scriptLangLabel }}</label>
            <t-select
              :disabled="readOnly"
              :model-value="readLoopStepField('language', 'python')"
              :options="[
                { label: 'Python', value: 'python' },
                { label: 'JavaScript', value: 'javascript' },
              ]"
              @update:model-value="(v: any) => patchLoopStepField('language', v)"
            />
          </div>
          <div class="wf-field">
            <label class="wf-label">{{ copy.inspector.scriptContentLabel }}</label>
            <t-textarea
              :disabled="readOnly"
              :model-value="readLoopStepField('code', '')"
              :autosize="{ minRows: 4, maxRows: 8 }"
              :placeholder="copy.inspector.scriptPlaceholder"
              @update:model-value="(v: any) => patchLoopStepField('code', v)"
            />
          </div>
        </template>
        <template v-else-if="effectiveLoopStepType === 'variable'">
          <div class="wf-field">
            <div class="wf-row-head">
              <label class="wf-label">{{ copy.inspector.varListLabel }}</label>
              <t-button size="small" variant="text" :disabled="readOnly" @click="addLoopAssignment">
                {{ copy.inspector.addVar }}
              </t-button>
            </div>
            <div v-for="(item, idx) in loopAssignmentList" :key="idx" class="wf-kv-card">
              <t-input
                size="small"
                :disabled="readOnly"
                :model-value="item.key"
                :placeholder="copy.inspector.keyPlaceholder"
                @update:model-value="(v: any) => updateLoopAssignment(idx, 'key', v)"
              />
              <t-select
                size="small"
                :disabled="readOnly"
                :model-value="item.mode || 'set'"
                :options="[
                  { label: copy.inspector.varModeSet, value: 'set' },
                  { label: copy.inspector.varModeAppend, value: 'append' },
                  { label: copy.inspector.varModeIncr, value: 'increment' },
                ]"
                @update:model-value="(v: any) => updateLoopAssignment(idx, 'mode', v)"
              />
              <t-input
                size="small"
                :disabled="readOnly"
                :model-value="item.value_expr"
                :placeholder="copy.inspector.valExprPlaceholder"
                @update:model-value="(v: any) => updateLoopAssignment(idx, 'value_expr', v)"
              />
              <t-button size="small" theme="danger" variant="text" :disabled="readOnly" @click="removeLoopAssignment(idx)">
                {{ copy.inspector.remove }}
              </t-button>
            </div>
          </div>
        </template>
        <div v-else class="wf-field">
          <label class="wf-label">{{ copy.inspector.itemTplLabel }}</label>
          <t-textarea
            :disabled="readOnly"
            :model-value="cfg.item_template || ''"
            :autosize="{ minRows: 2, maxRows: 5 }"
            @update:model-value="(v: any) => patchConfig('item_template', v)"
          />
        </div>
      </template>

      <!-- 9. HUMAN APPROVAL -->
      <template v-else-if="node.type === 'human_approval'">
        <div class="wf-field">
          <label class="wf-label">{{ copy.inspector.approvalTitleLabel }}</label>
          <t-input
            :disabled="readOnly"
            :model-value="cfg.title || ''"
            placeholder="{{vars.review_title}}"
            @update:model-value="(v: any) => patchConfig('title', v)"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">{{ copy.inspector.approvalRolesLabel }}</label>
          <t-select
            multiple
            clearable
            :disabled="readOnly"
            :model-value="Array.isArray(cfg.approver_roles) ? cfg.approver_roles : []"
            :options="[
              { label: copy.inspector.roleOwner, value: 'owner' },
              { label: copy.inspector.roleAdmin, value: 'admin' },
              { label: copy.inspector.roleContributor, value: 'contributor' },
            ]"
            :placeholder="copy.inspector.approvalRolesPlaceholder"
            @update:model-value="(v: any) => patchConfig('approver_roles', v)"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">{{ copy.inspector.approverUsersLabel }}</label>
          <t-select
            v-if="memberOptions.length > 0"
            multiple
            clearable
            filterable
            creatable
            :disabled="readOnly"
            :model-value="approverIdList"
            :options="memberOptions"
            :placeholder="copy.inspector.approverUsersPlaceholder"
            @update:model-value="(v: any) => patchConfig('approver_ids', Array.isArray(v) ? v : [])"
          />
          <t-input
            v-else
            :disabled="readOnly"
            :model-value="approverIdList.join(',')"
            :placeholder="copy.inspector.approverUsersPlaceholder"
            @update:model-value="(v: any) => patchConfig('approver_ids', String(v).split(',').map((s) => s.trim()).filter(Boolean))"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">{{ copy.inspector.approvalPromptLabel }}</label>
          <t-textarea
            :disabled="readOnly"
            :model-value="cfg.prompt || ''"
            :autosize="{ minRows: 2, maxRows: 5 }"
            @update:model-value="(v: any) => patchConfig('prompt', v)"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">{{ copy.inspector.approvalSummaryLabel }}</label>
          <t-textarea
            :disabled="readOnly"
            :model-value="cfg.summary || ''"
            :autosize="{ minRows: 3, maxRows: 6 }"
            @update:model-value="(v: any) => patchConfig('summary', v)"
          />
        </div>
        <div class="wf-callout">{{ copy.inspector.approvalCallout }}</div>
      </template>

      <!-- 10. SUB AGENT -->
      <template v-else-if="node.type === 'sub_agent'">
        <div class="wf-field">
          <label class="wf-label">{{ copy.inspector.subAgentLabel }}</label>
          <t-select
            v-if="agents.length > 0"
            filterable
            creatable
            :disabled="readOnly"
            :model-value="cfg.agent_id || ''"
            :options="agents.map((a) => ({ label: a.name, value: a.id }))"
            :placeholder="copy.inspector.subAgentPlaceholder"
            @update:model-value="(v: any) => patchConfig('agent_id', v)"
          />
          <t-input
            v-else
            :disabled="readOnly"
            :model-value="cfg.agent_id || ''"
            placeholder="builtin-smart-reasoning"
            @update:model-value="(v: any) => patchConfig('agent_id', v)"
          />
        </div>
        <div class="wf-field">
          <label class="wf-label">{{ copy.inspector.subAgentPromptLabel }}</label>
          <t-textarea
            :disabled="readOnly"
            :model-value="cfg.prompt || ''"
            :autosize="{ minRows: 3, maxRows: 7 }"
            placeholder="{{input.query}}"
            @update:model-value="(v: any) => patchConfig('prompt', v)"
          />
        </div>
      </template>

      <!-- 11. VARIABLE -->
      <template v-else-if="node.type === 'variable'">
        <div class="wf-field">
          <div class="wf-row-head">
            <label class="wf-label">{{ copy.inspector.varListLabel }}</label>
            <t-button size="small" variant="text" :disabled="readOnly" @click="addAssignment">
              {{ copy.inspector.addVar }}
            </t-button>
          </div>
          <div v-for="(item, idx) in assignmentList" :key="idx" class="wf-kv-card">
            <t-input
              size="small"
              :disabled="readOnly"
              :model-value="item.key"
              :placeholder="copy.inspector.keyPlaceholder"
              @update:model-value="(v: any) => updateArrayItem('assignments', idx, 'key', v)"
            />
            <t-select
              size="small"
              :disabled="readOnly"
              :model-value="item.mode || 'set'"
              :options="[
                { label: copy.inspector.varModeSet, value: 'set' },
                { label: copy.inspector.varModeAppend, value: 'append' },
                { label: copy.inspector.varModeIncr, value: 'increment' },
              ]"
              @update:model-value="(v: any) => updateArrayItem('assignments', idx, 'mode', v)"
            />
            <t-input
              size="small"
              :disabled="readOnly"
              :model-value="item.value_expr"
              :placeholder="copy.inspector.valExprPlaceholder"
              @update:model-value="(v: any) => updateArrayItem('assignments', idx, 'value_expr', v)"
            />
            <t-button size="small" theme="danger" variant="text" :disabled="readOnly" @click="removeArrayItem('assignments', idx)">
              {{ copy.inspector.remove }}
            </t-button>
          </div>
        </div>
      </template>

      <!-- 12. OUTPUT -->
      <template v-else-if="node.type === 'output'">
        <div class="wf-field">
          <div class="wf-row-head">
            <label class="wf-label">{{ copy.inspector.outputMapLabel }}</label>
            <t-button size="small" variant="text" :disabled="readOnly" @click="addOutputField">
              {{ copy.inspector.addField }}
            </t-button>
          </div>
          <div v-for="(item, idx) in outputList" :key="idx" class="wf-kv-card">
            <t-input
              size="small"
              :disabled="readOnly"
              :model-value="item.key"
              :placeholder="copy.inspector.outputKeyPlaceholder"
              @update:model-value="(v: any) => updateArrayItem('outputs', idx, 'key', v)"
            />
            <t-input
              size="small"
              :disabled="readOnly"
              :model-value="item.value_expr"
              :placeholder="copy.inspector.outputExprPlaceholder"
              @update:model-value="(v: any) => updateArrayItem('outputs', idx, 'value_expr', v)"
            />
            <t-button size="small" theme="danger" variant="text" :disabled="readOnly" @click="removeArrayItem('outputs', idx)">
              {{ copy.inspector.remove }}
            </t-button>
          </div>
        </div>
      </template>

      <!-- 任务219/A125 + 任务223/P2-10：单节点独立沙箱调试与重放面板（已发布工作流非管理员不可试运行） -->
      <div v-if="canDebugRunNode" class="wf-debug-card">
        <div class="wf-row-head">
          <label class="wf-label">{{ t('officeCollaboration.drawer.knock.wfDebugTitle') }}</label>
          <t-button
            size="small"
            theme="primary"
            variant="outline"
            :loading="debugRunning"
            @click="handleDebugRunNode"
          >
            <template #icon><t-icon name="play-circle" /></template>
            {{ t('officeCollaboration.drawer.knock.wfDebugRunBtn') }}
          </t-button>
        </div>
        <div class="wf-hint-mini">{{ t('officeCollaboration.drawer.knock.wfDebugHint') }}</div>
        <t-textarea
          v-model="debugMockJson"
          :autosize="{ minRows: 2, maxRows: 5 }"
          placeholder='{"query": "示例测试问题"}'
        />
        <div v-if="debugResult" class="wf-debug-result" :class="`is-${debugResult.status}`">
          <div class="wf-debug-meta">
            <t-tag
              size="small"
              variant="light"
              :theme="debugResult.status === 'completed' ? 'success' : debugResult.status === 'failed' ? 'danger' : 'warning'"
            >
              {{ debugResult.status }}
            </t-tag>
            <span>{{ debugResult.duration_ms }} ms</span>
          </div>
          <div v-if="debugResult.error" class="wf-debug-error">{{ debugResult.error }}</div>
          <pre class="wf-debug-json">{{ JSON.stringify(debugResult.output || {}, null, 2) }}</pre>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  debugRunWorkflowNode,
  type WorkflowGraph,
  type WorkflowNode,
  type WorkflowNodeDebugResult,
} from '@/api/agentWorkflow'
import { formatWfText, getWorkflowStudioCopy } from '@/i18n/workflowStudioCopy'
import { collectUpstreamVariableChips, getNodeSpec } from './workflowModel'

const props = defineProps<{
  node: WorkflowNode | null
  graph: WorkflowGraph
  workflowId?: string
  beforeDebugRun?: () => Promise<string | null>
  isPublished?: boolean
  canAdminWorkflow?: boolean
  knowledgeBases: Array<{ id: string; name: string }>
  agents: Array<{ id: string; name: string }>
  models?: Array<{ id: string; name: string }>
  dataSources?: Array<{ id: string; name: string; driver?: string }>
  members?: Array<{ user_id: string; username: string; email?: string; role?: string }>
  readOnly?: boolean
}>()

const emit = defineEmits<{
  (e: 'update-node', nodeId: string, patch: Partial<WorkflowNode>): void
  (e: 'delete-node', nodeId: string): void
}>()

const { t, locale } = useI18n()
const copy = computed(() => getWorkflowStudioCopy(locale.value))

const canDebugRunNode = computed(
  () => !props.readOnly && !(props.isPublished && props.canAdminWorkflow === false),
)

const spec = computed(() => getNodeSpec(props.node?.type || 'trigger'))
const nodeSpecCopy = computed(() => {
  const t = props.node?.type || 'trigger'
  return copy.value.nodes[t] || { label: spec.value.label, shortDesc: spec.value.shortDesc }
})
const cfg = computed<Record<string, any>>(() => props.node?.config || {})
const variableChips = computed(() =>
  props.node ? collectUpstreamVariableChips(props.graph, props.node.id) : [],
)

const modelOptions = computed(() =>
  (props.models || []).map((m) => ({ label: m.name, value: m.id })),
)

const dataSourceOptions = computed(() =>
  (props.dataSources || []).map((ds) => ({
    label: ds.driver ? `${ds.name} (${ds.driver})` : ds.name,
    value: ds.id,
  })),
)

const memberOptions = computed(() =>
  (props.members || []).map((m) => ({
    label: `${m.username || m.email || m.user_id}${m.role ? ` · ${m.role}` : ''}`,
    value: m.user_id,
  })),
)

const approverIdList = computed<string[]>(() => {
  if (Array.isArray(cfg.value.approver_ids)) {
    return cfg.value.approver_ids.map((s: any) => String(s).trim()).filter(Boolean)
  }
  if (typeof cfg.value.approver_ids === 'string' && cfg.value.approver_ids.trim()) {
    return cfg.value.approver_ids.split(',').map((s: string) => s.trim()).filter(Boolean)
  }
  return []
})

function headersToRows(raw: unknown): Array<{ key: string; value: string }> {
  if (raw && typeof raw === 'object' && !Array.isArray(raw)) {
    return Object.entries(raw as Record<string, unknown>).map(([k, v]) => ({
      key: k,
      value: String(v ?? ''),
    }))
  }
  return []
}

const localHttpHeaderRows = ref<Array<{ key: string; value: string }>>([])
const httpHeaderRows = localHttpHeaderRows

watch(
  () => props.node?.id,
  () => {
    localHttpHeaderRows.value = headersToRows(cfg.value.headers)
  },
  { immediate: true },
)

watch(
  () => cfg.value.headers,
  (nextHeaders) => {
    const incoming = headersToRows(nextHeaders)
    const currentCommitted: Record<string, string> = {}
    for (const r of localHttpHeaderRows.value) {
      const k = r.key.trim()
      if (k) currentCommitted[k] = r.value
    }
    const nextCommitted: Record<string, string> = {}
    for (const r of incoming) {
      const k = r.key.trim()
      if (k) nextCommitted[k] = r.value
    }
    if (JSON.stringify(currentCommitted) !== JSON.stringify(nextCommitted)) {
      localHttpHeaderRows.value = incoming
    }
  },
)

function syncHttpHeaders(rows: Array<{ key: string; value: string }>) {
  if (!props.node || props.readOnly) return
  localHttpHeaderRows.value = rows
  const headersObj: Record<string, string> = {}
  for (const r of rows) {
    const k = r.key.trim()
    if (k) headersObj[k] = r.value
  }
  const nextConfig: Record<string, any> = { ...(props.node.config || {}), headers: headersObj }
  delete nextConfig.header_rows
  emit('update-node', props.node.id, {
    config: nextConfig,
  })
}

function addHttpHeader() {
  syncHttpHeaders([...localHttpHeaderRows.value, { key: '', value: '' }])
}

function updateHttpHeaderRow(idx: number, field: 'key' | 'value', val: string) {
  const next = localHttpHeaderRows.value.map((r, i) => (i === idx ? { ...r, [field]: val } : { ...r }))
  syncHttpHeaders(next)
}

function removeHttpHeaderRow(idx: number) {
  syncHttpHeaders(localHttpHeaderRows.value.filter((_, i) => i !== idx))
}

const triggerTypeOptions = computed(() => [
  { label: copy.value.inspector.triggerOptions.manual, value: 'manual' },
  { label: copy.value.inspector.triggerOptions.scheduled, value: 'scheduled' },
  { label: copy.value.inspector.triggerOptions.webhook, value: 'webhook' },
  { label: copy.value.inspector.triggerOptions.event, value: 'event' },
])

const conditionOperatorOptions = computed(() =>
  ['not_empty', 'is_empty', 'eq', 'neq', 'contains', 'not_contains', 'gt', 'gte', 'lt', 'lte', 'regex'].map(
    (op) => ({ label: copy.value.inspector.operators[op] || op, value: op }),
  ),
)

const LOOP_WHILE_LEGACY_OP_MAP: Record<string, string> = {
  eq: '==',
  neq: '!=',
  lt: '<',
  lte: '<=',
  gt: '>',
  gte: '>=',
}

const normalizedLoopWhileOperator = computed<string>(() => {
  const raw = typeof cfg.value.operator === 'string' ? cfg.value.operator.trim() : ''
  if (!raw) return '<'
  return LOOP_WHILE_LEGACY_OP_MAP[raw] || raw
})

const loopWhileOperatorOptions = computed(() =>
  ['==', '!=', '<', '<=', '>', '>=', 'contains', 'not_empty', 'is_empty'].map((op) => {
    const aliasMap: Record<string, string> = {
      '==': 'eq',
      '!=': 'neq',
      '<': 'lt',
      '<=': 'lte',
      '>': 'gt',
      '>=': 'gte',
    }
    const labelKey = aliasMap[op] || op
    return {
      label: copy.value.inspector.operators[labelKey] || op,
      value: op === '==' ? '==' : op,
    }
  }),
)

const effectiveLoopStepType = computed<string>(() => {
  const direct = typeof cfg.value.step_type === 'string' ? cfg.value.step_type.trim() : ''
  if (direct) return direct
  const body = cfg.value.body_node
  if (body && typeof body === 'object' && typeof body.type === 'string') {
    return body.type.trim()
  }
  return ''
})

function readLoopStepField<T = any>(key: string, fallback: T): T {
  const body = cfg.value.body_node
  if (body && typeof body === 'object' && !Array.isArray(body) && body[key] !== undefined) {
    return body[key] as T
  }
  if (cfg.value[key] !== undefined) {
    return cfg.value[key] as T
  }
  return fallback
}

function patchLoopStepType(stepType: string) {
  if (!props.node || props.readOnly) return
  const nextConfig: Record<string, any> = { ...(props.node.config || {}), step_type: stepType }
  delete nextConfig.header_rows
  if (nextConfig.body_node && typeof nextConfig.body_node === 'object' && !Array.isArray(nextConfig.body_node)) {
    if (stepType) {
      nextConfig.body_node = { ...nextConfig.body_node, type: stepType }
    } else {
      delete nextConfig.body_node
    }
  }
  emit('update-node', props.node.id, { config: nextConfig })
}

function patchLoopStepField(key: string, value: any) {
  if (!props.node || props.readOnly) return
  const nextConfig: Record<string, any> = { ...(props.node.config || {}), [key]: value }
  delete nextConfig.header_rows
  if (nextConfig.body_node && typeof nextConfig.body_node === 'object' && !Array.isArray(nextConfig.body_node)) {
    nextConfig.body_node = { ...nextConfig.body_node, [key]: value }
  }
  emit('update-node', props.node.id, { config: nextConfig })
}

const loopAssignmentList = computed<any[]>(() => {
  const list = readLoopStepField<any>('assignments', [])
  return Array.isArray(list) ? list : []
})

function addLoopAssignment() {
  patchLoopStepField('assignments', [
    ...loopAssignmentList.value,
    { key: `var_${loopAssignmentList.value.length + 1}`, mode: 'set', value_expr: '' },
  ])
}

function updateLoopAssignment(idx: number, field: string, value: any) {
  const list = loopAssignmentList.value.map((x: any, i: number) => (i === idx ? { ...x, [field]: value } : { ...x }))
  patchLoopStepField('assignments', list)
}

function removeLoopAssignment(idx: number) {
  patchLoopStepField('assignments', loopAssignmentList.value.filter((_: any, i: number) => i !== idx))
}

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
  const nextConfig: Record<string, any> = { ...(props.node.config || {}), [key]: value }
  delete nextConfig.header_rows
  emit('update-node', props.node.id, {
    config: nextConfig,
  })
}

function updateArrayItem(listKey: string, idx: number, field: string, value: any) {
  if (!props.node || props.readOnly) return
  const list = Array.isArray(cfg.value[listKey]) ? cfg.value[listKey].map((x: any) => ({ ...x })) : []
  if (!list[idx]) return
  list[idx][field] = value
  patchConfig(listKey, list)
}

function removeArrayItem(listKey: string, idx: number) {
  if (!props.node || props.readOnly) return
  const list = Array.isArray(cfg.value[listKey]) ? cfg.value[listKey].filter((_: any, i: number) => i !== idx) : []
  patchConfig(listKey, list)
}

function addInputSchemaField() {
  patchConfig('input_schema', [
    ...inputSchemaList.value,
    { key: `param_${inputSchemaList.value.length + 1}`, label: `param_${inputSchemaList.value.length + 1}`, default: '' },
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
    MessagePlugin.success(formatWfText(copy.value.toasts.copiedVar, { expr }))
  } catch {
    MessagePlugin.info(expr)
  }
}

const debugRunning = ref(false)
const debugMockJson = ref('{\n  "query": "测试示例提问"\n}')
const debugResult = ref<WorkflowNodeDebugResult | null>(null)

watch(
  () => props.node?.id,
  () => {
    debugResult.value = null
  },
)

async function handleDebugRunNode() {
  if (!props.node || debugRunning.value || !canDebugRunNode.value) return
  let parsedInputs: Record<string, any> = {}
  const raw = debugMockJson.value.trim()
  if (raw) {
    try {
      const obj = JSON.parse(raw)
      if (!obj || typeof obj !== 'object' || Array.isArray(obj)) {
        MessagePlugin.warning(t('officeCollaboration.drawer.knock.wfDebugInvalidJson'))
        return
      }
      parsedInputs = obj
    } catch {
      MessagePlugin.warning(t('officeCollaboration.drawer.knock.wfDebugInvalidJson'))
      return
    }
  }
  debugRunning.value = true
  try {
    let wfId = props.workflowId || ''
    if (props.beforeDebugRun) {
      const savedId = await props.beforeDebugRun()
      if (!savedId) {
        return
      }
      wfId = savedId
    }
    if (!wfId) {
      MessagePlugin.warning(copy.value.toasts.saveFirst)
      return
    }
    debugResult.value = await debugRunWorkflowNode(wfId, props.node.id, {
      mock_inputs: parsedInputs,
      node_override: props.node,
    })
  } catch (err: any) {
    MessagePlugin.error(err?.error || err?.message || copy.value.toasts.runFailed)
  } finally {
    debugRunning.value = false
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

.wf-debug-card {
  margin-top: 6px;
  padding: 12px;
  border-radius: var(--app-radius-md);
  border: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-secondarycontainer);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.wf-hint-mini {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);
  line-height: 1.4;
}

.wf-debug-result {
  padding: 8px 10px;
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-container);
  border: 1px solid var(--td-component-stroke);
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.wf-debug-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.wf-debug-error {
  font-size: var(--app-text-xs);
  color: var(--td-error-color);
  word-break: break-word;
}

.wf-debug-json {
  margin: 0;
  max-height: 180px;
  overflow: auto;
  font-size: var(--app-text-2xs);
  line-height: 1.45;
  white-space: pre-wrap;
  word-break: break-word;
  color: var(--td-text-color-primary);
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
