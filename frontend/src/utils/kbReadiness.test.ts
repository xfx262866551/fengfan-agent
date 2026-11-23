import assert from 'node:assert/strict'
import test from 'node:test'
import {
  evaluateKbReadiness,
  fallbackFromModels,
  isKbFullyReady,
  kbBannerLevel,
  kbNeedsEmbedding,
  pickFallbackModel,
} from './kbReadiness.ts'

// 任务150/A76 三条**负对照**（方案书 §5.3 强制项）。
//
// 它们的作用不是「证明放松了」，而是证明**没有一刀切放行**：
// 如果哪天有人把 canIngest 也写成「有公司默认就行」，第一条与第三条就会红。

const kbWithoutModels = {
  summary_model_id: '',
  embedding_model_id: '',
  indexing_strategy: { vector_enabled: true, keyword_enabled: false },
}

const kbWithModels = {
  summary_model_id: 'kb-chat-model',
  embedding_model_id: 'kb-embed-model',
  indexing_strategy: { vector_enabled: true, keyword_enabled: false },
}

test('负对照①：无公司默认 + 库无模型 → 三项能力全否（仍显示阻断警告）', () => {
  const r = evaluateKbReadiness(kbWithoutModels, {})
  assert.equal(r.canChat, false, '公司没默认时不能聊，必须继续拦')
  assert.equal(r.canIngest, false, '不能上传')
  assert.equal(r.canEmbed, false, '不能建索引')
  assert.equal(isKbFullyReady(kbWithoutModels, {}), false)
})

test('负对照②：库有模型 + 公司无默认 → 完全就绪，无任何警告', () => {
  const r = evaluateKbReadiness(kbWithModels, {})
  assert.equal(r.canChat, true)
  assert.equal(r.canIngest, true)
  assert.equal(r.canEmbed, true)
  assert.equal(isKbFullyReady(kbWithModels, {}), true,
    '库自己配齐时不该出现任何提示')
})

test('负对照③：库无模型 + 公司有默认 → 可聊不可传（信息提示，非阻断）', () => {
  const r = evaluateKbReadiness(kbWithoutModels, {
    chatModelId: 'company-chat',
    embeddingModelId: 'company-embed',
  })
  assert.equal(r.canChat, true, '后端会回退公司默认，问答可用')
  assert.equal(r.canIngest, false,
    '上传仍必须库自身有模型——后端摘要不回退（knowledge_process.go:1697）')
  assert.equal(r.canEmbed, true, '向量可由公司默认兜底')
  assert.equal(isKbFullyReady(kbWithoutModels, {
    chatModelId: 'company-chat',
    embeddingModelId: 'company-embed',
  }), false)
})

// 边界：缺向量模型是独立的失败面，不能被「有对话模型」掩盖。
test('库有对话模型但缺向量模型时 canEmbed=false（公司也没默认）', () => {
  const r = evaluateKbReadiness({
    summary_model_id: 'kb-chat-model',
    embedding_model_id: '',
    indexing_strategy: { vector_enabled: true },
  }, {})
  assert.equal(r.canIngest, true)
  assert.equal(r.canEmbed, false)
  assert.equal(isKbFullyReady({ summary_model_id: 'kb-chat-model' }, {}), false)
})

// wiki 类库不走向量检索：未声明 embedding 也不该被判不可用。
test('未启用向量与关键词检索时不需要 Embedding 模型', () => {
  const kb = {
    summary_model_id: 'm',
    embedding_model_id: '',
    indexing_strategy: { vector_enabled: false, keyword_enabled: false },
  }
  assert.equal(kbNeedsEmbedding(kb), false)
  assert.equal(evaluateKbReadiness(kb, {}).canEmbed, true)
})

// 历史库没有 indexing_strategy 字段：按「需要向量」处理才能覆盖真实风险。
test('未声明索引策略时按需要向量处理', () => {
  assert.equal(kbNeedsEmbedding({ summary_model_id: 'm' }), true)
  assert.equal(evaluateKbReadiness({ summary_model_id: 'm' }, {}).canEmbed, false)
})

test('nil 库对象一律判不可用', () => {
  const r = evaluateKbReadiness(null, { chatModelId: 'x', embeddingModelId: 'y' })
  assert.deepEqual(r, { canChat: false, canIngest: false, canEmbed: false })
})

// 兜底模型推导必须与后端 PickDefaultModel 同序，否则又会出现
// 「前端警告、后端能答」的新一轮不一致。
test('pickFallbackModel 顺序：用途默认 → 部署默认 → 第一个可用', () => {
  const models = [
    { id: 'first', type: 'KnowledgeQA', status: 'active' },
    { id: 'deployment', type: 'KnowledgeQA', status: 'active', is_default: true },
    { id: 'purpose', type: 'KnowledgeQA', status: 'active', default_for: ['KnowledgeQA'] },
  ]
  assert.equal(pickFallbackModel(models, 'KnowledgeQA'), 'purpose')

  assert.equal(pickFallbackModel(models.slice(0, 2), 'KnowledgeQA'), 'deployment')
  assert.equal(pickFallbackModel(models.slice(0, 1), 'KnowledgeQA'), 'first')
})

test('pickFallbackModel 忽略停用模型与非目标类型', () => {
  const models = [
    { id: 'disabled', type: 'KnowledgeQA', status: 'download_failed', is_default: true },
    { id: 'embed', type: 'Embedding', status: 'active', is_default: true },
    { id: 'live', type: 'KnowledgeQA', status: 'active' },
  ]
  assert.equal(pickFallbackModel(models, 'KnowledgeQA'), 'live')
  assert.equal(pickFallbackModel(models, 'Embedding'), 'embed')
  assert.equal(pickFallbackModel([], 'KnowledgeQA'), undefined)
})

