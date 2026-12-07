package repository

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestSQLiteBlobJSONColumns_ChunkAndModelUsageQueries(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Chunk{}, &types.KnowledgeBase{}, &types.CustomAgent{}))

	ctx := context.Background()

	// Force raw []byte (BLOB storage class in SQLite 3.46) into JSON columns.
	faqMetaBlob := []byte(`{"standard_question":"如何申请跨部门知识库借调？","similar_questions":["怎么借调其他部门知识库"]}`)
	docMetaBlob := []byte(`{"generated_questions":["企业云连接器如何增量同步？","受限文档ACL如何生效？"]}`)
	require.NoError(t, db.Exec(
		`INSERT INTO chunks (id, tenant_id, knowledge_base_id, knowledge_id, chunk_type, status, is_enabled, flags, metadata, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, datetime('now'), datetime('now'))`,
		"faq-blob-1", uint64(10), "kb-faq-1", "kg-faq-1", string(types.ChunkTypeFAQ), int(types.ChunkStatusIndexed), true, 0, faqMetaBlob,
	).Error)
	require.NoError(t, db.Exec(
		`INSERT INTO chunks (id, tenant_id, knowledge_base_id, knowledge_id, chunk_type, status, is_enabled, flags, metadata, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, datetime('now'), datetime('now'))`,
		"doc-blob-1", uint64(10), "kb-doc-1", "kg-doc-1", string(types.ChunkTypeText), int(types.ChunkStatusIndexed), true, 0, docMetaBlob,
	).Error)

	chunkRepo := NewChunkRepository(db)

	dupStandard, err := chunkRepo.FindFAQChunkWithDuplicateQuestion(ctx, 10, "kb-faq-1", "", []string{"如何申请跨部门知识库借调？"})
	require.NoError(t, err)
	require.NotNil(t, dupStandard)
	assert.Equal(t, "faq-blob-1", dupStandard.ID)

	dupSimilar, err := chunkRepo.FindFAQChunkWithDuplicateQuestion(ctx, 10, "kb-faq-1", "", []string{"怎么借调其他部门知识库"})
	require.NoError(t, err)
	require.NotNil(t, dupSimilar)
	assert.Equal(t, "faq-blob-1", dupSimilar.ID)

	recentDocs, err := chunkRepo.ListRecentDocumentChunksWithQuestions(ctx, 10, []string{"kb-doc-1"}, nil, 5)
	require.NoError(t, err)
	require.Len(t, recentDocs, 1)
	assert.Equal(t, "doc-blob-1", recentDocs[0].ID)

	// Force raw []byte (BLOB) into knowledge_bases and custom_agents JSON config columns.
	require.NoError(t, db.Exec(
		`INSERT INTO knowledge_bases (id, name, tenant_id, embedding_model_id, summary_model_id, vlm_config, wiki_config, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, datetime('now'), datetime('now'))`,
		"kb-blob-1", "Blob KB", uint64(10), "emb-0", "sum-0",
		[]byte(`{"model_id":"vlm-model-blob"}`),
		[]byte(`{"synthesis_model_id":"wiki-synth-blob"}`),
	).Error)
	require.NoError(t, db.Exec(
		`INSERT INTO custom_agents (id, name, tenant_id, config, created_at, updated_at)
		 VALUES (?, ?, ?, ?, datetime('now'), datetime('now'))`,
		"agent-blob-1", "Blob Agent", uint64(10),
		[]byte(`{"model_id":"chat-model-blob","sandbox_config_id":"sbx-blob-7","question_suggestions":{"follow_ups":{"model_id":"followup-blob"}}}`),
	).Error)

	var kbCount int64
	require.NoError(t, scopeKnowledgeBasesByModelID(db.Model(&types.KnowledgeBase{}), "vlm-model-blob").Count(&kbCount).Error)
	assert.Equal(t, int64(1), kbCount)

	require.NoError(t, scopeKnowledgeBasesByModelID(db.Model(&types.KnowledgeBase{}), "wiki-synth-blob").Count(&kbCount).Error)
	assert.Equal(t, int64(1), kbCount)

	var agentCount int64
	require.NoError(t, scopeCustomAgentsByModelID(db.Model(&types.CustomAgent{}), "followup-blob").Count(&agentCount).Error)
	assert.Equal(t, int64(1), agentCount)

	require.NoError(t, scopeCustomAgentsBySandboxConfigID(db.Model(&types.CustomAgent{}), "sbx-blob-7").Count(&agentCount).Error)
	assert.Equal(t, int64(1), agentCount)
}
