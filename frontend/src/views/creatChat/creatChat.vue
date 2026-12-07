<template>
    <div class="dialogue-wrap">
        <div class="dialogue-answers">
            <div class="dialogue-title" style="--wails-draggable: drag">
                <span style="--wails-draggable: drag">{{ $t('createChat.title') }}</span>
            </div>
            <!-- 推荐问题 -->
            <div ref="sqContainerRef" class="suggested-questions-container">
                <!-- 骨架屏占位 -->
                <div v-if="sqInitialLoad && suggestedQuestions.length === 0" class="suggested-questions-inner">
                    <div class="suggested-questions-title"><t-skeleton animation="gradient"
                            :row-col="[{ width: '120px', height: '14px' }]" /></div>
                    <div class="suggested-questions-grid">
                        <div v-for="n in 6" :key="'sq-skel-' + n" class="suggested-question-card sq-card-skeleton">
                            <t-skeleton animation="gradient"
                                :row-col="[{ width: '100%', height: '14px', type: 'rect' }]" />
                        </div>
                    </div>
                </div>
                <transition v-else appear name="sq-slide-fade" mode="out-in" @before-leave="onBeforeLeave"
                    @after-leave="onAfterLeave" @enter="onEnter" @after-enter="onQuestionsEntered">
                    <div v-if="suggestedQuestions.length > 0" :key="sqRenderKey" class="suggested-questions-inner">
                        <div class="suggested-questions-title-row">
                            <p class="suggested-questions-caption">
                                <span class="suggested-questions-title">{{ $t('chat.suggestedQuestions') }}</span>
                                <button type="button" class="suggested-questions-refresh" :disabled="sqLoading"
                                    :title="$t('chat.refreshSuggestedQuestions')"
                                    :aria-label="$t('chat.refreshSuggestedQuestions')" @click="fetchSuggestedQuestions(true)">
                                    <t-icon :name="sqLoading ? 'loading' : 'refresh'"
                                        :class="{ 'sq-refresh-spin': sqLoading }" />
                                </button>
                            </p>
                        </div>
                        <div class="suggested-questions-grid">
                            <div v-for="(item, index) in suggestedQuestions" :key="item.question"
                                class="suggested-question-card" :class="{ 'sq-card-visible': sqCardsRevealed }"
                                :style="{ transitionDelay: sqCardsRevealed ? `${index * 50}ms` : '0ms' }"
                                @click="handleSuggestedQuestionClick(item)">
                                <span class="suggested-question-text">{{ item.question }}</span>
                                <span v-if="item.source === 'faq'" class="suggested-question-badge faq">FAQ</span>
                            </div>
                        </div>
                    </div>
                </transition>
            </div>
            <div class="create-chat-composer">
                <div v-if="hostSandboxEnabled" class="project-dir-bar">
                    <button type="button" class="project-dir-bar__btn"
                        :class="{ 'is-bound': !!selectedProjectDir, 'is-picking': pickingProjectDir }"
                        :disabled="pickingProjectDir" :title="selectedProjectDir || $t('createChat.openProject')"
                        @click="openProjectDir">
                        <t-icon :name="pickingProjectDir ? 'loading' : 'folder'" />
                        <span class="project-dir-bar__name">{{
                            selectedProjectDir ? projectDirBasename(selectedProjectDir) : $t('createChat.openProject')
                        }}</span>
                    </button>
                    <button v-if="selectedProjectDir" type="button" class="project-dir-bar__clear"
                        :aria-label="$t('createChat.clearProject')" @click="clearProjectDir">×</button>
                </div>
                <!-- 任务155/A81：员工「我的本月配额」只读状态条（未配置时自动隐藏） -->
                <MyBudgetQuotaBar />
                <!-- 智能结构化引导快选条：与办公室指令舱共享同一套角色自适应填空模板 -->
                <div class="smart-tpl-bar">
                    <div class="smart-tpl-bar__pills">
                        <LocalProjectTriggerButton />
                        <span class="smart-tpl-bar__badge">{{ $t('createChat.quickTemplates') }}</span>
                        <button
                            v-for="tpl in chatTemplates"
                            :key="tpl.key"
                            type="button"
                            class="smart-tpl-bar__pill"
                            :class="{ 'is-active': activeChatTplKey === tpl.key }"
                            @click="toggleChatTemplate(tpl.key)"
                        >
                            {{ tpl.title }}
                        </button>
                    </div>
                    <div v-if="activeChatTpl" class="smart-tpl-bar__panel">
                        <div v-for="slot in activeChatTpl.slots" :key="slot.key" class="smart-tpl-bar__row">
                            <span class="smart-tpl-bar__label">{{ slot.label }}</span>
                            <div class="smart-tpl-bar__opts">
                                <button
                                    v-for="opt in slot.options"
                                    :key="opt"
                                    type="button"
                                    class="smart-tpl-bar__opt"
                                    :class="{ 'is-picked': chatTplSlots[slot.key] === opt }"
                                    @click="chatTplSlots[slot.key] = opt"
                                >
                                    {{ opt }}
                                </button>
                            </div>
                        </div>
                        <div class="smart-tpl-bar__actions">
                            <input
                                v-model="chatTplTopic"
                                type="text"
                                class="smart-tpl-bar__input"
                                :placeholder="activeChatTpl.topicPlaceholder"
                                @keydown.enter.prevent="sendComposedTemplate"
                            />
                            <button type="button" class="smart-tpl-bar__btn" @click="prefillComposedTemplate">
                                {{ $t('createChat.fillToRefine') }}
                            </button>
                            <button type="button" class="smart-tpl-bar__btn is-primary" @click="sendComposedTemplate">
                                {{ $t('createChat.sendImmediately') }}
                            </button>
                        </div>
                    </div>
                </div>
                <!-- 任务150/A76 改动 G：本页输入框垂直居中、欢迎大标题紧贴其上方，
                     「深度思考」菜单若沿用默认的 top-right 会向上压住标题文字，
                     故指定向下展开。普通会话页保持默认（输入框贴底，向上才有空间）。 -->
                <InputField ref="inputFieldRef" reasoning-menu-placement="bottom-start"
                    @send-msg="sendMsg"></InputField>
                <!-- 任务122：企业四大高频场景快捷入口 -->
                <section v-if="enterpriseCards.cards.length" class="enterprise-scenarios"
                    :aria-label="enterpriseCards.sectionTitle">
                    <div class="enterprise-scenarios__header">
                        <span class="enterprise-scenarios__title">{{ enterpriseCards.sectionTitle }}</span>
                        <span class="enterprise-scenarios__hint">{{ enterpriseCards.sectionHint }}</span>
                    </div>
                    <div class="enterprise-scenarios__grid">
                        <button v-for="card in enterpriseCards.cards" :key="card.id" type="button"
                            class="enterprise-scenario-card" @click="selectScenarioCard(card.prompt)">
                            <div class="enterprise-scenario-card__head">
                                <span class="enterprise-scenario-card__emoji" aria-hidden="true">{{ card.emoji }}</span>
                                <span class="enterprise-scenario-card__title">{{ card.title }}</span>
                            </div>
                            <p class="enterprise-scenario-card__desc">{{ card.desc }}</p>
                        </button>
                    </div>
                </section>
            </div>
        </div>
    </div>

    <ContextualGuide tour="chat" :when="showChatContextualGuide" />

    <!-- 知识库编辑器（创建/编辑统一组件） -->
    <KnowledgeBaseEditorModal :visible="uiStore.showKBEditorModal" :mode="uiStore.kbEditorMode"
        :kb-id="uiStore.currentKBId || undefined" :initial-type="uiStore.kbEditorType"
        @update:visible="(val) => val ? null : uiStore.closeKBEditor()" @success="handleKBEditorSuccess" />
