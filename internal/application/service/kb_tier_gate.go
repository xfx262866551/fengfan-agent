package service

import (
	"context"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

// tierMetaLookupAdapter 适配 repository 元数据查询到 access.KBMetaLookup。
type tierMetaLookupAdapter struct{ repo repository.EnterpriseTierMetaRepository }

func (a *tierMetaLookupAdapter) GetKBTierMeta(
	ctx context.Context, kbID string,
) (access.KBMeta, bool, error) {
	kb, ok, err := a.repo.GetKBTierMeta(ctx, kbID)
	if err != nil || !ok {
		return access.KBMeta{}, ok, err
	}
	return access.KBMeta{
		ID: kb.ID, Hierarchy: types.KBHierarchy(kb.Hierarchy),
		DataLevel: types.DataLevel(kb.DataLevel), CreatorID: kb.CreatorID,
		Name: kb.Name, TenantID: kb.TenantID,
	}, true, nil
}

// tierAgreementGateAdapter 适配 repository 协议开关查询到 access 端口。
type tierAgreementGateAdapter struct{ repo repository.EnterpriseTierMetaRepository }

func (a *tierAgreementGateAdapter) EnterpriseAgreementSigned() bool {
	signed, _ := a.repo.AgreementSigned(context.Background())
	return signed
}

// SetEnterpriseTierGate 注入企业分层门（nil = 未启用，向后兼容：
// 上游既有测试与部署不设门即完全跳过层级判定）。
// 由容器装配时调用（container.go / 见 design.md D1 修订三）。
func (s *knowledgeBaseService) SetEnterpriseTierGate(gate access.KBTierGate) {
	s.enterpriseTierGate = gate
}

// WireEnterpriseTierGate 是容器装配入口：构造真实分层门（db 元数据查询 +
// 协议开关 + 共享判定）并注入 knowledgeBaseService。由 container.Invoke 调用。
// kbShareService 为 nil 时门不生效（向后兼容）。
func WireEnterpriseTierGate(
	svc interfaces.KnowledgeBaseService,
	db *gorm.DB,
	kbShareService interfaces.KBShareService,
) {
	if kbShareService == nil {
		return
	}
	kbs, ok := svc.(*knowledgeBaseService)
	if !ok {
		return
	}
	metaRepo := repository.NewEnterpriseTierMetaRepository(db)
	gates := access.EnterpriseGates{
		Meta: &tierMetaLookupAdapter{repo: metaRepo},
		ShareReadable: func(ctx context.Context, kbID string, kbTenantID uint64, required types.OrgMemberRole) (bool, error) {
			// 同租户 → 放行（ResolveKB 的 Admin 捷径语义）
			caller := types.CallerFromContext(ctx)
			if caller.TenantID == kbTenantID {
				return true, nil
			}
			// 跨租户 → 走 kb_shares 组织共享判定（NotFound = 无权限）
			if err := access.AuthorizeKBAccess(ctx, kbShareService,
				[]*types.KnowledgeBase{{ID: kbID, TenantID: kbTenantID}}); err != nil {
				return false, nil
			}
			return true, nil
		},
		Agreement: &tierAgreementGateAdapter{repo: metaRepo},
	}
	kbs.SetEnterpriseTierGate(gates)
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
