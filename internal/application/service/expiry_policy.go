package service

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// 任务177/A88：文档过期检索策略（design D2）。
//
// 本文件只负责**策略的读写与审计**，不碰检索排序。三条不变式：
//  1. 写权限直接复用 A32 层级写门 CheckWritableForKB（不另造一套）；
//     越权返回 ErrExpiryPolicyForbidden，由 handler 映射成 403。
//  2. 每次变更写 audit_logs（`knowledgebase.expiry_policy_changed`），
//     Details 带 before/after，便于回答「谁把某库改成 exclude 了」。
//  3. 三档策略**都不删数据**：这里只更新策略列，绝不动 knowledges 行或文件。

var (
	// ErrExpiryPolicyForbidden 表示调用者对该库无写权限（403）。
	ErrExpiryPolicyForbidden = errors.New("no permission to modify this knowledge base expiry policy")
	// ErrExpiryPolicyInvalid 表示策略值不在三档之内（400）。
	ErrExpiryPolicyInvalid = errors.New("invalid expiry retrieval policy")
)

// ExpiryPolicyAuditAction 是策略变更的审计动作名。
const ExpiryPolicyAuditAction types.AuditAction = "knowledgebase.expiry_policy_changed"

// expiryPolicyKBRepo 是策略服务需要的最小仓储面：按 ID 取库 + 只更新策略列。
//
// 用窄接口而不是完整的 KnowledgeBaseRepository：策略写入只允许碰这一列，
// 走 Save(kb) 会把整行回写，容易覆盖并发修改（例如管理员同时在改名称）。
type expiryPolicyKBRepo interface {
	GetKnowledgeBaseByIDTrusted(ctx context.Context, id, reason string) (*types.KnowledgeBase, error)
	UpdateExpiryRetrievalPolicy(ctx context.Context, id string, policy types.ExpiryRetrievalPolicy) error
}

// ExpiryPolicyService 读写知识库的过期检索策略。
type ExpiryPolicyService struct {
	repo      expiryPolicyKBRepo
	writeGate EntityAliasKBWriteGateSource
	audit     interfaces.AuditLogService
}

// NewExpiryPolicyServiceForContainer 装配完整依赖（容器用）。
//
// 参数刻意是**具体类型**而不是未导出窄接口：容器按函数签名解析依赖，
// 未导出接口没有可匹配的 Provider，启动时直接 panic（任务176/177 都踩过）。
// 写门在 WireExpiryPolicyWriteGate 里回填——CheckWritableForKB 只在
// *knowledgeBaseService 上，容器解析不到它作为独立类型。
func NewExpiryPolicyServiceForContainer(
	repo interfaces.KnowledgeBaseRepository,
	audit interfaces.AuditLogService,
) *ExpiryPolicyService {
	return &ExpiryPolicyService{repo: expiryRepoAdapter{repo: repo}, audit: audit}
}

// expiryRepoAdapter 把 interfaces.KnowledgeBaseRepository 收窄成策略服务需要的
// 两个方法。仓储接口没有 UpdateExpiryRetrievalPolicy（那是本任务新加在具体实现
// 上的），所以用类型断言取出；断言失败时写路径 fail-closed（返回错误）。
type expiryRepoAdapter struct {
	repo interfaces.KnowledgeBaseRepository
}

func (a expiryRepoAdapter) GetKnowledgeBaseByIDTrusted(
	ctx context.Context, id, reason string,
) (*types.KnowledgeBase, error) {
	return a.repo.GetKnowledgeBaseByIDTrusted(ctx, id, reason)
}

func (a expiryRepoAdapter) UpdateExpiryRetrievalPolicy(
	ctx context.Context, id string, policy types.ExpiryRetrievalPolicy,
) error {
	updater, ok := a.repo.(interface {
		UpdateExpiryRetrievalPolicy(context.Context, string, types.ExpiryRetrievalPolicy) error
	})
	if !ok {
		return errors.New("knowledge base repository does not support expiry policy updates")
	}
	return updater.UpdateExpiryRetrievalPolicy(ctx, id, policy)
}