</template>
<script setup lang="ts">
import { ref, watch, onMounted, nextTick, computed } from 'vue';
import ContextualGuide from '@/components/ContextualGuide.vue';
import LocalProjectTriggerButton from '@/components/LocalProjectTriggerButton.vue';
import InputField from '@/components/Input-field.vue';
import MyBudgetQuotaBar from '@/components/MyBudgetQuotaBar.vue';
import { createSessions } from "@/api/chat/index";
import { pickHostProjectDir } from '@/utils/desktopProjectDir';
import { projectDirBasename, shouldRenderHostProjectSettings, withOptionalProjectDir } from '@/utils/hostWorkspace';
import { getSuggestedQuestions, BUILTIN_QUICK_ANSWER_ID, BUILTIN_SMART_REASONING_ID } from "@/api/agent/index";
import type { SuggestedQuestion } from "@/api/agent/index";
import { questionOriginFromSuggestion, type SendMessageOptions } from '@/utils/questionOrigin';
import { useMenuStore } from '@/stores/menu';
import { useSettingsStore } from '@/stores/settings';
import { useUIStore } from '@/stores/ui';
import { useDeploymentCapabilitiesStore } from '@/stores/deploymentCapabilities';
import { useRoute, useRouter, onBeforeRouteLeave } from 'vue-router';
import { MessagePlugin } from 'tdesign-vue-next';
import { useI18n } from 'vue-i18n';
import KnowledgeBaseEditorModal from '@/views/knowledge/KnowledgeBaseEditorModal.vue';
import { useKnowledgeBaseCreationNavigation } from '@/hooks/useKnowledgeBaseCreationNavigation';
import { getEnterpriseCopy } from '@/i18n/enterpriseOverrides';
import { useAuthStore } from '@/stores/auth';
// 任务154/A80：首页场景卡改为后台可配，未配置时回退 enterpriseOverrides 的默认 4 卡。
import { listScenarioCards, type ScenarioCard } from '@/api/prompt-template';
import { scenarioCardsVersion } from '@/composables/slashTemplates';
import { useChatCanvasStore } from '@/stores/chatCanvas';
import {
    composeGuidedPrompt,
    visiblePromptTemplates,
    type SmartTemplateKey,
} from '@/utils/assistantSmartGuidance';

