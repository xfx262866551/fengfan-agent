<script setup lang="ts">
import { computed } from 'vue';
import { getActivePinia } from 'pinia';
import { useAuthStore } from '@/stores/auth';
import { useOrganizationStore } from '@/stores/organization';

interface KnowledgeItem {
  id: string;
  file_name?: string;
  title?: string;
  type?: string;
  parse_status?: string;
  tenant_id?: number | string;
  knowledge_base_id?: string;
}

const props = defineProps<{
  item: KnowledgeItem;
  canDownload: boolean;
  canMutateKnowledge: boolean;
  canManageAcl?: boolean;
  traceVisible: boolean;
  /** Whether the knowledge base has a folder structure to file documents into. */
  foldersAvailable?: boolean;
  isViaShare?: boolean;
  kbTenantId?: number | string;
}>();

const emit = defineEmits<{
  (e: 'download'): void;
  (e: 'edit'): void;
  (e: 'view-trace'): void;
  (e: 'reparse'): void;
  (e: 'cancel-parse'): void;
  (e: 'move'): void;
  (e: 'move-folder'): void;
  (e: 'batch-manage'): void;
  (e: 'delete'): void;
  /** 任务156/A82：设置/清除文档有效期。 */
  (e: 'set-expiry'): void;
  /** 任务224/A130：配置单文档受限访问权限（ACL）。 */
  (e: 'set-acl'): void;
}>();


const CANCELABLE_PARSE_STATUSES = new Set(['pending', 'processing', 'finalizing']);

const isParseInFlight = computed(() =>
  CANCELABLE_PARSE_STATUSES.has(String(props.item.parse_status ?? ''))
);

const fileName = computed(() => props.item.file_name || props.item.title || props.item.id);

const resolvedIsViaShare = computed(() => {
  if (props.isViaShare !== undefined) return props.isViaShare;
  if (!getActivePinia()) return false;
  const orgStore = useOrganizationStore();
  const kbId = props.item?.knowledge_base_id;
  if (!kbId) return false;
  return orgStore.sharedKnowledgeBases.some((s) => s.knowledge_base?.id === kbId);
});

const isSameActiveTenant = computed(() => {
  const kbTid = props.kbTenantId ?? props.item?.tenant_id;
  if (kbTid === undefined || kbTid === null || String(kbTid) === '') return true;
  if (!getActivePinia()) return true;
  const authStore = useAuthStore();
  const activeTid = authStore.effectiveTenantId || authStore.currentTenantId;
  if (activeTid === undefined || activeTid === null || String(activeTid) === '') return true;
  return String(kbTid) === String(activeTid);
});

const canMoveToOtherKB = computed(
  () => props.canMutateKnowledge && !resolvedIsViaShare.value && isSameActiveTenant.value,
);
</script>

