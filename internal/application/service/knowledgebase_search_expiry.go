package service

import (
	"context"
	"slices"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// 任务177/A88：过期策略在检索链路上的落点（design D2）。
//
// 三条路径必须**全部**覆盖，漏一处就等于没做（交付单 §4 ⑤ 的负对照就在查这个）：
//
//	① 向量召回   —— buildRetrievalParams 里把过期文档 ID 塞进 ExcludeKnowledgeIDs
//	② 关键词召回 —— 同一条 RetrieveParams，同样带 ExcludeKnowledgeIDs
//	③ 父块/FAQ 兜底 —— processSearchResults 里对候选与补充分块再做一次过滤
//
// 前两处靠引擎侧过滤（省带宽、省 TopK），第三处是兜底：父块水合与 FAQ 回捞
// 走的是 chunk_id 直查，不经过向量/关键词召回，引擎侧过滤根本管不到它们。
//
// **绝不删数据**：这里只决定「这次检索看不看得到」，knowledges 行与源文件
// 一个字节都不动，管理员续期后下一次检索立刻恢复。

// expiredKnowledgeIDs 返回本次检索范围内、`expires_at <= now` 的文档 ID 集合。
//
// 只对 policy=exclude 的库返回结果：demote 需要保留这些文档（只是降权），
// remind_only 根本不干预。返回 nil 表示「不过滤」。
//
// 取不到过期清单时 fail-open（返回 nil 不过滤）：宁可让过期文档多出现在一次
// 结果里，也不能因为一次辅助查询失败把整个检索变成空。
func (s *knowledgeBaseService) expiredKnowledgeIDs(
	ctx context.Context, kbs []*types.KnowledgeBase, policy types.ExpiryRetrievalPolicy,
) []string {
	if types.NormalizeExpiryRetrievalPolicy(policy) != types.ExpiryPolicyExclude {
		return nil
	}
	if s == nil || s.kgRepo == nil || len(kbs) == 0 {
		return nil
	}
	now := time.Now()
	seen := make(map[string]struct{})
	out := make([]string, 0)
	for _, kb := range kbs {
		if kb == nil || kb.ID == "" {
			continue
		}
		ids, err := s.kgRepo.ListExpiredKnowledgeIDs(ctx, kb.TenantID, kb.ID, now)
		if err != nil {
			logger.Warnf(ctx, "expiry policy: expired knowledge lookup failed for kb=%s: %v", kb.ID, err)
			return nil
		}
		for _, id := range ids {
			if id == "" {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	return out
}

// groupExpiryPolicy 汇总一组知识库的有效策略。
//
// 一个检索组里可能同时有 remind_only / demote / exclude 三种库。取「最严格」
// 的那一档作为组级策略：
//   - 有 exclude → exclude（该库的过期文档必须过滤，不能因为同组别的库宽松就漏）
//   - 否则有 demote → demote
//   - 否则 remind_only
//
// 注意过滤仍按库粒度在 expiredKnowledgeIDs 内逐库查询，这里只决定「要不要查」。
func groupExpiryPolicy(kbs []*types.KnowledgeBase) types.ExpiryRetrievalPolicy {
	hasDemote := false
	for _, kb := range kbs {
		if kb == nil {
			continue
		}
		switch types.NormalizeExpiryRetrievalPolicy(kb.ExpiryRetrievalPolicy) {
		case types.ExpiryPolicyExclude:
			return types.ExpiryPolicyExclude
		case types.ExpiryPolicyDemote:
			hasDemote = true
		}
	}
	if hasDemote {
		return types.ExpiryPolicyDemote
	}
	return types.ExpiryPolicyRemindOnly
}

// knowledgeExpiryIndex 是「文档 ID → expires_at」的查询结果，供 demote 降权与
// is_expired 透传共用，避免同一批文档被查两次。
type knowledgeExpiryIndex map[string]*time.Time

// buildKnowledgeExpiryIndex 一次性取回这批文档的 expires_at。
//
// 只在策略为 demote 时才需要：remind_only 不标注、exclude 直接过滤掉这些文档。
// 取不到时返回空索引，调用方按「未过期」处理（fail-open，避免误降权）。
func (s *knowledgeBaseService) buildKnowledgeExpiryIndex(
	ctx context.Context, knowledgeIDs []string, policy types.ExpiryRetrievalPolicy,
) knowledgeExpiryIndex {
	if types.NormalizeExpiryRetrievalPolicy(policy) != types.ExpiryPolicyDemote {
		return nil
	}
	if s == nil || s.kgRepo == nil || len(knowledgeIDs) == 0 {
		return nil
	}
	rows, err := s.kgRepo.GetKnowledgeExpiryBatch(ctx, knowledgeIDs)
	if err != nil {
		logger.Warnf(ctx, "expiry policy: knowledge expiry lookup failed: %v", err)
		return nil
	}
	return knowledgeExpiryIndex(rows)
}

// isExpiredAt reports whether the knowledge is past its validity deadline.
// 索引里没有该文档（查不到 / 未装配）时按未过期处理（fail-open）。
func (idx knowledgeExpiryIndex) isExpiredAt(knowledgeID string, now time.Time) (*time.Time, bool) {
	if idx == nil {
		return nil, false
	}
	expiresAt, ok := idx[knowledgeID]
	if !ok || expiresAt == nil {
		return nil, false
	}
	if expiresAt.After(now) {
		return expiresAt, false
	}
	return expiresAt, true
}

// applyDemoteWeight 对过期分块乘降权因子（design D2 的 0.35）。
//
// 在**融合之后**调用：融合已经把向量/关键词合并成可比分数，此时按比例缩放
// 才能既让过期文档排在新鲜文档之后，又不至于像 exclude 那样彻底消失。
func applyDemoteWeight(
	chunks []*types.IndexWithScore, idx knowledgeExpiryIndex, now time.Time,
) {
	if len(chunks) == 0 || idx == nil {
		return
	}
	for _, chunk := range chunks {
		if chunk == nil {
			continue
		}
		if _, expired := idx.isExpiredAt(chunk.KnowledgeID, now); expired {
			chunk.Score *= types.DemoteExpiryWeight
		}
	}
}

// filterExcludedExpired 丢弃属于被排除文档的分块（exclude 策略的兜底门）。
//
// 这一层覆盖向量/关键词召回够不到的地方：父块水合、FAQ 相邻问、图片子块
// 都是按 chunk_id 直查出来的，引擎侧的 ExcludeKnowledgeIDs 对它们无效。
func filterExcludedExpired(
	chunks []*types.IndexWithScore, excluded map[string]struct{},
) []*types.IndexWithScore {
	if len(chunks) == 0 || len(excluded) == 0 {
		return chunks
	}
	out := make([]*types.IndexWithScore, 0, len(chunks))
	for _, chunk := range chunks {
		if chunk == nil {
			continue
		}
		if _, drop := excluded[chunk.KnowledgeID]; drop {
			continue
		}
		out = append(out, chunk)
	}
	return out
}

// excludeSet 把 ID 切片转成查找集合（nil 安全）。
func excludeSet(ids []string) map[string]struct{} {
	if len(ids) == 0 {
		return nil
	}
	out := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if id != "" {
			out[id] = struct{}{}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// dropKnownExpiredChunks 是 exclude 策略的兜底过滤：把属于过期文档的分块丢掉。
//
// 这里按「候选自带的库归属」逐库查过期清单，因此能覆盖父块水合与 FAQ 相邻问
// 这类 chunk_id 直查路径——那两条路径根本不经过向量/关键词召回，引擎侧的
// ExcludeKnowledgeIDs 对它们无效。
//
// 查询失败时 fail-open（原样返回）：宁可多出现一次过期结果，也不能因为
// 一次辅助查询失败把整个检索变成空。
func (s *knowledgeBaseService) dropKnownExpiredChunks(
	ctx context.Context, chunks []*types.IndexWithScore,
) []*types.IndexWithScore {
	if s == nil || s.kgRepo == nil || s.repo == nil || len(chunks) == 0 {
		return chunks
	}
	now := time.Now()
	excluded := make(map[string]struct{})
	checkedKB := make(map[string]bool, 8)
	for _, chunk := range chunks {
		if chunk == nil || chunk.KnowledgeBaseID == "" {
			continue
		}
		if checkedKB[chunk.KnowledgeBaseID] {
			continue
		}
		checkedKB[chunk.KnowledgeBaseID] = true
		loaded, err := s.repo.GetKnowledgeBaseByIDs(ctx, []string{chunk.KnowledgeBaseID})
		if err != nil {
			logger.Warnf(ctx, "expiry policy: kb lookup failed for %s: %v", chunk.KnowledgeBaseID, err)
			return chunks
		}
		if len(loaded) == 0 || loaded[0] == nil {
			continue
		}
		kb := loaded[0]
		ids, idsErr := s.kgRepo.ListExpiredKnowledgeIDs(ctx, kb.TenantID, kb.ID, now)
		if idsErr != nil {
			logger.Warnf(ctx, "expiry policy: expired lookup failed for kb=%s: %v", kb.ID, idsErr)
			return chunks
		}
		for _, id := range ids {
			if id != "" {
				excluded[id] = struct{}{}
			}
		}
	}
	return filterExcludedExpired(chunks, excluded)
}

// applyDemoteExpiryToResults 对 demote 策略的结果降权并透传 is_expired/expires_at。
func applyDemoteExpiryToResults(
	results []*types.SearchResult, idx knowledgeExpiryIndex, now time.Time,
) {
	if len(results) == 0 || idx == nil {
		return
	}
	for _, r := range results {
		if r == nil {
			continue
		}
		expiresAt, expired := idx.isExpiredAt(r.KnowledgeID, now)
		if expiresAt == nil {
			continue
		}
		// 无论是否已过期都透传有效期，前端可据此展示「即将到期」。
		r.ExpiresAt = expiresAt
		if expired {
			r.IsExpired = true
			r.Score *= types.DemoteExpiryWeight
		}
	}
}

// sortSearchResultsByScoreDesc 稳定降序排序（降权后需要重排）。
func sortSearchResultsByScoreDesc(results []*types.SearchResult) {
	slices.SortStableFunc(results, func(a, b *types.SearchResult) int {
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

// expiryPolicyForSearchKB 取主库策略；主库为空时退回 remind_only（零回归）。
func expiryPolicyForSearchKB(kb *types.KnowledgeBase) types.ExpiryRetrievalPolicy {
	if kb == nil {
		return types.ExpiryPolicyRemindOnly
	}
	return types.NormalizeExpiryRetrievalPolicy(kb.ExpiryRetrievalPolicy)
}
