package service

import (
	"context"
	"slices"
	"strings"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
)

// 任务176/A87：实体别名归一 + 可控图谱混合检索（design D1）。
//
// 落点刻意放在「候选集已经过授权并召回完成」之后、FAQ 后处理之前：
//
//	retrieveFromStores → fuseRetrievalResults → [本文件] → applyFAQPostProcessing
//
// 这样做的理由：别名扩展只会**追加补充召回**，不可能放宽任何已有的授权判定。
// 追加的每一次召回都必须满足两个前置条件：
//   1. 目标 KB 已在本次请求的 SearchTargets（已被 authorizeKBAccessWithTiers
//      逐个验过）之内——扩展词只在这些 KB 上检索，绝不跨库；
//   2. 补充召回返回的分块还要再过一次 (tenant_id, kb_id, knowledge_id) 三连校验，
//      与既有 enrichParentChunkContext 同一口径，杜绝向量库脏数据串库。
//
// 开关 enterprise.graph_hybrid_retrieval 关闭时本文件整段不执行，检索行为与
// 任务 175 基线逐字节一致（安全回滚点）。

// aliasExpansionDepthKey 标记「当前 ctx 处于别名扩展的补充召回里」。
//
// 补充召回复用的是同一条 hybridSearchCandidates 管线，而那条管线末尾也会调用
// 本文件。没有这道闸，标准名里若再含另一个别名就会递归下去（A→B→A）。用
// depth 而非 bool，顺便防住人为构造的环形词表。
type aliasExpansionDepthKey struct{}

const maxAliasExpansionDepth = 1

func aliasExpansionDepth(ctx context.Context) int {
	if v, ok := ctx.Value(aliasExpansionDepthKey{}).(int); ok {
		return v
	}
	return 0
}

func withAliasExpansionDepth(ctx context.Context, depth int) context.Context {
	return context.WithValue(ctx, aliasExpansionDepthKey{}, depth)
}

