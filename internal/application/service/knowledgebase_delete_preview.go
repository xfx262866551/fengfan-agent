package service

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// KnowledgeBaseDeletePreviewService deliberately has no task, audit, FAQ, or
// mutating service dependencies. Authorization belongs to the HTTP boundary.
// A separate service avoids expanding KnowledgeBaseService and its mocks.
type KnowledgeBaseDeletePreviewService struct{ db *gorm.DB }

func NewKnowledgeBaseDeletePreviewService(db *gorm.DB) *KnowledgeBaseDeletePreviewService {
	return &KnowledgeBaseDeletePreviewService{db: db}
}

// PreviewKnowledgeBaseDelete performs one SELECT so every counter is observed
// in the same statement snapshot. In particular, do not reuse the UI document
// listing (which excludes deleting rows), or FAQ get-or-create helpers.
func (s *KnowledgeBaseDeletePreviewService) PreviewKnowledgeBaseDelete(ctx context.Context, kb *types.KnowledgeBase) (*types.KnowledgeBaseDeletePreview, error) {
	if s == nil || s.db == nil || kb == nil || kb.ID == "" || kb.TenantID == 0 {
		return nil, fmt.Errorf("knowledge base delete preview requires a database and an authorized knowledge base")
	}
	var preview types.KnowledgeBaseDeletePreview
	err := s.db.WithContext(ctx).Raw(`SELECT
 (SELECT COUNT(*) FROM knowledges WHERE tenant_id = @tenant AND knowledge_base_id = @kb AND deleted_at IS NULL) AS knowledge_count,
 (SELECT COUNT(*) FROM knowledges WHERE tenant_id = @tenant AND knowledge_base_id = @kb AND deleted_at IS NULL AND (type <> @faq OR type IS NULL)) AS document_count,
 (SELECT COUNT(*) FROM knowledges WHERE tenant_id = @tenant AND knowledge_base_id = @kb AND deleted_at IS NULL AND type = @faq) AS faq_container_count,
 (SELECT COUNT(*) FROM chunks WHERE tenant_id = @tenant AND knowledge_base_id = @kb AND deleted_at IS NULL) AS chunk_count,
 (SELECT COUNT(*) FROM chunks WHERE tenant_id = @tenant AND knowledge_base_id = @kb AND deleted_at IS NULL AND chunk_type = @faq) AS faq_entry_count,
 (SELECT COUNT(*) FROM wiki_pages WHERE tenant_id = @tenant AND knowledge_base_id = @kb AND deleted_at IS NULL) AS wiki_page_count,
 (SELECT COUNT(*) FROM wiki_folders WHERE tenant_id = @tenant AND knowledge_base_id = @kb AND deleted_at IS NULL) AS wiki_folder_count,
 (SELECT COUNT(*) FROM data_sources WHERE tenant_id = @tenant AND knowledge_base_id = @kb AND deleted_at IS NULL) AS data_source_count,
 (SELECT COUNT(*) FROM kb_shares WHERE knowledge_base_id = @kb AND deleted_at IS NULL) AS share_count,
 (SELECT COALESCE(SUM(storage_size), 0) FROM knowledges WHERE tenant_id = @tenant AND knowledge_base_id = @kb AND deleted_at IS NULL) AS storage_bytes`,
		sql.Named("tenant", kb.TenantID), sql.Named("kb", kb.ID), sql.Named("faq", types.KnowledgeTypeFAQ)).Scan(&preview).Error
	if err != nil {
		return nil, fmt.Errorf("aggregate knowledge base delete preview: %w", err)
	}
	preview.KnowledgeBaseID, preview.Name, preview.Type = kb.ID, kb.Name, kb.Type
	preview.VectorIndexCleanup, preview.Irreversible = true, true
	return &preview, nil
}
