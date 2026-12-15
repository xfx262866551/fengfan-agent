package service

import (
	"context"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
)

func (s *chunkService) writableChunk(ctx context.Context, id string) (*types.Chunk, error) {
	chunk, _, err := s.writableChunkWithParent(ctx, id)
	return chunk, err
}

func (s *chunkService) writableChunkWithParent(
	ctx context.Context, id string,
) (*types.Chunk, *types.Knowledge, error) {
	tenant, err := writeExecutionTenant(ctx)
	if err != nil {
		return nil, nil, err
	}
	chunk, err := s.chunkRepository.GetChunkByID(ctx, tenant, id)
	if err != nil {
		return nil, nil, err
	}
	if chunk == nil || chunk.ID != id || chunk.TenantID != tenant {
		return nil, nil, apperrors.NewNotFoundError("chunk not found")
	}
	knowledge, _, err := loadKnowledgeWrite(ctx, s.knowledgeRepo, s.kbRepository, chunk.KnowledgeID)
	if err != nil {
		return nil, nil, err
	}
	if chunk.KnowledgeBaseID != knowledge.KnowledgeBaseID {
		return nil, nil, apperrors.NewInternalServerError("chunk does not belong to its knowledge base")
	}
	copyOfChunk := *chunk
	return &copyOfChunk, knowledge, nil
}

func sameChunkDocument(a, b *types.Chunk) bool {
	return a != nil && b != nil && a.TenantID == b.TenantID &&
		a.KnowledgeBaseID == b.KnowledgeBaseID && a.KnowledgeID == b.KnowledgeID
}

// Batch validation is completed before calling the repository. Supplied full
// rows cannot reparent an existing chunk to a different authorized document.
func (s *chunkService) validateChunkWrites(ctx context.Context, chunks []*types.Chunk, create bool) error {
	ids := make([]string, 0, len(chunks))
	for _, chunk := range chunks {
		if chunk == nil || chunk.ID == "" {
			return apperrors.NewBadRequestError("chunk ID cannot be empty")
		}
		ids = append(ids, chunk.KnowledgeID)
	}
	knowledge, err := loadKnowledgeWriteBatch(ctx, s.knowledgeRepo, s.kbRepository, ids)
	if err != nil {
		return err
	}
	parents := make(map[string]*types.Knowledge, len(knowledge))
	for _, row := range knowledge {
		parents[row.ID] = row
	}
	storedByID := make(map[string]*types.Chunk)
	if !create && len(chunks) > 0 {
		chunkIDs := make([]string, 0, len(chunks))
		for _, chunk := range chunks {
			chunkIDs = append(chunkIDs, chunk.ID)
		}
		stored, err := s.chunkRepository.ListChunksByID(ctx, knowledge[0].TenantID, chunkIDs)
		if err != nil {
			return err
		}
		for _, chunk := range stored {
			if chunk != nil {
				storedByID[chunk.ID] = chunk
			}
		}
	}
	for _, chunk := range chunks {
		parent := parents[chunk.KnowledgeID]
		if parent == nil || parent.TenantID != chunk.TenantID || parent.KnowledgeBaseID != chunk.KnowledgeBaseID {
			return apperrors.NewInternalServerError("chunk does not belong to its knowledge document")
		}
		if !create {
			stored := storedByID[chunk.ID]
			if stored == nil || stored.ID != chunk.ID || !sameChunkDocument(stored, chunk) {
				return apperrors.NewInternalServerError("chunk ownership cannot be changed")
			}
		}
	}
	return nil
}

func (s *chunkService) writableChunks(
	ctx context.Context, ids []string,
) ([]*types.Chunk, []*types.Knowledge, error) {
	ids, err := writeResourceIDs(ids)
	if err != nil || len(ids) == 0 {
		return nil, nil, err
	}
	tenant, err := writeExecutionTenant(ctx)
	if err != nil {
		return nil, nil, err
	}
	chunks, err := s.chunkRepository.ListChunksByID(ctx, tenant, ids)
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[string]*types.Chunk, len(chunks))
	for _, chunk := range chunks {
		if chunk != nil {
			byID[chunk.ID] = chunk
		}
	}
	ordered := make([]*types.Chunk, 0, len(ids))
	docIDs := make([]string, 0, len(ids))
	for _, id := range ids {
		if byID[id] == nil {
			return nil, nil, apperrors.NewNotFoundError("chunk not found")
		}
		ordered = append(ordered, byID[id])
		docIDs = append(docIDs, byID[id].KnowledgeID)
	}
	// Rows were loaded from storage already; only their parent grants remain.
	docs, err := loadKnowledgeWriteBatch(ctx, s.knowledgeRepo, s.kbRepository, docIDs)
	return ordered, docs, err
}

// Editing a text chunk may also rewrite its parent and image children. Validate
// those persisted relationships before saving the first revision.
func (s *chunkService) validateDocumentChunkRelations(ctx context.Context, chunk *types.Chunk) error {
	parents := []*types.Chunk{chunk}
	if chunk.ParentChunkID != "" {
		parent, err := s.chunkRepository.GetChunkByID(ctx, chunk.TenantID, chunk.ParentChunkID)
		if err != nil {
			return err
		}
		if parent == nil || parent.ID != chunk.ParentChunkID || !sameChunkDocument(chunk, parent) {
			return apperrors.NewInternalServerError("parent chunk does not belong to its document")
		}
		parents = append(parents, parent)
	}
	for _, parent := range parents {
		children, err := s.chunkRepository.ListChunkByParentID(ctx, chunk.TenantID, parent.ID)
		if err != nil {
			return err
		}
		for _, child := range children {
			if !sameChunkDocument(chunk, child) || child.ParentChunkID != parent.ID {
				return apperrors.NewInternalServerError("child chunk does not belong to its document")
			}
		}
	}
	return nil
}
