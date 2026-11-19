package service

import (
	"context"
	"fmt"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// DirectorySource 钉钉 是统一身份与组织架构的主源（PRD 7.2-16）。
const DirectorySourceDingtalk = "dingtalk"

// DirectoryDepartment / DirectoryUser 是目录快照的元素。
type DirectoryDepartment struct {
	DeptID   string
	ParentID string
	Name     string
}

type DirectoryUser struct {
	ExternalUserID string
	UnionID        string
	Name           string
	DeptIDs        []string
	// Leader：钉钉部门主管标记 → 部门租户 admin（其余成员 contributor）。
	Leader bool
}

// DingTalkDirectory 是通讯录数据源端口：真实实现对接钉钉开放平台 API
// （企业 app 凭据走环境变量，M2 接线）；测试用假实现驱动。
type DingTalkDirectory interface {
	FetchDepartments(ctx context.Context) ([]DirectoryDepartment, error)
	FetchUsers(ctx context.Context) ([]DirectoryUser, error)
}

// UserProvisioner 用户端口：建号 + home 租户成员资格由装配层实现
// （上游 Register/租户服务），同步引擎只拿 user_id。
type UserProvisioner interface {
	ProvisionUser(ctx context.Context, source, externalUserID, displayName string) (userID string, created bool, err error)
}

// DirectoryChangeSink 目录变更事件（任务7 权限回收消费者的事件源）。
type DirectoryChangeSink interface {
	UserAddedToTenant(ctx context.Context, tenantID uint64, userID string) error
	UserRemovedFromTenant(ctx context.Context, tenantID uint64, userID string) error
	TenantDeactivated(ctx context.Context, tenantID uint64) error
}

// DingTalkSyncResult 一次同步的统计与告警点。
type DingTalkSyncResult struct {
	TenantsCreated     int
	TenantsUpdated     int
	TenantsDeactivated int
	UsersCreated       int
	IdentitiesUpserted int
	MembershipsAdded   int
	MembershipsRemoved int
	Warnings           []string
}

// dingTalkDirectorySync 引擎：全量快照对账。D1 修订三：
//   - 钉钉部门 → 子租户（external_org_nodes → tenant_id；根部门 = 企业主租户）
//   - 钉钉用户 → user + external_identities + TenantMember（主管→admin，成员→contributor）
//   - 快照消失 → 撤销事件（任务7 回收）+ 部门租户停用（Tenant.Status=inactive）
type dingTalkDirectorySync struct {
	db          *gorm.DB
	directory   DingTalkDirectory
	provisioner UserProvisioner
	sink        DirectoryChangeSink
}

// DirectorySyncer 是全量对账引擎的端口（供 runner / 容器装配消费）。
type DirectorySyncer interface {
	Sync(ctx context.Context) (*DingTalkSyncResult, error)
}

// newDingTalkDirectorySync 构造同步引擎（包内/测试用）。
func newDingTalkDirectorySync(db *gorm.DB, directory DingTalkDirectory,
	provisioner UserProvisioner, sink DirectoryChangeSink,
) *dingTalkDirectorySync {
	return &dingTalkDirectorySync{db: db, directory: directory, provisioner: provisioner, sink: sink}
}

// NewDingTalkDirectorySync 构造同步引擎（任务6 生产装配入口）。
func NewDingTalkDirectorySync(db *gorm.DB, directory DingTalkDirectory,
	provisioner UserProvisioner, sink DirectoryChangeSink,
) DirectorySyncer {
	return newDingTalkDirectorySync(db, directory, provisioner, sink)
}

// Sync 执行一次全量对账。单事务，失败整体回滚。
func (s *dingTalkDirectorySync) Sync(ctx context.Context) (*DingTalkSyncResult, error) {
	depts, err := s.directory.FetchDepartments(ctx)
	if err != nil {
		return nil, fmt.Errorf("fetch departments: %w", err)
	}
	users, err := s.directory.FetchUsers(ctx)
	if err != nil {
		return nil, fmt.Errorf("fetch users: %w", err)
	}

	result := &DingTalkSyncResult{}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1) 部门 → 子租户 + external_org_nodes
		tenantByDept := map[string]uint64{}
		for _, d := range depts {
			node, err := s.upsertDeptTenant(tx, d, result)
			if err != nil {
				return fmt.Errorf("upsert dept tenant %s: %w", d.DeptID, err)
			}
			tenantByDept[d.DeptID] = node.TenantID
		}

		// 1b) 回填 tenants.parent_id。
		// 必须等所有部门都建好再统一写：钉钉的部门列表不保证父级先返回，
		// 边建边写会让子部门的父级查不到而丢掉层级。
		if err := s.linkDepartmentParents(tx, depts, tenantByDept); err != nil {
			return fmt.Errorf("link department parents: %w", err)
		}

		// 2) 用户 → provision + identity + 租户成员资格
		userIDByExternal := map[string]string{}
		for _, u := range users {
			userID, created, err := s.provisioner.ProvisionUser(ctx, DirectorySourceDingtalk, u.ExternalUserID, u.Name)
			if err != nil {
				return fmt.Errorf("provision user %s: %w", u.ExternalUserID, err)
			}
			if created {
				result.UsersCreated++
			}
			userIDByExternal[u.ExternalUserID] = userID
			if err := s.upsertIdentity(tx, userID, u); err != nil {
				return fmt.Errorf("upsert identity %s: %w", u.ExternalUserID, err)
			}
			result.IdentitiesUpserted++
			for _, deptID := range u.DeptIDs {
				tenantID, ok := tenantByDept[deptID]
				if !ok {
					result.Warnings = append(result.Warnings,
						fmt.Sprintf("user %s references unknown dept %s", u.ExternalUserID, deptID))
					continue
				}
				added, err := s.ensureTenantMembership(tx, tenantID, userID, u.Leader)
				if err != nil {
					return fmt.Errorf("ensure membership tenant=%d user=%s: %w", tenantID, userID, err)
				}
				if added {
					result.MembershipsAdded++
					if s.sink != nil {
						if sinkErr := s.sink.UserAddedToTenant(ctx, tenantID, userID); sinkErr != nil {
							return fmt.Errorf("sink UserAddedToTenant tenant=%d user=%s: %w", tenantID, userID, sinkErr)
						}
					}
				}
			}
		}

		// 3) 撤销：快照中消失的租户成员资格删除（任务7 回收事件源）
		if err := s.removeStaleMemberships(tx, tenantByDept, users, userIDByExternal, result, ctx); err != nil {
			return err
		}

		// 4) 快照中消失的部门 → 子租户停用（保留历史）
		if err := s.deactivateMissingTenants(tx, tenantByDept, result, ctx); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	logger.Infof(ctx, "dingtalk directory sync done: tenants_created=%d tenants_deactivated=%d users_created=%d identities=%d memberships_added=%d memberships_removed=%d warnings=%d",
		result.TenantsCreated, result.TenantsDeactivated, result.UsersCreated,
		result.IdentitiesUpserted, result.MembershipsAdded, result.MembershipsRemoved, len(result.Warnings))
	return result, nil
}

