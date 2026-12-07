<template>
  <div class="entity-alias-settings">
    <div class="entity-alias-settings__header">
      <h3 class="entity-alias-settings__title">{{ $t('entityAlias.title') }}</h3>
      <p class="entity-alias-settings__desc">{{ $t('entityAlias.description') }}</p>
    </div>

    <t-alert theme="info" class="entity-alias-settings__notice">
      <template #message>
        <span>{{ $t('entityAlias.switchHint') }}</span>
      </template>
    </t-alert>

    <div class="entity-alias-settings__toolbar">
      <t-input v-model="query" class="alias-search" :placeholder="$t('menu.search')" clearable>
        <template #prefix-icon><t-icon name="search" size="16px" /></template>
      </t-input>
      <t-button theme="primary" :disabled="!canWrite" @click="openCreate">
        <t-icon name="add" size="16px" />
        {{ $t('entityAlias.create') }}
      </t-button>
    </div>

    <div v-if="loading" class="entity-alias-settings__loading">
      <t-loading :text="$t('common.loading')" />
    </div>

    <template v-else>
      <div v-if="filtered.length === 0" class="entity-alias-settings__empty">
        <t-empty :description="query ? $t('common.noResult') : $t('entityAlias.empty')" />
      </div>

      <t-table v-else row-key="id" size="small" :data="filtered" :columns="columns" :bordered="false">
        <template #alias="{ row }">
          <span class="alias-name">{{ row.alias_name }}</span>
        </template>
        <template #canonical="{ row }">
          <span class="alias-canonical">{{ row.canonical_name }}</span>
        </template>
        <template #enabled="{ row }">
          <t-tag :theme="row.enabled ? 'success' : 'default'" variant="light" size="small">
            {{ row.enabled ? $t('entityAlias.enabled') : $t('entityAlias.disabled') }}
          </t-tag>
        </template>
        <template #actions="{ row }">
          <t-space size="8px">
            <t-switch :value="row.enabled" :disabled="!canWrite" size="small"
              @change="(v: any) => toggle(row, v)" />
            <t-button variant="text" size="small" :disabled="!canWrite" @click="openEdit(row)">
              {{ $t('common.edit') }}
            </t-button>
            <t-popconfirm :content="$t('entityAlias.deleteConfirm')" theme="danger" @confirm="remove(row)">
              <t-button variant="text" size="small" theme="danger" :disabled="!canWrite">
                {{ $t('common.delete') }}
              </t-button>
            </t-popconfirm>
          </t-space>
        </template>
      </t-table>
    </template>

    <t-dialog v-model:visible="editorVisible" attach="body" destroy-on-close :z-index="2800"
      placement="center" :close-on-overlay-click="false"
      :header="editing ? $t('entityAlias.editTitle') : $t('entityAlias.createTitle')"
      :confirm-btn="$t('common.save')" :cancel-btn="$t('common.cancel')" width="520px"
      :confirm-loading="saving" @confirm="save" @closed="resetEditor">
      <div class="alias-editor">
        <div class="alias-editor__row">
          <label class="alias-editor__label">{{ $t('entityAlias.fieldAlias') }} <span class="required">*</span></label>
          <t-input v-model="form.alias_name" :placeholder="$t('entityAlias.aliasPlaceholder')" :disabled="saving" />
          <p class="alias-editor__hint">{{ $t('entityAlias.aliasHint') }}</p>
        </div>
        <div class="alias-editor__row">
          <label class="alias-editor__label">{{ $t('entityAlias.fieldCanonical') }} <span class="required">*</span></label>
          <t-input v-model="form.canonical_name" :placeholder="$t('entityAlias.canonicalPlaceholder')" :disabled="saving" />
          <p class="alias-editor__hint">{{ $t('entityAlias.canonicalHint') }}</p>
        </div>
      </div>
    </t-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'
import {
  createEntityAlias,
  deleteEntityAlias,
  listEntityAliases,
  setEntityAliasEnabled,
  updateEntityAlias,
  type EntityAlias,
  type EntityAliasScopeQuery,
} from '@/api/entityAlias'

// 任务176/A87：知识库级实体别名词表管理。
//
// 写权限完全由服务端层级写门判定：普通成员能看见面板（了解检索会怎么扩展），
// 但点下去必然 403。这里同步一道 canWrite 只为体验——不递一个点了必然失败的按钮。
const props = defineProps<{
  kbId: string
  scopeTenantId: number
  canWrite: boolean
}>()

const { t } = useI18n()

const loading = ref(false)
const saving = ref(false)
const query = ref('')
const rows = ref<EntityAlias[]>([])

const editorVisible = ref(false)
const editing = ref<EntityAlias | null>(null)
const form = ref<{ alias_name: string; canonical_name: string }>({ alias_name: '', canonical_name: '' })