test('fallbackFromModels 一次取到两类默认', () => {
  const fb = fallbackFromModels([
    { id: 'chat-1', type: 'KnowledgeQA', status: 'active' },
    { id: 'embed-1', type: 'Embedding', status: 'active' },
  ])
  assert.equal(fb.chatModelId, 'chat-1')
  assert.equal(fb.embeddingModelId, 'embed-1')
})

// —— 横幅分级（改动 B）——
//
// 这一组锁的是「分级不能退化成只要 canIngest 为假就报警」。真机数据里
// 4 个库只有 1 个没绑模型，且公司有默认模型，此时用户看到必须是**信息条**
// 而不是红色警告；否则等于把原本的误导横幅换了个颜色。
test('横幅分级：库无模型 + 公司有默认 → fallback（信息条，非阻断）', () => {
  assert.equal(
    kbBannerLevel(kbWithoutModels, { chatModelId: 'company-chat', embeddingModelId: 'company-embed' }),
    'fallback',
  )
})

test('横幅分级：库无模型 + 公司无默认 → blocked（红色警告）', () => {
  assert.equal(kbBannerLevel(kbWithoutModels, {}), 'blocked')
})

test('横幅分级：库有模型 → none（无任何提示）', () => {
  assert.equal(kbBannerLevel(kbWithModels, {}), 'none')
})

test('横幅分级：真机 4 库组合只统计那 1 个未绑模型的库', () => {
  // 数据取自 2026-11-23 真机 /api/v1/knowledge-bases（公司默认模型存在）
  const fallback = {
    chatModelId: '062356d6-70bc-4f14-ae73-c8882673a764',
    embeddingModelId: 'b32486fc-2600-43e5-9136-b558184eb02f',
  }
  const realKbs = [
    { name: '公司行政与差旅制度库', summary_model_id: fallback.chatModelId, embedding_model_id: fallback.embeddingModelId, indexing_strategy: { vector_enabled: true, keyword_enabled: true } },
    { name: '研发部知识库', summary_model_id: fallback.chatModelId, embedding_model_id: fallback.embeddingModelId, indexing_strategy: { vector_enabled: true, keyword_enabled: true } },
    { name: '公司知识库', summary_model_id: fallback.chatModelId, embedding_model_id: fallback.embeddingModelId, indexing_strategy: { vector_enabled: true, keyword_enabled: true } },
    { name: '我的知识库', summary_model_id: '', embedding_model_id: '', indexing_strategy: { vector_enabled: true, keyword_enabled: true } },
  ]
  const levels = realKbs.map((kb) => kbBannerLevel(kb, fallback))
  assert.deepEqual(levels, ['none', 'none', 'none', 'fallback'])
  assert.equal(levels.filter((l) => l === 'blocked').length, 0,
    '公司有默认模型时不得出现红色阻断——那正是本任务要消灭的误导')
  assert.equal(levels.filter((l) => l === 'fallback').length, 1)
})

// —— 复验修正：canEmbed 必须参与分级 ——
//
// 缺口：公司没配 Embedding + 库也没配时，canChat/canIngest 都为真、canEmbed 为假。
// 旧分级只看前两项 → 返回 none，列表页毫无提示，用户点进库、点上传才被
// KnowledgeBase.vue 拦住。缺向量模型和缺对话模型一样是上传前的硬前置条件。
test('复验回归：有对话模型但缺向量模型（公司也没有）→ fallback，不是 none', () => {
  const kb = {
    summary_model_id: 'kb-chat',
    embedding_model_id: '',
    indexing_strategy: { vector_enabled: true, keyword_enabled: true },
  }
  assert.equal(kbBannerLevel(kb, { chatModelId: 'kb-chat' }), 'fallback',
    '能聊但建不了索引，必须在列表页提前提示，不能等用户点上传')
  assert.equal(isKbFullyReady(kb, { chatModelId: 'kb-chat' }), false)
})

test('复验回归：缺向量模型同样计入真机 4 库组合', () => {
  // 假设公司没配 Embedding：3 个已绑向量模型的库仍就绪，第 4 个双重缺口
  const fallback = { chatModelId: '062356d6-70bc-4f14-ae73-c8882673a764' }
  const levels = [
    { summary_model_id: fallback.chatModelId, embedding_model_id: 'e1', indexing_strategy: { vector_enabled: true, keyword_enabled: true } },
    { summary_model_id: fallback.chatModelId, embedding_model_id: 'e1', indexing_strategy: { vector_enabled: true, keyword_enabled: true } },
    { summary_model_id: fallback.chatModelId, embedding_model_id: 'e1', indexing_strategy: { vector_enabled: true, keyword_enabled: true } },
    { summary_model_id: '', embedding_model_id: '', indexing_strategy: { vector_enabled: true, keyword_enabled: true } },
  ].map((kb) => kbBannerLevel(kb, fallback))
  assert.deepEqual(levels, ['none', 'none', 'none', 'fallback'])
})

test('复验回归：不走向量/关键词检索的库不因缺 Embedding 被提示', () => {
  const kb = {
    summary_model_id: 'kb-chat',
    embedding_model_id: '',
    indexing_strategy: { vector_enabled: false, keyword_enabled: false },
  }
  assert.equal(kbBannerLevel(kb, {}), 'none',
    '纯 wiki 型库不需要向量模型，不应出现提示')
})
