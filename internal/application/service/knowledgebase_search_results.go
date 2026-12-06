package service

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/searchutil"
	"github.com/Tencent/WeKnora/internal/types"
)

// processSearchResults handles the processing of search results, optimizing database queries.
func (s *knowledgeBaseService) processSearchResults(ctx context.Context,
	chunks []*types.IndexWithScore,
	primaryLimit int,
	skipEnrichment bool,
) ([]*types.SearchResult, error) {
	return s.processSearchResultsWithExpiry(ctx, chunks, primaryLimit, skipEnrichment, nil)
}

// processSearchResultsWithExpiry 是带过期策略的结果装配（任务177/A88）。
//
// 策略只影响两件事，且**都不删数据**：
//   - exclude：丢弃属于过期文档的候选与补充分块——这是父块/FAQ 兜底路径的
//     唯一过滤点，引擎侧的 ExcludeKnowledgeIDs 对 chunk_id 直查无效；
//   - demote：对过期文档的分块乘 DemoteExpiryWeight，并在结果上写
//     is_expired=true + expires_at，供前端渲染「已过期参考」角标。
//
// 任务176/177 返工（P1-1/P1-2）：策略是**逐库**属性。policyByKB 由调用方按
// 本次检索范围内的库各取自己的策略传入（租户无关）；传 nil 时按候选自带的
// 库归属现查一次。两个动作**独立执行、互不跳过**：同一批结果里 exclude 库的
// 过期文档被过滤，demote 库的过期文档降权标注，remind_only 库原样不动。
func (s *knowledgeBaseService) processSearchResultsWithExpiry(ctx context.Context,
	chunks []*types.IndexWithScore,
	primaryLimit int,
	skipEnrichment bool,
	policyByKB map[string]types.ExpiryRetrievalPolicy,
) ([]*types.SearchResult, error) {
	if policyByKB == nil {
		// 兼容只拿到候选的调用方（rerank 路径）：按候选的库归属反查策略。
		policyByKB = s.expiryPolicyByChunks(ctx, chunks)
	}
	// 步骤 A：exclude 逐库过滤。没有 exclude 库时整段跳过（零额外查询）。
	if hasPolicy(policyByKB, types.ExpiryPolicyExclude) {
		chunks = s.dropKnownExpiredChunks(ctx, chunks)
	}
	results, err := s.processSearchResultsAtRevisions(ctx, chunks, primaryLimit, skipEnrichment, nil)
	if err != nil || len(results) == 0 {
		return results, err
	}
	// 步骤 B：demote 逐库降权与透传。**不因上一步有 exclude 库而早退**——
	// 同一组里同时存在 exclude 与 demote 库时两者都要生效。
	s.applyPerKBDemote(ctx, results, policyByKB)
	return results, err
}

// applyPerKBDemote 对「所属库策略为 demote」的结果降权并透传 is_expired/expires_at。
//
// 逐库判断（返工 P1-2）：remind_only 库的结果既不打标也不降权；exclude 库的
// 过期结果已在更早一步被丢弃，这里只可能看到它未过期的那些（也不该标注，
// 因为该库不打算「提醒」）。**没有 demote 库时整段跳过**，零额外查询。
func (s *knowledgeBaseService) applyPerKBDemote(
	ctx context.Context,
	results []*types.SearchResult,
	policyByKB map[string]types.ExpiryRetrievalPolicy,
) {
	if len(results) == 0 || !hasPolicy(policyByKB, types.ExpiryPolicyDemote) {
		return
	}
	now := time.Now()
	ids := make([]string, 0, len(results))
	seen := make(map[string]bool, len(results))
	for _, r := range results {
		if r == nil || r.KnowledgeID == "" || seen[r.KnowledgeID] {
			continue
		}
		// 只对**所属库策略为 demote** 的结果取有效期：remind_only 库不标注。
		if policyForKB(policyByKB, r.KnowledgeBaseID) != types.ExpiryPolicyDemote {
			continue
		}
		seen[r.KnowledgeID] = true
		ids = append(ids, r.KnowledgeID)
	}
	if len(ids) == 0 {
		return
	}
	idx := s.buildKnowledgeExpiryIndex(ctx, ids)
	if idx == nil {
		return
	}
	applyDemoteExpiryToResults(results, idx, now)
	sortSearchResultsByScoreDesc(results)
}

