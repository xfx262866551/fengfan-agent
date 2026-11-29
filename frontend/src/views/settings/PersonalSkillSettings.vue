<template>
  <div class="personal-skill-settings">
    <div class="section-header">
      <div class="section-header__title-row">
        <h2>{{ $t('personalSkill.title') }}</h2>
        <t-tooltip :content="$t('personalSkill.helpTooltip')" placement="right">
          <t-icon name="help-circle" class="section-header__help" :aria-label="$t('personalSkill.helpTooltip')" />
        </t-tooltip>
      </div>
      <p class="section-description">{{ $t('personalSkill.description') }}</p>
      <!-- 纯文本契约要对用户讲清楚：这里不跑脚本、不进镜像。 -->
      <t-alert theme="info" class="personal-skill-settings__contract">
        <template #message>
          <span data-agent-field="personal_skill_contract">{{ $t('personalSkill.contract') }}</span>
        </template>
      </t-alert>
      <!-- 写操作后端要求 Contributor+。viewer 照样看得见面板和契约，但不该
           被递一个点下去必然 403 的按钮。 -->
      <p v-if="!canWrite" class="personal-skill-settings__readonly">
        {{ $t('personalSkill.viewerReadOnly') }}
      </p>
    </div>

    <div v-if="loading" class="loading-container">
      <t-loading :text="$t('common.loading')" />
    </div>

    <template v-else>
      <div class="personal-skill-settings__toolbar">
        <t-input v-model="query" class="list-search" :placeholder="$t('menu.search')" clearable>
          <template #prefix-icon><t-icon name="search" size="16px" /></template>
        </t-input>
        <t-button theme="primary" :disabled="!canWrite" @click="openCreate">
          <t-icon name="add" size="16px" />
          {{ $t('personalSkill.create') }}
        </t-button>
      </div>

      <div v-if="filtered.length === 0" class="empty-state">
        <t-empty :description="query ? $t('common.noResult') : $t('personalSkill.empty')" />
        <div class="empty-actions">
          <t-button v-if="query" variant="outline" @click="query = ''">{{ $t('common.clear') }}</t-button>
          <!-- 只读态上面已有 viewerReadOnly 提示，这里不再摆一个点不动的按钮。 -->
          <t-button v-else-if="canWrite" theme="primary" variant="outline" @click="openCreate">
            {{ $t('personalSkill.create') }}
          </t-button>
        </div>
      </div>

      <div v-else class="skill-list">
        <article v-for="item in filtered" :key="item.id" class="skill-card"
          :class="{ 'skill-card--disabled': !item.enabled }">
          <div class="skill-card__main">
            <div class="skill-card__title-row">
              <h3 class="skill-card__name">{{ item.name }}</h3>
              <t-tag v-if="!item.enabled" theme="default" variant="light" size="small">
                {{ $t('personalSkill.disabled') }}
              </t-tag>
            </div>
            <p class="skill-card__desc">{{ item.description || $t('personalSkill.noDescription') }}</p>
            <p class="skill-card__meta">
              {{ $t('personalSkill.instructionsBytes', { bytes: instructionBytes(item) }) }}
            </p>
          </div>
          <div class="skill-card__actions">
            <t-switch :value="item.enabled" :disabled="!canWrite" @change="(v: any) => toggle(item, v)" />
            <t-button variant="text" size="small" :disabled="!canWrite" @click="openEdit(item)">
              {{ $t('common.edit') }}
            </t-button>
            <t-popconfirm :content="$t('personalSkill.deleteConfirm')" theme="danger"
              @confirm="remove(item)">
              <t-button variant="text" size="small" theme="danger" :disabled="!canWrite">
                {{ $t('common.delete') }}
              </t-button>
            </t-popconfirm>
          </div>
        </article>
      </div>
    </template>

    <!-- 新建 / 编辑。attach="body" + destroy-on-close 确保保存后彻底销毁：
         不 attach 时弹窗留在设置页容器内，父级 overflow 会裁掉底部按钮，
         且关闭后留下遮罩残影。 -->
    <t-dialog v-model:visible="editorVisible" attach="body" destroy-on-close
      :z-index="2600" placement="center" :close-on-overlay-click="false"
      :header="editing ? $t('personalSkill.editTitle') : $t('personalSkill.createTitle')"
      :confirm-btn="$t('common.save')" :cancel-btn="$t('common.cancel')" width="680px"
      :confirm-loading="saving" @confirm="save" @closed="resetEditor">
      <div class="editor">
        <div class="editor__row">
          <label class="editor__label">{{ $t('personalSkill.fieldName') }} <span class="required">*</span></label>
          <t-input v-model="form.name" :placeholder="$t('personalSkill.namePlaceholder')" :disabled="saving"
            :tips="$t('personalSkill.nameTips')" />
        </div>
        <div class="editor__row">
          <label class="editor__label">{{ $t('personalSkill.fieldDescription') }}</label>
          <t-textarea v-model="form.description" :placeholder="$t('personalSkill.descriptionPlaceholder')"
            :autosize="{ minRows: 2, maxRows: 4 }" :disabled="saving" />
        </div>
        <div class="editor__row">
          <label class="editor__label">
            {{ $t('personalSkill.fieldInstructions') }} <span class="required">*</span>
          </label>
          <!-- 去掉 :maxlength：TDesign 自带字符计数会与下方字节计数同时出现，
               形成双计数器。上限改由 save() 按 UTF-8 字节前置校验。 -->
          <t-textarea v-model="form.instructions" :placeholder="$t('personalSkill.instructionsPlaceholder')"
            :autosize="{ minRows: 6, maxRows: 12 }" :disabled="saving" />
          <p class="editor__hint">{{ $t('personalSkill.instructionsBytes', { bytes: instructionBytes(form) }) }}</p>
        </div>
        <div class="editor__import">
          <t-button variant="text" size="small" @click="importVisible = true">
            {{ $t('personalSkill.importMarkdown') }}
          </t-button>
        </div>
      </div>
    </t-dialog>

    <!-- 粘贴 SKILL.md 导入 -->
    <t-dialog v-model:visible="importVisible" attach="body" destroy-on-close :z-index="2700"
      placement="center" :close-on-overlay-click="false" :header="$t('personalSkill.importTitle')"
      :confirm-btn="$t('personalSkill.importConfirm')" :cancel-btn="$t('common.cancel')" width="680px"
      :confirm-loading="importing" @confirm="runImport" @closed="importRaw = ''">
      <div class="editor">
        <t-textarea v-model="importRaw" :placeholder="$t('personalSkill.importPlaceholder')"
          :autosize="{ minRows: 12, maxRows: 20 }" />
        <p class="editor__hint">{{ $t('personalSkill.importHint') }}</p>
      </div>
    </t-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import {
  createPersonalSkill,
  deletePersonalSkill,
  importPersonalSkillMarkdown,
  listPersonalSkills,
  setPersonalSkillEnabled,
  updatePersonalSkill,
  type PersonalSkill,
  type PersonalSkillWrite,
} from '@/api/personalSkill'

