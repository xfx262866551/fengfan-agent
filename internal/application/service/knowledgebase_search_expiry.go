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
//
// 任务176/177 返工（P1-1/P1-2）：策略是**逐库**属性，不是「组」属性。
// 一个检索组里可能同时有 remind_only / demote / exclude 三种库，且库的归属
// 租户可以与调用者不同（公司库、借调库）。因此：
//   - 不再按调用者租户查主库（部门员工查公司库会查不到并静默退回 remind_only）；
//   - 不再取「组内最严」策略（主库 remind_only + 副库 exclude 会漏过滤，反之
//     会把 remind_only/demote 库的过期文档连带误杀）；
//   - 每个库各按自己的策略执行，互不串扰。

// expiryPolicyByKB 读取这批知识库各自的过期策略（租户无关）。
//
// 为什么不用 GetKnowledgeBaseByIDAndTenant：库的归属租户与调用者租户可以不同
// （部门员工检索公司库、借调库）。带调用者租户查询会查不到行，从而静默退回
// remind_only——复核者在 :18081 上实测到的 P1-1 就是这个。
//
// 取不到时返回 nil（调用方按 remind_only 处理）：策略读取失败只应退化成
// 「不干预」，不应让整个检索失败。
func (s *knowledgeBaseService) expiryPolicyByKB(
	ctx context.Context, kbIDs []string,
) map[string]types.ExpiryRetrievalPolicy {
	if s == nil || s.repo == nil || len(kbIDs) == 0 {
		return nil
	}
	unique := make([]string, 0, len(kbIDs))
	seen := make(map[string]bool, len(kbIDs))
	for _, id := range kbIDs {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return nil
	}
	kbs, err := s.repo.GetKnowledgeBaseByIDs(ctx, unique)
	if err != nil {
		logger.Warnf(ctx, "expiry policy: kb policy lookup failed for %d kb(s): %v", len(unique), err)
		return nil
	}
	return expiryPoliciesForKBs(kbs)
}

// expiryPolicyByChunks 从候选分块自带的库归属反查策略。
//
// 给 processSearchResults 用：它拿不到原始 searchKBIDs，只有融合后的候选。
// 兜底路径（父块/FAQ）本来就只对「有命中的库」做过滤与降权，这个集合足够。
func (s *knowledgeBaseService) expiryPolicyByChunks(
	ctx context.Context, chunks []*types.IndexWithScore,
) map[string]types.ExpiryRetrievalPolicy {
	if len(chunks) == 0 {
		return nil
	}
	kbIDs := make([]string, 0, len(chunks))
	for _, chunk := range chunks {
		if chunk == nil || chunk.KnowledgeBaseID == "" {
			continue
		}
		kbIDs = append(kbIDs, chunk.KnowledgeBaseID)
	}
	return s.expiryPolicyByKB(ctx, kbIDs)
}

// expiryPoliciesForKBs 把库对象列表折成 库 ID → 策略 的映射。
func expiryPoliciesForKBs(kbs []*types.KnowledgeBase) map[string]types.ExpiryRetrievalPolicy {
	if len(kbs) == 0 {
		return nil
	}
	out := make(map[string]types.ExpiryRetrievalPolicy, len(kbs))
	for _, kb := range kbs {
		if kb == nil || kb.ID == "" {
			continue
		}
		out[kb.ID] = types.NormalizeExpiryRetrievalPolicy(kb.ExpiryRetrievalPolicy)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// policyForKB 取某个库的策略；不在映射里（或映射为空）= remind_only。
func policyForKB(
	policyByKB map[string]types.ExpiryRetrievalPolicy, kbID string,
) types.ExpiryRetrievalPolicy {
	if policyByKB == nil {
		return types.ExpiryPolicyRemindOnly
	}
	policy, ok := policyByKB[kbID]
	if !ok {
		return types.ExpiryPolicyRemindOnly
	}
	return types.NormalizeExpiryRetrievalPolicy(policy)
}

// hasPolicy 判断这批库里是否存在指定策略（没有该档就整段跳过，零额外查询）。
func hasPolicy(policyByKB map[string]types.ExpiryRetrievalPolicy, want types.ExpiryRetrievalPolicy) bool {
	for _, policy := range policyByKB {
		if types.NormalizeExpiryRetrievalPolicy(policy) == want {
			return true
		}
	}
	return false
}

// expiredKnowledgeIDs 返回本次检索范围内、**自身策略为 exclude** 的库的过期文档 ID。
//
// 逐库判断，不做「组内最严」汇总（返工单 P1-2）：
//   - 主库 remind_only + 副库 exclude 时，副库的过期文档必须被过滤；
//   - 主库 exclude + 副库 remind_only/demote 时，副库的过期文档不能被连带误杀。
//
// 返回 nil 表示「不过滤」。取不到过期清单时 fail-open：宁可让过期文档多出现
// 一次，也不能因为一次辅助查询失败把整个检索变成空。
func (s *knowledgeBaseService) expiredKnowledgeIDs(
	ctx context.Context, kbs []*types.KnowledgeBase,
) []string {
	if s == nil || s.kgRepo == nil || len(kbs) == 0 {
		return nil
	}
	now := time.Now()
	seen := make(map[string]struct{})
	var out []string
	for _, kb := range kbs {
		if kb == nil || kb.ID == "" {
			continue
		}
		if types.NormalizeExpiryRetrievalPolicy(kb.ExpiryRetrievalPolicy) != types.ExpiryPolicyExclude {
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

// knowledgeExpiryIndex 是「文档 ID → expires_at」的查询结果，供 demote 降权与
// is_expired 透传共用，避免同一批文档被查两次。
type knowledgeExpiryIndex map[string]*time.Time

// buildKnowledgeExpiryIndex 一次性取回这批文档的 expires_at。
//
// 只应传入**所属库策略为 demote** 的文档 ID：remind_only 库不标注，
// exclude 库的过期文档已在更早一步被过滤掉。取不到时返回空索引，
// 调用方按「未过期」处理（fail-open，避免误降权）。
func (s *knowledgeBaseService) buildKnowledgeExpiryIndex(
	ctx context.Context, knowledgeIDs []string,
) knowledgeExpiryIndex {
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
// 逐库判断（返工单 P1-2）：**只对本库策略为 exclude 的库**查询并过滤过期分块，
// 不再「一旦组里有 exclude 库就整组过滤」——那会把同一批混搜里 remind_only /
// demote 库的过期文档连带误杀。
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
		// 只有 exclude 库才过滤：其余两档要么不干预，要么只降权。
		if types.NormalizeExpiryRetrievalPolicy(kb.ExpiryRetrievalPolicy) != types.ExpiryPolicyExclude {
			continue
		}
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
