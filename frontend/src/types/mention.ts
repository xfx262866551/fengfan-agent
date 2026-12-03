export type MentionItemType = 'kb' | 'file' | 'tag' | 'mcp' | 'skill'
  // 任务191/A102 定点返工（P1-C）：把「按权提及」真正接到 UI。
  //  - colleague：本部门/公司白名单内的同事（跨部门与 unassigned 不出现）；
  //  - ai_seat：部门共享的 AI 数字员工工位（与同事同口径）。
  | 'colleague'
  | 'ai_seat'
  // 任务193/A104（P2②）：@ 里补的两类业务实体。
  | 'automation'
  | 'doc_workflow';

/** TDesign icon for Skills in the agent editor, @-mention menu, and chat chips. */
export const SKILL_ICON = 'system-code';

export interface MentionItem {
  id: string;
  name: string;
  type: MentionItemType;
  group?: string;
  description?: string;
  kbType?: 'document' | 'faq';
  count?: number;
  kbName?: string;
  kbId?: string;
  orgName?: string;
  serviceId?: string;
  serviceName?: string;
  skillName?: string;
  isAgentConfigured?: boolean;
  /** MCP catalog tool count; omitted when the service has never been synced. */
  toolCount?: number;
  catalogStale?: boolean;
  catalogSynced?: boolean;
  // —— 任务191/A102（P1-C）：按权提及的白名单元数据 ——
  //
  // 只有"展示用"的标签，**物理不含**正文、prompt、个人库名或文件路径。
  // 后端 types.MentionedItem 只读 id/name/type 等，这些附加字段不会离开
  // 浏览器；它们只用于候选行的状态标签。
  /** 同事/AI 工位所属部门名。 */
  deptName?: string;
  /** 同事岗位名或 AI 工位的能力一句话。 */
  jobTitle?: string;
  /** 在线/忙碌等状态标签（与办公室态势同源，白名单字段）。 */
  statusLabel?: string;
  /** 工位类型；只用于候选行图标与说明。 */
  seatKind?: 'human' | 'ai_agent' | 'ai_automation';
  /** 该候选是否被当前身份允许；false 的候选会被统一过滤掉。 */
  allowed?: boolean;
}

export interface MentionRequestItem {
  id: string;
  name: string;
  type: MentionItemType;
  kb_type?: 'document' | 'faq';
  kb_id?: string;
  kb_name?: string;
  service_id?: string;
  skill_name?: string;
}

/**
 * 「同事 / AI 工位」是**业务实体**提及，不是检索目标：它们没有 kb_id，
 * 也不应被 mergeKnowledgeTargets 当成知识库/文件。
 */
export function isPeopleMention(type: MentionItemType | string): boolean {
  return type === 'colleague' || type === 'ai_seat';
}