// WithKBWriteGate 装配层级写门（供 Wire 函数在拿到具体实现后回填）。
func (s *ExpiryPolicyService) WithKBWriteGate(gate EntityAliasKBWriteGateSource) {
	if s == nil {
		return
	}
	s.writeGate = gate
}

// GetPolicy 返回某库当前生效的策略。库不存在 → ErrExpiryPolicyNotFound 语义由
// 上层按 404 处理（这里直接返回仓储错误）。
func (s *ExpiryPolicyService) GetPolicy(
	ctx context.Context, kbID string,
) (types.ExpiryRetrievalPolicy, error) {
	if s == nil || s.repo == nil {
		return types.ExpiryPolicyRemindOnly, nil
	}
	if kbID == "" {
		return "", ErrExpiryPolicyInvalid
	}
	kb, err := s.repo.GetKnowledgeBaseByIDTrusted(ctx, kbID, "expiry policy read")
	if err != nil {
		return "", err
	}
	if kb == nil {
		return types.ExpiryPolicyRemindOnly, nil
	}
	return types.NormalizeExpiryRetrievalPolicy(kb.ExpiryRetrievalPolicy), nil
}

// SetPolicy 修改某库的策略：先过写门，再只更新策略列，最后写审计。
func (s *ExpiryPolicyService) SetPolicy(
	ctx context.Context, kbID string, policy types.ExpiryRetrievalPolicy,
) (types.ExpiryRetrievalPolicy, error) {
	if s == nil || s.repo == nil {
		return "", errors.New("expiry policy service is not configured")
	}
	if kbID == "" || !types.IsValidExpiryRetrievalPolicy(policy) {
		return "", ErrExpiryPolicyInvalid
	}
	kb, err := s.repo.GetKnowledgeBaseByIDTrusted(ctx, kbID, "expiry policy write")
	if err != nil {
		return "", err
	}
	if kb == nil {
		return "", ErrExpiryPolicyInvalid
	}
	// 层级写门：个人库仅本人、部门库仅该部门管理员、公司库仅公司管理员。
	if s.writeGate == nil {
		// 未装配写门时 fail-closed：宁可拒绝，也不静默放开策略修改。
		return "", ErrExpiryPolicyForbidden
	}
	allowed, gateErr := s.writeGate.CheckWritableForKB(ctx, kb.ID, kb.TenantID)
	if gateErr != nil {
		return "", gateErr
	}
	if !allowed {
		return "", ErrExpiryPolicyForbidden
	}

	before := types.NormalizeExpiryRetrievalPolicy(kb.ExpiryRetrievalPolicy)
	if before == policy {
		// 值没变：不写库也不写审计，避免审计表被重复点击刷屏。
		return policy, nil
	}
	if err := s.repo.UpdateExpiryRetrievalPolicy(ctx, kb.ID, policy); err != nil {
		return "", err
	}
	s.emitAudit(ctx, kb, before, policy)
	return policy, nil
}

// emitAudit 写一条策略变更审计。审计失败只记日志：变更已落库，不应回滚。
func (s *ExpiryPolicyService) emitAudit(
	ctx context.Context, kb *types.KnowledgeBase,
	before, after types.ExpiryRetrievalPolicy,
) {
	if s.audit == nil || kb == nil {
		return
	}
	detailBytes, err := json.Marshal(map[string]interface{}{
		"knowledge_base_id": kb.ID,
		"before":            string(before),
		"after":             string(after),
	})
	if err != nil {
		logger.Warnf(ctx, "expiry policy audit detail marshal failed: kb=%s err=%v", kb.ID, err)
		return
	}
	caller := types.CallerFromContext(ctx)
	if logErr := s.audit.Log(ctx, &types.AuditLog{
		TenantID:    kb.TenantID,
		ActorUserID: caller.UserID,
		ActorRole:   string(caller.Role),
		Action:      ExpiryPolicyAuditAction,
		TargetType:  "knowledge_base",
		TargetID:    kb.ID,
		Details:     types.JSON(detailBytes),
		Outcome:     types.AuditOutcomeSuccess,
	}); logErr != nil {
		logger.Warnf(ctx, "expiry policy audit write failed: kb=%s err=%v", kb.ID, logErr)
	}
}