const router = useRouter();
const route = useRoute();
const usemenuStore = useMenuStore();
const settingsStore = useSettingsStore();
onBeforeRouteLeave((to) => {
    // The first send carries the draft into its new session; abandoning the
    // composer must not make this a default for the next conversation.
    if (!to.path.startsWith('/platform/chat/') || !usemenuStore.isFirstSession) {
        settingsStore.reasoningEffortOverride = '';
    }
});
const uiStore = useUIStore();
const deploymentCapabilities = useDeploymentCapabilitiesStore();
const { t, locale } = useI18n();
const authStore = useAuthStore();

// ---------------------------------------------------------------------------
// 任务154/A80：首页场景卡改为后台可配。
//
// 回退规则（R2.3 定案）：
//   1. 本部门配了卡 → 用部门的；
//   2. 否则用公司的；
//   3. 都没有（source === 'default'）→ 回退 enterpriseOverrides.ts 的默认 4 卡。
// 后端已把「部门覆盖公司、不合并」的逻辑做在 service 里，前端只认 source。
// 请求失败也走默认 4 卡：首页不能因为一个配置接口挂了就变空白。
// ---------------------------------------------------------------------------
const remoteScenarioCards = ref<ScenarioCard[]>([])
const scenarioCardsLoaded = ref(false)

const activeScenarioTenantId = computed(
    () => authStore?.selectedTenantId ?? authStore?.user?.tenant_id ?? authStore?.tenant?.id ?? null,
)

const loadScenarioCards = async () => {
    const tenantId = activeScenarioTenantId.value
    if (!tenantId) {
        scenarioCardsLoaded.value = true
        return
    }
    try {
        const resp = await listScenarioCards(tenantId)
        remoteScenarioCards.value = resp?.source === 'default' ? [] : (resp?.data ?? [])
    } catch {
        remoteScenarioCards.value = []
    } finally {
        scenarioCardsLoaded.value = true
    }
}

onMounted(() => { void loadScenarioCards() })
watch([activeScenarioTenantId, scenarioCardsVersion], () => { void loadScenarioCards() })

const staticEnterpriseCards = computed(() => getEnterpriseCopy(locale.value).creatChat)

/**
 * enterpriseCards 优先用后台配置的卡，否则回退静态 4 卡。
 * 映射成与静态卡同形的 {id, emoji, title, desc, prompt}，模板不用维护两套。
 */