const scopeQuery = computed<EntityAliasScopeQuery>(() => ({
  scopeType: 'kb',
  scopeTenantId: props.scopeTenantId,
  kbId: props.kbId,
}))

const filtered = computed(() => {
  const q = query.value.trim().toLowerCase()
  if (!q) return rows.value
  return rows.value.filter(
    (row) =>
      (row.alias_name || '').toLowerCase().includes(q) ||
      (row.canonical_name || '').toLowerCase().includes(q),
  )
})

const columns = computed(() => [
  { colKey: 'alias', title: t('entityAlias.fieldAlias'), width: 180, cell: 'alias' },
  { colKey: 'canonical', title: t('entityAlias.fieldCanonical'), cell: 'canonical' },
  { colKey: 'enabled', title: t('entityAlias.status'), width: 100, cell: 'enabled' },
  { colKey: 'actions', title: t('entityAlias.actions'), width: 200, cell: 'actions' },
])

async function load() {
  if (!props.kbId) return
  loading.value = true
  try {
    const res = await listEntityAliases(scopeQuery.value)
    if (res.success) {
      rows.value = res.data || []
    } else {
      MessagePlugin.error(res.message || t('entityAlias.loadFailed'))
    }
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('entityAlias.loadFailed'))
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editing.value = null
  form.value = { alias_name: '', canonical_name: '' }
  editorVisible.value = true
}

function openEdit(row: EntityAlias) {
  editing.value = row
  form.value = { alias_name: row.alias_name, canonical_name: row.canonical_name }
  editorVisible.value = true
}

function resetEditor() {
  editing.value = null
  form.value = { alias_name: '', canonical_name: '' }
}

async function save() {
  const aliasName = (form.value.alias_name || '').trim()
  const canonicalName = (form.value.canonical_name || '').trim()
  if (!aliasName || !canonicalName) {
    MessagePlugin.warning(t('entityAlias.bothRequired'))
    return
  }
  saving.value = true
  try {
    const payload = {
      scope_type: 'kb' as const,
      scope_tenant_id: props.scopeTenantId,
      kb_id: props.kbId,
      alias_name: aliasName,
      canonical_name: canonicalName,
    }
    const res = editing.value
      ? await updateEntityAlias(editing.value.id, payload)
      : await createEntityAlias(payload)
    if (res.success) {
      MessagePlugin.success(editing.value ? t('entityAlias.saved') : t('entityAlias.created'))
      editorVisible.value = false
      await load()
    } else {
      MessagePlugin.error(res.message || t('entityAlias.saveFailed'))
    }
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('entityAlias.saveFailed'))
  } finally {
    saving.value = false
  }
}

async function toggle(row: EntityAlias, enabled: any) {
  const next = Boolean(enabled)
  try {
    const res = await setEntityAliasEnabled(scopeQuery.value, row.id, next)
    if (res.success) {
      row.enabled = next
    } else {
      MessagePlugin.error(res.message || t('entityAlias.saveFailed'))
    }
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('entityAlias.saveFailed'))
  }
}

async function remove(row: EntityAlias) {
  try {
    const res = await deleteEntityAlias(scopeQuery.value, row.id)
    if (res.success) {
      MessagePlugin.success(t('entityAlias.deleted'))
      await load()
    } else {
      MessagePlugin.error(res.message || t('entityAlias.deleteFailed'))
    }
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('entityAlias.deleteFailed'))
  }
}

onMounted(load)

// 任务176/177 返工（P2-1）：切换知识库时组件实例会被复用，必须重新拉取，
// 否则面板会显示上一个库的旧列表/旧策略，误操作会改到别的库的词表。
watch(() => props.kbId, () => {
  rows.value = []
  editorVisible.value = false
  load()
})
</script>

<style scoped lang="less">
.entity-alias-settings {
  display: flex;
  flex-direction: column;
  gap: 16px;

  &__title {
    margin: 0 0 6px;
    font-size: var(--app-text-lg);
    font-weight: 600;
  }

  &__desc {
    margin: 0;
    color: var(--td-text-color-secondary);
    font-size: var(--app-text-sm);
    line-height: 1.6;
  }

  &__toolbar {
    display: flex;
    align-items: center;
    gap: 12px;

    .alias-search {
      max-width: 280px;
    }
  }

  &__empty,
  &__loading {
    padding: 24px 0;
  }
}

.alias-name {
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.alias-canonical {
  color: var(--td-text-color-secondary);
}

.alias-editor {
  display: flex;
  flex-direction: column;
  gap: 16px;

  &__row {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  &__label {
    font-size: var(--app-text-sm);
    font-weight: 600;
    color: var(--td-text-color-primary);
  }

  &__hint {
    margin: 0;
    font-size: var(--app-text-xs);
    color: var(--td-text-color-secondary);
  }
}
</style>
