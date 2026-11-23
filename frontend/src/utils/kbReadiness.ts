/**
 * 知识库「就绪度」统一判定（任务150/A76）。
 *
 * 为什么需要这个模块：同一套「库能不能用」的判定此前散落在 5 处
 * （KnowledgeBaseList.vue 的横幅/角标/点击拦截、chatResources.ts 的聊天选库过滤、
 * platform/index.vue 的拖拽上传检查），各写一遍且**口径与后端不一致**：
 *
 *   - 后端问答在库没有 summary_model_id 时会跳过该库并回退公司默认模型
 *     （session_knowledge_qa.go:310），所以这种库**实际能正常问答**；
 *   - 但前端旧判定只要库字段为空就判「未初始化」，既挂横幅又**拦着不让进**。
 *
 * 任务 147 把模型配置收归公司管理员后，这个矛盾被放大成死结：管理员在
 * 「设置 → 模型管理」改的是公司默认，**不会回写每个库的字段**，于是横幅
 * 永远不消失——提示让做的事，做完了也没用。
 *
 * 判定分三个能力，而不是一个布尔值：
 *
 *   canChat   库有对话模型 **或** 公司有默认对话模型
 *             —— 后端会回退，可以放松。放松后员工才能正常进入并提问。
 *   canIngest 必须**库自身**有对话模型
 *             —— 不能放松：knowledge_process.go:1697 在 SummaryModelID 为空时
 *                直接把 summary_status 标记为 failed，不会回退公司默认。
 *                若这里放松，用户会传完文档才发现摘要失败，比提前拦住更糟。
 *   canEmbed  需要向量/关键词检索时，库或公司默认有 Embedding 模型
 *             —— 入库与检索都依赖它，同样不能放松到「有无都行」。
 */

/** 判定所需的最小知识库字段（避免绑定到完整 KB 类型，便于测试与复用）。 */
export interface KbReadinessLike {
  summary_model_id?: string | null
  embedding_model_id?: string | null
  indexing_strategy?: {
    vector_enabled?: boolean
    keyword_enabled?: boolean
  } | null
}

/**
 * 公司级兜底模型：管理员在「设置 → 模型管理」配置的默认值。
 * 任务 147 后这是唯一由公司管理员维护的模型来源。
 */
export interface KbReadinessFallback {
  /** 公司默认对话模型 id；空表示公司没配对话模型 */
  chatModelId?: string | null
  /** 公司默认 Embedding 模型 id；空表示公司没配向量模型 */
  embeddingModelId?: string | null
}

export interface KbReadiness {
  /** 能否直接问答：库自身有对话模型，或公司有默认对话模型（后端会回退） */
  canChat: boolean
  /** 能否上传/重解析文档：必须库自身有对话模型（后端摘要不回退） */
  canIngest: boolean
  /** 需要向量/关键词检索时是否有可用 Embedding 模型 */
  canEmbed: boolean
}

const nonEmpty = (v: string | null | undefined): boolean =>
  typeof v === 'string' && v.trim() !== ''

/**
 * 知识库是否需要 Embedding 模型。
 *
 * 未声明索引策略时按「需要」处理：历史库大都没有显式策略字段，而它们确实
 * 走向量/关键词检索，按需要处理才能覆盖到真实风险。
 */
export function kbNeedsEmbedding(kb: KbReadinessLike | null | undefined): boolean {
  const strategy = kb?.indexing_strategy
  if (!strategy) return true
  return strategy.vector_enabled !== false || strategy.keyword_enabled !== false
}

/**
 * 统一判定一个知识库的三项能力。
 *
 * 纯函数，无副作用、不查库；调用方负责提供公司默认模型（来自已有的模型快照）。
 */
export function evaluateKbReadiness(
  kb: KbReadinessLike | null | undefined,
  fallback: KbReadinessFallback = {},
): KbReadiness {
  if (!kb) {
    // 没有库对象时一律判不可用：宁可少放行，也不要让界面显示「一切正常」
    // 却在上传时才失败。
    return { canChat: false, canIngest: false, canEmbed: false }
  }
  const hasKbChat = nonEmpty(kb.summary_model_id)
  const canChat = hasKbChat || nonEmpty(fallback.chatModelId)
  // 保持严格：后端摘要只在库自己有模型时才工作。
  const canIngest = hasKbChat
  const needsEmbedding = kbNeedsEmbedding(kb)
  const canEmbed =
    !needsEmbedding || nonEmpty(kb.embedding_model_id) || nonEmpty(fallback.embeddingModelId)
  return { canChat, canIngest, canEmbed }
}