func (s *knowledgeBaseService) processSearchResultsAtRevisions(
	ctx context.Context,
	chunks []*types.IndexWithScore,
	primaryLimit int,
	skipEnrichment bool,
	expectedRevisions map[string]int,
) ([]*types.SearchResult, error) {
	if len(chunks) == 0 {
		return nil, nil
	}

	tenantID := types.MustTenantIDFromContext(ctx)

	chunks = chunks[:min(len(chunks), maxRetrievalPoolSize)]
	knowledgeIDs := make([]string, 0, len(chunks))
	seenKnowledge := make(map[string]bool, len(chunks))
	for _, chunk := range chunks {
		if !seenKnowledge[chunk.KnowledgeID] {
			knowledgeIDs = append(knowledgeIDs, chunk.KnowledgeID)
			seenKnowledge[chunk.KnowledgeID] = true
		}
	}

	// Batch fetch knowledge data (include shared KB so cross-tenant retrieval works)
	logger.Infof(ctx, "Fetching knowledge data for %d IDs", len(knowledgeIDs))
	knowledgeMap, err := s.fetchKnowledgeDataWithShared(ctx, tenantID, knowledgeIDs)
	if err != nil {
		return nil, err
	}

	// Cancellation preserves partial index data for a later retry. Exclude
	// those hits before they can take a result slot or supply enrichment.
	// 任务218/A124：后置文档级 ACL 二次校验（兜底 FAQ/别名扩展/图谱/父块直查路径，失败严格阻断）。
	var aclDenied map[string]struct{}
	if s.docACLChecker != nil && len(knowledgeMap) > 0 {
		kbSet := make(map[string]struct{}, len(knowledgeMap))
		kbList := make([]string, 0, len(knowledgeMap))
		for _, k := range knowledgeMap {
			if k != nil && k.KnowledgeBaseID != "" {
				if _, seen := kbSet[k.KnowledgeBaseID]; !seen {
					kbSet[k.KnowledgeBaseID] = struct{}{}
					kbList = append(kbList, k.KnowledgeBaseID)
				}
			}
		}
		if len(kbList) > 0 {
			deniedIDs, aclErr := s.docACLChecker.DeniedKnowledgeIDsForCaller(ctx, kbList)
			if aclErr != nil {
				return nil, aclErr
			}
			if len(deniedIDs) > 0 {
				aclDenied = make(map[string]struct{}, len(deniedIDs))
				for _, did := range deniedIDs {
					aclDenied[did] = struct{}{}
				}
			}
		}
	}

	candidates := make([]*types.IndexWithScore, 0, len(chunks))
	chunkIDs := make([]string, 0, len(chunks))
	for _, chunk := range chunks {
		knowledge := knowledgeMap[chunk.KnowledgeID]
		if knowledge == nil || knowledge.ParseStatus == types.ParseStatusCancelled {
			continue
		}
		if aclDenied != nil {
			if _, denied := aclDenied[chunk.KnowledgeID]; denied {
				continue
			}
		}
		candidates = append(candidates, chunk)
		chunkIDs = append(chunkIDs, chunk.ChunkID)
	}
	if len(candidates) == 0 {
		return nil, nil
	}

	// Batch fetch chunks (include shared KB chunks)
	logger.Infof(ctx, "Fetching chunk data for %d IDs", len(chunkIDs))
	allChunks, err := s.listChunksByIDWithShared(ctx, tenantID, chunkIDs)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"tenant_id": tenantID,
			"chunk_ids": chunkIDs,
		})
		return nil, err
	}
	logger.Infof(ctx, "Chunk data fetched successfully, count: %d", len(allChunks))

	// A stale index hit can refer to a removed, disabled, or unsynchronized
	// chunk. Hydrate the bounded candidate pool before spending primary slots.
	candidateMap := make(map[string]*types.Chunk, len(allChunks))
	for _, chunk := range allChunks {
		candidateMap[chunk.ID] = chunk
	}
	selected := make([]*types.IndexWithScore, 0, min(primaryLimit, len(candidates)))
	selectedKnowledge := make(map[string]*types.Knowledge)
	chunkMap := make(map[string]*types.Chunk)
	allChunks = nil
	for _, candidate := range candidates {
		chunk := candidateMap[candidate.ChunkID]
		if !s.isSearchableChunk(chunk) || chunkMap[candidate.ChunkID] != nil {
			continue
		}
		// A rerank score describes the scored revision. A changed chunk must
		// neither consume a primary slot nor seed context enrichment.
		if expected, ok := expectedRevisions[chunk.ID]; ok && expected != chunk.ContentRevision {
			continue
		}
		selected = append(selected, candidate)
		selectedKnowledge[candidate.KnowledgeID] = knowledgeMap[candidate.KnowledgeID]
		chunkMap[chunk.ID] = chunk
		allChunks = append(allChunks, chunk)
		if len(selected) == primaryLimit {
			break
		}
	}
	index := s.buildChunkIndex(selected)

	if !skipEnrichment {
		additionalChunkIDs := s.collectEnrichmentChunkIDs(ctx, allChunks, index)
		if len(additionalChunkIDs) > 0 {
			logger.Infof(ctx, "Fetching %d additional chunks", len(additionalChunkIDs))
			additionalChunks, err := s.listChunksByIDWithShared(ctx, tenantID, additionalChunkIDs)
			if err != nil {
				logger.Warnf(ctx, "Failed to fetch some additional chunks: %v", err)
			} else {
				for _, chunk := range additionalChunks {
					chunkMap[chunk.ID] = chunk
				}
				// Second round: only needed when image chunks are among primary
				// results (image → text resolved above, now text → parent_text).
				// For normal text-only results this is a no-op.
				if s.hasImageChunks(allChunks) {
					parentIDs := s.collectParentChunkIDs(additionalChunks, index)
					if len(parentIDs) > 0 {
						logger.Infof(ctx, "Fetching %d second-level parent chunks", len(parentIDs))
						parentChunks, err := s.listChunksByIDWithShared(ctx, tenantID, parentIDs)
						if err != nil {
							logger.Warnf(ctx, "Failed to fetch second-level parent chunks: %v", err)
						} else {
							for _, chunk := range parentChunks {
								chunkMap[chunk.ID] = chunk
							}
						}
					}
				}
			}
		}
	}

	// Build final search results
	searchResults := s.assembleSearchResults(ctx, selected, chunkMap, selectedKnowledge, index, skipEnrichment)

	// Results can come from org-shared KBs owned by another workspace; the
	// chunks above were already permission checked, so look up their image
	// children without the caller-tenant filter (#3342).
	searchutil.EnrichSearchResultsImageInfoOnly(ctx, s.chunkRepo, searchResults)

	logger.Infof(ctx, "Search results processed, total: %d", len(searchResults))
	return searchResults, nil
}