const enterpriseCards = computed(() => {
    if (!scenarioCardsLoaded.value || remoteScenarioCards.value.length === 0) {
        return staticEnterpriseCards.value
    }
    return {
        sectionTitle: staticEnterpriseCards.value.sectionTitle,
        sectionHint: staticEnterpriseCards.value.sectionHint,
        cards: remoteScenarioCards.value.map((card) => ({
            id: card.id,
            emoji: card.emoji || '💡',
            title: card.title,
            desc: card.description,
            prompt: card.prompt,
        })),
    }
})
const { navigateToKnowledgeBaseList } = useKnowledgeBaseCreationNavigation();

const hostSandboxEnabled = computed(() =>
    shouldRenderHostProjectSettings(deploymentCapabilities.isSupported('settings.sandbox.host')),
);
const selectedProjectDir = ref('');
const pickingProjectDir = ref(false);

const showChatContextualGuide = computed(() => {
    return route.name === 'globalCreatChat' || route.name === 'kbCreatChat';
});

// ===== 推荐问题 =====
const suggestedQuestions = ref<SuggestedQuestion[]>([]);
const sqLoading = ref(true);
// The skeleton reserves space only until the first answer arrives. Later
// refetches keep the current content in place, so the composer below does not
// jump each time the agent or @mention selection changes.
const sqInitialLoad = ref(true);
const sqCardsRevealed = ref(false);
const sqRenderKey = ref(0);
const sqContainerRef = ref<HTMLElement | null>(null);
let suggestedQuestionsFetchId = 0;
let lastSuggestedQuestionsKey = '';
let debounceTimer: ReturnType<typeof setTimeout> | null = null;

const sameSuggestedQuestions = (a: SuggestedQuestion[], b: SuggestedQuestion[]) =>
    a.length === b.length && a.every((item, i) => item.question === b[i].question && item.source === b[i].source);

// --- 高度平滑过渡钩子 ---
const onBeforeLeave = () => {
    const c = sqContainerRef.value;
    if (!c) return;
    c.style.height = c.offsetHeight + 'px';
    c.style.overflow = 'hidden';
};

const onAfterLeave = () => {
    const c = sqContainerRef.value;
    if (!c) return;
    if (suggestedQuestions.value.length === 0) {
        requestAnimationFrame(() => { c.style.height = '0px'; });
        c.addEventListener('transitionend', () => {
            c.style.height = '';
            c.style.overflow = '';
        }, { once: true });
    }
};

const onEnter = (el: Element) => {
    const c = sqContainerRef.value;
    if (!c) return;
    const startHeight = c.offsetHeight;
    c.style.height = 'auto';
    c.style.overflow = 'hidden';
    const targetHeight = c.offsetHeight;
    c.style.height = startHeight + 'px';
    requestAnimationFrame(() => {
        c.style.height = targetHeight + 'px';
    });
};

const onQuestionsEntered = () => {
    const c = sqContainerRef.value;
    if (c) {
        c.style.height = '';
        c.style.overflow = '';
    }
    nextTick(() => { sqCardsRevealed.value = true; });
};

const fetchSuggestedQuestions = async (force = false) => {
    const agentId = settingsStore.selectedAgentId;
    const params = settingsStore.getSuggestedQuestionsParams();
    const requestKey = JSON.stringify([agentId, params]);
    if (!force && requestKey === lastSuggestedQuestionsKey) return;
    lastSuggestedQuestionsKey = requestKey;

    const fetchId = ++suggestedQuestionsFetchId;
    sqLoading.value = true;
    try {
        if (!agentId) {
            suggestedQuestions.value = [];
            return;
        }
        const res = await getSuggestedQuestions(agentId, params);
        if (fetchId === suggestedQuestionsFetchId) {
            const next = res?.data?.questions || [];
            if (!sameSuggestedQuestions(suggestedQuestions.value, next)) {
                sqCardsRevealed.value = false;
                sqRenderKey.value++;
                suggestedQuestions.value = next;
            }
        }
    } catch (err) {
        console.warn('[SuggestedQuestions] Failed to fetch:', err);
        if (fetchId === suggestedQuestionsFetchId) {
            lastSuggestedQuestionsKey = '';
            suggestedQuestions.value = [];
        }
    } finally {
        if (fetchId === suggestedQuestionsFetchId) {
            sqLoading.value = false;
            sqInitialLoad.value = false;
        }
    }
};