// upsertDeptTenant 确保部门对应的子租户与映射节点存在。
func (s *dingTalkDirectorySync) upsertDeptTenant(
	tx *gorm.DB, d DirectoryDepartment, result *DingTalkSyncResult,
) (*types.ExternalOrgNode, error) {
	var node types.ExternalOrgNode
	err := tx.Where("source = ? AND external_dept_id = ?", DirectorySourceDingtalk, d.DeptID).First(&node).Error
	if err == nil {
		if node.Name != d.Name || node.ParentExternalDeptID != d.ParentID {
			node.Name = d.Name
			node.ParentExternalDeptID = d.ParentID
			node.SyncedAt = timeNowPtr()
			if err := tx.Save(&node).Error; err != nil {
				return nil, err
			}
			result.TenantsUpdated++
		}
		return &node, nil
	}
	if !isRecordNotFound(err) {
		return nil, err
	}
	tenant := types.Tenant{Name: d.Name, Status: "active"}
	if err := tx.Create(&tenant).Error; err != nil {
		return nil, err
	}
	node = types.ExternalOrgNode{
		ID:     uuid.NewString(),
		Source: DirectorySourceDingtalk, ExternalDeptID: d.DeptID,
		ParentExternalDeptID: d.ParentID, Name: d.Name,
		TenantID: tenant.ID, IsRoot: d.ParentID == "",
		SyncedAt: timeNowPtr(),
	}
	if err := tx.Create(&node).Error; err != nil {
		return nil, err
	}
	result.TenantsCreated++
	return &node, nil
}