<template>
  <!-- 下载原始文档 -->
  <div
    v-if="canDownload && (item.type === 'file' || item.type === 'manual')"
    class="doc-action-menu-item"
    @click.stop="emit('download')"
  >
    <t-icon class="icon" name="download" />
    <span>{{ $t('common.download') }}</span>
  </div>

  <!-- 编辑文档 -->
  <div v-if="item.type === 'manual'" class="doc-action-menu-item" @click.stop="emit('edit')">
    <t-icon class="icon" name="edit" />
    <span>{{ $t('knowledgeBase.editDocument') }}</span>
  </div>

  <!-- 查看处理过程 -->
  <div v-if="traceVisible" class="doc-action-menu-item" @click.stop="emit('view-trace')">
    <t-icon class="icon" name="chart-bar" />
    <span>{{ $t('knowledgeStages.viewTrace') }}</span>
  </div>

  <!-- 重建知识 (in-flight: no popconfirm, just emits) -->
  <div v-if="isParseInFlight" class="doc-action-menu-item" @click.stop="emit('reparse')">
    <t-icon class="icon" name="refresh" />
    <span>{{ $t('knowledgeBase.rebuildDocument') }}</span>
  </div>

  <!-- 重建知识 (normal: with popconfirm) -->
  <t-popconfirm v-else theme="warning"
    :content="$t('knowledgeBase.rebuildConfirm', { fileName })"
    :confirm-btn="{ content: $t('common.confirm'), theme: 'primary' }"
    :cancel-btn="{ content: $t('common.cancel') }" placement="left"
    @confirm="emit('reparse')">
    <div class="doc-action-menu-item" @click.stop>
      <t-icon class="icon" name="refresh" />
      <span>{{ $t('knowledgeBase.rebuildDocument') }}</span>
    </div>
  </t-popconfirm>

  <!-- 取消解析 -->
  <t-popconfirm v-if="isParseInFlight" theme="warning"
    :content="$t('knowledgeBase.cancelParseConfirmBody', { title: fileName })"
    :confirm-btn="{ content: $t('knowledgeBase.cancelParse'), theme: 'danger' }"
    :cancel-btn="{ content: $t('common.cancel') }" placement="left"
    @confirm="emit('cancel-parse')">
    <div class="doc-action-menu-item danger" @click.stop>
      <t-icon class="icon" name="close-circle" />
      <span>{{ $t('knowledgeBase.cancelParse') }}</span>
    </div>
  </t-popconfirm>

  <!-- 移动到目录 -->
  <div v-if="canMutateKnowledge" class="doc-action-menu-item" @click.stop="emit('move-folder')">
    <t-icon class="icon" name="folder" />
    <span>{{ $t('knowledgeBase.moveToFolder.action') }}</span>
  </div>

  <!-- 移动到其他知识库 -->
  <div v-if="canMoveToOtherKB" class="doc-action-menu-item" @click.stop="emit('move')">
    <t-icon class="icon" name="swap" />
    <span>{{ $t('knowledgeBase.moveDocument') }}</span>
  </div>

  <!-- 任务156/A82：设置有效期（只在有写权限时出现） -->
  <div v-if="canMutateKnowledge" class="doc-action-menu-item" @click.stop="emit('set-expiry')">
    <t-icon class="icon" name="calendar" />
    <span>{{ $t('knowledgeBase.expirySetTitle') }}</span>
  </div>

  <!-- 任务224/A130：单文档受限访问控制（ACL，仅满足层级连接器/ACL 管理门禁时可见） -->
  <div v-if="canManageAcl" class="doc-action-menu-item" @click.stop="emit('set-acl')">
    <t-icon class="icon" name="lock-on" />
    <span>{{ $t('documentAcl.menuAction') }}</span>
  </div>

  <!-- 批量管理 -->
  <div v-if="canMutateKnowledge || canDownload" class="doc-action-menu-item" @click.stop="emit('batch-manage')">
    <t-icon class="icon" name="queue" />
    <span>{{ $t('menu.batchManage') }}</span>
  </div>

  <!-- 删除文档 -->
  <t-popconfirm theme="warning"
    :content="$t('knowledgeBase.confirmDeleteDocument', { fileName })"
    :confirm-btn="{ content: $t('knowledgeBase.confirmDelete'), theme: 'danger' }"
    :cancel-btn="{ content: $t('common.cancel') }" placement="left"
    @confirm="emit('delete')">
    <div class="doc-action-menu-item danger" @click.stop>
      <t-icon class="icon" name="delete" />
      <span>{{ $t('knowledgeBase.deleteDocument') }}</span>
    </div>
  </t-popconfirm>
</template>

<style scoped lang="less">
.doc-action-menu-item {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 6px 10px;
  font-family: var(--app-font-family);
  font-size: var(--app-text-base);
  font-weight: 400;
  line-height: 20px;
  color: var(--td-text-color-primary);
  cursor: pointer;
  border-radius: var(--app-radius-xs);
  transition: background-color var(--app-motion-fast) cubic-bezier(0.2, 0, 0, 1);

  &:hover {
    background: var(--td-bg-color-container-hover);
  }

  &:active {
    background: var(--td-bg-color-container-active);
  }

  .icon {
    font-size: var(--app-text-2xl);
    color: var(--td-text-color-secondary);
    transition: color var(--app-motion-fast) ease;
  }

  &:hover .icon {
    color: var(--td-text-color-primary);
  }

  &.danger {
    color: var(--td-error-color-6);
    margin-top: 4px;
    position: relative;

    &::before {
      content: '';
      position: absolute;
      top: -3px;
      left: 8px;
      right: 8px;
      height: 1px;
      background: var(--td-component-stroke);
    }

    .icon {
      color: var(--td-error-color-6);
    }

    &:hover {
      background: var(--td-error-color-1);
      color: var(--td-error-color-6);

      .icon {
        color: var(--td-error-color-6);
      }
    }

    &:active {
      background: var(--td-error-color-2);
    }
  }
}
</style>
