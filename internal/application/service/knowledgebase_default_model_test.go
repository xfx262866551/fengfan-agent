package service

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务150/A76 改动 E1：建库时自动绑定公司默认对话模型。
//
// 背景：任务147 把模型配置收归公司管理员后，前端建库不再传 summary_model_id，
// 新库一律空模型 → 列表页显示未就绪、上传后摘要在 knowledge_process.go:1697
// 直接失败。这一组测试锁定两条边界：
//   - 未指定 → 自动取公司默认（新库从出生就完整）；
//   - 已指定 → 保持调用方的选择，绝不被默认值覆盖。

func newKBServiceWithModels(repo *fakeKBRepo, models ...*types.Model) *knowledgeBaseService {
	svc := newPR3KBService(repo, &fakeRegistry{registered: map[string]struct{}{}}, &fakeOwnership{})
	svc.modelService = &stubModelService{availableModels: models}
	return svc
}

func activeChatModel(id string, isDefault bool) *types.Model {
	return &types.Model{
		ID:        id,
		TenantID:  1,
		Name:      "channel-" + id,
		Type:      types.ModelTypeKnowledgeQA,
		Status:    types.ModelStatusActive,
		IsDefault: isDefault,
	}
}

func TestCreateKnowledgeBaseBindsDefaultChatModel(t *testing.T) {
	repo := newFakeKBRepo()
	svc := newKBServiceWithModels(repo,
		activeChatModel("model-default", true),
		activeChatModel("model-other", false),
	)

	kb, err := svc.CreateKnowledgeBase(ctxWithTenant(1), &types.KnowledgeBase{Name: "kb"})
	require.NoError(t, err)
	assert.Equal(t, "model-default", kb.SummaryModelID,
		"未指定模型的新库必须自动绑定公司默认，否则一建出来就是未就绪状态")
	// 落库的也是绑定后的值（不是只在返回值上修饰）。
	assert.Equal(t, "model-default", repo.rows[kb.ID].SummaryModelID)
}

func TestCreateKnowledgeBaseKeepsExplicitModel(t *testing.T) {
	repo := newFakeKBRepo()
	svc := newKBServiceWithModels(repo,
		activeChatModel("model-default", true),
		activeChatModel("model-explicit", false),
	)

	kb, err := svc.CreateKnowledgeBase(ctxWithTenant(1), &types.KnowledgeBase{
		Name:           "kb",
		SummaryModelID: "model-explicit",
	})
	require.NoError(t, err)
	assert.Equal(t, "model-explicit", kb.SummaryModelID,
		"调用方显式指定的模型优先，不得被公司默认覆盖")
}

// TestCreateKnowledgeBaseWithoutAnyModelStaysEmpty：公司一个对话模型都没配时
// 不编造绑定。库仍能创建（用户可以先建库再让管理员配模型），只是保持空。
func TestCreateKnowledgeBaseWithoutAnyModelStaysEmpty(t *testing.T) {
	repo := newFakeKBRepo()
	svc := newKBServiceWithModels(repo) // 没有任何模型

	kb, err := svc.CreateKnowledgeBase(ctxWithTenant(1), &types.KnowledgeBase{Name: "kb"})
	require.NoError(t, err)
	assert.Empty(t, kb.SummaryModelID, "没有默认模型时不应编造一个 id")
}

// TestCreateKnowledgeBaseIgnoresInactiveDefault：停用的模型不能当默认。
// 与后端 PickDefaultModel 的 active 过滤保持同一口径。
func TestCreateKnowledgeBaseIgnoresInactiveDefault(t *testing.T) {
	repo := newFakeKBRepo()
	inactive := activeChatModel("model-disabled", true)
	inactive.Status = types.ModelStatusDownloadFailed
	svc := newKBServiceWithModels(repo, inactive, activeChatModel("model-live", false))

	kb, err := svc.CreateKnowledgeBase(ctxWithTenant(1), &types.KnowledgeBase{Name: "kb"})
	require.NoError(t, err)
	assert.Equal(t, "model-live", kb.SummaryModelID,
		"停用模型不可作默认；应落到第一个可用模型")
}

func activeEmbeddingModel(id string, isDefault bool) *types.Model {
	return &types.Model{
		ID:        id,
		TenantID:  1,
		Name:      "embed-" + id,
		Type:      types.ModelTypeEmbedding,
		Status:    types.ModelStatusActive,
		IsDefault: isDefault,
	}
}

func TestCreateKnowledgeBaseBindsDefaultEmbeddingModelForRAG(t *testing.T) {
	repo := newFakeKBRepo()
	svc := newKBServiceWithModels(repo,
		activeChatModel("chat-def", true),
		activeEmbeddingModel("embed-def", true),
		activeEmbeddingModel("embed-other", false),
	)

	kb, err := svc.CreateKnowledgeBase(ctxWithTenant(1), &types.KnowledgeBase{
		Name:             "rag-kb",
		IndexingStrategy: types.IndexingStrategy{VectorEnabled: true, KeywordEnabled: true},
	})
	require.NoError(t, err)
	assert.Equal(t, "embed-def", kb.EmbeddingModelID,
		"RAG 知识库未显式传入 EmbeddingModelID 时必须自动绑定公司默认 Embedding 模型")
	assert.Equal(t, "embed-def", repo.rows[kb.ID].EmbeddingModelID)
}

func TestCreateKnowledgeBaseKeepsExplicitEmbeddingModel(t *testing.T) {
	repo := newFakeKBRepo()
	svc := newKBServiceWithModels(repo,
		activeChatModel("chat-def", true),
		activeEmbeddingModel("embed-def", true),
		activeEmbeddingModel("embed-explicit", false),
	)

	kb, err := svc.CreateKnowledgeBase(ctxWithTenant(1), &types.KnowledgeBase{
		Name:             "rag-kb",
		EmbeddingModelID: "embed-explicit",
		IndexingStrategy: types.IndexingStrategy{VectorEnabled: true},
	})
	require.NoError(t, err)
	assert.Equal(t, "embed-explicit", kb.EmbeddingModelID)
}

func TestCreateKnowledgeBaseSkipsEmbeddingForWikiOnlyKB(t *testing.T) {
	repo := newFakeKBRepo()
	svc := newKBServiceWithModels(repo,
		activeChatModel("chat-def", true),
		activeEmbeddingModel("embed-def", true),
	)

	kb, err := svc.CreateKnowledgeBase(ctxWithTenant(1), &types.KnowledgeBase{
		Name:             "wiki-kb",
		IndexingStrategy: types.IndexingStrategy{WikiEnabled: true},
	})
	require.NoError(t, err)
	assert.Empty(t, kb.EmbeddingModelID, "纯 Wiki 知识库不需要 Embedding 模型，不应强制绑定")
}

func TestCreateKnowledgeBaseWithoutEmbeddingModelStaysEmpty(t *testing.T) {
	repo := newFakeKBRepo()
	svc := newKBServiceWithModels(repo, activeChatModel("chat-def", true))

	kb, err := svc.CreateKnowledgeBase(ctxWithTenant(1), &types.KnowledgeBase{
		Name:             "rag-no-embed",
		IndexingStrategy: types.IndexingStrategy{VectorEnabled: true},
	})
	require.NoError(t, err)
	assert.Empty(t, kb.EmbeddingModelID)
}
