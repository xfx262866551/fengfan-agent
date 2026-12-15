<script setup lang="ts">
import { ref, onMounted, onBeforeUnmount, onUnmounted, computed, watch, nextTick, h, type PropType } from "vue";
import { storeToRefs } from 'pinia';
import { useRoute, useRouter } from 'vue-router';
import { onBeforeRouteUpdate } from 'vue-router';
import { MessagePlugin } from "tdesign-vue-next";
import type { SendMessageOptions } from '@/utils/questionOrigin';
import { useSettingsStore } from '@/stores/settings';
import { useBrowserConnectionStore } from '@/stores/browserConnection';
import { useUIStore } from '@/stores/ui';
import BrowserIcon from '@/components/icons/BrowserIcon.vue';
import { useMenuStore } from '@/stores/menu';
import { listKnowledgeBases, searchKnowledge, batchQueryKnowledge, listKnowledgeTags } from '@/api/knowledge-base';
import { listMCPServices, type MCPService } from '@/api/mcp-service';
import { stopSession, transcribeVoice } from '@/api/chat';
import { useSessionArchiveState, setSessionArchived } from './sessionMutations';
import type { SteerQueueItem } from '@/api/chat/steer';
import { chatSubmitShortcut } from '@/utils/chatSubmitShortcut';
import { safeRemoveItem, userKey } from '@/composables/preferenceStorage';
import { useOrganizationStore } from '@/stores/organization';
import KnowledgeBaseSelector from './KnowledgeBaseSelector.vue';
import MentionSelector from './MentionSelector.vue';
import { useAuthStore } from '@/stores/auth';
import type { BrowserKnowledgeBase } from '@/utils/mentionFileBrowser';
import AgentSelector from './AgentSelector.vue';
import HostApprovalModeSelect from './HostApprovalModeSelect.vue';
import { getCaretCoordinates } from '@/utils/caret';
import { getRootZoom, rectToCssPx, cssViewportSize } from '@/utils/zoom';
import { type ModelConfig } from '@/api/model';
import { type CustomAgent, BUILTIN_QUICK_ANSWER_ID, BUILTIN_SMART_REASONING_ID } from '@/api/agent';
import { useChatResourcesStore } from '@/stores/chatResources';
import { useEditorResourcesStore } from '@/stores/editorResources';
import { useDeploymentCapabilitiesStore } from '@/stores/deploymentCapabilities';
import { hostSkillsOnly, mentionSkillTargetId } from '@/utils/skillTarget';
import { useI18n } from 'vue-i18n';
import AttachmentUpload, { type AttachmentFile } from './AttachmentUpload.vue';
import {
  kbSatisfiesAgentRequirements,
  deriveKbFilterForAgent,
  toolsConsumeFiles,
  type ScopeCapabilities,
} from '@/utils/tool-capabilities';
import {
  isAgentWebSearchEnabled,
  isAgentWebSearchReady,
  isTenantWebSearchReady,
} from '@/utils/agentWebSearch';
import {
  getAgentNotReadyReasonKeys,
  resolveAgentNotReadySection,
  resolveAgentNotReadyHighlight,
  canLocallyConfigureAgent,
  type AgentNotReadyReasonKey,
} from '@/utils/agent-readiness';
import { formatLocalizedList } from '@/utils/format-list';
import { SKILL_ICON, isPeopleMention, type MentionItem, type MentionItemType, type MentionRequestItem } from '@/types/mention';
// 任务191/A102 定点返工（P1-C）：@ 按权提及的纯函数 + 既有只读态势快照。
import { canSeeAISeat, canSeeColleague, selectAllowedMentions } from '@/utils/assistantMentions';
import { useOfficeCollaborationStore } from '@/stores/officeCollaboration';
// 任务193/A104（P2②）：@ 业务实体候选的既有只读数据源。
import { listAutomations } from '@/api/automation';
import { listDocumentWorkflowsForScope } from '@/api/document-workflow';
import { toolboxLocation } from '@/config/toolbox';
import { supportedLevels, levelLabelKey, levelFromLegacy, clampLevel, modelCannotDisableThinking, type ReasoningLevel } from '@/utils/reasoningEffort';
import { customAgentStreamMode } from '@/utils/agent-mode';
import { isVoiceInputSupported, useVoiceInput, type VoiceInputError } from '@/composables/useVoiceInput';
import { createHoldToTalk, voiceHotkeyLabel } from '@/utils/voiceHotkey';
// 任务154/A80：`/` 快捷唤出三级提示词模板 + {{变量}} 填空。
import SlashTemplateSelector from '@/components/SlashTemplateSelector.vue';
import SlashVariableFillDialog from '@/components/SlashVariableFillDialog.vue';
import { detectSlashCommand, useSlashTemplates, promptTemplatesVersion } from '@/composables/slashTemplates';
import { listPromptTemplates, type PromptTemplate } from '@/api/prompt-template';
// 任务191/A102 定点返工（P1-C）：`/` 业务动作必须进入键盘导航序列。
import {
  filterBusinessActions,
  buildSlashSelectables,
} from '@/utils/slashBusinessActions';
import { visibleBusinessActions, type BusinessAction } from '@/utils/assistantMentions';

const route = useRoute();
const router = useRouter();
const settingsStore = useSettingsStore();
const mentionAuth = useAuthStore();
// 任务191/A102 定点返工（P1-C）：同事 / AI 工位候选的唯一数据源。
// 只读态势快照，不含任何对话正文；后端已按 office scope 裁剪。
const officeStore = useOfficeCollaborationStore();
const browserConnection = useBrowserConnectionStore();
const uiStore = useUIStore();
const orgStore = useOrganizationStore();
const menuStore = useMenuStore();
const chatResources = useChatResourcesStore();
const editorResources = useEditorResourcesStore();
const deploymentCapabilities = useDeploymentCapabilitiesStore();
const {
  agents,
  disabledOwnAgentIds,
  allModels,
  chatModels: availableModels,
  webSearchProviders,
} = storeToRefs(chatResources);
const { t, locale } = useI18n();

let query = ref("");
const showKbSelector = ref(false);

// Image upload state
const uploadedImages = ref<Array<{ file: File; preview: string }>>([]);
const imageInputRef = ref<HTMLInputElement>();
const imageUploading = ref(false);

// Attachment upload state
const attachmentUploadRef = ref<InstanceType<typeof AttachmentUpload>>();
const uploadedAttachments = ref<AttachmentFile[]>([]);
const CHAT_FILE_DROP_EVENT = 'weknora:chat-file-drop';

const isImageFile = (file: File) => {
  if (file.type.startsWith('image/')) {
    return true;
  }
  const fileName = file.name.toLowerCase();
  return ['.jpg', '.jpeg', '.png', '.gif', '.webp', '.bmp'].some(ext => fileName.endsWith(ext));
};

const handleDroppedFiles = (files: File[]) => {
  if (!files.length) return;

  const imageFiles = files.filter(isImageFile);
  const attachmentFiles = files.filter(file => !isImageFile(file));

  if (imageFiles.length > 0) {
    if (isImageUploadEnabledByAgent.value) {
      addImageFiles(imageFiles);
    } else {
      MessagePlugin.warning(t('input.imageUploadDisabledByAgent'));
    }
  }

  if (attachmentFiles.length > 0) {
    attachmentUploadRef.value?.addFiles(attachmentFiles);
  }
};

const handleChatFileDrop = (event: Event) => {
  const customEvent = event as CustomEvent<{ files?: File[] }>;
  const files = customEvent.detail?.files;
  if (!files || files.length === 0) return;
  handleDroppedFiles(files);
};

const handleImageSelect = (event: Event) => {
  const input = event.target as HTMLInputElement;
  if (!input.files) return;
  addImageFiles(Array.from(input.files));
  input.value = '';
};

const addImageFiles = (files: File[]) => {
  if (!isImageUploadEnabledByAgent.value) return;
  const allowed = ['image/jpeg', 'image/png', 'image/gif', 'image/webp'];
  const maxSize = 10 * 1024 * 1024;
  for (const file of files) {
    if (uploadedImages.value.length >= 5) {
      MessagePlugin.warning(t('chat.imageTooMany'));
      break;
    }
    if (!allowed.includes(file.type)) {
      MessagePlugin.warning(t('chat.imageTypeSizeError'));
      continue;
    }
    if (file.size > maxSize) {
      MessagePlugin.warning(t('chat.imageTypeSizeError'));
      continue;
    }
    uploadedImages.value.push({ file, preview: URL.createObjectURL(file) });
  }
};

const removeImage = (index: number) => {
  const removed = uploadedImages.value.splice(index, 1);
  if (removed.length > 0) URL.revokeObjectURL(removed[0].preview);
};

const triggerImageUpload = () => {
  imageInputRef.value?.click();
};
const atButtonRef = ref<HTMLElement>();
const showAgentModeSelector = ref(false);
const agentModeButtonRef = ref<HTMLElement>();
const agentModeDropdownStyle = ref<Record<string, string>>({});

const selectedAgentId = computed({
  get: () => settingsStore.selectedAgentId || BUILTIN_QUICK_ANSWER_ID,
  set: (val: string) => settingsStore.selectAgent(val)
});
const selectedAgent = computed(() => {
  // When a shared-agent source tenant is set, resolve from sharedAgents FIRST.
  // Builtin agents (e.g. builtin-smart-reasoning) use the same constant ID across
  // tenants, so falling back to agents.value first would incorrectly return the
  // current tenant's own builtin instead of the shared one.
  const sourceTenantId = settingsStore.selectedAgentSourceTenantId;
  if (sourceTenantId && orgStore.sharedAgents?.length) {
    const shared = orgStore.sharedAgents.find(
      s => s.agent.id === selectedAgentId.value && String(s.source_tenant_id) === sourceTenantId
    );
    if (shared?.agent) return shared.agent as CustomAgent;
  }
  const mine = agents.value.find(a => a.id === selectedAgentId.value);
  if (mine) return mine;
  return {
    id: BUILTIN_QUICK_ANSWER_ID,
    name: t('input.normalMode'),
    is_builtin: true,
    config: { agent_mode: 'quick-answer' as const }
  } as CustomAgent;
});
const selectedSharedAgent = computed(() => {
  const sourceTenantId = settingsStore.selectedAgentSourceTenantId;
  if (!sourceTenantId) return undefined;
  return orgStore.sharedAgents?.find(
    s => s.agent.id === selectedAgentId.value && String(s.source_tenant_id) === sourceTenantId
  );
});

// 判断是否为自定义智能体（非内置）
const isCustomAgent = computed(() => {
  const agent = selectedAgent.value;
  return agent && !agent.is_builtin;
});

// 判断是否有智能体配置（包括内置智能体）
const hasAgentConfig = computed(() => {
  const agent = selectedAgent.value;
  // 共享智能体的 config 来自源空间，直接使用 agent.config，避免被本空间同 ID 的 builtin 覆盖
  const sourceTenantId = settingsStore.selectedAgentSourceTenantId;
  if (agent?.is_builtin && !sourceTenantId) {
    const builtinAgent = agents.value.find(a => a.id === agent.id);
    return !!builtinAgent?.config;
  }
  return !!agent?.config;
});

// 获取当前智能体的实际配置（内置智能体从 agents 列表获取）
const currentAgentConfig = computed(() => {
  const agent = selectedAgent.value;
  // For shared agents, agent.config already carries the source tenant's settings.
  // Re-looking it up by ID in the local agents.value would clobber it with the
  // current tenant's own builtin config (same constant ID for builtins).
  const sourceTenantId = settingsStore.selectedAgentSourceTenantId;
  if (agent?.is_builtin && !sourceTenantId) {
    const builtinAgent = agents.value.find(a => a.id === agent.id);
    return builtinAgent?.config || {};
  }
  return agent?.config || {};
});

// 智能体预配置的知识库 IDs
const agentKnowledgeBases = computed(() => {
  if (!hasAgentConfig.value) return [];
  return currentAgentConfig.value?.knowledge_bases || [];
});

// 智能体的知识库选择模式
const agentKBSelectionMode = computed(() => {
  if (!hasAgentConfig.value) return null; // null 表示不受智能体控制
  return currentAgentConfig.value?.kb_selection_mode || 'all';
});

// 共享智能体下的知识库列表（来自 listKnowledgeBases(agent_id)），用于已选知识库展示与 org 角标
const sharedAgentKbList = ref<Array<{ id: string; name: string; type?: string; knowledge_count?: number; chunk_count?: number }>>([]);

// 当智能体改变时，模型、可@知识库列表均跟随新智能体配置；网络搜索由用户主动开启
// 知识库：用新智能体配置的列表替换当前选中，使已选与可@列表一致（含共享智能体）
watch([selectedAgentId, agentKnowledgeBases, agentKBSelectionMode], ([newAgentId, newAgentKbs, newKbMode], [oldAgentId]) => {
  if (settingsStore._isApplyingSessionState) return;
  if (newAgentId !== oldAgentId && oldAgentId !== undefined && !props.embeddedMode) {
    if (newKbMode === 'none') {
      settingsStore.selectKnowledgeBases([]);
    } else {
      settingsStore.selectKnowledgeBases(newAgentKbs && newAgentKbs.length > 0 ? [...newAgentKbs] : []);
    }
    // 若 @ 面板已打开，刷新可@列表以立即反映新智能体的知识库范围
    if (showMention.value) {
      loadMentionItems(mentionQuery.value, true);
    }
    // Clear images when switching to an agent that doesn't support image upload
    if (!isImageUploadEnabledByAgent.value && uploadedImages.value.length > 0) {
      uploadedImages.value.forEach(img => URL.revokeObjectURL(img.preview));
      uploadedImages.value = [];
    }
  }
}, { immediate: true });

// 共享智能体时预取该智能体知识库列表，使已选标签在未打开 @ 时也能显示共享空间角标
watch([selectedAgentId, () => settingsStore.selectedAgentSourceTenantId], async ([agentId, sourceTenantId]) => {
  if (sourceTenantId && agentId) {
    try {
      const list = await chatResources.ensureAgentKnowledgeBases(agentId, sourceTenantId);
      sharedAgentKbList.value = list.map((kb: any) => ({
        id: kb.id,
        name: kb.name,
        type: kb.type || 'document',
        knowledge_count: kb.knowledge_count,
        chunk_count: kb.chunk_count
      }));
    } catch {
      sharedAgentKbList.value = [];
    }
  } else {
    sharedAgentKbList.value = [];
  }
}, { immediate: true });

// 智能体是否启用了网络搜索（仅显式开启才算支持）
const isWebSearchEnabledByAgent = computed(() => {
  if (!hasAgentConfig.value) return null;
  return isAgentWebSearchEnabled(currentAgentConfig.value);
});

// 网络搜索是否被智能体禁用
const isWebSearchDisabledByAgent = computed(() => {
  return hasAgentConfig.value && isWebSearchEnabledByAgent.value !== true;
});

// 知识库选择是否被智能体锁定
// 1. 如果智能体配置了 kb_selection_mode = 'none' → 完全禁用知识库
// 其他情况用户都可以在允许的范围内通过 @ 选择知识库
const isKnowledgeBaseLockedByAgent = computed(() => {
  if (!hasAgentConfig.value) return false;
  // 只有禁用了知识库才锁定
  return agentKBSelectionMode.value === 'none';
});

// 知识库是否被智能体完全禁用（kb_selection_mode = 'none'）
const isKnowledgeBaseDisabledByAgent = computed(() => {
  if (!hasAgentConfig.value) return false;
  return agentKBSelectionMode.value === 'none';
});
const isMentionDisabled = computed(() => {
  // The host pins the scope; @-mentions would edit the main chat's selection.
  if (props.embeddedMode) return true;
  if (settingsStore.isAgentStreamMode && isKnowledgeBaseDisabledByAgent.value) {
    return agentMCPSelectionMode.value === 'none' && agentSkillsSelectionMode.value === 'none';
  }
  return isKnowledgeBaseLockedByAgent.value && !settingsStore.isAgentStreamMode;
});

// 智能体配置的模型 ID
const agentModelId = computed(() => {
  if (!hasAgentConfig.value) return null;
  return currentAgentConfig.value?.model_id || null;
});

// 智能体支持的文件类型（空数组表示支持所有类型）
const agentSupportedFileTypes = computed(() => {
  if (!hasAgentConfig.value) return [];
  return currentAgentConfig.value?.supported_file_types || [];
});

// 智能体配置的工具列表，驱动 @ 菜单的 KB 兼容性过滤
const agentAllowedTools = computed<string[]>(() => {
  if (!hasAgentConfig.value) return [];
  return currentAgentConfig.value?.allowed_tools || [];
});

type SelectionMode = 'all' | 'selected' | 'none';
const normalizeSelectionMode = (mode?: string): SelectionMode => {
  return mode === 'all' || mode === 'selected' || mode === 'none' ? mode : 'none';
};

const agentMCPSelectionMode = computed<SelectionMode>(() => {
  if (!settingsStore.isAgentStreamMode || !hasAgentConfig.value) return 'none';
  return normalizeSelectionMode(currentAgentConfig.value?.mcp_selection_mode);
});

const agentMCPServiceIds = computed<string[]>(() => {
  if (agentMCPSelectionMode.value !== 'selected') return [];
  return currentAgentConfig.value?.mcp_services || [];
});

const isMCPAllowedByAgent = (service: MCPService) => {
  if (!settingsStore.isAgentStreamMode || !service.enabled) return false;
  const mode = agentMCPSelectionMode.value;
  if (mode === 'none') return false;
  if (mode === 'selected') return agentMCPServiceIds.value.includes(service.id);
  return true;
};

const agentSkillsSelectionMode = computed<SelectionMode>(() => {
  if (!settingsStore.isAgentStreamMode || !hasAgentConfig.value) return 'none';
  return normalizeSelectionMode(currentAgentConfig.value?.skills_selection_mode);
});

const agentSelectedSkills = computed<string[]>(() => {
  if (agentSkillsSelectionMode.value !== 'selected') return [];
  return currentAgentConfig.value?.selected_skills || [];
});

const isSkillAllowedByAgent = (skillName: string) => {
  if (!settingsStore.isAgentStreamMode || !editorResources.skillsAvailable) return false;
  const mode = agentSkillsSelectionMode.value;
  if (mode === 'none') return false;
  if (mode === 'selected') return agentSelectedSkills.value.includes(skillName);
  return true;
};

// 切换智能体时清理不允许的 MCP / Skill @mention
watch([selectedAgentId, agentMCPSelectionMode, agentSkillsSelectionMode], ([newAgentId], [oldAgentId]) => {
  if (props.embeddedMode || settingsStore._isApplyingSessionState) return;
  if (newAgentId === oldAgentId || oldAgentId === undefined) return;

  const mcpMode = agentMCPSelectionMode.value;
  if (mcpMode === 'none') {
    settingsStore.settings.selectedMCPServices = [];
  } else if (mcpMode === 'selected') {
    const allowed = new Set(agentMCPServiceIds.value);
    settingsStore.settings.selectedMCPServices = (settingsStore.settings.selectedMCPServices || [])
      .filter(id => allowed.has(id));
  }

  const skillsMode = agentSkillsSelectionMode.value;
  if (skillsMode === 'none') {
    settingsStore.settings.selectedSkills = [];
  } else if (skillsMode === 'selected') {
    const allowed = new Set(agentSelectedSkills.value);
    settingsStore.settings.selectedSkills = (settingsStore.settings.selectedSkills || [])
      .filter(name => allowed.has(name));
  }
});

// 从 KB 对象里抽能力位，优先用 backend 显式的 capabilities 字段；否则回退到 indexing_strategy，
// 最后拿 kb.type === 'faq' 兜底。shared / owned / agent-scope 三路的 KB 响应结构一致。
const kbToScopeCaps = (kb: any): Partial<ScopeCapabilities> => {
  if (kb?.capabilities) {
    return {
      vector: !!kb.capabilities.vector,
      keyword: !!kb.capabilities.keyword,
      wiki: !!kb.capabilities.wiki,
      graph: !!kb.capabilities.graph,
      faq: !!kb.capabilities.faq,
    };
  }
  const s = kb?.indexing_strategy;
  return {
    vector: s ? !!s.vector_enabled : false,
    keyword: s ? !!s.keyword_enabled : false,
    wiki: s ? !!s.wiki_enabled : false,
    graph: s ? !!s.graph_enabled : false,
    faq: kb?.type === 'faq',
  };
};

// 当前智能体的 agent_mode（quick-answer / smart-reasoning），用于把
// "RAG-only 模式不能 @ wiki-only 知识库"这种隐式约束带进 KB 过滤。
const agentMode = computed(() => {
  if (!hasAgentConfig.value) return '';
  return currentAgentConfig.value?.agent_mode || '';
});

// "all" 模式 + 智能体工具有 KB 依赖时的兼容性过滤；'selected'/'none' 不在这里二次过滤
// （selected 由编辑器负责，none 已经空表）。
const isKbCompatibleWithAgent = (kb: any): boolean => {
  if (!hasAgentConfig.value) return true;
  if (agentKBSelectionMode.value !== 'all') return true;
  return kbSatisfiesAgentRequirements(kbToScopeCaps(kb), agentMode.value, agentAllowedTools.value);
};

// 仅在用户没输入搜索词、且是因智能体工具兼容性把列表清空的场景展示专用空态文案
const mentionEmptyHint = computed(() => {
  if (mentionQuery.value) return '';
  if (!hasAgentConfig.value) return '';
  if (agentKBSelectionMode.value !== 'all') return '';
  // 列表为空 && 兼容性过滤器其实是有效的（否则"全部"不会被剔空）
  if (mentionItems.value.length !== 0) return '';
  const filter = deriveKbFilterForAgent(agentMode.value, agentAllowedTools.value);
  if (!filter) return '';
  return t('mentionDetail.noCompatibleKbForAgent');
});

// 智能体是否启用了图片上传（多模态）
const isImageUploadEnabledByAgent = computed(() => {
  if (!hasAgentConfig.value) return false;
  return currentAgentConfig.value?.image_upload_enabled === true;
});

// Input 工具栏：仅当智能体已启用且搜索引擎可用时才显示
const showWebSearchButton = computed(() => {
  if (hasAgentConfig.value && settingsStore.selectedAgentSourceTenantId && !isWebSearchReadinessKnown.value) {
    return false;
  }
  if (!hasAgentConfig.value) {
    return isTenantWebSearchReady(webSearchProviders.value);
  }
  return isAgentWebSearchReady(
    currentAgentConfig.value,
    webSearchProviders.value,
    selectedSharedAgent.value?.web_search_ready,
  );
});
const showImageUploadButton = computed(() => isImageUploadEnabledByAgent.value);

// 语音输入：复用智能体的「音频上传 + ASR 模型」配置
const voiceInputSupported = isVoiceInputSupported();
const showVoiceButton = computed(() => {
  if (props.embeddedMode || !voiceInputSupported || !hasAgentConfig.value) return false;
  const config = currentAgentConfig.value;
  return config?.audio_upload_enabled === true && !!config?.asr_model_id;
});
const voiceHotkeyText = voiceHotkeyLabel();
// Where the transcript lands: the caret when recording started, else the end.
let voiceInsertRange: { start: number; end: number } | null = null;

