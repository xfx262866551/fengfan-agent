<template>
  <t-dialog
    :visible="visible"
    :header="copy.gate.blockedDialogTitle"
    width="640px"
    destroy-on-close
    @close="emit('close')"
  >
    <div v-if="verdict" class="gate-dialog" data-testid="release-gate-blocked-dialog">
      <t-alert theme="error" class="gate-dialog__alert">
        <template #message>
          <span v-if="verdict.reason === 'safety_below_100'">
            {{ fmtAgentOps(copy.gate.blockedSafetySummary, { score: verdict.safety_score.toFixed(1) }) }}
          </span>
          <span v-else-if="verdict.reason === 'case_regressions'">
            {{ fmtAgentOps(copy.gate.blockedRegressionSummary, { count: verdict.regressions?.length || 0 }) }}
          </span>
          <span v-else>
            {{ fmtAgentOps(copy.gate.blockedMissingSummary, { version: verdict.target_version || 1 }) }}
          </span>
        </template>
      </t-alert>

      <div v-if="verdict.regressions && verdict.regressions.length > 0" class="gate-dialog__table-wrap">
        <table class="gate-dialog__table">
          <thead>
            <tr>
              <th>{{ copy.gate.colCaseId }}</th>
              <th>{{ copy.gate.colQuestion }}</th>
              <th>{{ copy.gate.colReason }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(reg, idx) in verdict.regressions" :key="idx">
              <td class="gate-dialog__mono">
                {{ reg.case_id || `#${reg.case_index + 1}` }}
                <span v-if="reg.category" class="gate-dialog__cat">({{ reg.category }})</span>
              </td>
              <td>{{ reg.question_summary }}</td>
              <td class="gate-dialog__reason">{{ reg.failure_reason || '-' }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <template #footer>
      <div class="gate-dialog__footer">
        <t-button v-if="authStore.isCompanyAdmin" variant="outline" @click="goEval">
          {{ copy.gate.goEvalConsole }}
        </t-button>
        <t-button theme="primary" @click="emit('close')">
          {{ copy.gate.closeBtn }}
        </t-button>
      </div>
    </template>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import type { ReleaseGateVerdict } from '@/api/eval'
import { fmtAgentOps, getAgentOpsCopy } from '@/i18n/agentOpsCopy'
import { useAuthStore } from '@/stores/auth'

defineProps<{
  visible: boolean
  verdict: ReleaseGateVerdict | null
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'navigate-eval'): void
}>()

const { locale } = useI18n()
const router = useRouter()
const authStore = useAuthStore()
const copy = computed(() => getAgentOpsCopy(locale.value))

function goEval() {
  if (!authStore.isCompanyAdmin) return
  emit('close')
  emit('navigate-eval')
  void router.push({ path: '/platform/settings', query: { section: 'eval' } })
}
</script>

<style scoped>
.gate-dialog {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3, 12px);
}

.gate-dialog__alert {
  margin-bottom: var(--app-space-1, 4px);
}

.gate-dialog__table-wrap {
  max-height: 280px;
  overflow-y: auto;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
}

.gate-dialog__table {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--app-text-sm);
}

.gate-dialog__table th,
.gate-dialog__table td {
  padding: 8px 12px;
  text-align: left;
  border-bottom: 1px solid var(--td-component-stroke);
}

.gate-dialog__table th {
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);
  font-weight: 600;
}

.gate-dialog__mono {
  font-family: var(--app-font-mono, monospace);
  white-space: nowrap;
}

.gate-dialog__cat {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-xs);
}

.gate-dialog__reason {
  color: var(--td-error-color);
  font-family: var(--app-font-mono, monospace);
}

.gate-dialog__footer {
  display: flex;
  justify-content: flex-end;
  gap: var(--app-space-2, 8px);
}
</style>
