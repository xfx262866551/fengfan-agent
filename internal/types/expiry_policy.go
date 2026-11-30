package types

// 任务177/A88：文档过期检索策略（design D2）。
//
// 承接任务156/A82 的 `knowledge.expires_at`：到期此前只触发管理员提醒，
// 不干预检索。本策略让每个知识库自己决定「过期的文档在问答里怎么对待」。
//
// 三档语义（**全部不删档**，原文与管理列表始终保留）：
//
//	remind_only  默认。行为与任务156 完全一致，零回归。
//	demote       仍可检索，但过期分块在融合排序阶段降权，引用标注「已过期参考」。
//	exclude      默认问答与 search_knowledge 在召回阶段过滤掉过期分块；
//	             管理员仍能在文档列表看到并续期，恢复后立即重新可检索。
type ExpiryRetrievalPolicy string

const (
	// ExpiryPolicyRemindOnly 是默认值，必须与迁移的 DEFAULT 一致。
	ExpiryPolicyRemindOnly ExpiryRetrievalPolicy = "remind_only"
	// ExpiryPolicyDemote 保留可检索但对过期分块降权。
	ExpiryPolicyDemote ExpiryRetrievalPolicy = "demote"
	// ExpiryPolicyExclude 把过期分块移出默认检索候选。
	ExpiryPolicyExclude ExpiryRetrievalPolicy = "exclude"
)

// DemoteExpiryWeight 是 demote 策略下过期分块的排序降权系数（design D2 原文 0.35）。
//
// 取 0.35 而不是接近 0：过期文档仍有参考价值（制度可能只微调过），
// 降权后排在新鲜文档之后即可，不该像 exclude 那样彻底消失。
const DemoteExpiryWeight = 0.35

// IsValidExpiryRetrievalPolicy reports whether p is one of the three known
// policies. Unknown values must never be stored: the retrieval path switches
// on them, and a typo would silently fall through to "no policy".
func IsValidExpiryRetrievalPolicy(p ExpiryRetrievalPolicy) bool {
	switch p {
	case ExpiryPolicyRemindOnly, ExpiryPolicyDemote, ExpiryPolicyExclude:
		return true
	default:
		return false
	}
}

// NormalizeExpiryRetrievalPolicy maps the zero value to the safe default.
//
// 历史行（迁移前写入）与调用方漏填都会得到空串，必须按 remind_only 处理，
// 而不是当作「未知策略 → 放开所有过滤」或「未知策略 → 全过滤」。
func NormalizeExpiryRetrievalPolicy(p ExpiryRetrievalPolicy) ExpiryRetrievalPolicy {
	if IsValidExpiryRetrievalPolicy(p) {
		return p
	}
	return ExpiryPolicyRemindOnly
}