// 防抖包装，切换知识库/文件时300ms内不重复请求
const debouncedFetch = () => {
    if (debounceTimer) clearTimeout(debounceTimer);
    debounceTimer = setTimeout(() => { fetchSuggestedQuestions(); }, 300);
};

// 监听 Agent / 知识库 / 文件 / 标签 @mention；MCP 与 Skill 不影响推荐范围
watch(
    () => ({
        agentId: settingsStore.selectedAgentId,
        kbs: settingsStore.settings.selectedKnowledgeBases,
        files: settingsStore.settings.selectedFiles,
        tags: settingsStore.settings.selectedTags,
    }),
    debouncedFetch,
    { deep: true },
);

onMounted(() => {
    useChatCanvasStore().resetForSession('');
    fetchSuggestedQuestions();
});

const inputFieldRef = ref();

// The suggestion's source rides with this send to the new session's first
// request, so the agent searches it before answering.
const handleSuggestedQuestionClick = (item: SuggestedQuestion) => {
    inputFieldRef.value?.triggerSend(item.question, { questionOrigin: questionOriginFromSuggestion(item) });
};

const selectScenarioCard = (prompt: string) => {
    if (settingsStore.selectedAgentId === BUILTIN_QUICK_ANSWER_ID) {
        settingsStore.selectAgent(BUILTIN_SMART_REASONING_ID, null);
    }
    inputFieldRef.value?.prefill(prompt);
    inputFieldRef.value?.focusInput();
};

const chatTemplates = computed(() =>
    visiblePromptTemplates({
        isCompanyAdmin: authStore.isCompanyAdmin,
        isDepartmentAdmin: authStore.isDepartmentAdmin,
        isAdmin: authStore.hasRole('admin'),
    }),
);
const activeChatTplKey = ref<SmartTemplateKey | null>(null);
const chatTplTopic = ref('');
const chatTplSlots = ref<Record<string, string>>({});
const activeChatTpl = computed(() =>
    activeChatTplKey.value
        ? chatTemplates.value.find((item) => item.key === activeChatTplKey.value) ?? null
        : null,
);

function toggleChatTemplate(key: SmartTemplateKey) {
    if (activeChatTplKey.value === key) {
        activeChatTplKey.value = null;
        return;
    }
    activeChatTplKey.value = key;
    const tpl = chatTemplates.value.find((item) => item.key === key);
    if (tpl) {
        const next: Record<string, string> = {};
        for (const s of tpl.slots) next[s.key] = s.defaultValue;
        chatTplSlots.value = next;
    }
}

function prefillComposedTemplate() {
    if (!activeChatTplKey.value) return;
    const prompt = composeGuidedPrompt(activeChatTplKey.value, chatTplSlots.value, chatTplTopic.value);
    activeChatTplKey.value = null;
    selectScenarioCard(prompt);
}

function sendComposedTemplate() {
    if (!activeChatTplKey.value) return;
    const prompt = composeGuidedPrompt(activeChatTplKey.value, chatTplSlots.value, chatTplTopic.value);
    activeChatTplKey.value = null;
    chatTplTopic.value = '';
    if (settingsStore.selectedAgentId === BUILTIN_QUICK_ANSWER_ID) {
        settingsStore.selectAgent(BUILTIN_SMART_REASONING_ID, null);
    }
    inputFieldRef.value?.triggerSend(prompt);
}

// 任务147/A73②：对话使用端已全员去选模。首次发送不再携带模型选择——
// modelId 形参保留（InputField 的 send-msg 签名未变），但一律以空串向后传递，
// 权威模型由服务端默认链解析。
const sendMsg = (value: string, _modelId: string, mentionedItems: any[], imageFiles: any[] = [], attachmentFiles: any[] = [], options: SendMessageOptions = {}) => {
    createNewSession(value, '', mentionedItems, imageFiles, attachmentFiles, options);
}

