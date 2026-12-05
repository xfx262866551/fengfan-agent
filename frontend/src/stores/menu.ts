import { reactive, ref, computed, watch } from 'vue'
import { defineStore } from 'pinia'
import i18n from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import { useDeploymentCapabilitiesStore } from '@/stores/deploymentCapabilities'
import type { DeploymentCapabilityKey } from '@/config/deploymentCapabilities'
import type { QuestionOrigin } from '@/utils/questionOrigin'

type MenuChild = Record<string, any>

interface MenuItem {
  title: string
  titleKey?: string
  icon: string
  path: string
  childrenPath?: string
  children?: MenuChild[]
  requiredCapability?: DeploymentCapabilityKey
}

const createMenuChildren = () => reactive<MenuChild[]>([])

export const useMenuStore = defineStore('menuStore', () => {
  const menuArr = reactive<MenuItem[]>([
    {
      title: '',
      titleKey: 'menu.newChat',
      icon: 'prefixIcon',
      path: 'creatChat',
      childrenPath: 'chat',
      children: createMenuChildren()
    },
    { title: '', titleKey: 'menu.knowledgeBase', icon: 'zhishiku', path: 'knowledge-bases' },
    // Artifacts only exist where skills run in a sandbox.
    { title: '', titleKey: 'menu.artifacts', icon: 'artifact', path: 'artifacts', requiredCapability: 'settings.sandbox' },
    { title: '', titleKey: 'menu.agents', icon: 'agent', path: 'agents', requiredCapability: 'agents' },
    // S1 可视化 Agent 工作流编排器（12 类多节点 DAG 画布；Viewer 只读预览，Contributor 编辑运行，Admin 发布删除）。
    { title: '', titleKey: 'menu.workflows', icon: 'workflow', path: 'workflows' },
    { title: '', titleKey: 'menu.automations', icon: 'automation', path: 'automations' },
    { title: '', titleKey: 'toolbox.title', icon: 'toolbox', path: 'toolbox' },
    { title: '', titleKey: 'menu.operations', icon: 'operations', path: 'operations' },
    // 任务156/A82：知识质量运营治理（点踩队列 + 零命中巡检）。
    // 仅公司管理员可见：队列里是全公司的点踩原文，部门管理员不应看到。
    { title: '', titleKey: 'menu.knowledgeQuality', icon: 'operations', path: 'knowledge-quality' },
    // 任务160/A86：平台健康体检面板（仅公司管理员可见）。
    { title: '', titleKey: 'menu.healthOverview', icon: 'operations', path: 'health' },
    // 外部数据源（阶段3）：客户 OA 只读库接入，仅管理员可见。
    { title: '', titleKey: 'menu.externalDataSources', icon: 'database', path: 'external-data-sources' },
    // 文档工作流（阶段2）：起草/人审/下发，成员与管理员都可见。
    { title: '', titleKey: 'menu.documentWorkflows', icon: 'file', path: 'document-workflows' },
    // 任务182/183/A93·A94：数字员工办公室（团队视角）。
    // 仅公司管理员与部门管理员可见；普通员工看不到团队监控入口，
    // 改由「我的协同与批示」精简视图（菜单项见下方 my-collaboration）承接。
    { title: '', titleKey: 'menu.office', icon: 'operations', path: 'office' },
    // 任务183/A94：普通员工的本人协同自查入口（管理员也能用，作为个人视角）。
    { title: '', titleKey: 'menu.myCollaboration', icon: 'operations', path: 'my-collaboration' },
    // 营销工具组（阶段2）：提示词增强 + 出图。
    { title: '', titleKey: 'menu.marketing', icon: 'image', path: 'marketing' },
    { title: '', titleKey: 'menu.organizations', icon: 'organization', path: 'organizations', requiredCapability: 'organizations' },
    { title: '', titleKey: 'menu.settings', icon: 'setting', path: 'settings' },
    { title: '', titleKey: 'menu.logout', icon: 'logout', path: 'logout' }
  ])

  const isFirstSession = ref(false)
  const firstQuery = ref('')
  const firstMentionedItems = ref<any[]>([])
  const firstModelId = ref('')
  const firstImageFiles = ref<any[]>([])
  const firstAttachmentFiles = ref<any[]>([])
  const firstQuestionOrigin = ref<QuestionOrigin | null>(null)
  const prefillQuery = ref('')

  const applyMenuTranslations = () => {
    menuArr.forEach(item => {
      if (item.titleKey) {
        item.title = i18n.global.t(item.titleKey)
      }
    })
  }

  applyMenuTranslations()

  watch(
    () => i18n.global.locale.value,
    () => {
      applyMenuTranslations()
    }
  )

  const liteHiddenPaths = new Set(['logout', 'organizations'])

  // 共享空间 (organizations) 仅对当前空间的 admin / owner 暴露入口。
  // viewer / contributor 即便在共享空间里拥有资源，也无需自行管理共享关系，
  // 入口在侧栏只会徒增噪音；后端 RBAC 才是权限的最终来源（见 middleware/rbac.go）。
  //
  // 任务115/A67⑤：公司级入口按「公司管理员」收敛——开启组织架构后，
  // 部门管理员不再看到运营统计与外部数据源（数据源只能由公司管理员配置，
  // 任务114；运营统计是全公司视图）。判定直接用 authStore.isCompanyAdmin
  // （按"是否公司根租户的 owner/admin 成员"回答，与 Settings.vue/模型配置
  // 的口径一致——部门管理员即便在本部门是 admin 也不是公司管理员）。
  const visibleMenuArr = computed(() => {
    const authStore = useAuthStore()
    const deploymentCapabilities = useDeploymentCapabilitiesStore()
    return menuArr.filter(item => {
      if (authStore.isLiteMode && liteHiddenPaths.has(item.path)) {
        return false
      }
      // 任务115/A67⑤：营销出图已统一收口至对话 generate_marketing_image 工具
      // + 右侧画布（PRD 7.2-53/54），独立填表页从主导航撤掉；后端 /marketing/*
      // 接口保留供画布能力查询与 A68③ 负对照使用。
      if (item.path === 'marketing') {
        return false
      }
      // 任务119/A51：企业单公司组织架构模式下，跨部门访问统一走「部门借调/分享」，
      // 彻底隐藏原版「共享空间 (organizations)」，避免与部门概念冲突或形成旁路。
      if (item.path === 'organizations') {
        return false
      }
      // 任务119/A51：精简普通员工侧栏，开发者/运维类入口（产物、自动化、工具箱）
      // 仅向管理员以上角色展示，普通员工保留「新对话、知识库、智能体、文档工作流」。
      if ((item.path === 'artifacts' || item.path === 'automations' || item.path === 'toolbox') &&
          !authStore.hasRole('admin') && !authStore.isCompanyAdmin) {
        return false
      }
      // 运营统计对公司管理员与部门管理员开放（部门管理员仅能看自己管理的部门，越权后端 403）；
      // 外部数据源管理维持仅公司管理员可见。
      if (item.path === 'operations' &&
          !authStore.isCompanyAdmin && !authStore.isDepartmentAdmin) {
        return false
      }
      if (item.path === 'external-data-sources' && !authStore.isCompanyAdmin) {
        return false
      }
      // 任务156/A82：知识质量治理页只对公司管理员开放。部门管理员与员工
      // 即使直接访问 URL，后端也会 403（AdminOrSystemAdmin + service 判定）。
      if (item.path === 'knowledge-quality' && !authStore.isCompanyAdmin) {
        return false
      }
      // 任务160/A86：平台健康体检面板仅对公司管理员开放（部门管理员与员工后端 403）。
      if (item.path === 'health' && !authStore.isCompanyAdmin) {
        return false
      }
      // 任务183/A94（R8.3）→ 任务191/A102 复核返工（P1-2）：
      // 办公室已从"团队管理视角"升级为**全角色默认首页**，因此入口必须对
      // 所有角色可见（含普通员工与无部门用户——后者进入后看到临时接待工位）。
      // 原规则只放行公司/部门管理员，普通员工在左栏根本没有入口，与
      // "全角色登录默认落办公室"直接矛盾。
      //
      // 数据侧仍按 scope 裁剪：员工只看到本部门同僚 + 共享 AI 工位的
      // 白名单态势（A101 的 department_peer），无部门用户得到 unassigned 空态。
      // 所以"放行入口"不等于"放出数据"。
      //
      // 这里刻意**不加判断**并留下这段说明：防止后来者以为是漏写又加回去。
      if (!deploymentCapabilities.isSupported(item.requiredCapability)) {
        return false
      }
      return true
    })
  })

  const chatMenuIndex = menuArr.findIndex(item => item.path === 'creatChat')

  const clearMenuArr = () => {
    const chatMenu = menuArr[chatMenuIndex]
    if (chatMenu && chatMenu.children) {
      chatMenu.children = createMenuChildren()
    }
  }

  const updatemenuArr = (obj: any) => {
    const chatMenu = menuArr[chatMenuIndex]
    if (!chatMenu.children) {
      chatMenu.children = createMenuChildren()
    }
    const exists = chatMenu.children.some((item: MenuChild) => item.id === obj.id)
    if (!exists) {
      chatMenu.children.push(obj)
    }
  }

  const updataMenuChildren = (item: MenuChild) => {
    const chatMenu = menuArr[chatMenuIndex]
    if (!chatMenu.children) {
      chatMenu.children = createMenuChildren()
    }
    chatMenu.children.unshift(item)
  }

  const updatasessionTitle = (sessionId: string, title: string) => {
    const chatMenu = menuArr[chatMenuIndex]
    chatMenu.children?.forEach((item: MenuChild) => {
      if (item.id === sessionId) {
        item.title = title
        item.isNoTitle = false
      }
    })
  }

  const changeIsFirstSession = (payload: boolean) => {
    isFirstSession.value = payload
  }

  const changeFirstQuery = (payload: string, mentionedItems: any[] = [], modelId: string = '', imageFiles: any[] = [], attachmentFiles: any[] = [], questionOrigin: QuestionOrigin | null = null) => {
    firstQuery.value = payload
    firstMentionedItems.value = mentionedItems
    firstModelId.value = modelId
    firstImageFiles.value = imageFiles
    firstAttachmentFiles.value = attachmentFiles
    firstQuestionOrigin.value = questionOrigin
  }

  const setPrefillQuery = (q: string) => {
    prefillQuery.value = q
  }

  const consumePrefillQuery = () => {
    const q = prefillQuery.value
    prefillQuery.value = ''
    return q
  }

  return {
    menuArr,
    visibleMenuArr,
    isFirstSession,
    firstQuery,
    firstMentionedItems,
    firstModelId,
    firstImageFiles,
    firstAttachmentFiles,
    firstQuestionOrigin,
    prefillQuery,
    clearMenuArr,
    updatemenuArr,
    updataMenuChildren,
    updatasessionTitle,
    changeIsFirstSession,
    changeFirstQuery,
    setPrefillQuery,
    consumePrefillQuery
  }
})
