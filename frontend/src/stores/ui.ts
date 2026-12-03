import { defineStore } from 'pinia'
import { clampSidebarWidth, SIDEBAR_COLLAPSED_WIDTH, SIDEBAR_COLLAPSE_THRESHOLD } from '../utils/sidebarWidth'

export const useUIStore = defineStore('ui', {
  state: () => ({
    showSettingsModal: false,
    showKBEditorModal: false,
    kbEditorMode: 'create' as 'create' | 'edit',
    currentKBId: null as string | null,
    kbEditorType: 'document' as 'document' | 'faq',
    // 当前选中的标签 ID，用于文件上传时传递
    selectedTagIds: [] as string[],
    kbEditorInitialSection: null as string | null,
    settingsInitialSection: null as string | null,
    settingsInitialSubSection: null as string | null,
    manualEditorVisible: false,
    manualEditorMode: 'create' as 'create' | 'edit',
    manualEditorKBId: null as string | null,
    // Soft chat preference: resolved against the writable candidate list.
    manualEditorPreferredKbIds: [] as string[],
    manualEditorKnowledgeId: null as string | null,
    manualEditorInitialTitle: '',
    manualEditorInitialContent: '',
    manualEditorInitialStatus: 'draft' as 'draft' | 'publish',
    manualEditorOnSuccess: null as null | ((payload: { kbId: string; knowledgeId: string; status: 'draft' | 'publish' }) => void),
    sidebarCollapsed: localStorage.getItem('sidebar_collapsed') === 'true',
    sidebarWidth: clampSidebarWidth(Number(localStorage.getItem('sidebar_width'))),
    sidebarResizing: false,
    sidebarBrowserStatus: localStorage.getItem('sidebar_browser_status') !== 'false',
    /**
     * 是否显示传统左栏（任务193/A104（D4）的左栏收敛开关）。
     *
     * **默认隐藏**：A103 缺口为 0、全入口「对话 + 控制台」双通之后，办公室
     * 就是壳本身；左栏那一竖排旧菜单与 13 张业务卡、⌘K 面板表达同一件事，
     * 还挤压 3D 画布。只有用户**显式打开过**（localStorage 里是 'true'）才
     * 恢复经典侧栏——没有存量偏好时一律隐藏。
     */
    classicSidebarVisible: localStorage.getItem('office_classic_sidebar') === 'true',
  }),

  getters: {
    sidebarDisplayWidth: (state) => state.sidebarCollapsed ? SIDEBAR_COLLAPSED_WIDTH : state.sidebarWidth,
  },

  actions: {
    /**
     * 切换经典侧栏（任务193/A104）。
     *
     * 持久化到 localStorage：这是一个跨会话的产品偏好，不是临时 UI 状态。
     */
    setClassicSidebarVisible(visible: boolean) {
      this.classicSidebarVisible = visible
      localStorage.setItem('office_classic_sidebar', visible ? 'true' : 'false')
    },

    openSettings(section?: string, subSection?: string) {
      this.settingsInitialSection = section || null
      this.settingsInitialSubSection = subSection || null
      this.showSettingsModal = true
    },

    closeSettings() {
      this.showSettingsModal = false
      this.settingsInitialSection = null
      this.settingsInitialSubSection = null
    },

    toggleSettings() {
      this.showSettingsModal = !this.showSettingsModal
    },

    openKBSettings(kbId: string, initialSection?: string) {
      this.currentKBId = kbId
      this.kbEditorMode = 'edit'
       this.kbEditorType = 'document'
      this.kbEditorInitialSection = initialSection || null
      this.showKBEditorModal = true
    },

    openEditKB(kbId: string, initialSection?: string) {
      this.openKBSettings(kbId, initialSection)
    },

    openCreateKB(type: 'document' | 'faq' = 'document', initialSection?: string) {
      this.currentKBId = null
      this.kbEditorMode = 'create'
      this.kbEditorType = type
      this.kbEditorInitialSection = initialSection || null
      this.showKBEditorModal = true
    },

    closeKBEditor() {
      this.showKBEditorModal = false
      this.currentKBId = null
      this.kbEditorInitialSection = null
      this.kbEditorType = 'document'
    },

    openManualEditor(options: {
      mode?: 'create' | 'edit'
      kbId?: string | null
      /** Soft preference from chat citations; resolved against writable candidates. */
      preferredKbIds?: string[] | null
      knowledgeId?: string | null
      title?: string
      content?: string
      status?: 'draft' | 'publish'
      onSuccess?: (payload: { kbId: string; knowledgeId: string; status: 'draft' | 'publish' }) => void
    } = {}) {
      this.manualEditorMode = options.mode || 'create'
      this.manualEditorKBId = options.kbId ?? null
      this.manualEditorPreferredKbIds = (options.preferredKbIds || []).filter(
        (id): id is string => typeof id === 'string' && !!id.trim(),
      )
      this.manualEditorKnowledgeId = options.knowledgeId ?? null
      this.manualEditorInitialTitle = options.title || ''
      this.manualEditorInitialContent = options.content || ''
      this.manualEditorInitialStatus = options.status || 'draft'
      this.manualEditorOnSuccess = options.onSuccess || null
      this.manualEditorVisible = true
    },

    closeManualEditor() {
      this.manualEditorVisible = false
      this.manualEditorKBId = null
      this.manualEditorPreferredKbIds = []
      this.manualEditorKnowledgeId = null
      this.manualEditorInitialContent = ''
      this.manualEditorInitialTitle = ''
      this.manualEditorInitialStatus = 'draft'
      this.manualEditorOnSuccess = null
    },

    notifyManualEditorSuccess(payload: { kbId: string; knowledgeId: string; status: 'draft' | 'publish' }) {
      if (typeof this.manualEditorOnSuccess === 'function') {
        try {
          this.manualEditorOnSuccess(payload)
        } catch (err) {
          console.error('Manual editor success callback error:', err)
        }
      }
      this.manualEditorOnSuccess = null
    },

    // 设置当前选中的标签 ID
    toggleSelectedTagId(tagId: string) {
      const idx = this.selectedTagIds.indexOf(tagId)
      if (idx >= 0) {
        this.selectedTagIds.splice(idx, 1)
      } else {
        this.selectedTagIds.push(tagId)
      }
    },

    clearSelectedTagIds() {
      this.selectedTagIds = []
    },

    setSidebarBrowserStatus(visible: boolean) {
      this.sidebarBrowserStatus = visible
      localStorage.setItem('sidebar_browser_status', String(visible))
    },

    toggleSidebar() {
      this.sidebarCollapsed = !this.sidebarCollapsed
      localStorage.setItem('sidebar_collapsed', String(this.sidebarCollapsed))
    },

    resizeSidebar(width: number) {
      if (!Number.isFinite(width)) return
      if (width < SIDEBAR_COLLAPSE_THRESHOLD) {
        this.collapseSidebar()
        return
      }
      this.sidebarWidth = clampSidebarWidth(width)
      localStorage.setItem('sidebar_width', String(this.sidebarWidth))
      this.expandSidebar()
    },

    collapseSidebar() {
      this.sidebarCollapsed = true
      localStorage.setItem('sidebar_collapsed', 'true')
    },

    expandSidebar() {
      this.sidebarCollapsed = false
      localStorage.setItem('sidebar_collapsed', 'false')
    }
  }
})