// chunkIndex holds pre-computed lookup structures for processing search results.
type chunkIndex struct {
	chunkIDs        []string
	scores          map[string]float64
	vectorScores    map[string]float64
	matchTypes      map[string]types.MatchType
	matchedContents map[string]string
	processedIDs    map[string]bool // tracks all IDs (chunk + enrichment) to avoid duplicates
}

// buildChunkIndex collects chunk IDs and builds score/matchType maps
// from the raw retrieval results.
func (s *knowledgeBaseService) buildChunkIndex(chunks []*types.IndexWithScore) *chunkIndex {
	idx := &chunkIndex{
		scores:          make(map[string]float64, len(chunks)),
		vectorScores:    make(map[string]float64, len(chunks)),
		matchTypes:      make(map[string]types.MatchType, len(chunks)),
		matchedContents: make(map[string]string, len(chunks)),
		processedIDs:    make(map[string]bool, len(chunks)*2),
	}

	for _, chunk := range chunks {
		idx.chunkIDs = append(idx.chunkIDs, chunk.ChunkID)
		idx.scores[chunk.ChunkID] = chunk.Score
		idx.vectorScores[chunk.ChunkID] = chunk.VectorScore
		idx.matchTypes[chunk.ChunkID] = chunk.MatchType
		idx.matchedContents[chunk.ChunkID] = chunk.Content
	}
	return idx
}

// collectEnrichmentChunkIDs gathers IDs for parent, related, and nearby chunks
// that should be fetched to enrich the search results.
func (s *knowledgeBaseService) collectEnrichmentChunkIDs(
	ctx context.Context,
	allChunks []*types.Chunk,
	idx *chunkIndex,
) []string {
	// Mark all primary chunks as processed
	for _, chunk := range allChunks {
		idx.processedIDs[chunk.ID] = true
	}

	var additionalIDs []string

	for _, chunk := range allChunks {
		// Collect parent chunks
		if chunk.ParentChunkID != "" && !idx.processedIDs[chunk.ParentChunkID] {
			additionalIDs = append(additionalIDs, chunk.ParentChunkID)
			idx.processedIDs[chunk.ParentChunkID] = true
			idx.scores[chunk.ParentChunkID] = idx.scores[chunk.ID]
			idx.matchTypes[chunk.ParentChunkID] = types.MatchTypeParentChunk
		}

		// Collect related chunks
		relationChunkIDs := s.collectRelatedChunkIDs(chunk, idx.processedIDs)
		for _, chunkID := range relationChunkIDs {
			additionalIDs = append(additionalIDs, chunkID)
			idx.matchTypes[chunkID] = types.MatchTypeRelationChunk
		}

		// Add nearby chunks (prev and next) for text chunks
		if slices.Contains([]string{types.ChunkTypeText}, chunk.ChunkType) {
			if chunk.NextChunkID != "" && !idx.processedIDs[chunk.NextChunkID] {
				additionalIDs = append(additionalIDs, chunk.NextChunkID)
				idx.processedIDs[chunk.NextChunkID] = true
				idx.matchTypes[chunk.NextChunkID] = types.MatchTypeNearByChunk
			}
			if chunk.PreChunkID != "" && !idx.processedIDs[chunk.PreChunkID] {
				additionalIDs = append(additionalIDs, chunk.PreChunkID)
				idx.processedIDs[chunk.PreChunkID] = true
				idx.matchTypes[chunk.PreChunkID] = types.MatchTypeNearByChunk
			}
		}
	}

	return additionalIDs
}