async function createNewSession(value: string, modelId: string, mentionedItems: any[] = [], imageFiles: any[] = [], attachmentFiles: any[] = [], options: SendMessageOptions = {}) {
    const selectedKbs = settingsStore.settings.selectedKnowledgeBases || [];
    const selectedFiles = settingsStore.settings.selectedFiles || [];

    // 构建 session 数据，包含 Agent 配置
    const sessionData: any = {};

    // 添加 Agent 配置（知识库信息在 agent_config 中）
    sessionData.agent_config = {
        enabled: true,
        max_iterations: settingsStore.agentConfig.maxIterations,
        temperature: settingsStore.agentConfig.temperature,
        knowledge_bases: selectedKbs,  // 所有选中的知识库
        knowledge_ids: selectedFiles,  // 所有选中的普通知识/文件
        allowed_tools: settingsStore.agentConfig.allowedTools
    };

    try {
        const res = await createSessions(withOptionalProjectDir(sessionData, selectedProjectDir.value));
        if (res.data && res.data.id) {
            await navigateToSession(res.data.id, value, modelId, mentionedItems, imageFiles, attachmentFiles, options);
        } else {
            console.error('[createChat] Failed to create session');
            MessagePlugin.error(t('createChat.messages.createFailed'));
        }
    } catch (error) {
        console.error('[createChat] Create session error:', error);
        MessagePlugin.error(t('createChat.messages.createError'));
    }
}

const navigateToSession = async (sessionId: string, value: string, modelId: string, mentionedItems: any[], imageFiles: any[] = [], attachmentFiles: any[] = [], options: SendMessageOptions = {}) => {
    const now = new Date().toISOString();
    let obj = {
        title: t('createChat.newSessionTitle'),
        path: `chat/${sessionId}`,
        id: sessionId,
        isMore: false,
        isNoTitle: true,
        created_at: now,
        updated_at: now
    };
    usemenuStore.updataMenuChildren(obj);
    usemenuStore.changeIsFirstSession(true);
    usemenuStore.changeFirstQuery(value, mentionedItems, modelId, imageFiles, attachmentFiles, options.questionOrigin ?? null);
    router.push(`/platform/chat/${sessionId}`);
}

const handleKBEditorSuccess = (kbId: string) => {
    navigateToKnowledgeBaseList(kbId)
}

function clearProjectDir() {
    selectedProjectDir.value = '';
}

async function openProjectDir() {
    if (pickingProjectDir.value) return;
    pickingProjectDir.value = true;
    try {
        const picked = await pickHostProjectDir();
        if (picked) selectedProjectDir.value = picked;
    } catch (e: any) {
        MessagePlugin.error(e?.message || t('createChat.pickFailed'));
    } finally {
        pickingProjectDir.value = false;
    }
}

</script>
<style lang="less" scoped>
.dialogue-wrap {
    flex: 1;
    display: flex;
    justify-content: center;
    align-items: center;
    // position: relative;
}

.dialogue-answers {
    display: flex;
    flex-flow: column;
    align-items: center;
    width: 100%;
    max-width: 960px;
    gap: 24px;

    :deep(.answers-input) {
        position: static;
        transform: translateX(0);
    }
}

.create-chat-composer {
    display: flex;
    flex-direction: column;
    align-items: stretch;
    gap: 8px;
    width: 100%;
}

.smart-tpl-bar {
    display: flex;
    flex-direction: column;
    gap: var(--app-space-2);
    width: 100%;
    max-width: 960px;
}

.smart-tpl-bar__pills {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
}

.smart-tpl-bar__badge {
    padding: 2px 8px;
    border-radius: var(--app-radius-pill);
    background: color-mix(in srgb, var(--td-brand-color) 12%, var(--td-bg-color-secondarycontainer));
    color: var(--td-brand-color);
    font-size: var(--app-text-xs);
    font-weight: 600;
}

.smart-tpl-bar__pill {
    padding: 3px 10px;
    border: 1px solid var(--td-component-stroke);
    border-radius: var(--app-radius-pill);
    background: var(--td-bg-color-container);
    color: var(--td-text-color-secondary);
    font-family: inherit;
    font-size: var(--app-text-xs);
    cursor: pointer;
}

