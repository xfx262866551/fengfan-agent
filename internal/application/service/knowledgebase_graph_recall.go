package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// 任务176b/A87⑤：图谱子图召回接入（design D1 第 2 步）。
//
// 交付单原文要求「调用**既有** GraphSearchService」——不是新建，是接线。
// 组件早已存在（`container.go` 里 Provide 的 NewGraphSearchService），自带：
//   - access.HasKBGrant 显式读授权 + CheckReadable 分层门
//   - kb.IsGraphEnabled() 库级开关
//   - types.GraphSearchTimeout 超时
//   - 未配置图库时返回 ServiceUnavailable
//
// 本文件只做三件事：按库遍历、把结果转成 IndexWithScore、把失败降级成告警。
// **权限判定一律不在这里做**——下面仍要过 filterExpansionChunks 的三连校验，
// 因为图谱服务只对它收到的那个 kb 负责，而扩展链路是混合库集合。

// GraphSubgraphRecaller 是别名扩展需要的唯一图谱能力：按单个知识库做受控子图召回。
//
// 刻意只暴露搜索一个方法：扩展链路不需要证据写入，也不需要图谱的全文能力。
// 用窄接口而不是 *graphSearchService，让「检索会不会调图谱」在装配处一眼可见
// （沿用任务174 的契约精神）。
type GraphSubgraphRecaller interface {
	Search(ctx context.Context, kb *types.KnowledgeBase, req types.GraphSearchRequest,
	) (*types.GraphSearchResult, error)
}

// graphSubgraphExpansionWeight 是图谱召回分块的降权因子（任务176b）。
//
// 与词面归一（0.85）区分开、再低一档：图谱给的是「实体关系上相关」，
// 比「同义改写」更间接。design D1 的风险表要求简称/扩展不得把弱相关文档
// 挤进 Top-K，两档权重正是为此留的余量。
const graphSubgraphExpansionWeight = 0.7

// WithGraphSubgraphRecaller 装配图谱召回来源。nil = 未接线，行为与 176 基线一致。
func (s *knowledgeBaseService) WithGraphSubgraphRecaller(r GraphSubgraphRecaller) {
	if s == nil {
		return
	}
	s.graphSubgraph = r
}

// recallGraphSubgraph 对每个标准名、每个授权库各调一次图谱召回。
//
// 为什么按库调而不是合并：GraphSearchService.Search 的签名就是单库
// （`kb *types.KnowledgeBase`），它内部用 kb.ID 做命名空间隔离。合并成一次
// 调用需要图谱侧支持多库，属于本任务范围外的改造。
//
// 任何一步失败都只降级成告警：图谱是增益，不能因为图库没配/查询超时
// 就让用户的主检索失败。
func (s *knowledgeBaseService) recallGraphSubgraph(
	ctx context.Context, canonicals, searchKBIDs []string,
) []*types.IndexWithScore {
	if s == nil || s.graphSubgraph == nil || len(canonicals) == 0 || len(searchKBIDs) == 0 {
		return nil
	}
	// 库对象按需加载并缓存：同一请求里同一个库不必查两次。
	kbCache := make(map[string]*types.KnowledgeBase, len(searchKBIDs))
	out := make([]*types.IndexWithScore, 0)
	seen := make(map[string]bool)

	for _, kbID := range searchKBIDs {
		if kbID == "" {
			continue
		}
		kb, cached := kbCache[kbID]
		if !cached {
			loaded, err := s.repo.GetKnowledgeBaseByIDs(ctx, []string{kbID})
			if err != nil || len(loaded) == 0 || loaded[0] == nil {
				logger.Warnf(ctx, "graph recall: kb lookup failed for %s: %v", kbID, err)
				kbCache[kbID] = nil
				continue
			}
			kb = loaded[0]
			kbCache[kbID] = kb
		}
		if kb == nil {
			continue
		}
		// 库级开关：该库没开图谱抽取就跳过，这不是错误。
		if !kb.IsGraphEnabled() {
			continue
		}
		// PROD-P1-09: searchKBIDs 已由上层 authorizeKBAccessWithTiers 逐库鉴权，
		// 显式注入本库读授权 grant 供 GraphSearchService.Search 的 access.HasKBGrant 门禁消费，
		// 同时 GraphSearchService 内部仍执行文档级 ACL 与过期剔除，下游再过 filterExpansionChunks 三连校验。
		grantCtx := ctx
		caller := types.CallerFromContext(ctx)
		effTenant := kb.TenantID
		if effTenant == 0 {
			effTenant = caller.TenantID
		}
		if !access.HasKBGrant(ctx, kb.ID, effTenant, types.OrgRoleViewer) {
			grantCtx = (&access.KBAccess{
				KnowledgeBase:     kb,
				EffectiveTenantID: effTenant,
				Caller:            caller,
				Permission:        types.OrgRoleViewer,
			}).WithGrant(ctx)
		}
		for _, canonical := range canonicals {
			if canonical == "" {
				continue
			}
			result, err := s.graphSubgraph.Search(grantCtx, kb, types.GraphSearchRequest{Query: canonical})
			if err != nil {
				// 本机无 Neo4j 时就是这里：降级，不阻断。
				logger.Warnf(ctx, "graph recall: search for %q on kb=%s skipped: %v", canonical, kb.ID, err)
				continue
			}
			if result == nil {
				continue
			}
			for _, src := range result.SourceChunks {
				if src.ID == "" || src.KnowledgeID == "" {
					continue
				}
				if seen[src.ID] {
					continue
				}
				seen[src.ID] = true
				out = append(out, &types.IndexWithScore{
					// 图谱只返回 chunk 维度信息，库/租户归属由 filterExpansionChunks
					// 从 chunks 表回读核对，这里只填已知字段。
					ID:              src.ID,
					ChunkID:         src.ID,
					KnowledgeID:     src.KnowledgeID,
					KnowledgeBaseID: kb.ID,
					Content:         src.Content,
					// 图谱不返回向量相似度，给一个保守的中性分，再乘权重后
					// 落在既有结果之后（不抢原词命中的位置）。
					Score:     graphSubgraphExpansionWeight,
					MatchType: types.MatchTypeParentChunk,
				})
			}
		}
	}
	if len(out) > 0 {
		logger.Infof(ctx, "graph recall: %d source chunk(s) from %d kb(s)", len(out), len(kbCache))
	}
	return out
}