const insertVoiceText = (text: string) => {
  const current = query.value;
  const range = voiceInsertRange ?? { start: current.length, end: current.length };
  const start = Math.min(range.start, current.length);
  const end = Math.min(Math.max(range.end, start), current.length);
  const before = current.slice(0, start);
  const after = current.slice(end);
  const lead = before && !/\s$/.test(before) && !/^[\u3000-\u303f\uff00-\uffef]/.test(text) ? ' ' : '';
  const inserted = lead + text;
  query.value = before + inserted + after;
  voiceInsertRange = null;
  nextTick(() => {
    const textarea = getTextareaEl();
    if (!textarea) return;
    textarea.focus({ preventScroll: true });
    const caret = before.length + inserted.length;
    textarea.setSelectionRange(caret, caret);
  });
};

const voiceErrorMessages: Record<VoiceInputError, string> = {
  unsupported: 'input.voiceUnsupported',
  insecure: 'input.voiceInsecureContext',
  permission: 'input.voicePermissionDenied',
  device: 'input.voiceDeviceError',
  decode: 'input.voiceDecodeError',
  transcribe: 'input.voiceTranscribeFailed',
  empty: 'input.voiceEmptyResult',
  releasedEarly: 'input.voiceReleasedEarly',
};

const voiceInput = useVoiceInput({
  target: () => showVoiceButton.value
    ? {
      agentId: selectedAgentId.value,
      agentSourceTenantId: settingsStore.selectedAgentSourceTenantId ?? undefined,
      locale: locale.value,
    }
    : null,
  transcribe: async (wav, target) => {
    const res = await transcribeVoice(wav, target.agentId, target.agentSourceTenantId, target.locale);
    return res?.data?.text ?? '';
  },
  onText: insertVoiceText,
  onError: (error, detail) => {
    if (detail) console.warn('[voice input]', error, detail);
    const message = t(voiceErrorMessages[error]);
    if (error === 'empty' || error === 'releasedEarly') MessagePlugin.info(message);
    else MessagePlugin.warning(message);
  },
});
const voiceState = voiceInput.state;
const voiceElapsedText = computed(() => {
  const seconds = Math.floor(voiceInput.elapsedMs.value / 1000);
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`;
});

const startVoiceInput = () => {
  if (!showVoiceButton.value || voiceState.value !== 'idle') return;
  const textarea = getTextareaEl();
  voiceInsertRange = textarea && document.activeElement === textarea
    ? { start: textarea.selectionStart, end: textarea.selectionEnd }
    : null;
  void voiceInput.start();
};
const stopVoiceInput = () => voiceInput.stop();

// The hotkey only targets this input: skip when it is hidden (another chat
// view owns the page) or when focus sits in some other field or dialog.
const voiceHotkeyAllowed = () => {
  if (!showVoiceButton.value || voiceState.value !== 'idle') return false;
  const textarea = getTextareaEl();
  if (!textarea?.isConnected || textarea.offsetParent === null) return false;
  const active = document.activeElement as HTMLElement | null;
  if (active && active !== textarea && active !== document.body) {
    if (active.closest('[role="dialog"], .t-dialog, .t-drawer')) return false;
    if (active.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(active.tagName)) return false;
  }
  return !isComposing.value;
};
const voiceHold = createHoldToTalk({
  enabled: voiceHotkeyAllowed,
  onStart: startVoiceInput,
  onStop: stopVoiceInput,
});
const onVoiceKeydown = (e: KeyboardEvent) => voiceHold.keydown(e);
const onVoiceKeyup = (e: KeyboardEvent) => voiceHold.keyup(e);
const onVoiceWindowBlur = () => voiceHold.release();
const onVoiceVisibilityChange = () => {
  if (document.visibilityState === 'hidden') voiceHold.release();
};

// Press-and-hold on the mic button mirrors the keyboard shortcut.
const onVoiceButtonPointerDown = (e: PointerEvent) => {
  if (e.button !== 0) return;
  e.preventDefault();
  (e.currentTarget as HTMLElement)?.setPointerCapture?.(e.pointerId);
  startVoiceInput();
};
const onVoiceButtonPointerUp = () => stopVoiceInput();

// Mention related state
const showMention = ref(false);
const mentionQuery = ref("");
const mentionItems = ref<MentionItem[]>([]);
/** 文件 ID -> 知识库 ID（用于批量查询时传 kb_id，支持共享知识库下的文档） */
const fileIdToKbId = ref<Record<string, string>>({});
const mcpServices = ref<MCPService[]>([]);
const mentionActiveIndex = ref(0);
const mentionStyle = ref<Record<string, string>>({});
const textareaRef = ref<any>(null); // Ref to t-textarea component
const mentionSelectorRef = ref<any>(null);
const mentionStartPos = ref(0);
const isComposing = ref(false);
const isMentionTriggeredByButton = ref(false);
const mentionHasMore = ref(false);
const mentionGroupCounts = ref<Partial<Record<MentionItemType, number>>>({});
// ---------------------------------------------------------------------------
// 任务154/A80：`/` 快捷唤出提示词模板。
//
// 与 @ mention 并存但互斥：@ 选知识库/文件，/ 选提示词模板。两者都由 onInput
// 触发，谁先命中谁接管；同一时刻只允许一个面板打开，否则两个浮层会叠在一起。
// ---------------------------------------------------------------------------
const slashTemplates = ref<PromptTemplate[]>([]);
const slashTemplatesLoaded = ref(false);
const slashTemplatesLoading = ref(false);
const slashFillVisible = ref(false);
const slashFillTemplate = ref<PromptTemplate | null>(null);
const slashStyle = ref<Record<string, string>>({});
const richInputContainerRef = ref<HTMLElement | null>(null);
const activeSlashTenantId = computed(
  () => mentionAuth?.selectedTenantId ?? mentionAuth?.tenant?.id ?? mentionAuth?.user?.tenant_id ?? null,
);
const {
  open: showSlash,
  query: slashQuery,
  activeIndex: slashActiveIndex,
  filtered: slashTemplateFiltered,
  openAt: openSlash,
  close: closeSlash,
} = useSlashTemplates(slashTemplates);

/**
 * 任务191/A102 定点返工（P1-C）：`/` 的**扁平可选列表必须包含业务动作**。
 *
 * 实测缺陷：业务动作已经渲染进菜单，但键盘导航用的是 `slashFiltered`
 * （只含提示词模板），于是 ↑↓ 永远在模板之间跳、回车永远选不到动作——
 * 菜单看得见、键盘选不动。菜单渲染与键盘导航必须用同一个列表。
 *
 * 顺序与 SlashTemplateSelector 渲染一致：业务动作在前，模板在后。
 */
const slashActionLabels = {
  label: (action: BusinessAction) => {
    const key = action.labelKey;
    return t(key) === key ? action.fallbackLabel : t(key);
  },
  description: (action: BusinessAction) => {
    const key = action.promptKey;
    return t(key) === key ? action.fallbackPrompt : t(key);
  },
};

const slashBusinessActionList = computed(() => filterBusinessActions(
  visibleBusinessActions({
    isCompanyAdmin: mentionAuth.isCompanyAdmin,
    isDepartmentAdmin: mentionAuth.isDepartmentAdmin,
    hasRole: (role) => mentionAuth.hasRole(role as 'viewer' | 'contributor' | 'admin' | 'owner'),
  }, locale.value),
  slashQuery.value,
  slashActionLabels,
));

const slashFiltered = computed(() => buildSlashSelectables(
  slashBusinessActionList.value,
  slashActionLabels,
  slashTemplateFiltered.value,
));

const moveSlash = (delta: number) => {
  const len = slashFiltered.value.length;
  if (len === 0) return;
  slashActiveIndex.value = (slashActiveIndex.value + delta + len) % len;
};

/** 当前高亮条目的 id（业务动作在前、模板在后，与菜单渲染顺序一致）。 */
const slashActiveId = computed(() => slashFiltered.value[slashActiveIndex.value]?.id ?? '');

// 动作数量会随关键词变化：越界索引要收回，否则回车会落到空位。
watch(() => slashFiltered.value.length, (len) => {
  if (len === 0) return;
  if (slashActiveIndex.value >= len) slashActiveIndex.value = len - 1;
});
watch([activeSlashTenantId, promptTemplatesVersion], () => {
  slashTemplatesLoaded.value = false;
  slashTemplates.value = [];
});
watch(slashFillVisible, (v) => {
  if (!v) {
    slashFillTemplate.value = null;
    slashReplaceRange.value = { start: -1, end: -1 };
  }
});
// 当前 @ 会话可见的 KB ID 集合（含工具兼容性过滤），分页加载文件时复用，
// 避免 append 请求把不兼容 KB 的文件漏进来。`null` 表示"不受限制"（非智能体场景）
const mentionAllowedKbIds = ref<Set<string> | null>(null);
const mentionBrowserKbs = ref<BrowserKnowledgeBase[]>([]);
const mentionLoading = ref(false);
const mentionOffset = ref(0);
const MENTION_PAGE_SIZE = 20;

// 共享智能体时用于标识「共享空间」的展示名（组织名或共享者），供 @ 列表与已选标签显示角标
const sharedAgentOrgName = computed(() => {
  const sourceTenantId = settingsStore.selectedAgentSourceTenantId;
  const agentId = selectedAgentId.value;
  if (!sourceTenantId || !agentId || !orgStore.sharedAgents?.length) return '';
  const shared = orgStore.sharedAgents.find(
    (s: any) => s.agent?.id === agentId && String(s.source_tenant_id) === sourceTenantId
  );
  return shared?.org_name || shared?.shared_by_username || '';
});

const props = defineProps({
  compact: {
    type: Boolean,
    default: false
  },
  autoFocus: {
    type: Boolean,
    default: false
  },
  isReplying: {
    type: Boolean,
    required: false
  },
  composerLocked: {
    type: Boolean,
    default: false
  },
  archivedAt: {
    type: String as PropType<string | null>,
    default: undefined
  },
  sessionId: {
    type: String,
    required: false
  },
  assistantMessageId: {
    type: String,
    required: false
  },
  embeddedMode: {
    type: Boolean,
    default: false
  },
  // Embedded only: the host owns the model choice (v-model:model-id) so the
  // main chat's pick is neither read nor overwritten. '' follows
  // defaultModelId.
  modelId: {
    type: String,
    default: ''
  },
  // Embedded only: the model used while modelId is empty, normally the open
  // knowledge base's chat model. Falls back to the first available model.
  defaultModelId: {
    type: String,
    default: ''
  },
  queuedSteers: {
    type: Array as PropType<SteerQueueItem[]>,
    default: () => []
  },
  // Only agent turns have a loop that can take a mid-run message. In a
  // quick-answer session the composer keeps its old behaviour: Stop is the
  // only action while a reply is streaming.
  canSteer: {
    type: Boolean,
    default: false
  },
  // 任务150/A76 改动 G：「深度思考」菜单的展开方向。
  //
  // 默认 top-right —— 普通会话页输入框贴底，向上展开才有空间。新对话页
  // 输入框垂直居中且欢迎标题紧贴上方，必须向下展开（boundary 自动翻转不可靠：
  // 它只看视口空间，看不出「按钮上方是一行大字」）。
  reasoningMenuPlacement: {
    type: String,
    default: 'top-right'
  }
});

const { isArchived, loading: archiveLoading } = useSessionArchiveState(() => props.sessionId, () => props.archivedAt);
const restoringArchive = ref(false);
async function restoreArchivedSession() {
  if (!props.sessionId || restoringArchive.value) return;
  restoringArchive.value = true;
  try {
    await setSessionArchived(props.sessionId, false);
    MessagePlugin.success(t('menu.unarchiveSuccess'));
  } catch {
    MessagePlugin.error(t('menu.unarchiveFailed'));
  } finally {
    restoringArchive.value = false;
  }
}

const hostApprovalModeVisible = computed(() =>
  !props.embeddedMode && !!props.sessionId && deploymentCapabilities.isSupported('settings.sandbox.host'),
);

const isAgentEnabled = computed(() => settingsStore.isAgentEnabled);
const isWebSearchEnabled = computed(() => settingsStore.isWebSearchEnabled);
const selectedKbIds = computed(() => settingsStore.settings.selectedKnowledgeBases || []);
const selectedFileIds = computed(() => settingsStore.settings.selectedFiles || []);
const selectedTags = computed(() => settingsStore.settings.selectedTags || []);
const selectedMCPServiceIds = computed(() => settingsStore.settings.selectedMCPServices || []);
const selectedSkillNames = computed(() => settingsStore.settings.selectedSkills || []);

// 任务191/A102 定点返工（P1-C）：@ 提及的业务实体（同事 / AI 工位）。
//
// 为什么不进 settingsStore：它保存的是"检索目标"（知识库/文件/标签/MCP/技能），
// 会在切换会话时被持久化与恢复；同事/AI 工位是"这一句话的指代对象"，
// 跟着当前输入走、换会话就该清空。放本地 ref 最贴合语义。
// 结构只保留白名单字段（id/name/type/部门/岗位/状态），零正文。
const peopleMentions = ref<MentionItem[]>([]);

function addPeopleMention(item: MentionItem) {
  if (!isPeopleMention(item.type)) return;
  if (!item.id) return;
  if (peopleMentions.value.some(entry => entry.type === item.type && entry.id === item.id)) return;
  peopleMentions.value = [...peopleMentions.value, {
    id: item.id,
    name: item.name,
    type: item.type,
    deptName: item.deptName,
    jobTitle: item.jobTitle,
    statusLabel: item.statusLabel,
    seatKind: item.seatKind,
  }];
}

function removePeopleMention(id: string) {
  peopleMentions.value = peopleMentions.value.filter(entry => entry.id !== id);
}

// 已就绪的知识库（来自空间级缓存）
const knowledgeBases = computed(() => chatResources.validKnowledgeBases);
const fileList = ref<Array<{ id: string; name: string }>>([]);

// 选中的知识库：包含自己的 + 组织共享的 + 共享智能体下的（用于展示已选列表与 org 角标）
const selectedKbs = computed(() => {
  const own = knowledgeBases.value.filter(kb => selectedKbIds.value.includes(kb.id));
  const sharedList = orgStore.sharedKnowledgeBases || [];
  const sharedMapped = sharedList
    .filter((s: any) => s.knowledge_base != null && selectedKbIds.value.includes(s.knowledge_base.id))
    .map((s: any) => ({
      id: s.knowledge_base.id,
      name: s.knowledge_base.name,
      type: s.knowledge_base.type || 'document',
      knowledge_count: s.knowledge_base.knowledge_count,
      chunk_count: s.knowledge_base.chunk_count,
      org_name: s.org_name || ''
    }));
  const ownIds = new Set(own.map(kb => kb.id));
  const sharedOnly = sharedMapped.filter((kb: any) => !ownIds.has(kb.id));
  const sharedOnlyIds = new Set(sharedOnly.map((kb: any) => kb.id));
  // 共享智能体下的知识库：从 sharedAgentKbList 中取在选中列表里的，并打上共享空间标识
  const agentOrg = sharedAgentOrgName.value;
  const sharedFromAgent = (sharedAgentKbList.value || []).filter(kb => selectedKbIds.value.includes(kb.id) && !ownIds.has(kb.id) && !sharedOnlyIds.has(kb.id)).map(kb => ({
    id: kb.id,
    name: kb.name,
    type: kb.type || 'document',
    knowledge_count: kb.knowledge_count,
    chunk_count: kb.chunk_count,
    org_name: agentOrg || ''
  }));
  return [...own, ...sharedOnly, ...sharedFromAgent];
});

const selectedFiles = computed(() => {
  // If we have file details in fileList, use them.
  // Otherwise we might show ID or Loading...
  return selectedFileIds.value.map((id: string) => {
    const found = fileList.value.find(f => f.id === id);
    return found || { id, name: 'Loading...' };
  });
});

const skillMentionItems = computed<MentionItem[]>(() => {
  return selectedSkillNames.value
    .filter((name: string) => isSkillAllowedByAgent(name))
    .map((name: string) => {
    const skill = editorResources.skills.find(s => s.name === name);
    return {
      id: name,
      name: skill?.name || name,
      type: 'skill' as const,
      skillName: name,
      description: skill?.description || '',
    };
  });
});

const toMCPMentionItem = (svc: MCPService): MentionItem => ({
  id: svc.id,
  name: svc.name,
  type: 'mcp',
  description: svc.usage_instructions || svc.description || '',
  toolCount: svc.catalog?.tool_count,
  catalogStale: Boolean(svc.catalog?.stale),
  catalogSynced: Boolean(svc.catalog),
});

const selectedMCPItems = computed<MentionItem[]>(() => {
  return selectedMCPServiceIds.value
    .map((id: string) => mcpServices.value.find(service => service.id === id))
    .filter((svc): svc is MCPService => !!svc && isMCPAllowedByAgent(svc))
    .map(toMCPMentionItem);
});

// 合并所有选中项（用于输入框内显示）
// 现在智能体配置的知识库也在 store 中，统一从 selectedKbs 获取
const allSelectedItems = computed(() => {
  // 获取智能体预配置的知识库 IDs（用于标记和排序）
  const agentKbIds = agentKnowledgeBases.value;

  // 所有选中的知识库，标记是否为智能体配置
  const allKbs = selectedKbs.value.map(kb => ({
    ...kb,
    type: 'kb' as const,
    kbType: kb.type,
    isAgentConfigured: agentKbIds.includes(kb.id)
  }));

  // 用户选择的文件（根据 fileIdToKbId + 共享列表/共享智能体补全 org_name，用于角标）
  const sharedKbOrgMap: Record<string, string> = {};
  (orgStore.sharedKnowledgeBases || []).forEach((s: any) => {
    if (s.knowledge_base?.id != null && s.org_name) {
      sharedKbOrgMap[String(s.knowledge_base.id)] = s.org_name;
    }
  });
  if (sharedAgentOrgName.value) {
    (sharedAgentKbList.value || []).forEach((kb) => {
      sharedKbOrgMap[String(kb.id)] = sharedAgentOrgName.value;
    });
  }
  const files = selectedFiles.value.map((f: { id: string; name: string }) => {
    const kbId = fileIdToKbId.value[f.id];
    const org_name = kbId ? sharedKbOrgMap[String(kbId)] || '' : '';
    return {
      ...f,
      type: 'file' as const,
      isAgentConfigured: false,
      org_name
    };
  });

  // 智能体配置的放在前面
  const agentConfiguredKbs = allKbs.filter(kb => kb.isAgentConfigured);
  const userSelectedKbs = allKbs.filter(kb => !kb.isAgentConfigured);
  const tags = selectedTags.value.map((tag: any) => ({
    id: tag.id,
    name: tag.name,
    type: 'tag' as const,
    kbId: tag.kbId,
    kbName: tag.kbName,
    description: tag.kbName || '',
    isAgentConfigured: false,
  }));

  // 任务191/A102（P1-C）：业务实体提及排在最前——它们是"对人说话"的
  // 显式指代，不应被一长串知识库 chip 挤到看不见的位置。
  return [
    ...peopleMentions.value,
    ...agentConfiguredKbs, ...userSelectedKbs, ...files, ...tags,
    ...selectedMCPItems.value, ...skillMentionItems.value,
  ];
});

// 移除选中项（智能体配置的项也可以移除）
const removeSelectedItem = (item: MentionItem) => {
  if (item.type === 'kb') {
    settingsStore.removeKnowledgeBase(item.id);
  } else if (item.type === 'file') {
    settingsStore.removeFile(item.id);
  } else if (item.type === 'tag') {
    settingsStore.removeTag(item.id, item.kbId);
  } else if (item.type === 'mcp') {
    settingsStore.removeMCPService(item.id);
  } else if (item.type === 'skill') {
    settingsStore.removeSkill(item.skillName || item.id);
  } else if (isPeopleMention(item.type)) {
    removePeopleMention(item.id);
  }
};

const getMentionIcon = (item: MentionItem) => {
  switch (item.type) {
    case 'file': return 'file';
    case 'tag': return 'tag';
    case 'mcp': return 'tools';
    case 'skill': return SKILL_ICON;
    // 任务191/A102（P1-C）：同事用「人」图标，AI 工位用机器人图标。
    case 'colleague': return 'user';
    case 'ai_seat': return 'robot';
    // 任务193 返工（P1-4）：自动化是齿轮，文档工作流是文档。
    case 'automation': return 'time';
    case 'doc_workflow': return 'file';
    default: return 'folder';
  }
};

const getMentionChipClass = (item: MentionItem) => {
  if (item.type === 'kb') return item.kbType === 'faq' ? 'mention-chip--faq' : 'mention-chip--kb';
  return `mention-chip--${item.type}`;
};

// 使用 computed 从 store 读取，并通过 setter 同步回 store
const selectedModelId = computed({
  get: () => settingsStore.conversationModels.selectedChatModelId || '',
  set: (val: string) => settingsStore.updateConversationModels({ selectedChatModelId: val })
});
const modelsLoading = ref(false);

// 显示的知识库标签（最多显示2个）
const displayedKbs = computed(() => selectedKbs.value.slice(0, 2));
const remainingCount = computed(() => Math.max(0, selectedKbs.value.length - 2));

// 加载知识库列表（自己的 + 共享的，用于 @ 提及等）
const loadKnowledgeBases = async (force = false) => {
  try {
    await chatResources.ensureKnowledgeBases(force);
    const validKbs = knowledgeBases.value;

    const validKbIds = new Set(validKbs.map((kb: any) => kb.id));
    const sharedKbIds = new Set(
      (orgStore.sharedKnowledgeBases || []).map((s: any) => s.knowledge_base?.id).filter(Boolean)
    );
    let sharedAgentKbIdSet = new Set<string>();
    const sourceTenantId = settingsStore.selectedAgentSourceTenantId;
    const agentId = settingsStore.selectedAgentId;
    if (sourceTenantId && agentId) {
      try {
        const list = await chatResources.ensureAgentKnowledgeBases(agentId, sourceTenantId, force);
        list.forEach((kb: any) => kb?.id && sharedAgentKbIdSet.add(kb.id));
      } catch {
        sharedAgentKbIdSet = new Set();
      }
    }
    const currentSelectedIds = settingsStore.settings.selectedKnowledgeBases || [];
    const validSelectedIds = currentSelectedIds.filter(
      (id: string) => validKbIds.has(id) || sharedKbIds.has(id) || sharedAgentKbIdSet.has(id)
    );

    if (validSelectedIds.length !== currentSelectedIds.length) {
      settingsStore.selectKnowledgeBases(validSelectedIds);
    }
  } catch (error) {
    console.error('Failed to load knowledge bases:', error);
  }
};

const loadFiles = async () => {
  const ids = selectedFileIds.value;
  if (ids.length === 0) return;

  const missingIds = ids.filter((id: string) => !fileList.value.find(f => f.id === id));
  if (missingIds.length === 0) return;

  try {
    // 按 kb_id 分组：共享知识库下的文档需带 kb_id 才能正确查询
    const byKbId = new Map<string, string[]>();
    const noKbId: string[] = [];
    missingIds.forEach((id: string) => {
      const kbId = fileIdToKbId.value[id];
      if (kbId) {
        if (!byKbId.has(kbId)) byKbId.set(kbId, []);
        byKbId.get(kbId)!.push(id);
      } else {
        noKbId.push(id);
      }
    });

    const allNewFiles: Array<{ id: string; name: string }> = [];
    const agentIdForBatch = settingsStore.selectedAgentSourceTenantId ? settingsStore.selectedAgentId : undefined;
    const runBatch = async (batchIds: string[], kbId?: string, agentId?: string) => {
      const query = new URLSearchParams();
      batchIds.forEach((id: string) => query.append('ids', id));
      const sourceTenantId = agentId ? settingsStore.selectedAgentSourceTenantId ?? undefined : undefined;
      const res: any = await batchQueryKnowledge(query.toString(), kbId, agentId, sourceTenantId);
      if (res.data && Array.isArray(res.data)) {
        res.data.forEach((f: any) => allNewFiles.push({ id: f.id, name: f.title || f.file_name }));
      }
    };

    for (const [kbId, batchIds] of byKbId) {
      await runBatch(batchIds, kbId);
    }
    if (noKbId.length > 0) {
      await runBatch(noKbId, undefined, agentIdForBatch);
    }
    if (allNewFiles.length > 0) {
      fileList.value = [...fileList.value, ...allNewFiles];
    }
  } catch (e) {
    console.error("Failed to load files", e);
  }
};

// A shared agent @mentions its OWNER's MCP services; this workspace's service
// ids match none of its preset, and the backend drops such a mention outright.
// So the list follows the selected agent and is refetched when it changes.
const currentAgentScope = computed(() => {
  const sourceTenantId = settingsStore.selectedAgentSourceTenantId;
  if (!sourceTenantId || !selectedAgentId.value) return undefined;
  return { agentId: selectedAgentId.value, sourceTenantId };
});

const agentScopeKey = (scope?: { agentId: string; sourceTenantId: string | number }) =>
  scope ? `${scope.sourceTenantId}:${scope.agentId}` : '';

// Guards against a slow response for a previously selected agent overwriting
// the list with another workspace's services after the user switched away.
let mcpServicesRequestKey = '';

const loadMCPServices = async () => {
  const scope = currentAgentScope.value;
  const requestKey = agentScopeKey(scope);
  mcpServicesRequestKey = requestKey;
  try {
    const list = await listMCPServices(scope);
    if (mcpServicesRequestKey !== requestKey) return;
    mcpServices.value = list;
  } catch (error) {
    console.error('Failed to load MCP services:', error);
    if (mcpServicesRequestKey !== requestKey) return;
    mcpServices.value = [];
  }
};

watch(currentAgentScope, () => {
  void loadMCPServices();
});

watch(selectedFileIds, () => {
  loadFiles();
}, { immediate: true });

const isWebSearchConfigured = computed(() => {
  if (hasAgentConfig.value) {
    return isAgentWebSearchReady(
      currentAgentConfig.value,
      webSearchProviders.value,
      selectedSharedAgent.value?.web_search_ready,
    );
  }
  return isTenantWebSearchReady(webSearchProviders.value);
});
const isWebSearchReadinessKnown = computed(
  () => !settingsStore.selectedAgentSourceTenantId || selectedSharedAgent.value !== undefined
);

const browserSourceUnavailableHint = computed(() => {
  if (!browserConnection.enabled) return 'localBrowser.unavailable';
  if (browserConnection.device) return 'localBrowser.reconnectHint';
  return 'localBrowser.settingsHint';
});

const openBrowserConnectionSettings = () => {
  void router.push(toolboxLocation('browserconnection'));
};

const toggleBrowserSource = () => {
  showMention.value = false;
  showAgentModeSelector.value = false;
  if (browserConnection.knownOffline) {
    openBrowserConnectionSettings();
    return;
  }
  settingsStore.toggleLocalBrowser(!settingsStore.isLocalBrowserEnabled);
};

const loadWebSearchConfig = async (force = false) => {
  try {
    await chatResources.ensureWebSearchProviders(force);

    if (isWebSearchReadinessKnown.value && !isWebSearchConfigured.value && settingsStore.isWebSearchEnabled) {
      settingsStore.toggleWebSearch(false);
    }
  } catch (error) {
    console.error('Failed to load web search config:', error);
    chatResources.invalidate('webSearchProviders');
    if (!settingsStore.selectedAgentSourceTenantId && settingsStore.isWebSearchEnabled) {
      settingsStore.toggleWebSearch(false);
    }
  }
};

// 选中的自定义智能体可能刚在编辑页改过运行模式。对话页回到前台时列表会刷新，
// 但 isAgentEnabled 只在“选择智能体”那一刻同步过，仍是旧值，请求因而走错管线
// （#4803）。列表刷新后按智能体当前配置纠正一次。
const syncSelectedAgentModeFromConfig = () => {
  if (props.embeddedMode) return;
  const agent = selectedAgent.value;
  // 列表尚未加载时 selectedAgent 会回退到快速问答占位对象，不能用它推断模式。
  if (!agent || agent.id !== selectedAgentId.value) return;
  const shouldEnable = customAgentStreamMode(selectedAgentId.value, agent.config);
  if (shouldEnable === null || shouldEnable === settingsStore.isAgentEnabled) return;
  settingsStore.toggleAgent(shouldEnable);
};

// 加载智能体列表（我的 + 共享，供选中态与就绪检查用）
const loadAgents = async (force = false) => {
  try {
    await chatResources.ensureAgents(force);
    ensureSelectedAgentNotDisabled();
    syncSelectedAgentModeFromConfig();
  } catch (error) {
    console.error('Failed to load agents:', error);
  }
};

// 会话恢复会按 last_request_state 覆盖 isAgentEnabled，可能把它改回编辑前的旧值；
// 选中智能体变化时也要重新对齐。挂载后的首次同步由 loadAgents 完成，这里兜住
// 之后任何一次漂移。
watch(
  () => [selectedAgentId.value, currentAgentConfig.value?.agent_mode, settingsStore.isAgentEnabled] as const,
  () => syncSelectedAgentModeFromConfig(),
);

// 默认选中的 builtin（builtin-quick-answer）也可能被当前空间管理员停用。
// 列表加载完后做一次纠偏：若当前选中的是本空间停用的 agent（仅限「我的/builtin」，
// 共享智能体由源空间决定，本地停用列表不适用），按 智能推理 → 快速问答 →
// 第一个可用 的顺序兜底切换。全部都被停用时保持原选择不动（极端场景，UI 仍会
// 在 enabledAgents 过滤后显示空，由用户在智能体页恢复任意一个）。
const ensureSelectedAgentNotDisabled = () => {
  if (settingsStore.selectedAgentSourceTenantId) return
  const currentId = settingsStore.selectedAgentId || BUILTIN_QUICK_ANSWER_ID
  if (!disabledOwnAgentIds.value.includes(currentId)) return

  const isEnabled = (id: string) =>
    agents.value.some(a => a.id === id) && !disabledOwnAgentIds.value.includes(id)

  let fallback: CustomAgent | undefined
  if (isEnabled(BUILTIN_SMART_REASONING_ID)) {
    fallback = agents.value.find(a => a.id === BUILTIN_SMART_REASONING_ID)
  } else if (isEnabled(BUILTIN_QUICK_ANSWER_ID)) {
    fallback = agents.value.find(a => a.id === BUILTIN_QUICK_ANSWER_ID)
  } else {
    fallback = agents.value.find(a => !disabledOwnAgentIds.value.includes(a.id))
  }
  if (!fallback) return

  settingsStore.selectAgent(fallback.id)
  // selectAgent 内部仅对两个 builtin 常量自动切 isAgentEnabled；自定义 agent 兜底时
  // 需要按其 agent_mode 显式同步一次，保证模式徽标与对话行为一致。
  if (fallback.id !== BUILTIN_QUICK_ANSWER_ID && fallback.id !== BUILTIN_SMART_REASONING_ID) {
    settingsStore.toggleAgent(fallback.config?.agent_mode === 'smart-reasoning')
  }
}

// 对话下拉中展示的「我的」智能体（排除当前空间已停用的）
const enabledAgents = computed(() =>
  agents.value.filter(a => !disabledOwnAgentIds.value.includes(a.id))
);

// ---------------------------------------------------------------------------
// 任务147/A73①（设计 D1/D2）：对话使用端全员去选模。
//
// 过去这里维护「上次选中的对话模型」localStorage 个人选模（`last_chat_model`
// 与上游遗留的 `weknora_last_chat_model_id`），并在智能体切换时回填。现在：
//
//   1. 个人选模读写全部停用，挂载时清除历史残留 key（老浏览器里存着的旧模型
//      会在后台换默认后继续把人钉在失效渠道上，见设计风险 R2）；
//   2. 内部 `selectedModelId` 不再来自用户点击，而由默认链推导——对齐后端
//      `types.PickDefaultModel` 的 DefaultFor → is_default → 首个可用顺序；
//   3. 该推导只服务两件事：思考档位能力（reasoningLevels）与视觉判断，
//      不再参与上送（发送时 modelId 传空串，见 createSession）。
// ---------------------------------------------------------------------------
const LAST_CHAT_MODEL_LEGACY_KEY = 'weknora_last_chat_model_id'

// 清理历史个人选模残留。老版本在这里存过具体 models.id，后台换默认模型后
// 这些值可能指向已删除/停用的渠道；不清掉会让 UI 能力判断继续读旧模型。
const clearLegacyChatModelPreference = () => {
  safeRemoveItem(userKey('last_chat_model'))
  safeRemoveItem(LAST_CHAT_MODEL_LEGACY_KEY)
}

// pickDefaultChatModel 对齐后端 types.PickDefaultModel 的取舍顺序：
//   DefaultFor 命中 → is_default → 列表中第一个可用项。
// 这里选的是「能力来源」（决定思考档位与视觉判断），不是发送目标。
const pickDefaultChatModel = (): ModelConfig | undefined => {
  const models = availableModels.value;
  if (models.length === 0) return undefined;
  const purposeHit = models.find(m => m.default_for?.includes('KnowledgeQA'));
  if (purposeHit) return purposeHit;
  const deploymentDefault = models.find(m => m.is_default);
  if (deploymentDefault) return deploymentDefault;
  return models[0];
}

const initChatModelSelection = () => {
  // 个人选模已退役：只清残留，不再写入任何用户级模型偏好。
  clearLegacyChatModelPreference();
  settingsStore.updateConversationModels({
    summaryModelId: '',
    selectedChatModelId: '',
    rerankModelId: '',
  });
  selectedModelId.value = '';
  ensureModelSelection();
};

const loadChatModels = async (force = false) => {
  if (modelsLoading.value) return;
  modelsLoading.value = true;
  try {
    await chatResources.ensureChatModels(force);
    ensureModelSelection();
  } catch (error) {
    // 任务191/A102 复核返工（P1-2）：409 TENANT_REQUIRED（无空间的用户）
    // 是正常状态，不当作故障打日志。
    const status = (error as any)?.$httpStatus ?? (error as any)?.response?.status ?? (error as any)?.status
    if (status !== 409) console.error('Failed to load chat models:', error);
    chatResources.invalidate('models');
  } finally {
    modelsLoading.value = false;
  }
};

// 能力来源推导：智能体显式配置的 model_id 优先（那是能力事实），
// 其次是服务端默认链。用户不再有选择权，所以不存在「用户手动覆盖」分支。
const ensureModelSelection = () => {
  const agentModel = agentModelId.value?.trim();
  if (agentModel) {
    if (selectedModelId.value !== agentModel) selectedModelId.value = agentModel;
    return;
  }
  const fallback = pickDefaultChatModel()?.id || '';
  if (selectedModelId.value !== fallback) selectedModelId.value = fallback;
};

// 智能体身份到位时，把「能力来源」同步到智能体配置的 model_id。
//
// 任务147/A73①：用户已无个人选模，原先「用户手动选过就保留 lastPick」的分支
// 随之消失——模型能力来源只有两个权威：智能体显式配置，或服务端默认链。
watch(
  [selectedAgentId, () => settingsStore.selectedAgentSourceTenantId, agentModelId],
  ([, , newModelId]) => {
    if (!newModelId || newModelId.trim() === '') {
      const fallback = pickDefaultChatModel()?.id || '';
      if (selectedModelId.value !== fallback) {
        selectedModelId.value = fallback;
      }
      return;
    }
    if (newModelId !== selectedModelId.value) {
      selectedModelId.value = newModelId;
    }
  },
  { immediate: true }
);

const selectedModel = computed(() => {
  return availableModels.value.find(model => model.id === selectedModelId.value);
});

// 嵌入宿主（侧边助手 / 公开嵌入）传入的模型只作为**能力来源**：
// 它决定思考档位与视觉判断，不再是一个用户可切换的选择。
const embeddedPickedModel = computed(() => (typeof props !== 'undefined' && props.modelId)
  ? availableModels.value.find(model => model.id === props.modelId) : undefined);
const embeddedDefaultModel = computed(() =>
  availableModels.value.find(model => model.id === (typeof props !== 'undefined' ? props.defaultModelId : undefined)) || availableModels.value[0]);
const composerModel = computed(() => {
  if (typeof props === 'undefined' || !props.embeddedMode) return selectedModel.value;
  return embeddedPickedModel.value || embeddedDefaultModel.value;
});

const reasoningLevels = computed(() => supportedLevels(composerModel.value?.capabilities));
const agentReasoningLevel = computed(() => clampLevel(
  levelFromLegacy(currentAgentConfig.value?.thinking, currentAgentConfig.value?.reasoning_effort),
  reasoningLevels.value,
));
// Show the effective level while leaving the request unset until the user
// chooses a different level. Selecting the agent's level restores inheritance.
const displayedReasoningLevel = computed(() => settingsStore.reasoningEffortOverride || agentReasoningLevel.value);
const showReasoningSelector = ref(false);
const selectReasoningLevel = (level: ReasoningLevel) => {
  settingsStore.reasoningEffortOverride = level === agentReasoningLevel.value ? '' : level;
  showReasoningSelector.value = false;
};
watch([composerModel, reasoningLevels, () => settingsStore.reasoningEffortOverride, () => settingsStore._isApplyingSessionState], () => {
  // Wait for model resources during session restoration. Once known, an
  // unsupported override returns to inheritance instead of inventing a level.
  if (!settingsStore._isApplyingSessionState && composerModel.value && settingsStore.reasoningEffortOverride
    && !reasoningLevels.value.includes(settingsStore.reasoningEffortOverride)) {
    settingsStore.reasoningEffortOverride = '';
  }
}, { immediate: true, flush: 'sync' });

// ---------------------------------------------------------------------------
// 「深度思考 · <状态>」自解释控件（任务147/A73①，设计 D3）
//
// 去掉相邻模型名之后，控件必须自己说清是什么：
//   - 基础文案「深度思考」，状态由当前生效档位给出（关闭 / 自动 / 低 / 中 / 高…）；
//   - 模型有 thinking_levels 但不含 off 时，提示「当前默认模型固定开启深度思考」，
//     而不是虚设一个点不动的「关闭」；
//   - thinking_levels 为空时整个控件不渲染（reasoningLevels.length === 0）。
// ---------------------------------------------------------------------------
// 模型展示名：本空间列表中有则用名称；若为共享智能体且其 model_id 不在本空间列表中则显示“共享智能体配置的模型”
const reasoningAlwaysOn = computed(() => modelCannotDisableThinking(composerModel.value?.capabilities));
const reasoningTriggerLabel = computed(() => t('input.reasoningState', {
  state: t(levelLabelKey(displayedReasoningLevel.value)),
}));
const reasoningTriggerAriaLabel = computed(() => reasoningLevels.value.length > 0
  ? `${t('input.reasoningEffort')}: ${t(levelLabelKey(displayedReasoningLevel.value))}`
  : t('input.reasoningEffort'));
const reasoningTriggerTooltip = computed(() => reasoningAlwaysOn.value
  ? t('input.reasoningAlwaysOnHint')
  : t('input.reasoningEffortHint'));


// Mention Logic
let lastMentionQuery = '';
// 关键词变化时旧请求可能晚于新请求返回；只采纳最新一次加载的结果
let mentionLoadSeq = 0;
const mentionBrowserContext = computed(() => ({
  key: JSON.stringify([mentionAuth.user?.id, mentionAuth.selectedTenantId, mentionAuth.tenant?.id,
    props.sessionId, selectedAgentId.value, settingsStore.selectedAgentSourceTenantId,
    agentKBSelectionMode.value, [...agentKnowledgeBases.value].sort(), [...agentAllowedTools.value].sort(),
    [...agentSupportedFileTypes.value].sort()]),
  agent_id: settingsStore.selectedAgentSourceTenantId ? selectedAgentId.value || undefined : undefined,
  agent_source_tenant_id: settingsStore.selectedAgentSourceTenantId || undefined,
}));
watch(() => mentionBrowserContext.value.key, () => {
  showMention.value = false;
  ++mentionLoadSeq;
  mentionBrowserKbs.value = [];
  mentionItems.value = [];
  mentionLoading.value = false;
}, { flush: 'sync' });
watch(showMention, visible => {
  if (!visible) {
    ++mentionLoadSeq;
    if (mentionSearchTimer) clearTimeout(mentionSearchTimer);
    mentionSearchTimer = null;
    mentionBrowserKbs.value = [];
    mentionLoading.value = false;
  }
}, { flush: 'sync' });
const loadMentionItems = async (q: string, resetIndex = true, append = false) => {
  console.log('[Mention] loadMentionItems called with query:', q, 'append:', append);

  // 任务193/A104（P2①）：主聊天页冷刷新时没有经过办公室页，officeStore 的
  // 态势快照是空的，于是 @ 里看不到同事与 AI 工位。这里**按需懒加载**一次：
  //   - 只在有有效 tenantId 时拉（无租户会 403/409，制造噪音）；
  //   - 已经有快照就跳过（办公室页加载过的情况不重复请求）。
  if (!append && !officeStore.snapshot) {
    const tid = Number(mentionAuth.effectiveTenantId) || 0
    if (tid > 0) {
      try {
        await officeStore.load(tid)
      } catch {
        // 快照加载失败不影响其它候选（知识库/文件仍可用）。
      }
    }
  }

  const seq = append ? mentionLoadSeq : ++mentionLoadSeq;
  const isStale = () => seq !== mentionLoadSeq;
  const nextGroupCounts: Partial<Record<MentionItemType, number>> = append ? mentionGroupCounts.value : {};
  if (!append) {
    mentionOffset.value = 0;
  }

  // 根据智能体的 kb_selection_mode 过滤知识库；选中共享智能体时使用该空间下的知识库，否则使用本空间 + 共享给自己的
  let kbItems: any[] = [];
  let tagItems: MentionItem[] = [];
  let mcpItems: MentionItem[] = [];
  // 任务191/A102 定点返工（P1-C）：业务实体提及（同事 / 部门共享 AI 工位）。
  // 数据源是**既有只读列表** officeCollaborationStore 的态势快照：
  // 后端已按 office scope 裁剪（跨部门 / unassigned 根本不在 items 里），
  // 前端再用 canSeeColleague/canSeeAISeat 做第二道过滤。两层都过才出现。
  let peopleItems: MentionItem[] = [];
  // 任务193/A104（P2②）：自动化与文档工作流实体（白名单 id/名称/状态）。
  let automationItems: MentionItem[] = [];
  let docWorkflowItems: MentionItem[] = [];
  let skillItems: MentionItem[] = [];
  if (!append) {
    let availableKbs: any[];
    const sourceTenantId = settingsStore.selectedAgentSourceTenantId;
    const agentId = selectedAgentId.value;
    if (sourceTenantId && agentId) {
      // 共享智能体：按 agent_id 拉取该智能体配置的知识库范围（后端从共享关系解析空间）
      try {
        const list = await chatResources.ensureAgentKnowledgeBases(agentId, sourceTenantId);
        if (isStale()) return;
        const orgLabel = sharedAgentOrgName.value || '';
        // 保留 capabilities / indexing_strategy，后面过滤时要用
        availableKbs = list.map((kb: any) => ({
          id: kb.id,
          name: kb.name,
          type: kb.type || 'document',
          knowledge_count: kb.knowledge_count,
          chunk_count: kb.chunk_count,
          org_name: orgLabel,
          capabilities: kb.capabilities,
          indexing_strategy: kb.indexing_strategy,
        }));
        sharedAgentKbList.value = list.map((kb: any) => ({
          id: kb.id,
          name: kb.name,
          type: kb.type || 'document',
          knowledge_count: kb.knowledge_count,
          chunk_count: kb.chunk_count
        }));
      } catch (e) {
        if (isStale()) return;
        console.error('[Mention] listKnowledgeBases(agent_id) error:', e);
        availableKbs = [];
        sharedAgentKbList.value = [];
      }
    } else {
      sharedAgentKbList.value = [];
      availableKbs = [...knowledgeBases.value];
      const sharedList = orgStore.sharedKnowledgeBases || [];
      const sharedKbsForMention = sharedList
        .filter((s: any) => s.knowledge_base != null)
        .map((s: any) => ({
          id: s.knowledge_base.id,
          name: s.knowledge_base.name,
          type: s.knowledge_base.type || 'document',
          knowledge_count: s.knowledge_base.knowledge_count,
          chunk_count: s.knowledge_base.chunk_count,
          org_name: s.org_name || '',
          capabilities: s.knowledge_base.capabilities,
          indexing_strategy: s.knowledge_base.indexing_strategy,
        }));
      const ownIds = new Set(availableKbs.map((kb: any) => kb.id));
      sharedKbsForMention.forEach((kb: any) => {
        if (!ownIds.has(kb.id)) {
          availableKbs.push(kb);
          ownIds.add(kb.id);
        }
      });
    }

    if (hasAgentConfig.value) {
      const kbMode = agentKBSelectionMode.value;
      // 共享智能体路径：`availableKbs` 已经来自 `listKnowledgeBases({agent_id})`,
      // 后端按 kb_selection_mode + allowed_tools 做过权威过滤；前端不再重复一遍。
      // 本人智能体路径：走 own KBs + user-shared KBs 合并，后端拿不到 agent 上下文，
      // 所以 'selected' 要收敛到配置集合，'all' 要按工具派生的能力过滤。
      const isSharedAgent = !!(sourceTenantId && agentId);
      if (kbMode === 'none') {
        availableKbs = [];
      } else if (!isSharedAgent) {
        if (kbMode === 'selected') {
          // 'selected' 完全信任用户在编辑器里的勾选；编辑器已经用 kb_filter 灰显
          // 不兼容项，这里不再二次过滤，避免越权擦除用户明确的选择。
          const configuredKbIds = agentKnowledgeBases.value;
          availableKbs = availableKbs.filter((kb: any) => configuredKbIds.includes(kb.id));
        } else if (kbMode === 'all') {
          // 'all' 的语义是"全部兼容的 KB"——按工具派生的能力集合过滤，
          // 避免 wiki-qa 选"全部"后 @ 出来一堆 wiki 工具跑不动的 KB。
          availableKbs = availableKbs.filter((kb: any) => isKbCompatibleWithAgent(kb));
        }
      }
    }

    // 非智能体场景不限制文件过滤；智能体场景按当前 availableKbs 的 ID 集合过滤文件
    mentionAllowedKbIds.value = hasAgentConfig.value
      ? new Set(availableKbs.map((kb: any) => String(kb.id)))
      : null;

    if (isStale()) return;
    const canBrowseFiles = !hasAgentConfig.value || (agentKBSelectionMode.value !== 'none' && toolsConsumeFiles(agentAllowedTools.value));
    mentionBrowserKbs.value = canBrowseFiles ? availableKbs.filter((kb: any) => !kb.type || kb.type === 'document')
      .map((kb: any) => ({ id: String(kb.id), name: kb.name, orgName: kb.org_name })) : [];
    const kbs = availableKbs.filter((kb: any) =>
      !q || (kb.name && kb.name.toLowerCase().includes(q.toLowerCase()))
    );
    kbItems = await Promise.all(kbs.map(async (kb: any) => {
      const kbType = kb.type || 'document';
      let count = kbType === 'faq' ? Number(kb.chunk_count || 0) : Number(kb.knowledge_count || 0);
      if (!count) {
        const detail = await chatResources.fetchKnowledgeBaseById(kb.id);
        if (detail) {
          count = detail.type === 'faq'
            ? Number(detail.chunk_count || 0)
            : Number(detail.knowledge_count || 0);
        }
      }
      return {
        id: kb.id,
        name: kb.name,
        type: 'kb' as const,
        kbType: kbType === 'faq' ? 'faq' as const : 'document' as const,
        count,
        orgName: kb.org_name || sharedAgentOrgName.value || undefined
      };
    }));
    if (isStale()) return;
    nextGroupCounts.kb = kbItems.length;

    const tagKeyword = q.trim();
    const tagSources = availableKbs;
    try {
      const tagResults = await Promise.all(tagSources.map(async (kb: any) => {
        const res: any = await listKnowledgeTags(kb.id, { page: 1, page_size: 20, keyword: tagKeyword || undefined });
        const payload = res?.data ?? res;
        const list = Array.isArray(payload?.data) ? payload.data : (Array.isArray(payload) ? payload : []);
        return list.map((tag: any) => ({
          id: tag.id,
          name: tag.name,
          type: 'tag' as const,
          kbId: kb.id,
          kbName: kb.name,
        }));
      }));
      tagItems = tagResults.flat();
      nextGroupCounts.tag = tagItems.length;
    } catch (e) {
      console.error('[Mention] listKnowledgeTags error:', e);
      tagItems = [];
    }
    if (isStale()) return;

    const mcpMode = agentMCPSelectionMode.value;
    if (mcpMode !== 'none') {
      mcpItems = mcpServices.value
        .filter(service => isMCPAllowedByAgent(service))
        .filter(service => !q || service.name?.toLowerCase().includes(q.toLowerCase()) || (service.usage_instructions || service.description || '').toLowerCase().includes(q.toLowerCase()))
        .map(toMCPMentionItem);
    }

    const skillsMode = agentSkillsSelectionMode.value;
    if (skillsMode !== 'none') {
      // The scope makes a shared agent's skills resolve in its owner's
      // workspace, where they are actually installed. Lite agents store no
      // sandbox config id; their skills live on the host target.
      await deploymentCapabilities.ensureLoaded();
      if (isStale()) return;
      await editorResources.ensureSkills(
        mentionSkillTargetId(
          hostSkillsOnly(
            deploymentCapabilities.isSupported('settings.sandbox.remote'),
            deploymentCapabilities.isSupported('settings.sandbox.host'),
          ),
          currentAgentConfig.value?.sandbox_config_id,
        ),
        currentAgentScope.value,
      );
      if (isStale()) return;
      skillItems = editorResources.skills
        .filter(skill => isSkillAllowedByAgent(skill.name))
        .map(skill => ({
          id: skill.name,
          name: skill.name,
          type: 'skill' as const,
          skillName: skill.name,
          description: skill.description || '',
        }))
        .filter(skill => {
          if (!q) return true;
          const keyword = q.toLowerCase();
          return skill.name.toLowerCase().includes(keyword)
            || (skill.description || '').toLowerCase().includes(keyword);
        });
    }
  }

  // Fetch Files from API
  if (isStale()) return;
  // 仅当满足以下两点才加载文件：
  //   1. 智能体确实会用到知识库（kb_selection_mode !== 'none'）；
  //   2. 智能体启用的工具里至少有一个能消费 @ 的文件 ID
  //      （比如 wiki-qa 全是 wiki_* 工具，用户 @ 的文件根本进不到任何工具里，就没必要展示）。
  let fileItems: any[] = [];
  const kbModeAllowsFiles = !hasAgentConfig.value || agentKBSelectionMode.value !== 'none';
  const toolsAllowFiles = !hasAgentConfig.value || toolsConsumeFiles(agentAllowedTools.value);
  const shouldLoadFiles = kbModeAllowsFiles && toolsAllowFiles;

  // 空关键词时显式请求最近文件；有关键词时返回匹配文件。
  // `recent=true` 只用于浏览态，避免其他搜索调用漏传关键词时静默退化为最近列表。
  const fileSearchKeyword = q.trim();
  if (shouldLoadFiles) {
    mentionLoading.value = true;
    try {
      const fileTypesParam = agentSupportedFileTypes.value.length > 0 ? agentSupportedFileTypes.value : undefined;
      const sourceTenantId = settingsStore.selectedAgentSourceTenantId;
      const agentId = selectedAgentId.value;
      const searchOptions = {
        ...(sourceTenantId && agentId ? { agent_id: agentId, agent_source_tenant_id: sourceTenantId } : {}),
        recent: !fileSearchKeyword,
      };
      const res: any = await searchKnowledge(
        fileSearchKeyword,
        mentionOffset.value,
        MENTION_PAGE_SIZE,
        fileTypesParam,
        searchOptions
      );
      if (isStale()) return;
      console.log('[Mention] searchKnowledge response:', res);
      if (res.data && Array.isArray(res.data)) {
        let files = res.data;
        const rawTotal = typeof res.total === 'number' ? res.total : undefined;
        const apiPageSize = res.data.length;
        // 按当前 @ 会话的兼容 KB 集合过滤：
        //   - 非智能体场景：`mentionAllowedKbIds` 为 null，跳过；
        //   - 智能体场景（含 shared agent）：'selected' 会把 ID 收敛到用户勾的 KB，
        //     'all' 会收敛到"兼容"的 KB，'none' 根本走不到这里（shouldLoadFiles=false）。
        //   这样分页 append 也能用同一份集合，不再只兜住 'selected' + 非共享的分支。
        if (mentionAllowedKbIds.value) {
          const allowed = mentionAllowedKbIds.value;
          files = files.filter((f: any) => {
            const kbId = f.knowledge_base_id ?? f.kb_id;
            return kbId != null && allowed.has(String(kbId));
          });
        }
        const sharedKbOrgMap: Record<string, string> = {};
        (orgStore.sharedKnowledgeBases || []).forEach((s: any) => {
          if (s.knowledge_base?.id != null && s.org_name) {
            sharedKbOrgMap[String(s.knowledge_base.id)] = s.org_name;
          }
        });
        const agentOrgLabel = sourceTenantId && agentId ? sharedAgentOrgName.value : '';
        fileItems = files.map((f: any) => {
          const kbId = f.knowledge_base_id ?? f.kb_id;
          const kbIdStr = kbId != null ? String(kbId) : '';
          const fileOrgName = agentOrgLabel || (kbIdStr ? sharedKbOrgMap[kbIdStr] : undefined);
          return {
            id: f.id,
            name: f.title || f.file_name,
            type: 'file' as const,
            kbName: f.knowledge_base_name || '',
            kbId: kbId || undefined,
            orgName: fileOrgName || undefined
          };
        });
        if (!append) {
          const clientFiltered = !!mentionAllowedKbIds.value && fileItems.length < apiPageSize;
          if (!clientFiltered && rawTotal != null) {
            nextGroupCounts.file = rawTotal;
          } else {
            delete nextGroupCounts.file;
          }
        }
      }
      mentionHasMore.value = res.has_more || false;
      mentionOffset.value += fileItems.length;
    } catch (e) {
      if (isStale()) return;
      console.error('[Mention] searchKnowledge error:', e);
      mentionHasMore.value = false;
    } finally {
      if (!isStale()) mentionLoading.value = false;
    }
  } else {
    if (isStale()) return;
    mentionHasMore.value = false;
  }

  // 任务191/A102 定点返工（P1-C）：把「按权提及」真正接入候选列表。
  //
  // 数据源刻意复用**既有的只读态势快照**（officeCollaborationStore），不新增
  // 接口：后端 OfficeCollaborationService 已按 scope 裁剪，跨部门同事与
  // unassigned 根本不在 items 里；这里再用 canSeeColleague/canSeeAISeat
  // 做一道前端过滤，保证"看得见 = 点得动 = 后端不 403"。
  // 去重与空 id 过滤走 selectAllowedMentions，与单测共用同一套规则。
  if (!append) {
    const identity = {
      isCompanyAdmin: mentionAuth.isCompanyAdmin,
      isDepartmentAdmin: mentionAuth.isDepartmentAdmin,
      callerTenantId: Number(mentionAuth.effectiveTenantId) || 0,
      officeScope: officeStore.scope,
    }
    const needle = q.trim().toLowerCase()
    const candidates = (officeStore.items || []).map((entry) => {
      const isHuman = (entry.seat_kind ?? 'human') === 'human'
      const ownDept = Number(entry.dept_tenant_id) || 0
      const allowed = isHuman
        ? canSeeColleague(identity, ownDept)
        : canSeeAISeat(identity, ownDept)
      return {
        id: String(entry.user_id || ''),
        name: entry.user_name || entry.user_id,
        kind: isHuman ? ('colleague' as const) : ('ai_seat' as const),
        detail: [entry.dept_name, entry.job_title].filter(Boolean).join(' · '),
        allowed,
        // 以下仅供 UI 展示的状态标签，不发往后端。
        deptName: entry.dept_name,
        jobTitle: entry.job_title,
        statusLabel: entry.screen_badge || entry.status || entry.online_state || '',
        seatKind: entry.seat_kind ?? 'human',
      }
    })
    const allowedItems = selectAllowedMentions(candidates)
      .filter((item) => !needle || `${item.name} ${item.detail ?? ''}`.toLowerCase().includes(needle))
    peopleItems = allowedItems.map((item) => {
      const typed = candidates.find(c => c.kind === item.kind && c.id === item.id)
      return {
        id: item.id,
        name: item.name,
        type: item.kind as MentionItemType,
        description: item.detail ?? '',
        deptName: typed?.deptName,
        jobTitle: typed?.jobTitle,
        statusLabel: typed?.statusLabel,
        seatKind: typed?.seatKind,
        allowed: true,
      }
    })
    nextGroupCounts.colleague = peopleItems.filter(item => item.type === 'colleague').length
    nextGroupCounts.ai_seat = peopleItems.filter(item => item.type === 'ai_seat').length
  }

  // 任务193/A104（P2②）：@ 里补「自动化」与「文档工作流」两类业务实体。
  //
  // 只拉取**当前身份可见**的项：自动化列表接口本身按 owner 过滤；文档工作流按
  // 审批视角返回。两者都只投影 id/名称（白名单），不含正文。
  //
  // 任务193 返工（P1-4）：**无有效租户时一条请求都不发**。
  // 缺陷原貌：无部门用户敲 @ 时这里照样打 /document-workflows/0 与
  // /automations，后端分别回 409 TENANT_REQUIRED / 400，控制台一路红字。
  // 这两个接口都要求"当前空间"，没有空间就没有候选——直接跳过即可。
  const mentionTenantId = Number(mentionAuth.effectiveTenantId) || 0
  const canLoadBusinessMentions =
    mentionTenantId > 0 && mentionAuth.hasValidTenant && officeStore.scope !== 'unassigned'
  if (!append && canLoadBusinessMentions) {
    const needle = q.trim().toLowerCase()
    try {
      const [autoRes, docRes] = await Promise.all([
        listAutomations().catch(() => null),
        // 任务193 R2-P1-3：公司管理员的 @ 候选要覆盖下属部门待审公文
        // （`0` → `?scope=all`）；其余角色仍限自己所在空间。
        listDocumentWorkflowsForScope(mentionAuth.isCompanyAdmin ? 0 : mentionTenantId).catch(() => null),
      ])
      if (isStale()) return
      const autos = Array.isArray((autoRes as any)?.data) ? (autoRes as any).data : []
      automationItems = autos
        .map((a: any) => ({
          id: String(a.id || ''),
          name: a.name || a.id,
          type: 'automation' as const,
          description: a.enabled === false ? (t('mentionDetail.automationPaused') || '已暂停') : '',
          allowed: true,
        }))
        .filter((item: MentionItem) => item.id && (!needle || item.name.toLowerCase().includes(needle)))
      const docs = Array.isArray((docRes as any)?.data) ? (docRes as any).data : []
      docWorkflowItems = docs
        .map((d: any) => ({
          id: String(d.id || ''),
          name: d.title || d.id,
          type: 'doc_workflow' as const,
          description: d.status || '',
          allowed: true,
        }))
        .filter((item: MentionItem) => item.id && (!needle || item.name.toLowerCase().includes(needle)))
      nextGroupCounts.automation = automationItems.length
      nextGroupCounts.doc_workflow = docWorkflowItems.length
    } catch {
      automationItems = []
      docWorkflowItems = []
    }
  }

  if (isStale()) return;
  if (!append) mentionGroupCounts.value = nextGroupCounts;
  if (append) {
    // Append file items to existing list
    mentionItems.value = [...mentionItems.value, ...fileItems];
  } else {
    // 同事 / AI 工位排在知识库前：它们是最"人"的入口，且数量少、命中率高。
    mentionItems.value = [
      ...peopleItems, ...automationItems, ...docWorkflowItems,
      ...kbItems, ...tagItems, ...mcpItems, ...skillItems, ...fileItems,
    ];
  }
  console.log('[Mention] Total items:', mentionItems.value.length, { peopleItems: peopleItems.length, kbItems: kbItems.length, fileItems: fileItems.length, tagItems: tagItems.length, mcpItems: mcpItems.length, skillItems: skillItems.length });

  // Only reset index if query changed or explicitly requested
  if (resetIndex || q !== lastMentionQuery) {
    mentionActiveIndex.value = 0;
  }
  // Ensure index is within bounds
  if (mentionActiveIndex.value >= mentionItems.value.length) {
    mentionActiveIndex.value = Math.max(0, mentionItems.value.length - 1);
  }
  lastMentionQuery = q;
};

const loadMoreMentionItems = () => {
  if (mentionHasMore.value && !mentionLoading.value) {
    loadMentionItems(lastMentionQuery, false, true);
  }
};

let mentionSearchTimer: ReturnType<typeof setTimeout> | null = null;
const onMentionSearchInput = (q: string) => {
  mentionQuery.value = q;
  if (mentionSearchTimer) clearTimeout(mentionSearchTimer);
  mentionSearchTimer = setTimeout(() => {
    mentionSearchTimer = null;
    loadMentionItems(q, true);
  }, 180);
};

const closeMentionFromPopup = () => {
  showMention.value = false;
  void focusInput();
};

const getTextareaEl = () => {
  if (!textareaRef.value) return null;
  // If it's a native element
  if (textareaRef.value instanceof HTMLTextAreaElement) return textareaRef.value;
  // If it's a component wrapper
  const el = textareaRef.value.$el || textareaRef.value;
  if (!el) return null;
  if (el.tagName === 'TEXTAREA') return el as HTMLTextAreaElement;
  return el.querySelector('textarea');
};

// ---------------------------------------------------------------------------
// 任务154/A80：`/` 模板面板的取数、定位与选中处理。
// ---------------------------------------------------------------------------

/**
 * ensureSlashTemplatesLoaded 懒加载模板列表：只在第一次敲 `/` 时请求一次。
 * 进对话页就拉一次是浪费——大多数会话根本不选模板。
 */
const ensureSlashTemplatesLoaded = async () => {
  if (slashTemplatesLoaded.value || slashTemplatesLoading.value) return;
  // 用当前生效租户（可能是租户切换后的），而不是用户注册时的 home 租户：
  // 公司管理员切到部门视角时，`/` 面板应该按那个部门的可见范围取模板。
  const tenantId = activeSlashTenantId.value;
  if (!tenantId) return;
  slashTemplatesLoading.value = true;
  try {
    const resp = await listPromptTemplates(tenantId);
    if (activeSlashTenantId.value === tenantId) {
      slashTemplates.value = resp?.data ?? [];
      slashTemplatesLoaded.value = true;
    }
  } catch {
    // 取失败不阻塞输入，且不锁死缓存以便下次输入 `/` 时重试。
    slashTemplates.value = [];
  } finally {
    slashTemplatesLoading.value = false;
  }
};

/**
 * estimateMentionMenuHeight 返回 @ 菜单的预期高度（CSS 像素）。
 *
 * 菜单 CSS 上限 360px，但实际高度取决于条目数：全新会话只有
 * 「知识库 / 技能 / 文件」3 组，实测 139px。以前两条定位路径都硬编码
 * 380px，于是一屏 749px 高、光标上方还有 303px 的页面上也会判成
 * 「上方放不下」→ 向下弹，正好盖住输入工具栏和下方场景卡（任务175/P2）。
 */
const estimateMentionMenuHeight = (): number => {
  const MENU_MIN = 120;
  const MENU_MAX = 360;
  const ROW_PX = 44;
  const CHROME_PX = 56; // 搜索行 + 内边距
  const groups = new Set((mentionItems.value || []).map((item: any) => item?.type).filter(Boolean));
  const rowCount = (mentionItems.value || []).length;
  const groupRows = Math.max(groups.size, 1);
  // 首次回车前 mentionItems 可能还是空的：按 3 组估算即可，宁可低估不误判。
  const estimated = CHROME_PX + Math.max(rowCount, groupRows) * ROW_PX;
  return Math.min(MENU_MAX, Math.max(MENU_MIN, estimated));
};

/**
 * mentionAnchorRect 返回 @ 菜单应当避让的「锚点矩形」——整个输入容器
 * （含工具栏那一行），而不是只有 textarea。
 *
 * 仅以 textarea 为锚点时，「向下弹」会正好压在工具栏（模型/附件/@/深度思考）
 * 上；以容器为锚点，向上弹才真正位于输入区之上、不遮挡工具栏与场景卡。
 */
const mentionAnchorRect = (textarea: HTMLTextAreaElement): DOMRect => {
  const composer = textarea.closest('.rich-input-container, .answers-input') as HTMLElement | null;
  return (composer ?? textarea).getBoundingClientRect();
};

/**
 * positionMentionMenu 统一 @ 菜单的上下定位。
 *
 * 规则：上方放得下就优先向上（不遮挡工具栏与下方场景卡）；否则下方放得下
 * 就向下；两边都放不下时选空间更大的一侧，并把可用 maxHeight 透传下去，
 * 避免矮视口下条目被视口边缘裁切。
 */
const positionMentionMenu = (opts: {
  left: number;
  anchorTop: number;
  anchorBottom: number;
  estimatedHeight: number;
}) => {
  try {
    const zoom = getRootZoom();
    const { width: vw, height: vh } = cssViewportSize(zoom);
    const menuWidth = 300;
    const GAP = 8;
    const menuHeight = opts.estimatedHeight;
    let left = opts.left;
    if (left + menuWidth > vw - GAP) left = Math.max(GAP, vw - menuWidth - GAP);
    if (left < GAP) left = GAP;

    const spaceAbove = Math.max(0, opts.anchorTop - GAP);
    const spaceBelow = Math.max(0, vh - opts.anchorBottom - GAP);

    let showAbove: boolean;
    if (spaceAbove >= menuHeight) {
      showAbove = true;
    } else if (spaceBelow >= menuHeight) {
      showAbove = false;
    } else {
      showAbove = spaceAbove >= spaceBelow;
    }

    if (showAbove) {
      const bottom = Math.max(GAP, vh - opts.anchorTop + GAP);
      const maxHeight = Math.max(120, Math.min(360, spaceAbove));
      mentionStyle.value = { left: `${left}px`, bottom: `${bottom}px`, top: 'auto', maxHeight: `${maxHeight}px` };
    } else {
      const top = Math.max(GAP, opts.anchorBottom + GAP);
      const maxHeight = Math.max(120, Math.min(360, spaceBelow));
      mentionStyle.value = { left: `${left}px`, top: `${top}px`, bottom: 'auto', maxHeight: `${maxHeight}px` };
    }
  } catch {
    mentionStyle.value = {};
  }
};

/** positionSlashMenu 把面板贴到光标下方，逻辑与 @ 面板一致（含缩放归一与 scrollTop 扣减）。 */
const positionSlashMenu = (textarea: HTMLTextAreaElement, cursor: number) => {
  try {
    const coords = getCaretCoordinates(textarea, cursor);
    const zoom = getRootZoom();
    const rect = rectToCssPx(textarea.getBoundingClientRect(), zoom);
    const { width: vw, height: vh } = cssViewportSize(zoom);
    const scrollTop = textarea.scrollTop;
    const menuWidth = Math.min(420, Math.max(240, vw - 16));
    const menuHeight = 380;
    let left = rect.left + coords.left;
    if (left + menuWidth > vw - 8) left = Math.max(8, vw - menuWidth - 8);
    if (left < 8) left = 8;

    const cursorTop = rect.top + coords.top - scrollTop;
    const lineHeight = coords.height || 20;
    const spaceBelow = Math.max(0, vh - (cursorTop + lineHeight + 4) - 8);
    const spaceAbove = Math.max(0, cursorTop - 6 - 8);
    // 下方放不下且上方空间更大时翻到光标上方；无论向上或向下都透传可用 maxHeight，
    // 防止 1280×720 等视口下上下均不足 380px 时 `.slash-menu__foot` 被视口边缘裁切。
    if (spaceBelow < menuHeight && spaceAbove > spaceBelow) {
      const bottom = Math.max(8, vh - cursorTop + 6);
      const maxHeight = Math.max(120, Math.min(menuHeight, Math.floor(vh - bottom - 8)));
      slashStyle.value = { left: `${left}px`, bottom: `${bottom}px`, top: 'auto', maxHeight: `${maxHeight}px` };
    } else {
      const top = Math.max(8, cursorTop + lineHeight + 4);
      const maxHeight = Math.max(120, Math.min(menuHeight, Math.floor(vh - top - 8)));
      slashStyle.value = { left: `${left}px`, top: `${top}px`, bottom: 'auto', maxHeight: `${maxHeight}px` };
    }
  } catch {
    slashStyle.value = {};
  }
};

/**
 * onSlashSelect 选中一条模板：
 *   - 有 {{变量}} → 弹出填空小窗，填完再插入；
 *   - 没有变量   → 直接把正文替换掉 `/关键词`。
 */
/**
 * 选中一条「可选条目」：提示词模板，或「业务动作」。
 *
 * 任务191/A102 定点返工（P1-C）：动作由 `actionToSlashTemplate` 转成同样
 * 的 {title, body, variables: []} 形状，因此这里无需分支——两者都只是
 * "把 body 填进输入框"。风险动作的真实门禁在服务端（ExecutionGuard +
 * 同源确认），前端只负责把引导词交给统一助手。
 *
 * 入参类型刻意只声明实际用到的字段：动作不是完整的 PromptTemplate
 * （没有 tenant_id/sort_order 等服务端字段），而填空对话框与替换逻辑
 * 只需要 title/body/variables。
 */
type SlashSelectableItem = Pick<PromptTemplate, 'id' | 'title' | 'body' | 'variables' | 'scope'>;

const onSlashSelect = (item: SlashSelectableItem) => {
  const textarea = getTextareaEl();
  const cursor = textarea?.selectionStart ?? query.value.length;
  const start = slashStartRef.value;
  closeSlash();
  if (item.variables && item.variables.length > 0) {
    slashFillTemplate.value = item as PromptTemplate;
    // 记住待替换区间，填空完成后按这个区间替换。
    slashReplaceRange.value = { start, end: cursor };
    slashFillVisible.value = true;
    return;
  }
  slashReplaceRange.value = { start, end: cursor };
  applySlashTemplate(item.body);
};

/** 记录触发 `/` 的位置：closeSlash() 会清掉 query，区间要自己留住。 */
const slashStartRef = ref(0);

const slashReplaceRange = ref<{ start: number; end: number }>({ start: -1, end: -1 });

/**
 * applySlashTemplate 用模板正文替换输入框里的 `/关键词` 片段，并把光标放到刚插入的正文后。
 * 替换而不是追加：用户敲 `/周报` 的意图是"用这个模板"，保留 `/周报` 字面量
 * 会让模型收到一句莫名其妙的前缀。
 */
const applySlashTemplate = (text: string) => {
  const textarea = getTextareaEl();
  const current = query.value ?? '';
  const range = slashReplaceRange.value;
  let next: string;
  let insertStart = 0;
  if (
    textarea &&
    range.start >= 0 &&
    range.end > range.start &&
    range.end <= current.length
  ) {
    insertStart = range.start;
    next = current.slice(0, range.start) + text + current.slice(range.end);
  } else {
    const cursor = Math.min(textarea?.selectionStart ?? current.length, current.length);
    insertStart = cursor;
    next = current.slice(0, cursor) + text + current.slice(cursor);
  }
  query.value = next;
  slashReplaceRange.value = { start: -1, end: -1 };
  const caretPos = insertStart + text.length;
  nextTick(() => {
    const el = getTextareaEl();
    if (!el) return;
    el.focus();
    el.setSelectionRange(caretPos, caretPos);
  });
};

/** onSlashFillApply 填空小窗确认后回填。 */
const onSlashFillApply = (text: string) => {
  applySlashTemplate(text);
  slashFillTemplate.value = null;
};

const focusInput = async () => {
  await nextTick();
  const textarea = getTextareaEl();
  if (textarea?.isConnected) textarea.focus({ preventScroll: true });
};

const onInput = (val: string | InputEvent) => {
  // 如果正在输入法组合中，不处理搜索逻辑，等待 compositionend
  if (isComposing.value) return;

  // TDesign t-textarea passes the value directly, not an event
  const inputVal = typeof val === 'string' ? val : query.value;

  const textarea = getTextareaEl();
  if (!textarea) {
    console.warn('[Mention] Could not get textarea element');
    return;
  }

  const cursor = textarea.selectionStart;
  const textBeforeCursor = inputVal.slice(0, cursor);

  // 任务154/A80：只要 @ 面板未打开，每次输入都实时重算 `/`：
  // 命中则打开/刷新筛选；未命中（打了空格、删掉 /、光标移出）则立刻关闭 `/` 面板。
  if (!showMention.value) {
    const slash = detectSlashCommand(inputVal, cursor);
    if (slash) {
      showMention.value = false;
      void ensureSlashTemplatesLoaded();
      positionSlashMenu(textarea, cursor);
      slashStartRef.value = slash.start;
      openSlash(slash.start, slash.query);
      return;
    }
    if (showSlash.value) {
      closeSlash();
    }
  }

  console.log('[Mention] onInput called', { inputVal, cursor, textBeforeCursor, showMention: showMention.value });

  if (showMention.value) {
    // 如果不是按钮触发的，检查 @ 符号
    if (!isMentionTriggeredByButton.value) {
      if (!inputVal || inputVal.length <= mentionStartPos.value || inputVal.charAt(mentionStartPos.value) !== '@') {
        showMention.value = false;
        return;
      }
    }

    // 如果是按钮触发的，mentionStartPos 指向的是光标位置（即虚拟的 @ 位置前），所以实际上不应该往左删
    // 但如果用户删除了前面的内容导致长度变短，也需要处理
    if (cursor < mentionStartPos.value) {
      showMention.value = false;
      return;
    }

    // Get query
    // 如果是按钮触发，mentionStartPos 是起始位置，不需要 +1 跳过 @
    const start = isMentionTriggeredByButton.value ? mentionStartPos.value : mentionStartPos.value + 1;
    const q = inputVal.slice(start, cursor);

    if (q.includes(' ')) {
      showMention.value = false;
      return;
    }
    if (q !== mentionQuery.value) {
      onMentionSearchInput(q);
    }
  } else {
    if (textBeforeCursor.endsWith('@')) {
      // 如果智能体禁用了知识库，不触发 @ 菜单
      if (isMentionDisabled.value) {
        return;
      }

      console.log('[Mention] @ detected, opening menu');
      closeSlash();
      isMentionTriggeredByButton.value = false;
      mentionStartPos.value = cursor - 1;
      showMention.value = true;
      mentionQuery.value = "";

      const coords = getCaretCoordinates(textarea, cursor);
      // Normalize coordinates to CSS pixels (root <html> may carry `zoom`).
      const zoom = getRootZoom();
      const rect = rectToCssPx(textarea.getBoundingClientRect(), zoom);
      const anchor = rectToCssPx(mentionAnchorRect(textarea), zoom);
      const scrollTop = textarea.scrollTop;

      const left = rect.left + coords.left;

      // 光标相对于视口的实际 top 位置（CSS 像素）
      const cursorAbsoluteTop = rect.top + coords.top - scrollTop;
      const lineHeight = coords.height; // 光标高度

      // 任务175/P2：以上方的「整个输入容器」为锚点判断，不再只避让 textarea，
      // 否则向下弹会正好压在工具栏上；高度按实测条目数估算，不用固定 380px。
      positionMentionMenu({
        left,
        anchorTop: Math.min(cursorAbsoluteTop, anchor.top),
        anchorBottom: anchor.bottom,
        estimatedHeight: estimateMentionMenuHeight(),
      });

      if (mentionSearchTimer) clearTimeout(mentionSearchTimer);
      loadMentionItems("");
    }
  }
};

const onCompositionStart = () => {
  isComposing.value = true;
};

const onCompositionEnd = (e: CompositionEvent) => {
  isComposing.value = false;
  // 手动触发 onInput 逻辑
  // 注意：在 compositionend 时，v-model 可能还没更新，或者已经更新但我们需要用最新值
  // TDesign textarea 可能需要 nextTick
  nextTick(() => {
    onInput(query.value);
  });
};

const triggerMention = () => {
  // 如果当前没有任何可提及资源，不允许打开选择器
  if (isMentionDisabled.value) {
    const msgKey = isKnowledgeBaseDisabledByAgent.value ? 'input.kbDisabledByAgent' : 'input.kbLockedByAgent';
    MessagePlugin.warning(t(msgKey));
    return;
  }

  const textarea = getTextareaEl();
  if (!textarea) return;

  // 关闭其他选择器
  showAgentModeSelector.value = false;
  closeSlash();

  textarea.focus();

  // 直接显示菜单，不插入 @
  showMention.value = true;
  isMentionTriggeredByButton.value = true;
  mentionQuery.value = "";
  mentionStartPos.value = textarea.selectionStart;

  // Normalize coordinates to CSS pixels (root <html> may carry `zoom`).
  const zoom = getRootZoom();
  const rect = rectToCssPx(textarea.getBoundingClientRect(), zoom);
  const anchor = rectToCssPx(mentionAnchorRect(textarea), zoom);
  // 任务175/P2：与输入框内键入 @ 的路径共用同一套定位（容器锚点 + 优先上翻）。
  positionMentionMenu({
    left: rect.left,
    anchorTop: anchor.top,
    anchorBottom: anchor.bottom,
    estimatedHeight: estimateMentionMenuHeight(),
  });

  if (mentionSearchTimer) clearTimeout(mentionSearchTimer);
  loadMentionItems("");
};

const onMentionSelect = (item: any) => {
  if (!showMention.value) return;
  if (item.type === 'kb') {
    settingsStore.addKnowledgeBase(item.id);
  } else if (item.type === 'file') {
    settingsStore.addFile(item.id);
    if (item.kbId) {
      fileIdToKbId.value[item.id] = item.kbId;
      settingsStore.setFileKbMap({ [item.id]: item.kbId });
    }
    // Add to local cache immediately
    if (!fileList.value.find(f => f.id === item.id)) {
      fileList.value.push({ id: item.id, name: item.name });
    }
  } else if (item.type === 'tag') {
    if (item.kbId) {
      settingsStore.addTag({ id: item.id, name: item.name, kbId: item.kbId, kbName: item.kbName });
    }
  } else if (item.type === 'mcp') {
    settingsStore.addMCPService(item.id);
  } else if (item.type === 'skill') {
    settingsStore.addSkill(item.skillName || item.id);
  } else if (isPeopleMention(item.type)) {
    // 任务191/A102 定点返工（P1-C）：同事 / AI 工位是**业务实体**提及。
    // 任务193 返工（P1-4）：自动化 / 文档工作流走同一条路径——它们也是
    // 指代对象而不是检索目标，必须能落成 chip 并随消息发出去。
    addPeopleMention(item);
  }

  const textarea = getTextareaEl();
  if (textarea) {
    // 如果是通过输入 @ 触发的，需要删除 @ 和后面的查询文字
    if (!isMentionTriggeredByButton.value) {
      const cursor = textarea.selectionStart;
      const textBeforeAt = query.value.slice(0, mentionStartPos.value);
      const textAfterCursor = query.value.slice(cursor);
      query.value = textBeforeAt + textAfterCursor;

      nextTick(() => {
        textarea.selectionStart = textarea.selectionEnd = mentionStartPos.value;
        textarea.focus();
      });
    } else {
      // 通过按钮触发的，如果用户输入了查询词，需要删除查询词
      const cursor = textarea.selectionStart;
      if (cursor > mentionStartPos.value) {
        const textBeforeStart = query.value.slice(0, mentionStartPos.value);
        const textAfterCursor = query.value.slice(cursor);
        query.value = textBeforeStart + textAfterCursor;

        nextTick(() => {
          textarea.selectionStart = textarea.selectionEnd = mentionStartPos.value;
          textarea.focus();
        });
      } else {
        // 直接聚焦
        textarea.focus();
      }
    }
  }

  showMention.value = false;
};

const removeFile = (id: string) => {
  settingsStore.removeFile(id);
  delete fileIdToKbId.value[id];
};


const handleReasoningVisibleChange = (visible: boolean) => {
  if (!visible) return;
  closeSlash();
  showMention.value = false;
  showAgentModeSelector.value = false;
};

// 任务150/A76 改动 G：菜单展开方向由宿主页面决定（见 props.reasoningMenuPlacement）。
const reasoningMenuPlacement = computed(() => props.reasoningMenuPlacement || 'top-right');

// 任务150 复验修正：显式关闭 popper 的 flip。
//
// tdesign 的 Popup 只把 popperOptions 展开覆盖到它自己的 placement/onFirstUpdate
// 之上，从不设置任何 modifiers，因此 @popperjs 的默认 flip 一直生效——当指定方向
// 空间不足时它会自动把弹层翻到另一侧，把页面决定的展开方向悄悄改掉。新对话页
// 输入框在下半页，bottom-start 经常被判「下方不够」而翻回上方，正好压住欢迎标题。
//
// 关掉 flip 后方向完全由命名 placement 决定；仍保留 preventOverflow 让它不要
// 溢出视口，以及 tdesign 自己的 onFirstUpdate → updatePopper（weknora 侧不改）。
const reasoningPopperOptions = computed(() => ({
  modifiers: [
    { name: 'flip', enabled: false },
  ],
}));

// 关闭 Agent 模式选择器（点击外部）
const closeAgentModeSelector = () => {
  showAgentModeSelector.value = false;
};

const closeMentionSelector = (e: MouseEvent) => {
  const target = e.target as HTMLElement;
  // 如果点击的是输入框区域，不关闭 Mention 列表（由光标逻辑控制）
  if (target.closest('.rich-input-container')) {
    return;
  }
  showMention.value = false;
};

const closeSlashSelector = (e: MouseEvent) => {
  if (!showSlash.value) return;
  const target = e.target as HTMLElement | null;
  if (!target) return;
  if (target.closest('.slash-menu')) return;
  if (richInputContainerRef.value?.contains(target) || target.closest('.rich-input-container')) {
    return;
  }
  closeSlash();
};

// 窗口事件处理器
let resizeHandler: (() => void) | null = null;
let scrollHandler: (() => void) | null = null;

onMounted(() => {
  if (props.autoFocus) void focusInput();
  document.addEventListener('click', closeSlashSelector);
  // 嵌入时 agent/KB 由宿主注入，只需模型列表供宿主选择
  if (props.embeddedMode) {
    void loadChatModels();
    return;
  }

  // Capture phase so Option+Space is cancelled before the textarea types U+00A0.
  window.addEventListener('keydown', onVoiceKeydown, true);
  window.addEventListener('keyup', onVoiceKeyup, true);
  window.addEventListener('blur', onVoiceWindowBlur);
  document.addEventListener('visibilitychange', onVoiceVisibilityChange);

  browserConnection.watchStatus();

  // 并行拉取；若 platform 已预取且缓存未过期则直接复用
  initChatModelSelection();
  void Promise.all([
    loadKnowledgeBases(),
    loadWebSearchConfig(),
    loadChatModels(),
    loadAgents(),
    loadMCPServices(),
  ]);
  window.addEventListener(CHAT_FILE_DROP_EVENT, handleChatFileDrop as EventListener);

  // 从持久化恢复 fileId -> kbId，刷新后共享知识库文件可带 kb_id 拉取（仅保留当前仍选中的文件）
  const persisted = settingsStore.settings.selectedFileKbMap;
  const ids = settingsStore.settings.selectedFiles || [];
  if (persisted && typeof persisted === 'object' && ids.length > 0) {
    const next: Record<string, string> = {};
    ids.forEach((id: string) => {
      if (persisted[id]) next[id] = persisted[id];
    });
    fileIdToKbId.value = next;
  }

  // 如果从知识库内部进入，自动选中该知识库
  const kbId = (route.params as any)?.kbId as string;
  if (kbId && !selectedKbIds.value.includes(kbId)) {
    settingsStore.addKnowledgeBase(kbId);
  }

  // Searches can target this already-mounted composer.
  watch(() => menuStore.prefillQuery, (prefill) => {
    if (!prefill || route.path !== '/platform/creatChat') return;
    query.value = menuStore.consumePrefillQuery();
    // Let the closing search panel finish its autofocus before taking focus.
    requestAnimationFrame(() => { void focusInput(); });
  }, { immediate: true });

  // 监听点击外部关闭下拉菜单
  document.addEventListener('click', closeAgentModeSelector);
  document.addEventListener('click', closeMentionSelector);

  // 监听窗口大小变化和滚动，重新计算位置
  resizeHandler = () => {
    if (showAgentModeSelector.value) {
      updateAgentModeDropdownPosition();
    }
  };
  scrollHandler = () => {
    if (showAgentModeSelector.value) {
      updateAgentModeDropdownPosition();
    }
  };

  window.addEventListener('resize', resizeHandler, { passive: true });
  window.addEventListener('scroll', scrollHandler, { passive: true, capture: true });
});

onBeforeUnmount(() => {
  // Let TDesign handle blur while its textarea is still attached to the DOM.
  const textarea = getTextareaEl();
  if (textarea?.isConnected && document.activeElement === textarea) textarea.blur();
});

onUnmounted(() => {
  window.removeEventListener('keydown', onVoiceKeydown, true);
  window.removeEventListener('keyup', onVoiceKeyup, true);
  window.removeEventListener('blur', onVoiceWindowBlur);
  document.removeEventListener('visibilitychange', onVoiceVisibilityChange);
  if (!props.embeddedMode) browserConnection.unwatchStatus();
  window.removeEventListener(CHAT_FILE_DROP_EVENT, handleChatFileDrop as EventListener);
  document.removeEventListener('click', closeAgentModeSelector);
  document.removeEventListener('click', closeMentionSelector);
  document.removeEventListener('click', closeSlashSelector);
  if (mentionSearchTimer) clearTimeout(mentionSearchTimer);
  if (resizeHandler) {
    window.removeEventListener('resize', resizeHandler);
  }
  if (scrollHandler) {
    window.removeEventListener('scroll', scrollHandler, { capture: true });
  }
  if (uploadedImages.value.length > 0) {
    uploadedImages.value.forEach((img) => {
      if (img.preview?.startsWith('blob:')) {
        URL.revokeObjectURL(img.preview);
      }
    });
    uploadedImages.value = [];
  }
});

// 监听路由变化
watch(() => route.params.kbId, (newKbId) => {
  if (props.embeddedMode) return;
  if (newKbId && typeof newKbId === 'string' && !selectedKbIds.value.includes(newKbId)) {
    settingsStore.addKnowledgeBase(newKbId);
  }
});

// 模型 / 联网搜索列表由设置页在写操作后直接写回 chatResources
// （replaceModels / ensureWebSearchProviders(true)），这里读的是同一份快照，
// 不再靠「设置弹窗关闭」「离开设置路由」两个信号各强刷一次。
watch(() => uiStore.showSettingsModal, (visible, prevVisible) => {
  if (prevVisible && !visible && !props.embeddedMode) {
    void browserConnection.refresh();
  }
});

const emit = defineEmits<{
  (e: 'send-msg', query: string, modelId: string, mentionedItems: MentionRequestItem[], imageFiles: File[], attachmentFiles: AttachmentFile[], options: SendMessageOptions): void;
  (e: 'update:modelId', modelId: string): void;
  (e: 'stop-generation'): void;
  (e: 'stop-confirmed'): void;
  (e: 'stop-failed'): void;
  // Running input defaults to after; the explicit shortcut/action steers.
  // Empty input while replying shows Stop; typed text also shows Send.
  (e: 'steer-msg', query: string, mentionedItems: MentionRequestItem[], delivery: 'inject' | 'after'): void;
  (e: 'promote-steer', steerId: string): void;
  (e: 'remove-steer', steerId: string): void;
  (e: 'retry-steer', steerId: string): void;
}>();

// options ride along with this one send only: a send that returns early (or
// steers into the running turn) drops them instead of leaving them behind.
const createSession = async (
  val: string,
  delivery: 'inject' | 'after' = 'after',
  options: SendMessageOptions = {},
) => {
  closeSlash();
  if (isArchived.value) {
    MessagePlugin.warning(t('menu.archivedSendBlocked'));
    return;
  }
  if (archiveLoading.value) return;
  if (props.composerLocked) {
    return;
  }
  if (!val.trim()) {
    MessagePlugin.info(t('input.messages.enterContent'));
    return;
  }
  if (props.isReplying) {
    if (!props.canSteer) {
      // Quick-answer turns have no round boundary to take a message at, and
      // no follow-up handoff on teardown — queueing here would park the
      // message until it expired. Stop first.
      MessagePlugin.info(t('input.messages.replying'));
      return;
    }
    // Queue the selected delivery mode until its next safe boundary.
    // Attachments are intentionally not allowed on the steer path — the
    // running turn already resolved its own scope.
    if (uploadedAttachments.value.some(item => item.status === 'uploading')) {
      MessagePlugin.warning(t('input.messages.steerAttachmentPending'));
      return;
    }
    if (uploadedAttachments.value.length || uploadedImages.value.length) {
      MessagePlugin.warning(t('input.messages.steerHasAttachments'));
      return;
    }
    // Embedded scope belongs to the host, including queued and injected turns.
    const steerMentions: MentionRequestItem[] = (props.embeddedMode ? [] : allSelectedItems.value).map(item => ({
      id: item.id,
      name: item.name,
      type: item.type,
      kb_type: item.type === 'kb' ? (item.kbType || 'document') : undefined,
      kb_id: item.kbId,
      kb_name: item.kbName,
      service_id: item.serviceId,
      skill_name: item.skillName,
    }));
    emit('steer-msg', val.trim(), steerMentions, delivery);
    clearvalue();
    void focusInput();
    return;
  }
  // Only block while the file is still uploading (no document ID yet). Once
  // uploaded, sending is allowed even if parsing is still in progress: the
  // backend shows a "parsing attachment" step on the timeline and waits.
  const pendingAttachment = uploadedAttachments.value.find(item =>
    item.status === 'uploading'
  );
  if (pendingAttachment) {
    MessagePlugin.warning(t('chat.attachmentStillProcessing', { name: pendingAttachment.name }));
    return;
  }
  const failedAttachment = uploadedAttachments.value.find(item => item.status === 'failed');
  if (failedAttachment) {
    MessagePlugin.error(failedAttachment.error || t('chat.attachmentParseFailed'));
    return;
  }

  // 嵌入时 agent/KB 由宿主注入，勿走平台侧 agent 列表与就绪校验。
  // 模型只用宿主的选择，不能把主对话里选的模型带进来。
  if (props.embeddedMode) {
    emit('send-msg', val, '', [], [], [], options);
    clearvalue();
    void focusInput();
    return;
  }

  // Images and non-embedded attachments both travel to the backend as
  // `attachment_ids`, which enforces a combined cap (MaxTemporaryAttachmentsPerMessage).
  // The per-picker limits (5 images / 5 attachments) are independent, so guard the
  // merged total here to avoid a late 400 after the files are already uploaded.
  const MAX_TOTAL_ATTACHMENTS = 5;
  const combinedAttachmentCount =
    uploadedImages.value.length +
    uploadedAttachments.value.filter(item => item.status !== 'failed').length;
  if (combinedAttachmentCount > MAX_TOTAL_ATTACHMENTS) {
    MessagePlugin.warning(t('chat.attachmentTotalTooMany', { max: MAX_TOTAL_ATTACHMENTS }));
    return;
  }

  if (!chatResources.isLoaded('models')) {
    await loadChatModels()
  }

  // 发送前校验当前选中的智能体（含默认快速问答）是否已配置完成
  const agentToCheck = selectedAgent.value;
  let actualAgent = agentToCheck;
  if (agentToCheck.is_builtin && !settingsStore.selectedAgentSourceTenantId) {
    let builtin = agents.value.find(a => a.id === selectedAgentId.value);
    if (!builtin) {
      await loadAgents();
      builtin = agents.value.find(a => a.id === selectedAgentId.value);
    }
    actualAgent = builtin || agentToCheck;
  }
  const isAgentMode = actualAgent.config?.agent_mode === 'smart-reasoning';
  const { keys: notReadyKeys, labels: notReadyReasons } = collectAgentNotReadyReasons(
    actualAgent,
    isAgentMode,
    settingsStore.selectedAgentSourceTenantId ?? undefined,
  );
  if (notReadyReasons.length > 0) {
    showAgentNotReadyMessage(
      actualAgent,
      notReadyReasons,
      notReadyKeys,
      settingsStore.selectedAgentSourceTenantId ?? undefined,
    );
    return;
  }
  // 获取@提及的知识库和文件信息
  //
  // 任务191/A102 定点返工（P1-C）：同事 / AI 工位也随消息发出（type 为
  // `colleague` / `ai_seat`）。它们**没有** kb_id/kb_name，后端
  // mergeKnowledgeTargets 只认 kb/file，因此不会污染检索目标；消息留存
  // 后用户消息下方会显示对应 chip，保证"选中后插入引用并可随消息发送"。
  const mentionedItems: MentionRequestItem[] = allSelectedItems.value.map(item => ({
    id: item.id,
    name: item.name,
    type: item.type,
    kb_type: item.type === 'kb' ? (item.kbType || 'document') : undefined,
    kb_id: isPeopleMention(item.type) ? undefined : item.kbId,
    kb_name: isPeopleMention(item.type) ? undefined : item.kbName,
    service_id: item.serviceId,
    skill_name: item.skillName,
  }));
  const imageFiles = uploadedImages.value.map(img => img.file);
  const attachmentFiles = uploadedAttachments.value;

  // 任务147/A73②（设计 D1）：对话使用端全员去选模，发送时模型恒传空串。
  // selectedModelId 只作内部「能力来源」（思考档位 / 视觉判断），不是发送目标；
  // 权威模型由服务端 sessionService.resolveChatModelID 按默认链解析。
  if (isArchived.value || archiveLoading.value) {
    MessagePlugin.warning(t('menu.archivedSendBlocked'));
    return;
  }
  emit('send-msg', val, '', mentionedItems, imageFiles, attachmentFiles, options);

  // Clean up image previews
  uploadedImages.value.forEach(img => URL.revokeObjectURL(img.preview));
  uploadedImages.value = [];

  // Clean up attachments
  attachmentUploadRef.value?.clear();
  uploadedAttachments.value = [];

  // 任务191/A102（P1-C）：业务实体提及随这条消息发出后即清空，
  // 不让下一条消息继承上一句的"对人指代"。
  peopleMentions.value = [];

  clearvalue();
  void focusInput();
}

const updateAgentModeDropdownPosition = () => {
  const anchor = agentModeButtonRef.value;

  if (!anchor) {
    agentModeDropdownStyle.value = {
      position: 'fixed',
      top: '50%',
      left: '50%',
      transform: 'translate(-50%, -50%)'
    };
    return;
  }

  // Normalize coordinates to CSS pixels (root <html> may carry `zoom`).
  const zoom = getRootZoom();
  const rect = rectToCssPx(anchor.getBoundingClientRect(), zoom);
  const dropdownWidth = 200;
  const offsetY = 8;
  const { width: vw, height: vh } = cssViewportSize(zoom);

  // 水平位置：左对齐
  let left = Math.floor(rect.left);
  const minLeft = 16;
  const maxLeft = Math.max(16, vw - dropdownWidth - 16);
  left = Math.max(minLeft, Math.min(maxLeft, left));

  // 垂直位置：紧贴按钮，使用合理的高度避免空白
  const preferredDropdownHeight = 140; // Agent 模式选择器内容较少，用更小的优选高度
  const maxDropdownHeight = 150;
  const minDropdownHeight = 100;
  const topMargin = 20;
  const spaceBelow = vh - rect.bottom;
  const spaceAbove = rect.top;

  console.log('[Agent Dropdown] Space check:', {
    spaceBelow,
    spaceAbove,
    windowHeight: vh
  });

  let actualHeight: number;

  // 优先考虑下方空间
  if (spaceBelow >= minDropdownHeight + offsetY) {
    // 下方有足够空间，向下弹出
    actualHeight = Math.min(preferredDropdownHeight, spaceBelow - offsetY - 16);
    const top = Math.floor(rect.bottom + offsetY);

    agentModeDropdownStyle.value = {
      position: 'fixed !important',
      width: `${dropdownWidth}px`,
      left: `${left}px`,
      top: `${top}px`,
      maxHeight: `${actualHeight}px`,
      transform: 'none !important',
      margin: '0 !important',
      padding: '0 !important',
    };
    console.log('[Agent Dropdown] Position: below button', { actualHeight });
  } else {
    // 向上弹出，使用 bottom 定位确保紧贴按钮
    const availableHeight = spaceAbove - offsetY - topMargin;
    if (availableHeight >= preferredDropdownHeight) {
      actualHeight = preferredDropdownHeight;
    } else {
      actualHeight = Math.max(minDropdownHeight, availableHeight);
    }

    const bottom = vh - rect.top + offsetY;

    agentModeDropdownStyle.value = {
      position: 'fixed !important',
      width: `${dropdownWidth}px`,
      left: `${left}px`,
      bottom: `${bottom}px`, // 使用 bottom 定位，确保紧贴按钮
      maxHeight: `${actualHeight}px`,
      transform: 'none !important',
      margin: '0 !important',
      padding: '0 !important',
    };
    console.log('[Agent Dropdown] Position: above button', { actualHeight, bottom });
  }
};

const toggleAgentModeSelector = () => {
  // 互斥
  closeSlash();
  showMention.value = false;

  showAgentModeSelector.value = !showAgentModeSelector.value;
  if (showAgentModeSelector.value) {
    if (!chatResources.isLoaded('agents')) {
      void loadAgents(true);
    }
    // 多次更新位置确保准确
    nextTick(() => {
      updateAgentModeDropdownPosition();
      requestAnimationFrame(() => {
        updateAgentModeDropdownPosition();
        setTimeout(() => {
          updateAgentModeDropdownPosition();
        }, 50);
      });
    });
  }
}

const selectAgentMode = async (mode: 'quick-answer' | 'smart-reasoning') => {
  if (!chatResources.isLoaded('models')) {
    await loadChatModels()
  }

  const builtinAgentId = mode === 'smart-reasoning' ? BUILTIN_SMART_REASONING_ID : BUILTIN_QUICK_ANSWER_ID;
  const builtinAgent = agents.value.find(a => a.id === builtinAgentId);

  if (builtinAgent) {
    const { keys: notReadyKeys, labels: notReadyReasons } = collectAgentNotReadyReasons(
      builtinAgent,
      mode === 'smart-reasoning',
    );
    if (notReadyReasons.length > 0) {
      showAgentModeSelector.value = false;
      showAgentNotReadyMessage(builtinAgent, notReadyReasons, notReadyKeys);
      return;
    }
  }

  const shouldEnableAgent = mode === 'smart-reasoning';
  if (shouldEnableAgent !== isAgentEnabled.value) {
    settingsStore.toggleAgent(shouldEnableAgent);
    // 同时更新选中的智能体
    settingsStore.selectAgent(shouldEnableAgent ? BUILTIN_SMART_REASONING_ID : BUILTIN_QUICK_ANSWER_ID);
    MessagePlugin.success(shouldEnableAgent ? t('input.messages.agentSwitchedOn') : t('input.messages.agentSwitchedOff'));
  }
  showAgentModeSelector.value = false;
}

// 选择智能体（新版）；sourceTenantId 为共享智能体时传入
const handleAgentNotReady = (
  agent: CustomAgent,
  labels: string[],
  keys: AgentNotReadyReasonKey[],
  sourceTenantId?: string,
) => {
  showAgentNotReadyMessage(agent, labels, keys, sourceTenantId);
};

const handleSelectAgent = async (agent: CustomAgent, sourceTenantId?: string) => {
  if (!chatResources.isLoaded('models')) {
    await loadChatModels()
  }

  // 根据智能体的 agent_mode 判断是否为 Agent 模式
  const isAgentType = agent.config?.agent_mode === 'smart-reasoning';

  // 统一检查智能体是否就绪（内置和自定义智能体使用相同逻辑）
  const actualAgent = agent.is_builtin && !sourceTenantId
    ? (agents.value.find(a => a.id === agent.id) || agent)
    : agent;

  const { keys: notReadyKeys, labels: notReadyReasons } = collectAgentNotReadyReasons(
    actualAgent,
    isAgentType,
    sourceTenantId,
  );

  if (notReadyReasons.length > 0) {
    showAgentModeSelector.value = false;
    showAgentNotReadyMessage(actualAgent, notReadyReasons, notReadyKeys, sourceTenantId);
    return;
  }

  settingsStore.selectAgent(agent.id, sourceTenantId);
  settingsStore.toggleAgent(!!isAgentType);

  // 同步「能力来源」（决定思考档位与视觉判断，不参与上送）。
  // 网络搜索已由 selectAgent 重置为关闭，智能体配置只控制该开关是否可用。
  //
  // 任务147/A73①：用户已无个人选模，若智能体未绑定模型则直接走服务端默认链
  // （pickDefaultChatModel），不再回填任何历史个人选择。
  const agentModel = agent.config?.model_id;
  if (agentModel && agentModel.trim() !== '') {
    selectedModelId.value = agentModel;
  } else {
    selectedModelId.value = pickDefaultChatModel()?.id || '';
  }

  showAgentModeSelector.value = false;

  // Only the two "mode-entry" built-ins are re-branded as "Normal / Agent Mode"
  // in the dropdown — the switched-on/off toasts only make sense for them.
  // Other built-ins (wiki researcher, data analyst, etc.) share `is_builtin`
  // but should fall back to the generic agentSelected toast like custom agents,
  // otherwise selecting e.g. the Wiki Questioner incorrectly says
  // "Switched to Intelligent Reasoning".
  const isModeBuiltin =
    agent.id === BUILTIN_QUICK_ANSWER_ID || agent.id === BUILTIN_SMART_REASONING_ID;
  const message = isModeBuiltin
    ? (isAgentType ? t('input.messages.agentSwitchedOn') : t('input.messages.agentSwitchedOff'))
    : t('input.messages.agentSelected', { name: agent.name });
  MessagePlugin.success(message);
}

const clearvalue = () => {
  closeSlash();
  // Guard: only clear when the textarea DOM element is still mounted,
  // otherwise TDesign's autosize will call getComputedStyle on a non-Element.
  if (!getTextareaEl()) return;
  query.value = "";
}

// Drop any pending images/attachments and stop their status polling. Used when
// switching sessions: leftover documentIds belong to the previous session, so
// keeping them would make polling 404 (falsely marking them failed) or send IDs
// the new session does not own ("attachment ... not found in this session").
const clearPendingUploads = () => {
  uploadedImages.value.forEach(img => URL.revokeObjectURL(img.preview));
  uploadedImages.value = [];
  attachmentUploadRef.value?.clear();
  uploadedAttachments.value = [];
  // 任务191/A102（P1-C）：换会话时同事/AI 工位指代同样属于上一段对话。
  peopleMentions.value = [];
}

const steerShortcutLabel = /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘ Enter' : 'Alt+Enter';
const firstQueuedSteer = computed(() => props.queuedSteers.find(item =>
  item.delivery === 'after' && !item.pending && !item.promoting && !item.failed));
const injectCurrentInput = () => {
  if (props.composerLocked) return;
  if (!props.isReplying || !props.canSteer) return;
  if (isArchived.value || archiveLoading.value) return;
  if (query.value.trim()) void createSession(query.value, 'inject');
  else if (firstQueuedSteer.value) emit('promote-steer', firstQueuedSteer.value.steer_id);
};

const onKeydown = (val: string, event: { e: KeyboardEvent }) => {
  if (isComposing.value || event.e.isComposing || event.e.keyCode === 229) return;

  // 任务154/A80：`/` 模板面板打开时接管方向键/回车/Tab/Esc，
  // 否则回车会把 `/周报` 直接发出去，而不是选中模板。
  if (showSlash.value) {
    if (event.e.keyCode === 38) { // Up
      event.e.preventDefault();
      moveSlash(-1);
      return;
    }
    if (event.e.keyCode === 40) { // Down
      event.e.preventDefault();
      moveSlash(1);
      return;
    }
    if ((event.e.keyCode === 13 && !event.e.shiftKey) || (event.e.keyCode === 9 && !event.e.shiftKey)) { // Enter/Tab
      event.e.preventDefault();
      const picked = slashFiltered.value[slashActiveIndex.value];
      if (picked) {
        onSlashSelect(picked);
      }
      return;
    }
    if (event.e.keyCode === 27) { // Esc
      event.e.preventDefault();
      closeSlash();
      return;
    }
  }

  if (showMention.value) {
    if (event.e.keyCode === 38) { // Up
      event.e.preventDefault();
      mentionSelectorRef.value?.moveActive(-1);
      return;
    }
    if (event.e.keyCode === 40) { // Down
      event.e.preventDefault();
      mentionSelectorRef.value?.moveActive(1);
      return;
    }
    if (event.e.keyCode === 13) { // Enter
      event.e.preventDefault();
      mentionSelectorRef.value?.confirmActive();
      return;
    }
    if (event.e.keyCode === 9 && !event.e.shiftKey) { // Tab
      if (mentionSelectorRef.value?.enterActiveGroup()) event.e.preventDefault();
      return;
    }
    if (event.e.keyCode === 27) { // Esc
      if (mentionSelectorRef.value?.leaveGroup()) {
        return;
      }
      showMention.value = false;
      return;
    }
  }

  // 退格键：当输入框为空且有选中项时，删除最后一个选中项
  if (event.e.keyCode === 8) { // Backspace
    const textarea = getTextareaEl();
    if (textarea && textarea.selectionStart === 0 && textarea.selectionEnd === 0 && query.value === '') {
      const items = allSelectedItems.value;
      if (items.length > 0) {
        event.e.preventDefault();
        const lastItem = items[items.length - 1];
        removeSelectedItem(lastItem);
        return;
      }
    }
  }

  const delivery = chatSubmitShortcut(event.e, props.isReplying && props.canSteer);
  if (delivery) {
    event.e.preventDefault();
    if (props.composerLocked) return;
    if (delivery === 'inject' && props.isReplying && props.canSteer) injectCurrentInput();
    else void createSession(val, delivery);
  }
}

const onPaste = (e: ClipboardEvent) => {
  const items = e.clipboardData?.items;
  if (!items) return;
  const imageFiles: File[] = [];
  for (const item of items) {
    if (item.type.startsWith('image/')) {
      const file = item.getAsFile();
      if (file) imageFiles.push(file);
    }
  }
  if (imageFiles.length > 0 && isImageUploadEnabledByAgent.value) {
    e.preventDefault();
    addImageFiles(imageFiles);
  }
};

const onDrop = (e: DragEvent) => {
  e.preventDefault();
  const files = e.dataTransfer?.files;
  if (!files || files.length === 0) return;
  handleDroppedFiles(Array.from(files));
};

const onDragOver = (e: DragEvent) => {
  e.preventDefault();
};

const handleGoToWebSearchSettings = () => {
  uiStore.openSettings('websearch');
  if (route.path !== '/platform/settings') {
    router.push('/platform/settings');
  }
};

const handleGoToWebSearchConfig = () => {
  if (hasAgentConfig.value && selectedAgent.value) {
    handleGoToAgentSettings('websearch');
    return;
  }
  handleGoToWebSearchSettings();
};

const handleGoToAgentSettings = (section?: string) => {
  const agent = selectedAgent.value;
  if (!agent) {
    router.push('/platform/agents');
    return;
  }
  const query: Record<string, string> = { edit: agent.id };
  if (section) {
    query.section = section;
  }
  router.push({ path: '/platform/agents', query });
};

const formatAgentNotReadyReasons = (
  reasonKeys: AgentNotReadyReasonKey[],
  isBuiltin: boolean,
): string[] => {
  return reasonKeys.map((key) => {
    if (key === 'summary_model') {
      return isBuiltin
        ? t('input.agentMissingSummaryModel')
        : t('input.customAgentMissingSummaryModel');
    }
    if (key === 'rerank_model') {
      return isBuiltin
        ? t('input.agentMissingRerankModel')
        : t('input.customAgentMissingRerankModel');
    }
    return t('input.agentMissingAllowedTools');
  });
};

const collectAgentNotReadyReasons = (
  agent: CustomAgent,
  isAgentMode: boolean,
  sourceTenantId?: string,
): { keys: AgentNotReadyReasonKey[]; labels: string[] } => {
  const isSharedAgent = !!sourceTenantId;
  const keys = getAgentNotReadyReasonKeys(agent.config, allModels.value, {
    isAgentMode,
    isSharedAgent,
    isBuiltinAgent: agent.is_builtin === true,
  });
  return {
    keys,
    labels: formatAgentNotReadyReasons(keys, agent.is_builtin),
  };
};

const goToAgentEditor = (
  agent: CustomAgent,
  section = 'model',
  highlight?: AgentNotReadyReasonKey,
  sourceTenantId?: string,
) => {
  router.push({
    path: '/platform/agents',
    query: {
      edit: agent.id,
      section,
      ...(highlight ? { highlight } : {}),
      ...(sourceTenantId ? { sourceTenantId } : {}),
    },
  });
};

// 显示智能体未就绪的消息（统一处理内置和自定义智能体）
const showAgentNotReadyMessage = (
  agent: CustomAgent,
  reasons: string[],
  reasonKeys?: AgentNotReadyReasonKey[],
  sourceTenantId?: string,
) => {
  const reasonsText = formatLocalizedList(reasons, locale.value)
  const isRemoteShared = !canLocallyConfigureAgent(sourceTenantId)

  const messageContent = h('div', { style: 'display: flex; flex-direction: column; gap: 8px; max-width: 320px;' }, [
    h(
      'span',
      { style: 'color: var(--td-text-color-primary); line-height: 1.5;' },
      isRemoteShared
        ? t('input.sharedAgentNotReadyDetail', { agentName: agent.name, reasons: reasonsText })
        : t('input.agentNotReadyDetail', { agentName: agent.name, reasons: reasonsText }),
    ),
    ...(isRemoteShared ? [] : [
      h('a', {
        href: '#',
        onClick: (e: Event) => {
          e.preventDefault();
          const section = resolveAgentNotReadySection(reasonKeys || ['summary_model'])
          const highlight = resolveAgentNotReadyHighlight(reasonKeys || ['summary_model'])
          goToAgentEditor(agent, section, highlight, sourceTenantId);
        },
        style: 'color: var(--td-brand-color); text-decoration: none; font-weight: 500; cursor: pointer; align-self: flex-start;',
        onMouseenter: (e: Event) => {
          (e.target as HTMLElement).style.textDecoration = 'underline';
        },
        onMouseleave: (e: Event) => {
          (e.target as HTMLElement).style.textDecoration = 'none';
        }
      }, t('input.goToAgentEditor')),
    ]),
  ]);

  MessagePlugin.warning({
    content: () => messageContent,
    duration: 5000
  });
}

const toggleWebSearch = () => {
  // 互斥：虽然不是弹出层，但操作时关闭其他弹出层体验更好
  showMention.value = false;
  showAgentModeSelector.value = false;

  // 如果智能体禁用了网络搜索，不允许开启
  if (isWebSearchDisabledByAgent.value) {
    MessagePlugin.warning(t('input.webSearchDisabledByAgent'));
    return;
  }

  if (!isWebSearchConfigured.value) {
    const messageContent = h('div', { style: 'display: flex; flex-direction: column; gap: 6px; max-width: 280px;' }, [
      h('span', { style: 'color: var(--td-text-color-primary); line-height: 1.5;' }, t('input.messages.webSearchNotConfigured')),
      h('a', {
        href: '#',
        onClick: (e: Event) => {
          e.preventDefault();
          handleGoToWebSearchConfig();
        },
        style: 'color: var(--td-brand-color); text-decoration: none; font-weight: 500; cursor: pointer; align-self: flex-start;',
        onMouseenter: (e: Event) => {
          (e.target as HTMLElement).style.textDecoration = 'underline';
        },
        onMouseleave: (e: Event) => {
          (e.target as HTMLElement).style.textDecoration = 'none';
        }
      }, t('input.goToAgentSettings'))
    ]);
    MessagePlugin.warning({
      content: () => messageContent,
      duration: 5000
    });
    return;
  }

  const currentValue = settingsStore.isWebSearchEnabled;
  const newValue = !currentValue;
  settingsStore.toggleWebSearch(newValue);
  MessagePlugin.success(newValue ? t('input.messages.webSearchEnabled') : t('input.messages.webSearchDisabled'));
};

const toggleKbSelector = () => {
  showKbSelector.value = !showKbSelector.value;
}

const removeKb = (kbId: string) => {
  settingsStore.removeKnowledgeBase(kbId);
}

const handleStop = async () => {
  if (!props.sessionId) {
    MessagePlugin.warning(t('input.messages.sessionMissing'));
    return;
  }

  if (!props.assistantMessageId) {
    console.error('[Stop] Assistant message ID is empty');
    MessagePlugin.warning(t('input.messages.messageMissing'));
    return;
  }

  console.log('[Stop] Stopping generation for message:', props.assistantMessageId);

  emit('stop-generation');

  try {
    await stopSession(props.sessionId, props.assistantMessageId);
    emit('stop-confirmed');
    MessagePlugin.success(t('input.messages.stopSuccess'));
  } catch (error) {
    console.error('Failed to stop session:', error);
    emit('stop-failed');
    MessagePlugin.error(t('input.messages.stopFailed'));
  }
}

onBeforeRouteUpdate((to, from, next) => {
  // The route belongs to the page behind an embedded assistant. Its draft
  // and uploads belong to the assistant session, which the host manages.
  if (!props.embeddedMode) {
    closeSlash()
    clearvalue()
    clearPendingUploads()
  }
  next()
})

defineExpose({
  focusInput,
  // 任务147/A73①：对话使用端已无选模，宿主/父页面取到的模型恒为空串，
  // 由服务端按默认链解析（sentinel 不再参与任何能力判断）。
  getComposerModelId: () => '',
  triggerSend(text: string, options: SendMessageOptions = {}) {
    if (!text.trim()) return;
    query.value = text;
    nextTick(() => createSession(text, 'after', options));
  },
  /**
   * Puts text in the composer WITHOUT sending it. Session fork uses this so
   * the user lands on the branch with the original question ready to edit —
   * the whole point of branching at a user message.
   */
  prefill(text: string) {
    query.value = text;
  }
});

</script>
<template>
  <div class="answers-input" :class="{ 'is-embedded': embeddedMode, 'is-compact': compact }" @drop="onDrop" @dragover="onDragOver">
    <section v-if="isArchived" class="session-archive-banner" role="status">
      <div><strong>{{ t('menu.archivedBannerTitle') }}</strong><p>{{ t('menu.archivedBannerDesc') }}</p></div>
      <t-button size="small" :loading="restoringArchive" @click="restoreArchivedSession">
        {{ t('menu.unarchive') }}
      </t-button>
    </section>
    <!-- Hidden file input for image upload -->
    <input ref="imageInputRef" type="file" accept="image/jpeg,image/png,image/gif,image/webp" multiple
      style="display:none" @change="handleImageSelect" />
    <!-- 队列紧贴输入框上方，不参与输入区的焦点高亮 -->
    <div v-if="queuedSteers.length" class="steer-queue" role="list" :aria-label="$t('input.steerQueueWaiting')">
      <div v-for="item in queuedSteers" :key="item.steer_id" class="steer-queue-item" role="listitem">
        <t-tooltip :content="$t('input.steerAfter')">
          <t-icon name="time" class="steer-queue-icon" :aria-label="$t('input.steerAfter')" />
        </t-tooltip>
        <span class="steer-queue-text" :title="item.content">{{ item.content }}</span>
        <div class="steer-queue-actions">
          <t-tooltip v-if="item.failed" :content="$t('input.steerRetry')">
            <button type="button" class="steer-queue-action" :aria-label="$t('input.steerRetry')" :disabled="isArchived || archiveLoading" @click="emit('retry-steer', item.steer_id)"><t-icon name="refresh" /></button>
          </t-tooltip>
          <t-icon v-else-if="item.pending" name="loading" class="steer-sending" :aria-label="$t('common.loading')" />
          <t-tooltip v-else :content="`${$t('input.steerQueueSendNow')}${item.steer_id === firstQueuedSteer?.steer_id ? ` · ${steerShortcutLabel}` : ''}`">
            <button type="button" class="steer-queue-action"
              :aria-label="$t('input.steerQueueSendNow')" :disabled="item.promoting || item.pending || isArchived || archiveLoading"
              @click="emit('promote-steer', item.steer_id)"><t-icon name="arrow-up" /></button>
          </t-tooltip>
          <t-tooltip :content="$t('common.remove')">
            <button type="button" class="steer-queue-action steer-queue-remove"
              :aria-label="$t('common.remove')" :disabled="item.promoting || item.pending || isArchived || archiveLoading"
              @click="emit('remove-steer', item.steer_id)"><t-icon name="close" /></button>
          </t-tooltip>
        </div>
      </div>
    </div>
    <div ref="richInputContainerRef" class="rich-input-container" data-guide="chat-input">
      <!-- 图片预览区域 -->
      <div v-if="uploadedImages.length > 0" class="image-preview-bar">
        <div v-for="(img, idx) in uploadedImages" :key="idx" class="image-preview-item">
          <img :src="img.preview" class="image-preview-thumb" />
          <span class="image-preview-remove" @click="removeImage(idx)">×</span>
        </div>
      </div>

      <!-- 附件列表区域 (由 AttachmentUpload 组件渲染) -->
      <AttachmentUpload ref="attachmentUploadRef" :max-files="5"
        :session-id="sessionId" :agent-id="selectedAgentId"
        :agent-source-tenant-id="settingsStore.selectedAgentSourceTenantId ?? undefined"
        @update:files="uploadedAttachments = $event" />

      <!-- 选中的知识库和文件标签（显示在输入框内顶部） -->
      <div v-if="$slots.chips || (!embeddedMode && allSelectedItems.length > 0)" class="selected-tags-inline">
        <slot name="chips" />
        <span v-for="item in (embeddedMode ? [] : allSelectedItems)" :key="`${item.type}:${item.id}`" class="mention-chip" :class="[
          getMentionChipClass(item),
          { 'mention-chip--agent': item.isAgentConfigured }
        ]">
          <span class="mention-chip__icon-wrap" :class="{ 'has-org': item.org_name }">
            <span class="mention-chip__icon">
              <t-icon v-if="item.type === 'kb'" :name="item.kbType === 'faq' ? 'chat-bubble-help' : 'folder'" />
              <t-icon v-else :name="getMentionIcon(item)" />
            </span>
            <span v-if="item.org_name" class="mention-chip__org-badge">
              <img :src="getImgSrc(item.type === 'file' ? 'organization-grey.svg' : 'organization-green.svg')"
                class="mention-chip__org-img" alt="" aria-hidden="true" />
            </span>
          </span>
          <span class="mention-chip__name" :title="item.name">{{ item.name }}</span>
          <span class="mention-chip__remove" @click.stop="removeSelectedItem(item)"
            :aria-label="$t('common.remove')">×</span>
        </span>
      </div>

      <!-- 实际输入框 -->
      <t-textarea ref="textareaRef" v-model="query" :placeholder="isArchived ? t('menu.archivedInputPlaceholder') : t('input.placeholder')" :disabled="isArchived || archiveLoading" name="description" :autosize="true"
        @keydown="onKeydown" @input="onInput" @compositionstart="onCompositionStart" @compositionend="onCompositionEnd"
        @paste="onPaste" />

      <!-- 控制栏按文档流排列，换行时自动撑开容器 -->
      <div class="control-bar" :class="{ 'is-embedded': embeddedMode }">
        <!-- 左侧控制按钮 -->
        <div class="control-left">
          <!-- 嵌入时宿主已定好 agent/KB，只保留模型选择 -->
          <template v-if="!embeddedMode">
          <!-- Agent 模式切换按钮 -->
          <div ref="agentModeButtonRef" class="control-btn agent-mode-btn" :class="{
            'is-normal': !isCustomAgent && !isAgentEnabled,
            'is-agent': !isCustomAgent && isAgentEnabled,
            'is-custom': isCustomAgent
          }" @click.stop="toggleAgentModeSelector">
            <span class="agent-mode-text">
              {{ selectedAgent.name || (isAgentEnabled ? $t('input.agentMode') : $t('input.normalMode')) }}
            </span>
            <svg width="12" height="12" viewBox="0 0 12 12" fill="currentColor" class="dropdown-arrow"
              :class="{ 'rotate': showAgentModeSelector }">
              <path d="M2.5 4.5L6 8L9.5 4.5H2.5Z" />
            </svg>
          </div>

          <!-- Agent 选择器下拉菜单 -->
          <AgentSelector :visible="showAgentModeSelector" :anchorEl="agentModeButtonRef"
            :currentAgentId="selectedAgentId" :agents="enabledAgents" :all-models="allModels"
            @close="closeAgentModeSelector" @select="handleSelectAgent" @not-ready="handleAgentNotReady" />

          <HostApprovalModeSelect v-if="hostApprovalModeVisible && sessionId" :session-id="sessionId" />

          <t-tooltip v-if="settingsStore.isAgentStreamMode" placement="top" theme="light"
            :popupProps="{ overlayClassName: 'input-field-tooltip' }">
            <template #content>
              <div v-if="!browserConnection.knownOffline" class="browser-source-tooltip">
                <strong>{{ $t('localBrowser.local') }}</strong>
                <span>{{ $t('localBrowser.sourceHint') }}</span>
              </div>
              <div v-else class="tooltip-with-link">
                <span>{{ $t(browserSourceUnavailableHint) }}</span>
                <a href="#" @click.prevent="openBrowserConnectionSettings">{{ $t('localBrowser.openSettings') }}</a>
              </div>
            </template>
            <button type="button" class="control-btn browser-source-btn"
              :class="{
                active: settingsStore.isLocalBrowserEnabled && browserConnection.online,
                disabled: browserConnection.knownOffline,
              }"
              :aria-pressed="settingsStore.isLocalBrowserEnabled && browserConnection.online"
              :aria-disabled="browserConnection.knownOffline"
              :aria-label="$t('localBrowser.local')"
              @click.stop="toggleBrowserSource">
              <BrowserIcon class="control-icon" />
            </button>
          </t-tooltip>

          <!-- WebSearch 开关按钮（智能体未启用时不显示） -->
          <t-tooltip v-if="showWebSearchButton" placement="top" theme="light"
            :popupProps="{ overlayClassName: 'input-field-tooltip' }">
            <template #content>
              <span v-if="isWebSearchConfigured">{{ isWebSearchEnabled ? $t('input.webSearch.toggleOff') :
                $t('input.webSearch.toggleOn') }}</span>
              <div v-else class="tooltip-with-link">
                <span>{{ $t('input.webSearch.notConfigured') }}</span>
                <a href="#" @click.prevent="handleGoToWebSearchConfig">{{ $t('input.goToAgentSettings') }}</a>
              </div>
            </template>
            <div class="control-btn websearch-btn" :class="{
              'active': isWebSearchEnabled && isWebSearchConfigured,
              'disabled': !isWebSearchConfigured
            }" @click.stop="toggleWebSearch">
              <svg width="18" height="18" viewBox="0 0 18 18" fill="none" xmlns="http://www.w3.org/2000/svg"
                class="control-icon websearch-icon" :class="{ 'active': isWebSearchEnabled && isWebSearchConfigured }">
                <circle cx="9" cy="9" r="7" stroke="currentColor" stroke-width="1.2" fill="none" />
                <path d="M 9 2 A 3.5 7 0 0 0 9 16" stroke="currentColor" stroke-width="1.2" fill="none" />
                <path d="M 9 2 A 3.5 7 0 0 1 9 16" stroke="currentColor" stroke-width="1.2" fill="none" />
                <line x1="2.94" y1="5.5" x2="15.06" y2="5.5" stroke="currentColor" stroke-width="1.2"
                  stroke-linecap="round" />
                <line x1="2.94" y1="12.5" x2="15.06" y2="12.5" stroke="currentColor" stroke-width="1.2"
                  stroke-linecap="round" />
              </svg>
            </div>
          </t-tooltip>

          <!-- 图片上传按钮（智能体未启用时不显示） -->
          <t-tooltip v-if="showImageUploadButton" placement="top" theme="light"
            :popupProps="{ overlayClassName: 'input-field-tooltip' }">
            <template #content>
              <span>{{ $t('chat.imageUploadTooltip') }}</span>
            </template>
            <div class="control-btn image-upload-btn" :class="{
              'active': uploadedImages.length > 0
            }" @click.stop="triggerImageUpload()">
              <svg width="18" height="18" viewBox="0 0 1024 1024" fill="currentColor" class="control-icon">
                <path
                  d="M896 128H128c-35.3 0-64 28.7-64 64v640c0 35.3 28.7 64 64 64h768c35.3 0 64-28.7 64-64V192c0-35.3-28.7-64-64-64zM128 832V192h768l0.1 640H128z" />
                <path d="M352 448a96 96 0 1 0 0-192 96 96 0 0 0 0 192z" />
                <path d="M128 768l224-288 160 160 192-256L896 640v128H128z" />
              </svg>
              <span v-if="uploadedImages.length > 0" class="image-count">{{ uploadedImages.length }}</span>
            </div>
          </t-tooltip>

          <!-- 附件上传按钮 -->
          <t-tooltip placement="top" theme="light" :popupProps="{ overlayClassName: 'input-field-tooltip' }">
            <template #content>
              <span>{{ uploadedAttachments.length > 0 ? $t('chat.attachmentWithCount', {
                count: uploadedAttachments.length
              }) : $t('chat.attachmentUploadTooltip') }}</span>
            </template>
            <div class="control-btn attachment-upload-btn" :class="{ 'active': uploadedAttachments.length > 0 }"
              @click.stop="attachmentUploadRef?.triggerFileSelect()">
              <!-- 回形针图标 -->
              <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"
                stroke-linecap="round" stroke-linejoin="round" class="control-icon">
                <path
                  d="M21.44 11.05l-9.19 9.19a6 6 0 0 1-8.49-8.49l9.19-9.19a4 4 0 0 1 5.66 5.66l-9.2 9.19a2 2 0 0 1-2.83-2.83l8.49-8.48" />
              </svg>
              <span v-if="uploadedAttachments.length > 0" class="attachment-count">{{ uploadedAttachments.length
              }}</span>
            </div>
          </t-tooltip>

          <!-- 语音输入按钮（智能体启用音频上传并配置 ASR 模型时显示）：按住说话 -->
          <t-tooltip v-if="showVoiceButton" placement="top" theme="light"
            :popupProps="{ overlayClassName: 'input-field-tooltip' }">
            <template #content>
              <span v-if="voiceState === 'preparing'">{{ $t('input.voicePreparing') }}</span>
              <span v-else-if="voiceState === 'recording'">{{ $t('input.voiceRecording') }}</span>
              <span v-else-if="voiceState === 'transcribing'">{{ $t('input.voiceTranscribing') }}</span>
              <span v-else>{{ $t('input.voiceTooltip', { shortcut: voiceHotkeyText }) }}</span>
            </template>
            <button type="button" class="control-btn voice-input-btn" :class="{
              'is-preparing': voiceState === 'preparing',
              'is-recording': voiceState === 'recording',
              'is-transcribing': voiceState === 'transcribing',
            }" :aria-label="$t('input.voiceTooltip', { shortcut: voiceHotkeyText })"
              :aria-pressed="voiceState === 'preparing' || voiceState === 'recording'" :disabled="voiceState === 'transcribing'"
              @click.stop @pointerdown="onVoiceButtonPointerDown" @pointerup="onVoiceButtonPointerUp"
              @pointercancel="onVoiceButtonPointerUp" @lostpointercapture="onVoiceButtonPointerUp">
              <t-loading v-if="voiceState === 'transcribing'" size="14px" />
              <svg v-else width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor"
                stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" class="control-icon">
                <rect x="9" y="3" width="6" height="11" rx="3" />
                <path d="M5 11a7 7 0 0 0 14 0" />
                <path d="M12 18v3" />
              </svg>
              <span v-if="voiceState === 'recording'" class="voice-elapsed">{{ voiceElapsedText }}</span>
            </button>
          </t-tooltip>

          <!-- @ 知识库/文件选择按钮 -->
          <t-tooltip placement="top" theme="light" :popupProps="{ overlayClassName: 'input-field-tooltip' }">
            <template #content>
              <div v-if="isMentionDisabled && isKnowledgeBaseDisabledByAgent" class="tooltip-with-link">
                <span>{{ $t('input.kbDisabledByAgent') }}</span>
                <a href="#" @click.prevent="handleGoToAgentSettings('knowledge')">{{ $t('input.goToAgentSettings')
                }}</a>
              </div>
              <span v-else>{{ allSelectedItems.length > 0 ? $t('input.knowledgeBaseWithCount', {
                count:
                  allSelectedItems.length
              }) : $t('input.knowledgeBase') }}</span>
            </template>
            <div ref="atButtonRef" class="control-btn kb-btn" data-guide="chat-kb-mention" :class="{
              'active': allSelectedItems.length > 0,
              'disabled': isMentionDisabled
            }" @click.stop @mousedown.prevent="triggerMention">
              <svg width="18" height="18" viewBox="0 0 20 20" fill="none" xmlns="http://www.w3.org/2000/svg"
                class="control-icon at-icon">
                <circle cx="10" cy="10" r="3.5" stroke="currentColor" stroke-width="1.8" />
                <path
                  d="M13.5 10V11.5C13.5 12.163 13.7634 12.7989 14.2322 13.2678C14.7011 13.7366 15.337 14 16 14C16.663 14 17.2989 13.7366 17.7678 13.2678C18.2366 12.7989 18.5 12.163 18.5 11.5V10C18.5 7.74566 17.6045 5.58365 16.0104 3.98959C14.4163 2.39553 12.2543 1.5 10 1.5C7.74566 1.5 5.58365 2.39553 3.98959 3.98959C2.39553 5.58365 1.5 7.74566 1.5 10C1.5 12.2543 2.39553 14.4163 3.98959 16.0104C5.58365 17.6045 7.74566 18.5 10 18.5H12"
                  stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" />
              </svg>
            </div>
          </t-tooltip>
          <slot name="background-work" />
          </template>
          <slot v-if="embeddedMode" name="background-work" />

          <slot name="controls" />

          <!--
            任务147/A73①（设计 D1/D3）：对话使用端全员去选模。
            原先这里渲染 .model-display（模型名 + 上下文窗口 + 下拉）与
            「+ 添加模型」弹层；现在一律移除，只保留自解释的「深度思考 · 状态」
            控件。模型由服务端按默认链解析，公司管理员改用
            「设置 → 模型管理 → 调试抽屉」验证单个渠道。
          -->
          <!--
            任务150/A76 改动 G：弹层方向必须可配。
            新对话页（creatChat）的输入框在页面垂直居中、欢迎大标题紧贴其上方，
            原先固定的 top-right 会让菜单向上展开压住「Hi，我是风帆…」。
            默认仍是 top-right（普通会话页输入框贴底，向上展开才不会被裁），
            新对话页传 bottom-start 向下展开。

            任务150 复验修正：只传 placement 不够。@popperjs 默认启用 flip
            modifier，新对话页输入框在下半页、下方空间不足时它会**自动翻回上方**，
            于是传参正确却被翻转抵消（首轮真机未复现是因为那个视口刚好够高）。
            这里显式关掉 flip，让布局方向由页面决定：菜单要么按指定方向展开，
            要么允许溢出容器（preventOverflow 仍兜住视口边界）。
          -->
          <t-popup v-if="reasoningLevels.length > 0" v-model:visible="showReasoningSelector"
            trigger="click" :placement="reasoningMenuPlacement" :disabled="composerLocked"
            :popper-options="reasoningPopperOptions"
            :overlay-inner-style="{ padding: '4px', borderRadius: 'var(--app-radius-lg)' }"
            @visible-change="handleReasoningVisibleChange">
            <button type="button" class="model-selector-trigger reasoning-effort-trigger"
              :disabled="composerLocked" :class="{ disabled: composerLocked }"
              :aria-label="reasoningTriggerAriaLabel" :title="reasoningTriggerTooltip"
              aria-haspopup="menu" :aria-expanded="showReasoningSelector"
              @keydown.esc="showReasoningSelector = false">
              <t-icon name="gesture-pray" size="14px" class="reasoning-effort-icon" />
              <span class="model-selector-name">{{ reasoningTriggerLabel }}</span>
              <svg width="12" height="12" viewBox="0 0 12 12" fill="currentColor" class="model-dropdown-arrow"
                :class="{ rotate: showReasoningSelector }">
                <path d="M2.5 4.5L6 8L9.5 4.5H2.5Z" />
              </svg>
            </button>
            <template #content>
              <div class="reasoning-effort-menu" role="menu" :aria-label="$t('input.reasoningEffort')"
                @keydown.esc="showReasoningSelector = false">
                <div class="reasoning-effort-title" role="presentation">{{ $t('input.reasoningEffort') }}</div>
                <button v-for="level in reasoningLevels" :key="level" type="button" role="menuitemradio"
                  class="reasoning-effort-option" :class="{ selected: level === displayedReasoningLevel }"
                  :aria-checked="level === displayedReasoningLevel" @click="selectReasoningLevel(level)">
                  <span>{{ $t(levelLabelKey(level)) }}</span>
                  <t-icon v-if="level === displayedReasoningLevel" name="check" size="14px" />
                </button>
                <div v-if="reasoningAlwaysOn" class="reasoning-effort-note" role="presentation">
                  {{ $t('input.reasoningAlwaysOnHint') }}
                </div>
              </div>
            </template>
          </t-popup>
        </div>

        <!-- 右侧控制：回复中且输入为空是停止，一旦输入新内容同一位置变成发送 -->
        <div class="control-right">
          <t-tooltip v-if="isReplying && (!canSteer || !query.trim())" :content="$t('input.stopGeneration')" placement="top">
            <button type="button" @click="handleStop" class="control-btn stop-btn" :aria-label="$t('input.stopGeneration')">
              <t-icon name="stop" />
            </button>
          </t-tooltip>
          <t-tooltip v-else :content="`${isReplying && canSteer ? $t('input.steerAfter') : $t('input.send')} · Enter`">
            <button type="button" @click="createSession(query)" class="control-btn send-btn" data-guide="chat-send"
              :disabled="!query.trim() || composerLocked || isArchived || archiveLoading" :class="{ 'disabled': !query.trim() || composerLocked || isArchived || archiveLoading }"
              :aria-label="isReplying && canSteer ? $t('input.steerAfter') : $t('input.send')">
              <t-icon name="arrow-up" />
            </button>
          </t-tooltip>
        </div>
      </div>
    </div>

    <!-- Mention Selector -->
    <Teleport to="body">
      <MentionSelector ref="mentionSelectorRef" :visible="showMention" :style="mentionStyle" :items="mentionItems" :hasMore="mentionHasMore"
        :loading="mentionLoading" :emptyHint="mentionEmptyHint" :query="mentionQuery" :searchable="isMentionTriggeredByButton"
        :group-counts="mentionGroupCounts" v-model:activeIndex="mentionActiveIndex"
        :browser-knowledge-bases="mentionBrowserKbs" :browser-context="mentionBrowserContext"
        :browser-file-types="agentSupportedFileTypes" :browser-selected-ids="selectedFileIds"
        :browser-whole-kb-ids="settingsStore.getSelectedKnowledgeBases()" :browser-tag-kb-ids="selectedTags.map(tag => tag.kbId)"
        @update:query="onMentionSearchInput" @close="closeMentionFromPopup" @focus-input="getTextareaEl()?.focus()"
        @select="onMentionSelect" @loadMore="loadMoreMentionItems" />
    </Teleport>

    <!-- 任务154/A80：`/` 提示词模板选择器 + {{变量}} 填空小窗 -->
    <Teleport to="body">
      <SlashTemplateSelector
        :visible="showSlash"
        :style="slashStyle"
        :items="slashTemplateFiltered"
        :query="slashQuery"
        :active-index="slashActiveIndex"
        :active-id="slashActiveId"
        @select="onSlashSelect"
        @hover="(id) => { const i = slashFiltered.findIndex(t => t.id === id); if (i >= 0) slashActiveIndex = i; }"
      />
      <SlashVariableFillDialog
        v-model:visible="slashFillVisible"
        :template="slashFillTemplate"
        @apply="onSlashFillApply"
      />
    </Teleport>

    <!-- 知识库选择下拉（使用 Teleport 传送到 body，避免父容器定位影响） -->
    <Teleport to="body">
      <KnowledgeBaseSelector v-model:visible="showKbSelector" :anchorEl="atButtonRef" @close="showKbSelector = false" />
    </Teleport>
  </div>
</template>
<script lang="ts">
import organizationGreyIcon from '@/assets/img/organization-grey.svg';
import organizationGreenIcon from '@/assets/img/organization-green.svg';

const ORG_ICONS: Record<string, string> = {
  'organization-grey.svg': organizationGreyIcon,
  'organization-green.svg': organizationGreenIcon,
};

const getImgSrc = (url: string) => ORG_ICONS[url] || '';
</script>
<style scoped lang="less">
.session-archive-banner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 10px;
  padding: 12px;
  border: 1px solid var(--td-warning-color);
  border-radius: var(--app-radius-md);
  background: var(--td-warning-color-light);
  color: var(--td-text-color-primary);
  p { margin: 4px 0 0; font-size: 12px; }
  button { flex-shrink: 0; }
}

@import './css/chat-resource-chips.less';

.answers-input {
  position: absolute;
  z-index: 99;
  bottom: 60px;
  left: 50%;
  transform: translateX(-50%);
  width: 100%;
  display: flex;
  flex-direction: column;
  align-items: center;

  &.is-embedded {
    position: relative;
    bottom: auto;
    left: auto;
    transform: none;
    z-index: auto;

    .rich-input-container,
    .steer-queue {
      max-width: 100%;
    }
  }
}

.steer-queue {
  width: calc(100% - 24px);
  max-width: 936px;
  box-sizing: border-box;
  max-height: 140px;
  overflow-y: auto;
  background: var(--td-bg-color-secondarycontainer);
  border: 1px solid var(--td-component-stroke);
  border-bottom: 0;
  border-radius: var(--app-radius-lg) 10px 0 0;
}

.steer-queue-item {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 4px 12px;
}

.steer-queue-item + .steer-queue-item {
  border-top: 1px solid var(--td-component-stroke);
}

.steer-queue-text {
  flex: 1;
  min-width: 0;
  font-size: var(--app-text-md);
  line-height: 1.5;
  color: var(--td-text-color-primary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.steer-queue-actions {
  display: flex;
  align-items: center;
  flex-shrink: 0;
  gap: 4px;
}

.steer-queue-icon {
  flex-shrink: 0;
  font-size: var(--app-text-base);
  color: var(--td-text-color-secondary);
}

.steer-queue-action {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 26px;
  height: 26px;
  padding: 0;
  border: 0;
  border-radius: var(--app-radius-sm);
  background: transparent;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-xl);
  cursor: pointer;
  &:hover:not(:disabled) { background: var(--td-bg-color-secondarycontainer); color: var(--td-text-color-primary); }
  &:disabled { opacity: 0.4; cursor: default; }
}

.steer-sending { animation: wk-spin 1s linear infinite; }
@media (prefers-reduced-motion: reduce) { .steer-sending { animation: none; } }

/* 富文本输入框容器 */
.rich-input-container {
  position: relative;
  width: 100%;
  max-width: 960px;
  background: var(--td-bg-color-container);
  border-radius: var(--app-radius-xl);
  border: 1px solid var(--td-component-stroke);
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.04), 0 8px 16px -4px rgba(0, 0, 0, 0.06);

  &:focus-within {
    border-color: var(--td-brand-color);
  }
}

/* 选中的知识库/文件标签（mention list 已选项） */
.selected-tags-inline {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  padding: 12px 16px 0;
  background: var(--td-bg-color-container);
  border-radius: 11px 11px 0 0;
  /* 与 .rich-input-container 内缘上边圆角一致（12px - 1px 边框） */
}

.rich-input-container:has(.selected-tags-inline) :deep(.t-textarea__inner) {
  padding-top: 8px;
}

.mention-chip {
  .chat-resource-chip-surface();

  display: inline-flex;
  align-items: center;
  gap: 5px;
  min-height: 26px;
  padding: 3px 7px 3px 6px;
  border-radius: var(--td-radius-medium);
  box-sizing: border-box;
  font-size: var(--app-text-sm);
  font-weight: 500;
  cursor: default;
  transition: background var(--app-motion-fast), border-color var(--app-motion-fast);
  line-height: 18px;

  &:hover {
    .chat-resource-chip-hover();
  }
}

.mention-chip__icon-wrap {
  position: relative;
  display: inline-flex;
  width: 16px;
  height: 16px;
  flex: 0 1 auto;
  min-width: 0;
  align-items: center;
  justify-content: center;
}

.mention-chip__icon {
  font-size: var(--app-text-sm);
  display: flex;
  align-items: center;
  justify-content: center;
  color: inherit;
}

.mention-chip__org-badge {
  position: absolute;
  right: -1px;
  bottom: -1px;
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--td-bg-color-secondarycontainer);
  box-shadow: 0 0 0 1px rgba(0, 0, 0, 0.06);
  display: flex;
  align-items: center;
  justify-content: center;
  pointer-events: none;
}

.mention-chip__org-img {
  width: 5px;
  height: 5px;
  object-fit: contain;
}

.mention-chip__name {
  max-width: 100px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: currentColor;
}

.mention-chip__remove {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 14px;
  height: 14px;
  margin-left: 1px;
  border-radius: 50%;
  font-size: var(--app-text-base);
  line-height: 1;
  font-weight: 400;
  cursor: pointer;
  opacity: 0.5;
  transition: opacity var(--app-motion-fast), background var(--app-motion-fast), color var(--app-motion-fast);
  color: currentColor;
  flex-shrink: 0;
}

.mention-chip:hover .mention-chip__remove {
  opacity: 0.85;
}

.mention-chip__remove:hover {
  opacity: 1;
  background: var(--td-bg-color-component);
  color: var(--td-text-color-primary);
}

/* 标签表面保持中性，仅用图标颜色表达资源类型。 */
.mention-chip--kb {
  color: var(--td-text-color-primary);
}

.mention-chip--kb .mention-chip__icon-wrap {
  color: var(--td-brand-color);
}

.mention-chip--faq {
  color: var(--td-text-color-primary);
}

.mention-chip--faq .mention-chip__icon-wrap {
  color: var(--weknora-faq-color, #0052d9);
}

.mention-chip--file {
  color: var(--td-text-color-primary);
}

.mention-chip--file .mention-chip__icon-wrap {
  color: var(--td-text-color-secondary);
}

.mention-chip--tag,
.mention-chip--mcp,
.mention-chip--tool {
  color: var(--td-text-color-primary);
}

/* 任务191/A102（P1-C）：同事 / AI 工位 chip。中性表面 + 图标着色，
   与既有资源 chip 一致；精细视觉留任务 195。 */
.mention-chip--colleague,
.mention-chip--ai_seat {
  color: var(--td-text-color-primary);
}

.mention-chip--colleague .mention-chip__icon-wrap {
  color: var(--td-success-color);
}

.mention-chip--ai_seat .mention-chip__icon-wrap {
  color: var(--td-warning-color);
}

.mention-chip--tag .mention-chip__icon-wrap {
  color: #9f7aea;
}

.mention-chip--mcp .mention-chip__icon-wrap {
  color: #0f766e;
}

.mention-chip--tool .mention-chip__icon-wrap {
  color: #b7791f;
}

/* 智能体预配置：虚线边框区分 */
.mention-chip--agent {
  border-style: dashed;
  border-color: var(--td-component-border);
}

:deep(.t-textarea__inner) {
  width: 100%;
  max-height: 152px !important;
  min-height: var(--composer-input-min-height, 72px) !important;
  resize: none;
  color: var(--td-text-color-primary);
  font-size: var(--app-text-xl);
  font-weight: 400;
  line-height: 24px;
  font-family: var(--app-font-family);
  padding: 12px 16px;
  border-radius: 0 0 12px 12px;
  border: none;
  box-sizing: border-box;
  background: transparent;
  box-shadow: none;

  &:focus {
    border: none;
    box-shadow: none;
  }

  &::placeholder {
    color: var(--td-text-color-placeholder);
    font-family: var(--app-font-family);
    font-size: var(--app-text-xl);
    font-weight: 400;
    line-height: 24px;
  }
}

/* 当没有选中标签时，textarea 样式 */
.rich-input-container:not(:has(.selected-tags-inline)) :deep(.t-textarea__inner) {
  border-radius: var(--app-radius-xl);
  padding-top: 16px;
}

/* 控制栏 */
.control-bar {
  position: relative;
  margin: 0 12px 12px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
  z-index: 10;
  pointer-events: auto;
  padding-top: 8px;

  &.is-embedded {
    justify-content: flex-end;
    flex-wrap: nowrap;

    .control-left {
      flex-wrap: nowrap;
    }

    // Long names shrink before the fixed controls wrap or move.
    .model-selector-trigger {
      min-width: 0;
      max-width: 100%;
    }
  }
}

.answers-input.is-compact {
  --composer-input-min-height: 56px;

  .rich-input-container :deep(.t-textarea__inner) {
    padding: 12px 14px;
  }

  .control-bar {
    margin: 0 12px 8px;
    padding-top: 4px;
  }

  .control-icon {
    width: 16px;
    height: 16px;
  }
}

.control-left {
  display: flex;
  align-items: center;
  gap: 4px;
  flex: 1;
  flex-wrap: wrap;
  min-width: 0;
}

.control-btn {
  border: 0;
  font: inherit;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  padding: 6px 10px;
  border-radius: var(--app-radius-sm);
  color: var(--td-text-color-secondary);
  cursor: pointer;
  transition: background var(--app-motion-instant), color var(--app-motion-instant);
  user-select: none;
  flex-shrink: 0;

  &:hover {
    background: var(--td-bg-color-secondarycontainer-hover);
  }

  &.disabled {
    opacity: 0.5;
    cursor: not-allowed;

    &:hover {
      background: var(--td-bg-color-secondarycontainer);
    }
  }
}

.agent-mode-btn {
  height: 28px;
  padding: 0 8px 0 10px;
  margin-right: 4px;
  box-sizing: border-box;
  min-width: auto;
  font-weight: 500;
  position: relative;
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-secondarycontainer);
}

.agent-icon {
  width: 18px;
  height: 18px;
  flex-shrink: 0;
}

.agent-btn-icon {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
  border-radius: 5px;
  flex-shrink: 0;
  color: var(--td-text-color-secondary);
}

.agent-mode-text {
  font-size: var(--app-text-md);
  color: var(--td-text-color-secondary);
  font-weight: 500;
  white-space: nowrap;
  margin: 0 2px;
}

.control-icon {
  width: 18px;
  height: 18px;
}

.kb-btn {
  height: 28px;
  width: 28px;
  padding: 0;
  min-width: auto;
  position: relative;

  &:hover:not(.disabled):not(.active) {
    color: var(--td-text-color-primary);
  }

  &.active {
    background: var(--td-bg-color-secondarycontainer);
    color: var(--td-brand-color);

    &:hover {
      color: var(--td-brand-color);
      background: var(--td-bg-color-secondarycontainer);
    }
  }

  &.agent-controlled {
    cursor: not-allowed;
    opacity: 0.85;

    &:hover {
      background: var(--td-bg-color-secondarycontainer);
    }

    &.active:hover {
      background: var(--td-bg-color-secondarycontainer);
    }
  }
}

.kb-btn-text {
  font-size: var(--app-text-md);
  color: var(--td-text-color-secondary);
  font-weight: 500;
  white-space: nowrap;
}

.kb-btn.active .kb-btn-text {
  color: var(--td-brand-color);
}

/* Image upload */
.image-upload-btn {
  width: 28px;
  height: 28px;
  padding: 0;
  min-width: auto;
  display: flex;
  align-items: center;
  justify-content: center;
  position: relative;
  color: var(--td-text-color-secondary);

  &:hover {
    background: var(--td-bg-color-secondarycontainer-hover);
    color: var(--td-text-color-primary);
  }

  &.active {
    background: var(--td-bg-color-secondarycontainer);
    color: var(--td-brand-color);
  }

  .image-count {
    position: absolute;
    top: -2px;
    right: -2px;
    background: var(--td-brand-color);
    color: var(--td-text-color-anti);
    font-size: var(--app-text-2xs);
    width: 14px;
    height: 14px;
    border-radius: 50%;
    display: flex;
    align-items: center;
    justify-content: center;
    line-height: 1;
  }
}

/* Voice input (hold to talk) */
.voice-input-btn {
  min-width: 28px;
  height: 28px;
  padding: 0 5px;
  background: transparent;
  color: var(--td-text-color-secondary);
  touch-action: none;

  &:hover {
    background: var(--td-bg-color-secondarycontainer-hover);
    color: var(--td-text-color-primary);
  }

  &.is-preparing {
    background: var(--td-warning-color-light);
    color: var(--td-warning-color);
    cursor: progress;
  }

  &.is-recording {
    background: var(--td-error-color-light);
    color: var(--td-error-color);
    animation: voice-input-pulse 1.2s ease-in-out infinite;
  }

  &.is-transcribing {
    cursor: progress;
  }

  .voice-elapsed {
    font-size: var(--app-text-2xs);
    font-variant-numeric: tabular-nums;
  }
}

@keyframes voice-input-pulse {
  0%, 100% { box-shadow: 0 0 0 0 var(--td-error-color-focus); }
  50% { box-shadow: 0 0 0 4px var(--td-error-color-focus); }
}

@media (prefers-reduced-motion: reduce) {
  .voice-input-btn.is-recording { animation: none; }
}

/* Attachment upload */
.attachment-upload-btn {
  width: 28px;
  height: 28px;
  padding: 0;
  min-width: auto;
  display: flex;
  align-items: center;
  justify-content: center;
  position: relative;
  color: var(--td-text-color-secondary);

  &:hover {
    background: var(--td-bg-color-secondarycontainer-hover);
    color: var(--td-text-color-primary);
  }

  &.active {
    background: var(--td-bg-color-secondarycontainer);
    color: var(--td-brand-color);
  }

  .attachment-count {
    position: absolute;
    top: -2px;
    right: -2px;
    background: var(--td-brand-color);
    color: var(--td-text-color-anti);
    font-size: var(--app-text-2xs);
    width: 14px;
    height: 14px;
    border-radius: 50%;
    display: flex;
    align-items: center;
    justify-content: center;
    line-height: 1;
  }
}

.image-preview-bar {
  display: flex;
  gap: 8px;
  padding: 8px 12px 4px;
  flex-wrap: wrap;
}

.image-preview-item {
  position: relative;
  width: 60px;
  height: 60px;
  border-radius: var(--app-radius-md);
  overflow: hidden;
  border: 1px solid var(--td-border-level-1-color);

  .image-preview-thumb {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }

  .image-preview-remove {
    position: absolute;
    top: 2px;
    right: 2px;
    width: 16px;
    height: 16px;
    background: rgba(0, 0, 0, 0.5);
    color: #fff;
    border-radius: 50%;
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: var(--app-text-sm);
    cursor: pointer;
    line-height: 1;

    &:hover {
      background: rgba(0, 0, 0, 0.7);
    }
  }
}

.browser-source-btn {
  width: 28px;
  height: 28px;
  padding: 0;
  background: transparent;

  &:hover:not(.disabled):not(.active) {
    color: var(--td-text-color-primary);
  }

  &.active {
    color: var(--td-brand-color);
    background: var(--td-bg-color-secondarycontainer);

    &:hover {
      color: var(--td-brand-color);
      background: var(--td-bg-color-secondarycontainer);
    }
  }

  &:focus-visible {
    outline: 2px solid var(--td-brand-color);
    outline-offset: 2px;
  }
}

.browser-source-tooltip {
  display: flex;
  flex-direction: column;
  gap: 4px;
  max-width: 240px;
  line-height: 1.5;

  strong {
    font-weight: 500;
  }
}

.websearch-btn {
  width: 28px;
  height: 28px;
  padding: 0;
  min-width: auto;
  display: flex;
  align-items: center;
  justify-content: center;
  position: relative;

  &.active {
    background: var(--td-bg-color-secondarycontainer);

    .websearch-icon {
      color: var(--td-brand-color);
    }

    &:hover {
      background: var(--td-bg-color-secondarycontainer);
    }
  }

  &:not(.active) {
    .websearch-icon {
      color: var(--td-text-color-secondary);
    }

    &:hover {
      background: var(--td-bg-color-secondarycontainer-hover);

      .websearch-icon {
        color: var(--td-text-color-primary);
      }
    }
  }

  &.agent-controlled {
    cursor: not-allowed;
    opacity: 0.85;

    &:hover {
      background: var(--td-bg-color-secondarycontainer);
    }

    &.active:hover {
      background: var(--td-bg-color-secondarycontainer);
    }
  }
}

:global(.input-field-tooltip) {
  .t-popup__content {
    box-shadow: var(--td-shadow-2);
    border: .5px solid var(--td-component-border);
  }
}

:global(.tooltip-with-link) {
  display: flex;
  flex-direction: column;
  gap: 6px;
  max-width: 220px;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-primary);
}

:global(.tooltip-with-link a) {
  color: var(--td-brand-color);
  font-weight: 500;
  text-decoration: none;
}

:global(.tooltip-with-link a:hover) {
  text-decoration: underline;
}

.websearch-icon {
  width: 18px;
  height: 18px;
}

.dropdown-arrow {
  width: 10px;
  height: 10px;
  margin-left: 2px;
  transition: transform var(--app-motion-instant);

  &.rotate {
    transform: rotate(180deg);
  }
}

.control-right {
  display: flex;
  align-items: center;
  gap: 8px;
}

.stop-btn, .send-btn {
  width: 28px;
  height: 28px;
  padding: 0;
  border-radius: 50%;
  box-sizing: border-box;
  font-size: var(--app-text-xl);
  line-height: 1;

  &:focus-visible {
    outline: 2px solid var(--td-brand-color);
    outline-offset: 2px;
  }
}

.stop-btn, .send-btn {
  background-color: var(--td-brand-color);
  color: #fff;

  &:hover:not(.disabled) {
    background-color: var(--td-brand-color-active);
  }

  &.disabled {
    opacity: 1;
    background-color: var(--td-bg-color-component);
    color: var(--td-text-color-placeholder);

    &:hover {
      background-color: var(--td-bg-color-component);
    }
  }

  img {
    width: 16px;
    height: 16px;
  }
}

/* 模型显示样式 */
.model-selector-trigger.reasoning-effort-trigger {
  flex-shrink: 0;
  min-width: 0;
  background: transparent;
  font: inherit;
}

/* 任务147/A73①：「深度思考 · <状态>」——图标与状态文案同排，语义自解释。 */
.reasoning-effort-icon {
  flex-shrink: 0;
  margin-right: 4px;
  color: var(--td-text-color-placeholder);
}

.reasoning-effort-note {
  padding: 6px 8px 4px;
  margin-top: 2px;
  border-top: .5px solid var(--td-component-stroke);
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-sm);
  line-height: 18px;
  max-width: 220px;
}

.reasoning-effort-menu {
  min-width: 120px;
  display: flex;
  flex-direction: column;
  gap: 2px;
  /* 任务147 真机走查修复：侧边助手（embeddedMode）里弹层的容器背景为透明，
     菜单在浮层内会透出下方面板文字。显式给不透明底色与内边距，两个模式一致。 */
  background: var(--td-bg-color-container);
  border-radius: var(--app-radius-sm);
}

.reasoning-effort-title {
  padding: 6px 8px;
  margin-bottom: 2px;
  border-bottom: .5px solid var(--td-component-stroke);
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
  font-weight: 500;
  line-height: 20px;
}

.reasoning-effort-option {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  min-height: 30px;
  padding: 4px 8px;
  border: 0;
  border-radius: var(--app-radius-sm);
  background: transparent;
  color: var(--td-text-color-secondary);
  font: inherit;
  font-size: var(--app-text-sm);
  line-height: 20px;
  text-align: left;
  cursor: pointer;

  &:hover, &:focus-visible {
    background: var(--td-bg-color-secondarycontainer-hover);
  }

  &.selected {
    background: var(--td-bg-color-secondarycontainer);
    color: var(--td-brand-color);
  }
}

.model-display {
  display: flex;
  align-items: center;
  margin-left: auto;
  flex-shrink: 0;
}

.model-selector-trigger {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 0 8px;
  height: 28px;
  box-sizing: border-box;
  border: 0;
  border-radius: var(--app-radius-sm);
  transition: background var(--app-motion-instant), border-color var(--app-motion-instant);
  cursor: pointer;

  &:hover {
    background: var(--td-bg-color-secondarycontainer-hover);
  }

  &.disabled {
    opacity: 0.5;
    cursor: not-allowed;

    &:hover {
      background: var(--td-bg-color-secondarycontainer);
    }
  }
}

.model-selector-name {
  flex: 1;
  font-size: var(--app-text-sm);
  font-weight: 500;
  color: var(--td-text-color-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.model-selector-ctx {
  flex-shrink: 0;
  font-size: var(--app-text-xs);
  font-variant-numeric: tabular-nums;
  color: var(--td-text-color-placeholder);
  font-weight: 400;

  &.is-default {
    opacity: 0.85;
  }
}

.model-selector-default {
  flex-shrink: 0;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
  font-weight: 400;
}

.model-dropdown-arrow {
  width: 10px;
  height: 10px;
  color: var(--td-text-color-placeholder);
  flex-shrink: 0;
  transition: transform var(--app-motion-instant);

  &.rotate {
    transform: rotate(180deg);
  }
}

.model-selector-trigger.disabled .model-dropdown-arrow {
  color: var(--td-text-color-placeholder);
}

/* Agent 模式选择下拉菜单 */
.agent-mode-selector-overlay {
  position: fixed;
  inset: 0;
  z-index: 9998;
  background: transparent;
  touch-action: none;
}

.agent-mode-selector-dropdown {
  position: fixed !important;
  z-index: 9999;
  background: var(--td-bg-color-container);
  border-radius: var(--app-radius-lg);
  box-shadow: var(--td-shadow-2);
  border: 1px solid var(--td-component-border);
  overflow: hidden;
  padding: 6px 8px;
  min-width: 200px;
  display: flex;
  flex-direction: column;
  margin: 0 !important;
  padding: 0 !important;
  transform: none !important;
}

.agent-mode-option {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 10px;
  cursor: pointer;
  transition: background var(--app-motion-instant);
  border-radius: var(--app-radius-sm);
  position: relative;
  margin: 4px 6px;

  &:hover:not(.disabled) {
    background: var(--td-bg-color-container-hover);
  }

  &.disabled {
    opacity: 0.6;
    cursor: not-allowed;

    &:hover {
      background: transparent;
    }
  }

  &.selected {
    background: var(--td-brand-color-light);

    .agent-mode-option-name {
      color: var(--td-success-color);
      font-weight: 700;
    }
  }
}

.agent-mode-option-main {
  display: flex;
  flex-direction: column;
  gap: 1px;
  flex: 1;
  min-width: 0;
}

.agent-mode-option-name {
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
  line-height: 1.4;
  transition: color var(--app-motion-instant);
}

.agent-mode-option-desc {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
  line-height: 1.3;
}

.check-icon {
  width: 14px;
  height: 14px;
  color: var(--td-success-color);
  flex-shrink: 0;
  margin-left: 6px;
}

.agent-mode-warning {
  display: flex;
  align-items: center;
  margin-left: 6px;

  .warning-icon {
    color: var(--td-warning-color);
    font-size: var(--app-text-base);
  }
}

.agent-mode-footer {
  padding: 6px 10px;
  border-top: 1px solid var(--td-component-border);
  margin-top: 2px;
  background: var(--td-bg-color-secondarycontainer);
}

.agent-mode-link {
  color: var(--td-success-color);
  text-decoration: none;
  font-size: var(--app-text-xs);
  font-weight: 500;
  display: inline-flex;
  align-items: center;
  gap: 3px;
  transition: all var(--app-motion-instant);

  &:hover {
    color: var(--td-brand-color-active);
    text-decoration: underline;
  }
}
</style>