.smart-tpl-bar__pill:hover,
.smart-tpl-bar__pill.is-active {
    border-color: var(--td-brand-color);
    color: var(--td-brand-color);
    background: color-mix(in srgb, var(--td-brand-color) 8%, var(--td-bg-color-container));
}

.smart-tpl-bar__panel {
    display: flex;
    flex-direction: column;
    gap: var(--app-space-2);
    padding: var(--app-space-3);
    border: 1px solid var(--td-component-stroke);
    border-radius: var(--app-radius-lg);
    background: var(--td-bg-color-container);
}

.smart-tpl-bar__row {
    display: flex;
    align-items: center;
    gap: var(--app-space-2);
}

.smart-tpl-bar__label {
    flex: 0 0 auto;
    width: 36px;
    color: var(--td-text-color-secondary);
    font-size: var(--app-text-xs);
    font-weight: 600;
}

.smart-tpl-bar__opts {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
}

.smart-tpl-bar__opt {
    padding: 2px 10px;
    border: 1px solid var(--td-component-stroke);
    border-radius: var(--app-radius-pill);
    background: var(--td-bg-color-secondarycontainer);
    color: var(--td-text-color-secondary);
    font-family: inherit;
    font-size: var(--app-text-xs);
    cursor: pointer;
}

.smart-tpl-bar__opt.is-picked {
    border-color: var(--td-brand-color);
    background: color-mix(in srgb, var(--td-brand-color) 12%, var(--td-bg-color-container));
    color: var(--td-brand-color);
    font-weight: 600;
}

.smart-tpl-bar__actions {
    display: flex;
    align-items: center;
    gap: var(--app-space-2);
}

.smart-tpl-bar__input {
    flex: 1 1 auto;
    min-width: 0;
    height: 32px;
    padding: 0 var(--app-space-2);
    border: 1px solid var(--td-component-border);
    border-radius: var(--app-radius-md);
    background: var(--td-bg-color-container);
    color: var(--td-text-color-primary);
    font-family: inherit;
    font-size: var(--app-text-sm);
    outline: none;
}

.smart-tpl-bar__input:focus {
    border-color: var(--td-brand-color);
}

.smart-tpl-bar__btn {
    flex: 0 0 auto;
    height: 32px;
    padding: 0 12px;
    border: 1px solid var(--td-component-stroke);
    border-radius: var(--app-radius-md);
    background: var(--td-bg-color-container);
    color: var(--td-text-color-primary);
    font-family: inherit;
    font-size: var(--app-text-xs);
    font-weight: 600;
    cursor: pointer;
}

.smart-tpl-bar__btn.is-primary {
    border-color: var(--td-brand-color);
    background: var(--td-brand-color);
    color: var(--td-text-color-anti);
}

.enterprise-scenarios {
    width: 100%;
    max-width: 960px;
    margin-top: 8px;
}

.enterprise-scenarios__header {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 12px;
    margin-bottom: 10px;
    flex-wrap: wrap;
}

.enterprise-scenarios__title {
    font-size: var(--app-text-sm);
    font-weight: 600;
    color: var(--td-text-color-primary);
}

.enterprise-scenarios__hint {
    font-size: var(--app-text-xs);
    color: var(--td-text-color-placeholder);
}

.enterprise-scenarios__grid {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 10px;

    @media (max-width: 720px) {
        grid-template-columns: minmax(0, 1fr);
    }
}

.enterprise-scenario-card {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 4px;
    padding: 12px 14px;
    text-align: left;
    border-radius: var(--app-radius-lg);
    border: 1px solid var(--td-component-border);
    background: var(--td-bg-color-container);
    cursor: pointer;
    transition:
        border-color var(--app-motion-fast) ease,
        background var(--app-motion-fast) ease,
        transform var(--app-motion-fast) ease;

    &:hover {
        border-color: var(--td-brand-color);
        background: var(--td-bg-color-container-hover);
        transform: translateY(-1px);
    }

    &:focus-visible {
        outline: 2px solid var(--td-brand-color);
        outline-offset: 2px;
    }
}

