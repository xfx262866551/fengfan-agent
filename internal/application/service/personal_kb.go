package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

// DefaultPersonalKBName 是新用户个人空间中自动创建的知识库名称（A30）。
const DefaultPersonalKBName = "我的知识库"

// PersonalKBProvisioner ensures every user who owns a personal workspace has
// the default personal knowledge base required by A30 (PRD 7.2-30).
//
// It is a narrow port so userService does not depend on the full knowledge
// base service assembly, and so registration tests can stub the provisioner.
type PersonalKBProvisioner interface {
	EnsureDefaultPersonalKB(ctx context.Context, userID string, tenant *types.Tenant) error
}

type personalKBProvisioner struct {
	kbs interfaces.KnowledgeBaseService
	db  *gorm.DB
}

// NewPersonalKBProvisioner returns the production implementation. The
// knowledge base service owns creation defaults (storage backend, indexing
// strategy, audit); this type only adds the tier columns owned by migration
// 000137 and keeps the operation idempotent.
func NewPersonalKBProvisioner(kbs interfaces.KnowledgeBaseService, db *gorm.DB) PersonalKBProvisioner {
	return &personalKBProvisioner{kbs: kbs, db: db}
}

// EnsureDefaultPersonalKB creates 「我的知识库」 in tenant when the tenant has
// no personal-tier KB yet. Repeated calls are no-ops.
//
// The tenant must be the user's own home workspace: a personal KB placed in a
// department workspace would be writable by every member through the
// same-tenant Admin shortcut (S14), which is exactly what A30 forbids.
//
// Idempotency is sequential: two concurrent calls for one tenant can both
// pass the existence check. Registration itself is sequential per user and
// the workspace is created in the same call path, so this window is accepted
// (matching the existing AdminCreateUser contract); a unique partial index is
// intentionally not added because admins may legitimately re-tier other KBs.
func (p *personalKBProvisioner) EnsureDefaultPersonalKB(
	ctx context.Context, userID string, tenant *types.Tenant,
) error {
	if p == nil || p.kbs == nil || p.db == nil {
		return errors.New("personal kb provisioner is not configured")
	}
	if tenant == nil || tenant.ID == 0 {
		return errors.New("personal kb provisioner: tenant is required")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return errors.New("personal kb provisioner: user id is required")
	}

	existingID, err := p.personalKBID(ctx, tenant.ID, userID)
	if err != nil {
		return fmt.Errorf("look up personal kb for tenant %d: %w", tenant.ID, err)
	}
	if existingID != "" {
		return nil
	}

	// CreateKnowledgeBase reads the execution tenant, creator and tenant
	// defaults from the context. Registration runs on a public request
	// context without them, so derive one scoped to the new personal tenant.
	kbCtx := context.WithValue(ctx, types.TenantIDContextKey, tenant.ID)
	kbCtx = context.WithValue(kbCtx, types.TenantInfoContextKey, tenant)
	kbCtx = context.WithValue(kbCtx, types.UserIDContextKey, userID)

	kb, err := p.kbs.CreateKnowledgeBase(kbCtx, &types.KnowledgeBase{
		Name:        DefaultPersonalKBName,
		Description: "个人空间默认知识库",
	})
	if err != nil {
		return fmt.Errorf("create default personal kb for tenant %d: %w", tenant.ID, err)
	}

	// hierarchy/data_level live on knowledge_bases through migration 000137
	// but are not fields of types.KnowledgeBase, so they are written here.
	if err := p.markPersonalKB(ctx, kb.ID); err != nil {
		// Never leave a row that would default to the department tier inside
		// a personal workspace; remove the half-provisioned KB.
		if delErr := p.db.WithContext(ctx).
			Where("id = ?", kb.ID).
			Delete(&types.KnowledgeBase{}).Error; delErr != nil {
			logger.Errorf(ctx,
				"personal kb provisioner: failed to roll back kb %s after tier write failure: %v",
				kb.ID, delErr)
		}
		return fmt.Errorf("mark kb %s as personal: %w", kb.ID, err)
	}

	logger.Infof(ctx,
		"personal kb provisioned: kb=%s tenant=%d creator=%s", kb.ID, tenant.ID, userID)
	return nil
}

// personalKBID returns the id of userID's personal-tier KB in tenant, or "".
//
// 任务175/P1-1：查重必须带 creator_id。个人库落在部门租户内（design D3），
// 同一部门下所有员工的 tenant_id 相同；只按 (tenant_id, hierarchy) 查重会让
// 第 2+ 名员工被第 1 名员工的个人库短路跳过，永远建不出自己的「我的知识库」。
//
// EnterpriseKBColumns has no DeletedAt field, so the soft-delete predicate is
// explicit.
func (p *personalKBProvisioner) personalKBID(
	ctx context.Context, tenantID uint64, userID string,
) (string, error) {
	var ids []string
	if err := p.db.WithContext(ctx).
		Model(&types.EnterpriseKBColumns{}).
		Where("tenant_id = ? AND hierarchy = ? AND creator_id = ? AND deleted_at IS NULL",
			tenantID, string(types.KBHierarchyPersonal), userID).
		Order("created_at ASC").
		Limit(1).
		Pluck("id", &ids).Error; err != nil {
		return "", err
	}
	if len(ids) == 0 {
		return "", nil
	}
	return ids[0], nil
}

// markPersonalKB pins the tier columns after creation.
func (p *personalKBProvisioner) markPersonalKB(ctx context.Context, kbID string) error {
	result := p.db.WithContext(ctx).
		Model(&types.EnterpriseKBColumns{}).
		Where("id = ?", kbID).
		Updates(map[string]interface{}{
			"hierarchy":  string(types.KBHierarchyPersonal),
			"data_level": string(types.DataLevelNormal),
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("kb %s not found while writing tier", kbID)
	}
	return nil
}
