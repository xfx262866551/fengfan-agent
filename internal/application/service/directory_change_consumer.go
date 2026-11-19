package service

import (
	"context"
	"encoding/json"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// 目录同步事件动作（审计 action；沿用上游 audit_logs 的 action varchar 语义，
// 新增枚举值写这里——新增优于修改，不改上游 action 常量表）。
const (
	AuditActionDirectoryMemberAdded       AuditActionAlias = "dingtalk_member_added"
	AuditActionDirectoryMemberRemoved     AuditActionAlias = "dingtalk_member_removed"
	AuditActionDirectoryTenantDeactivated AuditActionAlias = "dingtalk_tenant_deactivated"
)

// AuditActionAlias：上游 types.AuditAction 是 string 底型；为避免修改上游
// 常量表，事件动作以裸字符串常量声明（类型对齐即可直接赋值）。
type AuditActionAlias = types.AuditAction

// DirectoryAuditSink 实现 DirectoryChangeSink：把同步产生的成员/租户变更
// 逐条写入上游 audit_logs（任务7：权限回收留痕——A19 的审计证据链）。
// 权限本身随 TenantMember 行删除即时失效（access 层读 tenant_members 实时判定），
// 本 sink 不做缓存失效——请求级权限缓存（KBSharePermissions）天然不残留。
type DirectoryAuditSink struct {
	audit interfaces.AuditLogService
	next  DirectoryChangeSink // 链式转发（M2 渠道通知接线）
}

// NewDirectoryAuditSink constructs the audit sink; next 可为 nil。
func NewDirectoryAuditSink(audit interfaces.AuditLogService, next DirectoryChangeSink) *DirectoryAuditSink {
	return &DirectoryAuditSink{audit: audit, next: next}
}

// UserAddedToTenant 记录成员加入审计并转发。
func (s *DirectoryAuditSink) UserAddedToTenant(ctx context.Context, tenantID uint64, userID string) error {
	if err := s.log(ctx, tenantID, AuditActionDirectoryMemberAdded, userID, nil); err != nil {
		return err
	}
	if s.next != nil {
		return s.next.UserAddedToTenant(ctx, tenantID, userID)
	}
	return nil
}

// UserRemovedFromTenant 记录成员移除审计并转发（任务7：权限回收留痕）。
func (s *DirectoryAuditSink) UserRemovedFromTenant(ctx context.Context, tenantID uint64, userID string) error {
	if err := s.log(ctx, tenantID, AuditActionDirectoryMemberRemoved, userID, nil); err != nil {
		return err
	}
	if s.next != nil {
		return s.next.UserRemovedFromTenant(ctx, tenantID, userID)
	}
	return nil
}

// TenantDeactivated 记录部门租户停用审计并转发。
func (s *DirectoryAuditSink) TenantDeactivated(ctx context.Context, tenantID uint64) error {
	if err := s.log(ctx, tenantID, AuditActionDirectoryTenantDeactivated, "", nil); err != nil {
		return err
	}
	if s.next != nil {
		return s.next.TenantDeactivated(ctx, tenantID)
	}
	return nil
}

// log 写一条审计；details 记录事件元数据。
func (s *DirectoryAuditSink) log(ctx context.Context, tenantID uint64, action AuditActionAlias, userID string, details map[string]interface{}) error {
	entry := &types.AuditLog{
		TenantID:     tenantID,
		ActorUserID:  "system:dingtalk-sync",
		ActorRole:    "system",
		Action:       action,
		ScopeType:    "tenant",
		ScopeID:      "",
		TargetType:   "user",
		TargetID:     userID,
		TargetUserID: userID,
		Outcome:      types.AuditOutcomeSuccess,
	}
	if details != nil {
		raw, marshalErr := json.Marshal(details)
		if marshalErr != nil {
			return marshalErr
		}
		entry.Details = types.JSON(raw)
	}
	return s.audit.Log(ctx, entry)
}
