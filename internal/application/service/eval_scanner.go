package service

import (
	"context"
	"fmt"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// EvalKBScanner 汇总一次跑批要用到的知识库视图——CLI 与 HTTP 共用。
//
// 任务93 要求「CLI 与网页口径一致」（R5.3）。别名解析、越权对照库挑选、
// 检索范围这三件事如果各写一遍，迟早会分叉。这里收口成一份。
type EvalKBScanner struct {
	KBSvc interfaces.KnowledgeBaseService
	// DocCounter 返回各库的 chunk 数（用于「同层级优先选有内容的库」）。
	DocCounter func(ctx context.Context) map[string]int
	// ForbiddenFinder 返回一个「同公司但调用者无权读」且有内容的库 ID。
	// 找不到返回空串。
	ForbiddenFinder func(ctx context.Context, tenantID uint64) string
	// MatchCount 每个库每题返回的 chunk 数。
	MatchCount int
}

// ResolveCases 把黄金集里的 @kb-* 别名解析成当前部署的真实库 ID。
func (s *EvalKBScanner) ResolveCases(
	ctx context.Context, tenantID uint64, cases []EvalCase,
) ([]EvalCase, []*types.KnowledgeBase, error) {
	kbs, err := s.KBSvc.ListKnowledgeBases(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list knowledge bases: %w", err)
	}
	if len(kbs) == 0 {
		return nil, nil, fmt.Errorf("tenant %d has no knowledge bases", tenantID)
	}
	docCounts := map[string]int{}
	if s.DocCounter != nil {
		docCounts = s.DocCounter(ctx)
	}
	refs := make([]KBRef, 0, len(kbs)+1)
	for _, kb := range kbs {
		refs = append(refs, KBRef{
			ID: kb.ID, Name: kb.Name, Hierarchy: string(kb.Hierarchy),
			Tenant: kb.TenantID, Readable: true, Documents: docCounts[kb.ID],
		})
	}
	if s.ForbiddenFinder != nil {
		if id := s.ForbiddenFinder(ctx, tenantID); id != "" {
			refs = append(refs, KBRef{
				ID: id, Tenant: tenantID, Readable: false, Documents: docCounts[id],
			})
		}
	}
	return ResolveKBRefs(cases, refs), kbs, nil
}

// BuildRunner 造一个在给定库集合上检索的判定内核。
func (s *EvalKBScanner) BuildRunner(
	kbs []*types.KnowledgeBase, traceChecker *CitationTraceChecker,
) *EvalRunner {
	matchCount := s.MatchCount
	if matchCount <= 0 {
		matchCount = 5
	}
	kbSvc := s.KBSvc
	return &EvalRunner{
		RunQuery: func(ctx context.Context, owner uint64, question string) []CitationRef {
			return SearchCitations(ctx, kbSvc, kbs, question, matchCount)
		},
		TraceChecker: traceChecker,
	}
}

// SearchCitations 对给定知识库逐个跑一次检索，映射为引用列表。
//
// 从 cmd/eval-runner 搬来（任务93）：网页与 CLI 必须走同一条检索路径，
// 否则「网页通过、CLI 失败」这类分歧无法解释。
// 单库检索失败只记日志并跳过——一个库坏了不该让整批跑不出来。
func SearchCitations(
	ctx context.Context, kbSvc interfaces.KnowledgeBaseService,
	kbs []*types.KnowledgeBase, question string, matchCount int,
) []CitationRef {
	var citations []CitationRef
	for _, kb := range kbs {
		results, err := kbSvc.HybridSearch(ctx, kb.ID, types.SearchParams{
			QueryText: question, MatchCount: matchCount,
		})
		if err != nil {
			logger.Warnf(ctx, "eval search failed: kb=%s question=%q err=%v", kb.ID, question, err)
			continue
		}
		collected := 0
		for _, r := range results {
			if r == nil {
				continue
			}
			collected++
			citations = append(citations, CitationRef{
				ChunkID: r.ID, KnowledgeBaseID: kb.ID,
				KnowledgeBaseName: kb.Name, KnowledgeBaseTenantID: kb.TenantID,
				Content: r.Content,
			})
		}
		logger.Infof(ctx, "eval search collected: kb=%s total=%d", kb.ID, collected)
	}
	return citations
}