// collectParentChunkIDs returns unprocessed parent IDs from the given chunks.
// Unlike collectEnrichmentChunkIDs, this only resolves parent links without
// expanding nearby or related chunks, making it suitable for second-round
// parent chain resolution (e.g., text → parent_text after image → text).
func (s *knowledgeBaseService) collectParentChunkIDs(
	chunks []*types.Chunk,
	idx *chunkIndex,
) []string {
	var ids []string
	for _, chunk := range chunks {
		if chunk.ParentChunkID != "" && !idx.processedIDs[chunk.ParentChunkID] {
			ids = append(ids, chunk.ParentChunkID)
			idx.processedIDs[chunk.ParentChunkID] = true
			idx.scores[chunk.ParentChunkID] = idx.scores[chunk.ID]
			idx.matchTypes[chunk.ParentChunkID] = types.MatchTypeParentChunk
		}
	}
	return ids
}

// hasImageChunks returns true if any chunk is one of the image child types.
func (s *knowledgeBaseService) hasImageChunks(chunks []*types.Chunk) bool {
	for _, c := range chunks {
		if types.IsImageChildChunkType(c.ChunkType) {
			return true
		}
	}
	return false
}

// assembleSearchResults builds the final []*types.SearchResult from chunk data and knowledge data.
// Primary results (from input chunks) are added first in order, then enrichment results.
func (s *knowledgeBaseService) assembleSearchResults(
	ctx context.Context,
	inputChunks []*types.IndexWithScore,
	chunkMap map[string]*types.Chunk,
	knowledgeMap map[string]*types.Knowledge,
	idx *chunkIndex,
	skipEnrichment bool,
) []*types.SearchResult {
	var searchResults []*types.SearchResult
	addedChunkIDs := make(map[string]bool)
	const maxInvalidChunkLog = 8
	invalidChunkCnt := 0
	invalidChunkSamples := make([]string, 0, maxInvalidChunkLog)

	// First pass: Add results in the original order from input chunks
	for _, inputChunk := range inputChunks {
		chunk, exists := chunkMap[inputChunk.ChunkID]
		if !exists {
			logger.Debugf(ctx, "Chunk not found in chunkMap: %s", inputChunk.ChunkID)
			continue
		}
		if !s.isSearchableChunk(chunk) {
			invalidChunkCnt++
			if len(invalidChunkSamples) < maxInvalidChunkLog {
				invalidChunkSamples = append(invalidChunkSamples, chunk.ID+":"+chunk.ChunkType)
			}
			continue
		}
		if addedChunkIDs[chunk.ID] {
			continue
		}

		score := idx.scores[chunk.ID]
		if knowledge, ok := knowledgeMap[chunk.KnowledgeID]; ok {
			matchType := idx.matchTypes[chunk.ID]
			matchedContent := idx.matchedContents[chunk.ID]
			result := s.buildSearchResult(chunk, knowledge, score, matchType, matchedContent)
			result.VectorScore = idx.vectorScores[chunk.ID]
			searchutil.CaptureImageEvidence(result)
			searchResults = append(searchResults, result)
			addedChunkIDs[chunk.ID] = true
		} else {
			logger.Warnf(ctx, "Knowledge not found for chunk: %s, knowledge_id: %s", chunk.ID, chunk.KnowledgeID)
		}
	}
	if invalidChunkCnt > 0 {
		logger.Debugf(ctx,
			"Skip non-searchable chunks in search results: total=%d sampled=%d samples=%v",
			invalidChunkCnt, len(invalidChunkSamples), invalidChunkSamples,
		)
	}

	// Second pass: Add enrichment chunks (parent, nearby, relation)
	if !skipEnrichment {
		for chunkID, chunk := range chunkMap {
			if addedChunkIDs[chunkID] || !s.isSearchableChunk(chunk) {
				continue
			}

			score, hasScore := idx.scores[chunkID]
			if !hasScore || score <= 0 {
				score = 0.0
			}

			if knowledge, ok := knowledgeMap[chunk.KnowledgeID]; ok {
				matchType := types.MatchTypeParentChunk
				if specificType, exists := idx.matchTypes[chunkID]; exists {
					matchType = specificType
				} else {
					logger.Warnf(ctx, "Unkonwn match type for chunk: %s", chunkID)
					continue
				}
				matchedContent := idx.matchedContents[chunkID]
				searchResults = append(searchResults, s.buildSearchResult(chunk, knowledge, score, matchType, matchedContent))
			}
		}
	}

	logSearchResultChunkTypes(ctx, searchResults)
	return searchResults
}