const { t } = useI18n()
const authStore = useAuthStore()

// 后端对个人技能的写操作要求 Contributor+（GET 是 Viewer+）。这里同步一道，
// 纯为体验：不让人点一个必然被 403 打回的按钮。
const canWrite = computed(() => authStore.hasRole('contributor'))

const loading = ref(false)
const saving = ref(false)
const importing = ref(false)
const query = ref('')
const rows = ref<PersonalSkill[]>([])

const editorVisible = ref(false)
const editing = ref<PersonalSkill | null>(null)
const form = ref<PersonalSkillWrite>({ name: '', description: '', instructions: '' })

const importVisible = ref(false)
const importRaw = ref('')

const filtered = computed(() => {
  const q = query.value.trim().toLowerCase()
  if (!q) return rows.value
  return rows.value.filter(
    item =>
      item.name.toLowerCase().includes(q) ||
      (item.description || '').toLowerCase().includes(q),
  )
})

// instructions 的字节数：后端按字节卡 65536，这里同步按字节显示，
// 否则中文用户会按"字符数"估算而踩上限。
function instructionBytes(item: { instructions?: string }): number {
  return new TextEncoder().encode(item.instructions || '').length
}

// 与后端 personal_skill.go 的 65536 字节上限一致。上限校验放在保存前，
// 不再依赖 textarea 的 :maxlength（那会引出第二个计数器和「按字符截断」问题）。
const MAX_INSTRUCTION_BYTES = 65536

async function load() {
  loading.value = true
  try {
    const res = await listPersonalSkills()
    if (res.success) {
      rows.value = res.data || []
    } else {
      MessagePlugin.error(res.message || t('personalSkill.loadFailed'))
    }
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('personalSkill.loadFailed'))
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editing.value = null
  form.value = { name: '', description: '', instructions: '' }
  editorVisible.value = true
}