// applyEntityAliasExpansion 在开关打开时，按查询命中的别名做一次补充召回，
// 并把结果并入已融合的分块列表（按 归一化 RRF 权重 降序、去重）。
//
// 返回值 extra 只包含新增分块，便于单测断言「扩展确实加了东西」而不必反推。
func (s *knowledgeBaseService) applyEntityAliasExpansion(
	ctx context.Context,
	queryText string,
	searchKBIDs []string,
	params types.SearchParams,
	existing []*types.IndexWithScore,
) (merged []*types.IndexWithScore, extra []*types.IndexWithScore) {
	if s == nil || (s.entityAliasExpander == nil && s.graphSubgraph == nil) || !isGraphHybridRetrievalEnabled(s.graphHybridRetrievalGate, ctx) {
		return existing, nil
	}
	// 已经是「别名扩展的补充召回」里了：绝不再套一层，杜绝 A→B→A 递归。
	if aliasExpansionDepth(ctx) >= maxAliasExpansionDepth {
		return existing, nil
	}
	trimmedQuery := strings.TrimSpace(queryText)
	if trimmedQuery == "" || len(searchKBIDs) == 0 {
		return existing, nil
	}

	var canonicals []string
	if s.entityAliasExpander != nil {
		targets := s.resolveExpansionTargets(ctx, searchKBIDs)
		if len(targets) > 0 {
			expansions, err := s.entityAliasExpander.LoadExpansions(ctx, targets, trimmedQuery)
			if err != nil {
				// 词表读取失败不阻断主检索或图谱子图召回：别名只是锦上添花。
				logger.Warnf(ctx, "entity alias expansion skipped: lookup failed: %v", err)
			} else if len(expansions) > 0 {
				// 收集需要补充检索的标准名。同一标准名只补一次；已经是查询原文一部分
				// 的标准名跳过（重复检索同样内容纯粹浪费预算）。
				seenCanonical := make(map[string]bool, len(expansions))
				canonicals = make([]string, 0, len(expansions))
				lowerQuery := strings.ToLower(trimmedQuery)
				for _, e := range expansions {
					if e.CanonicalName == "" || seenCanonical[e.CanonicalName] {
						continue
					}
					seenCanonical[e.CanonicalName] = true
					if strings.Contains(lowerQuery, e.CanonicalName) {
						continue
					}
					canonicals = append(canonicals, e.CanonicalName)
				}
				if len(canonicals) > 0 {
					logger.Infof(ctx, "entity alias expansion: query=%q matched=%d canonicals=%v",
						secutils.SanitizeForLog(trimmedQuery), len(expansions), canonicals)
				}
			}
		}
	}

	if len(canonicals) == 0 && s.graphSubgraph == nil {
		return existing, nil
	}

	extraCandidates := make([]*types.IndexWithScore, 0)
	// 补充召回带 depth 标记：管线末尾的 applyEntityAliasExpansion 会识别并直接返回，
	// 不会对标准名再套一层别名扩展。
	expansionCtx := withAliasExpansionDepth(ctx, aliasExpansionDepth(ctx)+1)
	for _, canonical := range canonicals {
		// 复用同一条 HybridSearch 管线做补充召回：它内部会重新走
		// authorizeKBAccessWithTiers + 向量/关键词召回 + 融合，因此这里拿到的
		// 结果与用户直接搜该标准名完全一致，不需要另造一套参数拼装。
		expanded, err := s.hybridSearchCandidates(expansionCtx, searchKBIDs[0], types.SearchParams{
			QueryText:             canonical,
			KnowledgeBaseIDs:      searchKBIDs,
			KnowledgeIDs:          params.KnowledgeIDs,
			TagIDs:                params.TagIDs,
			ScopeTagIDs:           params.ScopeTagIDs,
			MatchCount:            params.MatchCount,
			VectorThreshold:       params.VectorThreshold,
			KeywordThreshold:      params.KeywordThreshold,
			DisableVectorMatch:    params.DisableVectorMatch,
			DisableKeywordsMatch:  params.DisableKeywordsMatch,
			SkipContextEnrichment: true,
		})
		if err != nil {
			logger.Warnf(ctx, "entity alias expansion: recall for %q failed: %v", canonical, err)
			continue
		}
		for _, chunk := range expanded {
			if chunk == nil {
				continue
			}
			chunk.Score *= entityAliasExpansionWeight
			extraCandidates = append(extraCandidates, chunk)
		}
	}
	// 任务176b/A87⑤ + PROD-P1-09：在标准名补充召回之后追加图谱子图召回。
	// 当查询未命中任何别名但库启用图谱时，直接使用原始查询词做受控子图召回，
	// 不再被别名未命中提前短路。
	if s.graphSubgraph != nil {
		graphQueries := canonicals
		if len(graphQueries) == 0 {
			graphQueries = []string{trimmedQuery}
		}
		graphChunks := s.recallGraphSubgraph(expansionCtx, graphQueries, searchKBIDs)
		extraCandidates = append(extraCandidates, graphChunks...)
	}

	if len(extraCandidates) == 0 {
		return existing, nil
	}

	// 三连校验后再合并：extendChunks 只接收「租户+库+文档+标签」能对齐到本次请求
	// 授权 KB 与文档/标签范围的分块，与 enrichParentChunkContext 同一口径。
	approved, err := s.filterExpansionChunksInScope(
		ctx, searchKBIDs, params.KnowledgeIDs, params.TagIDs, extraCandidates,
	)
	if err != nil {
		logger.Warnf(ctx, "entity alias expansion: cross-check failed: %v", err)
		return existing, nil
	}
	if len(approved) == 0 {
		return existing, nil
	}

	seen := make(map[string]bool, len(existing)+len(approved))
	for _, chunk := range existing {
		if chunk != nil {
			seen[chunk.ChunkID] = true
		}
	}
	merged = existing
	for _, chunk := range approved {
		if seen[chunk.ChunkID] {
			continue
		}
		seen[chunk.ChunkID] = true
		merged = append(merged, chunk)
		extra = append(extra, chunk)
	}
	if len(extra) == 0 {
		return existing, nil
	}
	// 重新按分数降序排列，保证扩展进来的分块与既有结果同场竞争，
	// 而不是无条件插在最前或最后（否则就是变相提权）。
	sortChunksByScoreDesc(merged)
	return merged, extra
}

// entityAliasExpansionWeight 是别名扩展补充召回的降权因子。
//
// 取 0.85 而不是 1.0：别名归一命中的是「同义不同词」的间接相关，语义上弱于
// 用户原词的直接命中。乘一个略小于 1 的系数，既能让简称提问捞回标准名文档，
// 又保证原词精确命中依旧排在前面（design D1 风险表：防止简称把无关文档挤进 Top-K）。
const entityAliasExpansionWeight = 0.85

// filterExpansionChunks 对补充召回结果做 (tenant_id, kb_id, knowledge_id) 三连校验。
//
// IndexWithScore 本身不带 TenantID，所以不能靠"看起来对"的自述字段放行。这里
// 走与 enrichParentChunkContext 同一口径：按库归属租户把这批 chunk_id 从 chunks
// 表里读回来，逐条比对 tenant_id / kb_id / knowledge_id 三者是否与本次授权
// 白名单一致。任何一项对不上就丢弃——向量库脏数据串库时这里是最后一道闸。
func (s *knowledgeBaseService) filterExpansionChunks(
	ctx context.Context, searchKBIDs []string, chunks []*types.IndexWithScore,
) ([]*types.IndexWithScore, error) {
	return s.filterExpansionChunksInScope(ctx, searchKBIDs, nil, nil, chunks)
}

