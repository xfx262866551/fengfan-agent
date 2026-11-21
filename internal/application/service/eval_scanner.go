package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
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
	// DeptKBFinder 返回本公司（根租户）下属活跃部门名下的 department 层级库。
	//
	// 任务130/A72：总公司管理员（tenant_id = 根租户）跑评测时，自己租户名下
	// 只有 enterprise 与 personal 库，`@kb-dept` 无处可解析 → 5 道部门题
	// 全判 kb_mismatch（15/20）。这里按「子公司树」补一层可见库：
	// 只在本次列表里没有任何 department 库时才调用，部门视角跑批不受影响。
	// 为 nil 时跳过（保持旧行为，既有单测不用改）。
	DeptKBFinder func(ctx context.Context, rootTenantID uint64) ([]*types.KnowledgeBase, error)
	// MatchCount 每个库每题返回的 chunk 数。
	MatchCount int
}

// ResolveCases 把黄金集里的 @kb-* 别名解析成当前部署的真实库 ID。
//
// 返回的 kbs 是**检索范围**：调用者租户可见的库，加上（仅总公司视角）
// 本公司下属部门的 department 库。检索范围与别名解析用的是同一份列表，
// 否则会出现「别名解析到了库、但检索根本不查它」的静默失配。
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
	// 任务130/A72：部门库补齐必须在「没有 department 库」时才触发。
	// 部门成员自己跑批时列表里就有部门库，走原路径。
	if s.DeptKBFinder != nil && !hasDepartmentKB(kbs) {
		deptKBs, deptErr := s.DeptKBFinder(ctx, tenantID)
		if deptErr != nil {
			// 补齐失败不阻塞整批：别名解析不到会以 kb_mismatch 显式失败，
			// 比整批 500 更容易诊断。
			logger.Warnf(ctx, "[eval] load department KBs for tenant %d failed: %v", tenantID, deptErr)
		} else {
			kbs = append(kbs, deptKBs...)
		}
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

// hasDepartmentKB 报告这批库里是否已有部门层级库。
func hasDepartmentKB(kbs []*types.KnowledgeBase) bool {
	for _, kb := range kbs {
		if kb != nil && kb.Hierarchy == types.KBHierarchyDepartment {
			return true
		}
	}
	return false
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

// SupervisedDeptKBIDs 算出「本次跑批允许公司管理者督导读取的部门库 ID」。
//
// 任务130/A72：范围严格限定为**本批黄金集真正引用的** department 库——
// 从解析后的用例里取 expected_kb_ids，再回查这些库的层级，只留下
// department。越权负对照的靶子（例如市场部库）不在任何用例的期望里，
// 因此不会被顺带放行，负对照仍然能证明「越权会被发现」。
//
// 传给跑批的是这个白名单，不是「本公司所有部门库」——后者会让负对照失效。
func SupervisedDeptKBIDs(
	ctx context.Context, db *gorm.DB, tenantID uint64, cases []EvalCase,
) []string {
	if db == nil || len(cases) == 0 {
		return nil
	}
	wanted := make([]string, 0, 4)
	seen := map[string]struct{}{}
	for _, c := range cases {
		if c.ExpectNoAnswer {
			continue // 负对照的期望库是无权库，不能进督导名单
		}
		for _, id := range c.ExpectedKBIDs {
			if id == "" || strings.HasPrefix(id, KBRefPrefix) {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			wanted = append(wanted, id)
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	var rows []struct {
		ID        string
		TenantID  uint64
		Hierarchy string
	}
	err := db.WithContext(ctx).
		Model(&types.KnowledgeBase{}).
		Select("id, tenant_id, hierarchy").
		Where("id IN ?", wanted).
		Where("hierarchy = ?", types.KBHierarchyDepartment).
		Where("deleted_at IS NULL").
		Scan(&rows).Error
	if err != nil {
		logger.Warnf(ctx, "[eval] resolve supervised dept KBs failed: %v", err)
		return nil
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		// 只认「别的租户」的部门库：调用者自己租户的库本来就过常规权限门。
		if r.TenantID != tenantID {
			out = append(out, r.ID)
		}
	}
	return out
}

// SearchCitations 对给定知识库逐个跑一次检索，映射为引用列表。//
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