// linkDepartmentParents 把部门层级写到 tenants.parent_id。
//
// 与 external_org_nodes.parent_external_dept_id 保持一致，但落在租户表上，
// 这样"按部门汇总用量"等报表不必反查组织映射表（非钉钉场景也能用）。
// 父级找不到（不在本次同步列表里，例如已被删除）时置 NULL 而不是瞎猜：
// 错误的父子关系比没有更糟——会让汇总把小部门算到不相干的大部门下。
func (s *dingTalkDirectorySync) linkDepartmentParents(
	tx *gorm.DB, depts []DirectoryDepartment, tenantByDept map[string]uint64,
) error {
	for _, d := range depts {
		tenantID, ok := tenantByDept[d.DeptID]
		if !ok {
			continue
		}
		var parent *uint64
		if d.ParentID != "" {
			if pid, ok := tenantByDept[d.ParentID]; ok {
				parent = &pid
			}
		}
		// 先读后比：只在真的变化时写，避免每次全量同步 UPDATE 所有租户。
		// （用一条复杂 WHERE 表达"NULL 与值都算变化"容易写错，可读性也差。）
		var current *uint64
		if err := tx.Model(&types.Tenant{}).Select("parent_id").
			Where("id = ?", tenantID).Scan(&current).Error; err != nil {
			return err
		}
		if sameParent(current, parent) {
			continue
		}
		if err := tx.Model(&types.Tenant{}).Where("id = ?", tenantID).
			Update("parent_id", parent).Error; err != nil {
			return err
		}
	}
	return nil
}