func (s *knowledgeBaseService) filterExpansionChunksInScope(
	ctx context.Context, searchKBIDs, allowedKnowledgeIDs, allowedTagIDs []string, chunks []*types.IndexWithScore,
) ([]*types.IndexWithScore, error) {
	if len(chunks) == 0 {
		return nil, nil
	}
	allowed := make(map[string]bool, len(searchKBIDs))
	for _, id := range searchKBIDs {
		if id != "" {
			allowed[id] = true
		}
	}
	if len(allowed) == 0 {
		return nil, nil
	}
	var allowedDocs map[string]bool
	if len(allowedKnowledgeIDs) > 0 {
		allowedDocs = make(map[string]bool, len(allowedKnowledgeIDs))
		for _, id := range allowedKnowledgeIDs {
			if id != "" {
				allowedDocs[id] = true
			}
		}
	}
	var allowedTags map[string]bool
	if len(allowedTagIDs) > 0 {
		allowedTags = make(map[string]bool, len(allowedTagIDs))
		for _, id := range allowedTagIDs {
			if id != "" {
				allowedTags[id] = true
			}
		}
	}

	// ① 库必须在本次授权的 KB 白名单内，且拿到它的归属租户。
	kbList, err := s.repo.GetKnowledgeBaseByIDs(ctx, mapKeys(allowed))
	if err != nil {
		return nil, err
	}
	kbTenant := make(map[string]uint64, len(kbList))
	for _, kb := range kbList {
		if kb != nil && kb.TenantID != 0 {
			kbTenant[kb.ID] = kb.TenantID
		}
	}

	// ② 按库归属租户分批把 chunk_id 读回来，得到权威的 (tenant, kb, knowledge)。
	idsByTenant := make(map[uint64][]string)
	seenID := make(map[string]bool, len(chunks))
	for _, chunk := range chunks {
		if chunk == nil || chunk.ChunkID == "" || chunk.KnowledgeBaseID == "" || chunk.KnowledgeID == "" {
			continue
		}
		if !allowed[chunk.KnowledgeBaseID] {
			continue
		}
		tid := kbTenant[chunk.KnowledgeBaseID]
		if tid == 0 || seenID[chunk.ChunkID] {
			continue
		}
		seenID[chunk.ChunkID] = true
		idsByTenant[tid] = append(idsByTenant[tid], chunk.ChunkID)
	}
	if len(idsByTenant) == 0 {
		return nil, nil
	}

	type chunkKey struct {
		tenantID    uint64
		chunkID     string
		kbID        string
		knowledgeID string
	}
	verified := make(map[chunkKey]bool, len(chunks))
	if s.chunkRepo != nil {
		for tid, ids := range idsByTenant {
			stored, cErr := s.chunkRepo.ListChunksByID(ctx, tid, ids)
			if cErr != nil {
				logger.Warnf(ctx, "entity alias expansion: chunk ownership lookup failed (tenant=%d): %v", tid, cErr)
				continue
			}
			for _, c := range stored {
				if c == nil || c.TenantID != tid || !c.IsEnabled {
					continue
				}
				if len(allowedDocs) > 0 && !allowedDocs[c.KnowledgeID] {
					continue
				}
				if len(allowedTags) > 0 && !allowedTags[c.TagID] {
					continue
				}
				verified[chunkKey{tenantID: tid, chunkID: c.ID, kbID: c.KnowledgeBaseID, knowledgeID: c.KnowledgeID}] = true
			}
		}
	}

	out := make([]*types.IndexWithScore, 0, len(chunks))
	for _, chunk := range chunks {
		if chunk == nil || chunk.ChunkID == "" || chunk.KnowledgeBaseID == "" || chunk.KnowledgeID == "" {
			continue
		}
		if !allowed[chunk.KnowledgeBaseID] {
			continue
		}
		tid := kbTenant[chunk.KnowledgeBaseID]
		if tid == 0 {
			continue
		}
		// ③ 三连必须与库内真实行完全一致；查不到行（chunkRepo 未装配或脏数据）一律丢弃。
		if !verified[chunkKey{tenantID: tid, chunkID: chunk.ChunkID, kbID: chunk.KnowledgeBaseID, knowledgeID: chunk.KnowledgeID}] {
			continue
		}
		out = append(out, chunk)
	}
	return out, nil
}