// logSearchResultChunkTypes records how many returned hits came from each
// chunk type. It exists to answer one question with data: how often does the
// document-level summary chunk actually surface, compared with text chunks?
// If "summary" stays near zero in production, indexing it can be dropped.
func logSearchResultChunkTypes(ctx context.Context, results []*types.SearchResult) {
	if len(results) == 0 {
		return
	}
	counts := make(map[string]int, 4)
	for _, r := range results {
		if r == nil {
			continue
		}
		key := r.ChunkType
		if key == "" {
			key = string(types.ChunkTypeText)
		}
		counts[key]++
	}
	logger.GetLogger(ctx).WithField("chunk_type_counts", counts).
		WithField("total", len(results)).
		Infof("search results by chunk type")
}

// collectRelatedChunkIDs extracts related chunk IDs from a chunk.
func (s *knowledgeBaseService) collectRelatedChunkIDs(chunk *types.Chunk, processedIDs map[string]bool) []string {
	var relatedIDs []string
	if len(chunk.RelationChunks) > 0 {
		var relations []string
		if err := json.Unmarshal(chunk.RelationChunks, &relations); err == nil {
			for _, id := range relations {
				if !processedIDs[id] {
					relatedIDs = append(relatedIDs, id)
					processedIDs[id] = true
				}
			}
		}
	}
	return relatedIDs
}

// buildSearchResult creates a search result from chunk and knowledge.
func (s *knowledgeBaseService) buildSearchResult(chunk *types.Chunk,
	knowledge *types.Knowledge,
	score float64,
	matchType types.MatchType,
	matchedContent string,
) *types.SearchResult {
	return &types.SearchResult{
		ID:                      chunk.ID,
		Content:                 chunk.Content,
		ContentRevision:         chunk.ContentRevision,
		KnowledgeID:             chunk.KnowledgeID,
		ChunkIndex:              chunk.ChunkIndex,
		KnowledgeTitle:          knowledge.Title,
		StartAt:                 chunk.StartAt,
		EndAt:                   chunk.EndAt,
		Seq:                     chunk.ChunkIndex,
		Score:                   score,
		MatchType:               matchType,
		Metadata:                knowledge.GetMetadata(),
		ChunkType:               string(chunk.ChunkType),
		ParentChunkID:           chunk.ParentChunkID,
		ImageInfo:               chunk.ImageInfo,
		KnowledgeFilename:       knowledge.FileName,
		KnowledgeSource:         knowledge.Source,
		KnowledgeChannel:        knowledge.Channel,
		KnowledgeDescription:    knowledge.Description,
		KnowledgeCustomMetadata: knowledge.CustomMetadataText(),
		ChunkMetadata:           chunk.Metadata,
		ContextHeader:           chunk.ContextHeader,
		MatchedContent:          matchedContent,
		KnowledgeBaseID:         knowledge.KnowledgeBaseID,
		SourceLocators:          chunk.SourceLocators,
	}
}

// isSearchableChunk checks if a chunk type should be included in search results.
func (s *knowledgeBaseService) isSearchableChunk(chunk *types.Chunk) bool {
	if chunk == nil || !chunk.IsEnabled {
		return false
	}
	// An edit is persisted before its retrieval artifacts are synchronized.
	// Do not hydrate stale vector hits while that synchronization is pending or
	// failed. Empty is accepted for legacy rows created before index_status.
	if chunk.IndexStatus == "processing" || chunk.IndexStatus == "failed" {
		return false
	}
	return slices.Contains([]types.ChunkType{
		types.ChunkTypeText, types.ChunkTypeSummary,
		types.ChunkTypeTableColumn, types.ChunkTypeTableSummary,
		types.ChunkTypeFAQ,
		types.ChunkTypeImageOCR, types.ChunkTypeImageCaption, types.ChunkTypeImageVector,
	}, chunk.ChunkType)
}