// sameParent 比较两个可空父级 id。
func sameParent(a, b *uint64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// upsertIdentity 确保 external_identities 行存在并刷新主属部门与 unionId。
func (s *dingTalkDirectorySync) upsertIdentity(tx *gorm.DB, userID string, u DirectoryUser) error {
	var identity types.ExternalIdentity
	err := tx.Where("source = ? AND external_user_id = ?", DirectorySourceDingtalk, u.ExternalUserID).First(&identity).Error
	now := timeNowPtr()
	if err == nil {
		identity.OrgNodeExternalID = primaryDept(u)
		identity.ExternalUnionID = u.UnionID
		identity.SyncedAt = now
		return tx.Save(&identity).Error
	}
	if !isRecordNotFound(err) {
		return err
	}
	identity = types.ExternalIdentity{
		ID:     uuid.NewString(),
		UserID: userID, Source: DirectorySourceDingtalk,
		ExternalUserID: u.ExternalUserID, ExternalUnionID: u.UnionID,
		OrgNodeExternalID: primaryDept(u), SyncedAt: now,
	}
	return tx.Create(&identity).Error
}

// ensureTenantMembership 幂等加入部门租户：主管→admin，成员→contributor。
// 已有成员资格时若角色需要提升则更新（成员变主管的常见情形）。
func (s *dingTalkDirectorySync) ensureTenantMembership(
	tx *gorm.DB, tenantID uint64, userID string, leader bool,
) (bool, error) {
	var member types.TenantMember
	err := tx.Where("user_id = ? AND tenant_id = ?", userID, tenantID).First(&member).Error
	if err == nil {
		want := types.TenantRoleContributor
		if leader {
			want = types.TenantRoleAdmin
		}
		if member.Role != want {
			member.Role = want
			if err := tx.Save(&member).Error; err != nil {
				return false, err
			}
		}
		return false, nil
	}
	if !isRecordNotFound(err) {
		return false, err
	}
	member = types.TenantMember{
		UserID: userID, TenantID: tenantID,
		Role: types.TenantRoleContributor, Status: "active",
	}
	if leader {
		member.Role = types.TenantRoleAdmin
	}
	if err := tx.Create(&member).Error; err != nil {
		return false, err
	}
	return true, nil
}

// removeStaleMemberships：删除快照中已不存在的租户成员资格，逐条发撤销事件。
// 只对账「本源部门租户」的成员资格（external_org_nodes 里登记过的租户）。
func (s *dingTalkDirectorySync) removeStaleMemberships(
	tx *gorm.DB, tenantByDept map[string]uint64, users []DirectoryUser,
	userIDByExternal map[string]string, result *DingTalkSyncResult, ctx context.Context,
) error {
	valid := map[string]bool{} // "tenant|user"
	for _, u := range users {
		uid := userIDByExternal[u.ExternalUserID]
		for _, deptID := range u.DeptIDs {
			if tenantID, ok := tenantByDept[deptID]; ok {
				valid[fmt.Sprintf("%d|%s", tenantID, uid)] = true
			}
		}
	}
	var nodes []types.ExternalOrgNode
	if err := tx.Where("source = ?", DirectorySourceDingtalk).Find(&nodes).Error; err != nil {
		return err
	}
	for _, node := range nodes {
		var memberships []types.TenantMember
		if err := tx.Where("tenant_id = ?", node.TenantID).Find(&memberships).Error; err != nil {
			return err
		}
		for _, m := range memberships {
			if valid[fmt.Sprintf("%d|%s", m.TenantID, m.UserID)] {
				continue
			}
			if err := tx.Delete(&m).Error; err != nil {
				return err
			}
			result.MembershipsRemoved++
			if s.sink != nil {
				if sinkErr := s.sink.UserRemovedFromTenant(ctx, m.TenantID, m.UserID); sinkErr != nil {
					return fmt.Errorf("sink UserRemovedFromTenant tenant=%d user=%s: %w", m.TenantID, m.UserID, sinkErr)
				}
			}
		}
	}
	return nil
}

// deactivateMissingTenants：快照中消失的部门 → 子租户停用（Status=inactive，
// 保留历史与 KB 数据），发停用事件。
func (s *dingTalkDirectorySync) deactivateMissingTenants(
	tx *gorm.DB, tenantByDept map[string]uint64, result *DingTalkSyncResult, ctx context.Context,
) error {
	var nodes []types.ExternalOrgNode
	if err := tx.Where("source = ?", DirectorySourceDingtalk).Find(&nodes).Error; err != nil {
		return err
	}
	for _, node := range nodes {
		if _, alive := tenantByDept[node.ExternalDeptID]; alive {
			continue
		}
		if err := tx.Model(&types.Tenant{}).Where("id = ?", node.TenantID).
			Update("status", "inactive").Error; err != nil {
			return err
		}
		if err := tx.Delete(&node).Error; err != nil {
			return err
		}
		result.TenantsDeactivated++
		if s.sink != nil {
			if sinkErr := s.sink.TenantDeactivated(ctx, node.TenantID); sinkErr != nil {
				return fmt.Errorf("sink TenantDeactivated tenant=%d: %w", node.TenantID, sinkErr)
			}
		}
	}
	return nil
}

// primaryDept 取第一个部门作为主属（真实客户端对齐钉钉主职部门语义）。
func primaryDept(u DirectoryUser) string {
	if len(u.DeptIDs) == 0 {
		return ""
	}
	return u.DeptIDs[0]
}

func isRecordNotFound(err error) bool {
	return err == gorm.ErrRecordNotFound
}

func timeNowPtr() *time.Time {
	t := time.Now()
	return &t
}
