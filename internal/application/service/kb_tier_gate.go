package service

import (
	"context"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/types"
)

// SetEnterpriseTierGate 注入企业分层门（nil = 未启用，向后兼容：
// 上游既有测试与部署不设门即完全跳过层级判定）。
// 由容器装配时调用（container.go / 见 design.md D1 修订三）。
func (s *knowledgeBaseService) SetEnterpriseTierGate(gate access.KBTierGate) {
	s.enterpriseTierGate = gate
}

// authorizeKBAccessWithTiers = authorizeKBAccess + 企业分层判定。
// 先跑上游共享/组织授权，再过层级与敏感库门：被拦的库返回 NotFound，
// 沿用 AuthorizeKBAccess 的防枚举语义（不泄露库的存在性）——A2/A4 红线。
// 出错（元数据查询失败等）按内部错误处理，绝不放行（fail-closed）。
func (s *knowledgeBaseService) authorizeKBAccessWithTiers(
	ctx context.Context,
	kbs []*types.KnowledgeBase,
) error {
	if err := s.authorizeKBAccess(ctx, kbs); err != nil {
		return err
	}
	if s.enterpriseTierGate == nil {
		return nil
	}
	for _, kb := range kbs {
		allowed, gateErr := s.enterpriseTierGate.CheckReadableForKB(
			ctx, kb.ID, kb.TenantID, types.OrgRoleViewer)
		if gateErr != nil {
			return apperrors.NewInternalServerError("failed to verify knowledge base tier access")
		}
		if !allowed {
			return apperrors.NewNotFoundError("knowledge base not found")
		}
	}
	return nil
}