.enterprise-scenario-card__head {
    display: flex;
    align-items: center;
    gap: 8px;
}

.enterprise-scenario-card__emoji {
    font-size: var(--app-text-base);
    line-height: 1;
}

.enterprise-scenario-card__title {
    font-size: var(--app-text-md);
    font-weight: 600;
    color: var(--td-text-color-primary);
}

.enterprise-scenario-card__desc {
    margin: 0;
    font-size: var(--app-text-sm);
    line-height: 1.45;
    color: var(--td-text-color-secondary);
}

.project-dir-bar {
    display: flex;
    align-items: center;
    gap: 4px;
    width: 100%;
    max-width: 960px;
    padding: 0;
    box-sizing: border-box;
}

.project-dir-bar__btn {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    max-width: 100%;
    height: 28px;
    padding: 0 10px;
    border: 0.5px solid var(--td-component-border);
    border-radius: var(--app-radius-md);
    background: var(--td-bg-color-container);
    color: var(--td-text-color-secondary);
    font-size: var(--app-text-sm);
    cursor: pointer;
}

.project-dir-bar__btn.is-bound {
    color: var(--td-text-color-primary);
}

.project-dir-bar__btn.is-picking,
.project-dir-bar__btn:disabled {
    cursor: default;
    opacity: 0.75;
}

.project-dir-bar__name {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
}

.project-dir-bar__clear {
    flex: 0 0 auto;
    border: none;
    background: transparent;
    padding: 0 4px;
    color: var(--td-text-color-placeholder);
    font-size: var(--app-text-base);
    line-height: 1;
    cursor: pointer;
}

.dialogue-title {
    display: flex;
    color: var(--td-text-color-primary);
    font-family: var(--app-font-family);
    font-size: 28px;
    font-weight: 600;
    align-items: center;
    margin-bottom: 0;

    .icon {
        display: flex;
        width: 32px;
        height: 32px;
        justify-content: center;
        align-items: center;
        border-radius: var(--app-radius-sm);
        background: var(--td-bg-color-container);
        box-shadow: var(--td-shadow-1);
        margin-right: 12px;

        .logo_img {
            height: 24px;
            width: 24px;
        }
    }
}

@import '../../components/css/suggested-questions.less';

@keyframes skeletonFadeIn {
    from {
        opacity: 0;
    }

    to {
        opacity: 1;
    }
}

.suggested-questions-container {
    max-width: 960px;
    margin: 0;
    padding: 0 16px;
    transition: height 0.35s @suggested-ease;
}

.suggested-questions-inner {
    animation: skeletonFadeIn 0.3s ease-out;
}

.sq-slide-fade-enter-active {
    transition: opacity 0.35s @suggested-ease, transform 0.35s @suggested-ease;
}

.sq-slide-fade-leave-active {
    transition: opacity var(--app-motion-fast) cubic-bezier(0.4, 0, 1, 1),
        transform 0.15s cubic-bezier(0.4, 0, 1, 1);
}

.sq-slide-fade-enter-from {
    opacity: 0;
    transform: translateY(10px);
}

.sq-slide-fade-leave-to {
    opacity: 0;
    transform: translateY(-4px);
}

.suggested-question-card {
    opacity: 0;
    transform: translateY(8px) scale(0.97);
    transition:
        opacity 0.35s @suggested-ease,
        transform 0.35s @suggested-ease,
        background 0.2s @suggested-ease,
        border-color 0.25s @suggested-ease,
        box-shadow 0.25s @suggested-ease;

    &.sq-card-skeleton {
        opacity: 1;
        transform: none;
    }

    &.sq-card-visible {
        opacity: 1;
        transform: translateY(0) scale(1);
    }

    &:not(.sq-card-skeleton):active {
        transform: scale(0.98);
    }

    &.sq-card-visible:active {
        transform: scale(0.98);
    }
}
</style>
<style lang="less">
.del-menu-popup {
    z-index: 99 !important;

    .t-popup__content {
        width: 100px;
        height: 40px;
        line-height: 30px;
        padding-left: 14px;
        cursor: pointer;
        margin-top: 4px !important;

    }
}
</style>