// resolveExpansionTargets 用已授权 KB 的真实归属租户与公司根租户构造 SearchTargets（PROD-P1-09）。
//
// 原实现把所有目标都填成 caller.TenantID，导致子部门员工检索公司库/借调库或命中公司级词表时
// 永远拿不到 root.ID 与目标库归属租户的别名词条。
func (s *knowledgeBaseService) resolveExpansionTargets(ctx context.Context, searchKBIDs []string) types.SearchTargets {
	if s == nil || (s.repo == nil && s.tenantRepo == nil) {
		return expansionTargets(ctx, searchKBIDs)
	}
	caller := types.CallerFromContext(ctx)
	kbTenant := make(map[string]uint64, len(searchKBIDs))
	if s.repo != nil {
		if kbs, err := s.repo.GetKnowledgeBaseByIDs(ctx, searchKBIDs); err == nil {
			for _, kb := range kbs {
				if kb != nil && kb.TenantID != 0 {
					kbTenant[kb.ID] = kb.TenantID
				}
			}
		}
	}

	targets := make(types.SearchTargets, 0, len(searchKBIDs)+1)
	seenTenant := make(map[uint64]bool, len(searchKBIDs)+1)
	firstKBID := ""
	for _, id := range searchKBIDs {
		if id == "" {
			continue
		}
		if firstKBID == "" {
			firstKBID = id
		}
		tid := kbTenant[id]
		if tid == 0 {
			tid = caller.TenantID
		}
		if tid != 0 {
			seenTenant[tid] = true
		}
		targets = append(targets, &types.SearchTarget{
			Type:            types.SearchTargetTypeKnowledgeBase,
			KnowledgeBaseID: id,
			TenantID:        tid,
		})
	}
	if firstKBID != "" && s.tenantRepo != nil {
		if root, err := s.tenantRepo.GetCompanyRootTenant(ctx); err == nil && root != nil && root.ID != 0 && !seenTenant[root.ID] {
			includeRoot := caller.TenantID == 0 || caller.TenantID == root.ID
			if !includeRoot && caller.TenantID != 0 {
				curID := caller.TenantID
				visited := map[uint64]bool{curID: true}
				for depth := 0; depth < 16; depth++ {
					ct, cErr := s.tenantRepo.GetTenantByID(ctx, curID)
					if cErr != nil || ct == nil || ct.ParentID == nil {
						break
					}
					if *ct.ParentID == root.ID {
						includeRoot = true
						break
					}
					if visited[*ct.ParentID] {
						break
					}
					visited[*ct.ParentID] = true
					curID = *ct.ParentID
				}
			}
			if includeRoot {
				// LoadExpansions 按 kb_id / tenant_id 分别去重：复用首个授权 KB 挂载 root.ID，
				// 使公司级词表（scope_type='company', tenant_id=root.ID）对子公司员工生效而不扩大 KB 集合。
				targets = append(targets, &types.SearchTarget{
					Type:            types.SearchTargetTypeKnowledgeBase,
					KnowledgeBaseID: firstKBID,
					TenantID:        root.ID,
				})
			}
		}
	}
	return targets
}

// expansionTargets 用本次请求的 KB 集合构造 SearchTargets（无仓储依赖时的降级路径）。
//
// 每个目标带上库的归属租户（TenantID），这样 EntityAliasService.LoadExpansions
// 才能据此限定 department/company 作用域词条；KB 级词条则靠 kb_id 限定。
func expansionTargets(ctx context.Context, searchKBIDs []string) types.SearchTargets {
	targets := make(types.SearchTargets, 0, len(searchKBIDs))
	caller := types.CallerFromContext(ctx)
	for _, id := range searchKBIDs {
		if id == "" {
			continue
		}
		targets = append(targets, &types.SearchTarget{
			Type:            types.SearchTargetTypeKnowledgeBase,
			KnowledgeBaseID: id,
			TenantID:        caller.TenantID,
		})
	}
	return targets
}

// sortChunksByScoreDesc 稳定降序排序（同分保持原有相对顺序）。
func sortChunksByScoreDesc(chunks []*types.IndexWithScore) {
	slices.SortStableFunc(chunks, func(a, b *types.IndexWithScore) int {
		sa, sb := 0.0, 0.0
		if a != nil {
			sa = a.Score
		}
		if b != nil {
			sb = b.Score
		}
		if sa > sb {
			return -1
		}
		if sa < sb {
			return 1
		}
		return 0
	})
}

// mapKeys 取 map key 切片（顺序无关，仅用于批量查询）。
func mapKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
