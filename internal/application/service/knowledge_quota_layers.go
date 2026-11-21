package service

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// 任务129/A36：三层存储额度拦截（PRD 7.2-36）。
//
// PRD 要求「单个知识库容量上限 + 个人存储额度 + 部门级存储额度 + 单文件上限」。
// 现状：个人额度（user_storage_quotas，默认 3 GiB）已有拦截；单库上限
// （knowledge_bases.storage_quota）此前**只存不判**；部门级（tenants.storage_quota）
// 也只在服务层做「已用 >= 额度」的粗判。
//
// 本文件把三层补齐，并把判定放在「上传前」：
//
//	第一层 单知识库：kb.StorageQuota != nil && >0 时，已用 + 本次大小 > 上限 → 拒绝
//	第二层 部门级：kb.Hierarchy == department 时，部门租户已用 + 本次 > 部门额度 → 拒绝
//	第三层 个人库：沿用 user_storage_quotas（checkPersonalStorageQuota，不动）
//
// 三层都用「已用 + incoming > 上限」而不是「已用 >= 上限」——后者会让最后
// 一次把库塞满，前者不会。降额后已用超额只是阻止新上传，绝不删已有文档。

// kbStorageUsedBytes 统计一个知识库当前已占用的字节数（软删不计）。
func (s *knowledgeService) kbStorageUsedBytes(
	ctx context.Context, kbID string,
) (int64, error) {
	if s == nil || s.repo == nil {
		return 0, nil
	}
	used, err := s.repo.SumFileSizeByKnowledgeBase(ctx, kbID)
	if err != nil {
		return 0, fmt.Errorf("kb storage usage: %w", err)
	}
	return used, nil
}

// departmentStorageUsedBytes 统计一个部门租户名下「部门库」的已用字节数。
//
// 口径：该租户下所有未删除的部门层级知识库的文档字节之和。与个人库分开，
// 因为个人库额度是「按人」的（user_storage_quotas），部门额度是「按部门」的。
func (s *knowledgeService) departmentStorageUsedBytes(
	ctx context.Context, tenantID uint64,
) (int64, error) {
	if s == nil || s.repo == nil || tenantID == 0 {
		return 0, nil
	}
	used, err := s.repo.SumFileSizeByDepartmentKBs(ctx, tenantID)
	if err != nil {
		return 0, fmt.Errorf("department storage usage: %w", err)
	}
	return used, nil
}

// checkKnowledgeBaseStorageQuota 第一层：单知识库容量上限（任务129）。
//
// incomingBytes 是本次上传的文件大小；replacement 表示覆盖同名文件时旧文件
// 的字节会被替换而不是叠加。
func (s *knowledgeService) checkKnowledgeBaseStorageQuota(
	ctx context.Context, kb *types.KnowledgeBase, incomingBytes int64, replacement int64,
) error {
	if kb == nil || kb.StorageQuota == nil || *kb.StorageQuota <= 0 {
		return nil // nil / 0 = 不限
	}
	used, err := s.kbStorageUsedBytes(ctx, kb.ID)
	if err != nil {
		return err
	}
	effectiveUsed := used - replacement
	if effectiveUsed < 0 {
		effectiveUsed = 0
	}
	if effectiveUsed+incomingBytes > *kb.StorageQuota {
		logger.Warnf(ctx,
			"[quota] kb %s over limit: used=%d incoming=%d quota=%d",
			kb.ID, effectiveUsed, incomingBytes, *kb.StorageQuota)
		s.auditQuota(ctx, kb, "kb.quota_exceeded", effectiveUsed, *kb.StorageQuota, incomingBytes)
		return types.NewKnowledgeBaseStorageQuotaExceededError(
			kb.Name, effectiveUsed, *kb.StorageQuota)
	}
	return nil
}

// checkDepartmentStorageQuota 第二层：部门级存储额度（任务129）。
//
// 只对 department 层级的库生效：个人库归个人额度管，公司库归租户总额度管。
func (s *knowledgeService) checkDepartmentStorageQuota(
	ctx context.Context, kb *types.KnowledgeBase, incomingBytes int64, replacement int64,
) error {
	if kb == nil || kb.Hierarchy != types.KBHierarchyDepartment || kb.TenantID == 0 {
		return nil
	}
	tenant, err := s.kbLoadTenant(ctx, kb.TenantID)
	if err != nil || tenant == nil || tenant.StorageQuota <= 0 {
		return nil // 部门未设额度 = 不限（沿用既有行为）
	}
	used, err := s.departmentStorageUsedBytes(ctx, kb.TenantID)
	if err != nil {
		return err
	}
	effectiveUsed := used - replacement
	if effectiveUsed < 0 {
		effectiveUsed = 0
	}
	if effectiveUsed+incomingBytes > tenant.StorageQuota {
		logger.Warnf(ctx,
			"[quota] department %d over limit: used=%d incoming=%d quota=%d",
			kb.TenantID, effectiveUsed, incomingBytes, tenant.StorageQuota)
		s.auditQuota(ctx, kb, "dept.quota_exceeded", effectiveUsed, tenant.StorageQuota, incomingBytes)
		return types.NewDepartmentStorageQuotaExceededError(
			tenant.Name, effectiveUsed, tenant.StorageQuota)
	}
	return nil
}

// kbLoadTenant 读取部门租户行（额度判定只需要 name/storage_quota）。
func (s *knowledgeService) kbLoadTenant(
	ctx context.Context, tenantID uint64,
) (*types.Tenant, error) {
	if s == nil || s.tenantRepo == nil || tenantID == 0 {
		return nil, nil
	}
	tenant, err := s.tenantRepo.GetTenantByID(ctx, tenantID)
	if err != nil || tenant == nil {
		return nil, nil // 读不到按「未设额度」处理，不因额度服务故障阻塞上传
	}
	return tenant, nil
}

// auditQuota 落额度拒绝审计（A36 要求可追溯）。
func (s *knowledgeService) auditQuota(
	ctx context.Context, kb *types.KnowledgeBase, action string,
	used, quota, incoming int64,
) {
	if s == nil || s.audit == nil || kb == nil {
		return
	}
	details, err := json.Marshal(map[string]any{
		"knowledge_base_id": kb.ID,
		"tenant_id":         kb.TenantID,
		"hierarchy":         string(kb.Hierarchy),
		"used_bytes":        used,
		"quota_bytes":       quota,
		"incoming_bytes":    incoming,
	})
	if err != nil {
		return
	}
	if logErr := s.audit.Log(ctx, &types.AuditLog{
		TenantID:  kb.TenantID,
		Action:    types.AuditAction(action),
		ScopeType: "knowledge_base",
		ScopeID:   kb.ID,
		Outcome:   types.AuditOutcomeDenied,
		Details:   types.JSON(details),
	}); logErr != nil {
		logger.Warnf(ctx, "[quota] audit %s for kb %s failed: %v", action, kb.ID, logErr)
	}
}