function openEdit(item: PersonalSkill) {
  editing.value = item
  form.value = {
    name: item.name,
    description: item.description,
    instructions: item.instructions,
  }
  editorVisible.value = true
}

function resetEditor() {
  editing.value = null
  form.value = { name: '', description: '', instructions: '' }
}

async function save() {
  const name = (form.value.name || '').trim()
  const instructions = (form.value.instructions || '').trim()
  if (!name || !instructions) {
    MessagePlugin.warning(t('personalSkill.nameAndInstructionsRequired'))
    return
  }
  // 按 UTF-8 字节校验（中文一字 3 字节），与后端上限口径一致。
  const bytes = instructionBytes({ instructions })
  if (bytes > MAX_INSTRUCTION_BYTES) {
    MessagePlugin.warning(t('personalSkill.instructionsTooLong', { bytes, max: MAX_INSTRUCTION_BYTES }))
    return
  }
  saving.value = true
  try {
    const payload: PersonalSkillWrite = {
      name,
      description: (form.value.description || '').trim(),
      instructions,
    }
    const res = editing.value
      ? await updatePersonalSkill(editing.value.id, payload)
      : await createPersonalSkill(payload)
    if (res.success) {
      MessagePlugin.success(editing.value ? t('personalSkill.saved') : t('personalSkill.created'))
      editorVisible.value = false
      await load()
    } else {
      MessagePlugin.error(res.message || t('personalSkill.saveFailed'))
    }
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('personalSkill.saveFailed'))
  } finally {
    saving.value = false
  }
}

async function toggle(item: PersonalSkill, enabled: any) {
  const next = Boolean(enabled)
  try {
    const res = await setPersonalSkillEnabled(item.id, next)
    if (res.success) {
      item.enabled = next
    } else {
      MessagePlugin.error(res.message || t('personalSkill.saveFailed'))
    }
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('personalSkill.saveFailed'))
  }
}

async function remove(item: PersonalSkill) {
  try {
    const res = await deletePersonalSkill(item.id)
    if (res.success) {
      MessagePlugin.success(t('personalSkill.deleted'))
      await load()
    } else {
      MessagePlugin.error(res.message || t('personalSkill.deleteFailed'))
    }
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('personalSkill.deleteFailed'))
  }
}

async function runImport() {
  if (!importRaw.value.trim()) {
    MessagePlugin.warning(t('personalSkill.importEmpty'))
    return
  }
  importing.value = true
  try {
    const res = await importPersonalSkillMarkdown(importRaw.value)
    if (res.success && res.data) {
      form.value = {
        name: res.data.name || '',
        description: res.data.description || '',
        instructions: res.data.instructions || '',
      }
      importVisible.value = false
      editorVisible.value = true
      MessagePlugin.success(t('personalSkill.importParsed'))
    } else {
      MessagePlugin.error(res.message || t('personalSkill.importFailed'))
    }
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('personalSkill.importFailed'))
  } finally {
    importing.value = false
  }
}

onMounted(load)
</script>

<style scoped lang="less">
.personal-skill-settings {
  display: flex;
  flex-direction: column;
  gap: 16px;

  &__contract {
    margin-top: 4px;
  }

  &__readonly {
    margin: 0;
    font-size: var(--app-text-xs);
    color: var(--td-text-color-secondary);
  }

  &__toolbar {
    display: flex;
    align-items: center;
    gap: 12px;

    .list-search {
      max-width: 320px;
    }
  }
}

.section-header {
  &__title-row {
    // 问号图标与标题同一行：默认 flex 换行会把 help-circle 挤到下一行。
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }

  &__help {
    color: var(--td-text-color-placeholder);
    cursor: help;
  }
}

.editor {
  display: flex;
  flex-direction: column;
  gap: 16px;
  // 1440×900 与 1280×720 下都要让底部「保存 / 取消」留在视口内：
  // 内容超高时只滚动表单区，不把弹窗 footer 顶出屏幕。
  max-height: calc(85vh - 150px);
  overflow-y: auto;
  padding-right: 4px;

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
    font-size: var(--app-text-xs);
    color: var(--td-text-color-secondary);
  }

  &__import {
    display: flex;
    justify-content: flex-end;
  }
}
</style>
