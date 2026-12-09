// 助手智能引导六语言拷贝层类型定义。
export interface AssistantGuidanceTemplateStrings {
  title: string
  topicPlaceholder: string
  slots: Record<string, { label: string; options: string[]; defaultValue: string }>
}

export interface AssistantGuidanceCopy {
  // ===== SMART_PROMPT_TEMPLATES =====
  templates: Record<'docs.submit' | 'office.directive' | 'ai.delegate' | 'kb.ask', AssistantGuidanceTemplateStrings>

  // ===== composeGuidedPrompt =====
  compose: {
    docsWithTopic: string
    docsNoTopic: string
    directiveWithTopic: string
    directiveNoTopic: string
    directiveWhoFallback: string
    aiDelegateWithTopic: string
    aiDelegateNoTopic: string
    aiDelegateWhoFallback: string
    aiDelegateWhoNamed: string
    kbWithTopic: string
    kbNoTopic: string
    kbScopeNamed: string
    kbScopeFallback: string
  }

  // ===== buildSmartBriefing =====
  briefing: {
    unassignedBadge: string
    unassignedSummary: string
    unassignedAction: string
    unassignedPrompt: string
    mentionAiBadge: string
    mentionAiSummary: string
    mentionAiAction: string
    mentionAiPrompt: string
    mentionKbBadge: string
    mentionKbSummary: string
    mentionKbAction: string
    mentionKbPrompt: string
    mentionColleagueAdminBadge: string
    mentionColleagueAdminSummary: string
    mentionColleagueAdminAction: string
    mentionColleagueAdminPrompt: string
    mentionColleagueBadge: string
    mentionColleagueSummary: string
    mentionColleagueAction: string
    mentionColleaguePrompt: string
    focusAiBadge: string
    focusAiSummary: string
    focusAiAction: string
    focusAiPrompt: string
    focusPendingBadge: string
    focusPendingSummary: string
    focusPendingAction: string
    focusPendingPrompt: string
    pendingBadge: string
    pendingSummary: string
    pendingAction: string
    pendingPrompt: string
    pendingWhoMulti: string
    deptSummary: string
    deptAction: string
    deptActionPrompt: string
    overviewBadge: string
    overviewSummary: string
    overviewAiExtra: string
    overviewAdminAction: string
    overviewAdminPrompt: string
    overviewUserAction: string
    overviewUserPrompt: string
  }

  // ===== buildContextualQuickActions =====
  chips: {
    unassignedJoinLabel: string
    unassignedJoinPrompt: string
    unassignedCapLabel: string
    unassignedCapPrompt: string
    ctxDirectiveLabel: string
    ctxDirectivePrompt: string
    ctxCollabLabel: string
    ctxCollabPrompt: string
    ctxAiDelegateLabel: string
    ctxAiDelegatePrompt: string
    ctxKbLabel: string
    ctxKbPrompt: string
    sceneStatusDept: string
    sceneStatusTeam: string
    sceneStatusPrompt: string
    tplDirectiveLabel: string
    tplDirectivePrompt: string
    myTodosLabel: string
    myTodosPrompt: string
    tplDocLabel: string
    tplDocPrompt: string
    docReadLabel: string
    docReadPrompt: string
    docReviewLabel: string
    docReviewPrompt: string
    tplAiLabel: string
    tplAiPrompt: string
    kbAskLabel: string
    kbAskPrompt: string
    teamFallback: string
  }

  // ===== matchLiveDraftIntent =====
  intent: {
    docsWriter: string
    docsReader: string
    directive: string
    aiDelegate: string
    kbQuery: string
  }

  // ===== resolveEnterpriseWelcome =====
  welcome: {
    unassignedDesc: string
    unassignedStarters: [string, string, string]
    aiSeatDesc: string
    aiSeatStarters: [string, string, string]
    colleagueAdminDesc: string
    colleagueAdminStarters: [string, string, string]
    colleagueDesc: string
    colleagueStarters: [string, string, string]
    deptAdminDesc: string
    deptAdminStarters: [string, string, string]
    deptWriterDesc: string
    deptWriterStarters: [string, string, string]
    deptReaderDesc: string
    deptReaderStarters: [string, string, string]
    overviewCompanyAdminDesc: string
    overviewCompanyAdminStarters: [string, string, string]
    overviewWriterDesc: string
    overviewWriterStarters: [string, string, string]
    overviewReaderDesc: string
    overviewReaderStarters: [string, string, string]
    myCollabDesc: string
    myCollabStarters: [string, string, string]
    docAdminDesc: string
    docAdminStarters: [string, string, string]
    docWriterDesc: string
    docWriterStarters: [string, string, string]
    docReaderDesc: string
    docReaderStarters: [string, string, string]
    kqDesc: string
    kqStarters: [string, string, string]
    opsDesc: string
    opsStarters: [string, string, string]
    extDataDesc: string
    extDataStarters: [string, string, string]
    healthDesc: string
    healthStarters: [string, string, string]
    auditDesc: string
    auditStarters: [string, string, string]
  }

  // ===== buildNewAccountOnboardingDialogue =====
  onboarding: {
    defaultName: string
    unassignedBadge: string
    unassignedTitle: string
    unassignedGreeting: string
    unassignedBanner: string
    unassignedPrimaryLabel: string
    unassignedSecondaryLabel: string
    unassignedStep1Title: string
    unassignedStep1Subtitle: string
    unassignedStep1Cta: string
    unassignedStep1Prompt: string
    unassignedStep2Title: string
    unassignedStep2Subtitle: string
    unassignedStep2Cta: string
    unassignedStep2Prompt: string
    unassignedStep3Title: string
    unassignedStep3Subtitle: string
    unassignedStep3Cta: string
    unassignedStep3Prompt: string
    adminBadge: string
    adminScopeCompany: string
    adminScopeDept: string
    adminTitle: string
    adminGreeting: string
    adminBanner: string
    adminPrimaryLabel: string
    adminSecondaryLabel: string
    adminStep1Title: string
    adminStep1Subtitle: string
    adminStep1Cta: string
    adminStep1Prompt: string
    adminStep2Title: string
    adminStep2Subtitle: string
    adminStep2Cta: string
    adminStep2Prompt: string
    adminStep3Title: string
    adminStep3Subtitle: string
    adminStep3Cta: string
    adminStep3Prompt: string
    employeeBadge: string
    employeeTitle: string
    employeeGreeting: string
    employeeBanner: string
    employeePrimaryLabel: string
    employeeSecondaryLabel: string
    employeeStep1Title: string
    employeeStep1Subtitle: string
    employeeStep1Cta: string
    employeeStep1Prompt: string
    employeeStep2Title: string
    employeeStep2Subtitle: string
    employeeStep2Cta: string
    employeeStep2Prompt: string
    employeeStep3Title: string
    employeeStep3Subtitle: string
    employeeStep3Cta: string
    employeeStep3Prompt: string
    deptFallback: string
  }
}