/**
 * 该库是否「完全就绪」——三项能力齐备，界面不需要任何提示。
 *
 * 对应旧 isInitialized() 的语义，但口径已按后端真实能力修正。
 */
export function isKbFullyReady(
  kb: KbReadinessLike | null | undefined,
  fallback: KbReadinessFallback = {},
): boolean {
  const r = evaluateKbReadiness(kb, fallback)
  return r.canChat && r.canIngest && r.canEmbed
}

/** 推导公司默认模型所需的最小字段（`ModelConfig` 天然满足）。 */
export interface FallbackModelLike {
  id?: string
  type?: string
  status?: string
  is_default?: boolean
  default_for?: string[]
}
const isUsableModel = (m: FallbackModelLike): boolean => {
  if (!m || !m.id) return false
  // 后端只把 active 模型算作可用；其他状态一律忽略，避免把停用模型当成兜底。
  return !m.status || m.status === 'active'
}

/**
 * 从模型快照推导「公司默认兜底模型」，口径与后端 PickDefaultModel 对齐：
 * 先看 workspace 用途默认（`default_for` 含该类型），再看部署默认
 * （`is_default`），最后取第一个可用模型。
 *
 * 与后端顺序一致很重要：前端若判「无默认」而后端能回退到某个模型，就会出现
 * 「前端警告、后端能答」的新一轮不一致。
 */
export function pickFallbackModel(
  models: FallbackModelLike[] | null | undefined,
  type: 'KnowledgeQA' | 'Embedding',
): string | undefined {
  const list = (models || []).filter((m) => m && isUsableModel(m) && m.type === type)
  if (list.length === 0) return undefined
  const purposeDefault = list.find((m) => (m.default_for || []).includes(type))
  if (purposeDefault?.id) return purposeDefault.id
  const deploymentDefault = list.find((m) => m.is_default)
  if (deploymentDefault?.id) return deploymentDefault.id
  return list[0]?.id
}

/** 生成判定所需的兜底模型对象（供 `evaluateKbReadiness` 直接使用）。 */
export function fallbackFromModels(
  models: FallbackModelLike[] | null | undefined,
): KbReadinessFallback {
  return {
    chatModelId: pickFallbackModel(models, 'KnowledgeQA'),
    embeddingModelId: pickFallbackModel(models, 'Embedding'),
  }
}

/**
 * 横幅分级（任务150/A76 改动 B）。
 *
 * 返回一个库应归入哪一级：
 *   - `blocked`：连问答都不成立（库无模型且公司无默认），需要红色警告；
 *   - `fallback`：问答能走公司默认，但仍有能力缺口（缺上游模型或缺向量模型），
 *     属于**非阻断**信息提示；
 *   - `none`：三项能力齐备，不需要任何提示。
 *
 * 抽成纯函数是为了让「分级口径」被单测锁定——分级若退回「只要 canIngest
 * 为假就报警」，等于把本任务要消灭的误导横幅换个颜色。
 *
 * 任务150 复验修正：**必须把 canEmbed 也算进来**。此前只看 canChat/canIngest，
 * 「公司没配 Embedding + 库也没配」时前两项都为真、canEmbed 为假 → 返回 none，
 * 列表页毫无提示；可用户点进库、点上传才被 KnowledgeBase.vue 拦下，等于把
 * 「提前告知」退化成「试了才知道」。缺向量模型与缺对话模型一样是上传前的硬
 * 前置条件，都应归入 fallback（能聊、暂时不能传），而不是静默 none。
 */
export type KbBannerLevel = 'blocked' | 'fallback' | 'none'

export function kbBannerLevel(
  kb: KbReadinessLike | null | undefined,
  fallback: KbReadinessFallback = {},
): KbBannerLevel {
  const r = evaluateKbReadiness(kb, fallback)
  if (!r.canChat && !r.canIngest) return 'blocked'
  // 任一能力缺口都值得提示：canIngest 是「摘要不回退」，canEmbed 是「索引建不了」，
  // 两者都是上传前的硬阻塞，而 canChat 已由上面的 blocked 分支处理。
  if (!r.canIngest || !r.canEmbed) return 'fallback'
  return 'none'
}

