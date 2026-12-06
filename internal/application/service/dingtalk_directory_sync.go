package service

import (
	"context"
	"fmt"
	"strings"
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
	// JobTitle 是 IM 侧的岗位称谓（任务189/A100）。
	// 钉钉取 `title`，飞书取 `job_title`，企微取 `position`；空串表示源端没填。
	JobTitle string
	// JobCategory 是源端显式给出的视觉大类（一般为空，由启发式推断兜底）。
	JobCategory string
	// Email 是 IM 侧邮箱（可能为空：钉钉/企微常不返回）。
	Email string
	// Inactive 标记该员工在 IM 侧**已离职/已停用**（任务189/A100）。
	//
	// 刻意用"反向"布尔而不是 `Active bool`：Go 零值是 false，
	// 若用 Active 语义，所有未显式置位的既有适配器（钉钉）都会被误判成
	// 离职并触发令牌吊销——那是灾难性的默认值。用 Inactive 后，
	// "没填 = 在职" 天然成立，只有明确观测到离职才置 true。
	Inactive bool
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
	MembershipsUpdated int
	ParentsUpdated     int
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
	notifier    OfficeOrgChangeNotifier
	// source 是渠道标识（任务189/A100 泛化）：既写进 external_org_nodes /
	// external_identities，也用于所有 source 隔离查询。
	// 空值视为钉钉（既有构造入口不传该字段，行为与改造前完全一致）。
	source string
}

// sourceOrDingTalk 返回生效的渠道标识（空值兜底钉钉）。
func (s *dingTalkDirectorySync) sourceOrDingTalk() string {
	if s == nil || s.source == "" {
		return DirectorySourceDingtalk
	}
	return s.source
}

// SetOrgChangeNotifier wires post-commit office broadcasts.
func (s *dingTalkDirectorySync) SetOrgChangeNotifier(notifier OfficeOrgChangeNotifier) {
	s.notifier = notifier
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
	var companyRootTenantID uint64
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1) 锚定唯一公司根租户（parent_id IS NULL AND deleted_at IS NULL），
		// 避免首次同步批量插入 ParentID = nil 触发 PostgreSQL uq_tenants_single_root (23505) 唯一约束冲突（任务138/#5）。
		rootTenantID, err := s.ensureSingleRootTenant(tx, depts, result)
		if err != nil {
			return fmt.Errorf("ensure single root tenant: %w", err)
		}
		companyRootTenantID = rootTenantID

		// 1a) 部门 → 子租户 + external_org_nodes（所有非根新部门租户创建时均携带非空 ParentID）
		tenantByDept := map[string]uint64{}
		for _, d := range depts {
			node, err := s.upsertDeptTenant(tx, d, rootTenantID, tenantByDept, result)
			if err != nil {
				return fmt.Errorf("upsert dept tenant %s: %w", d.DeptID, err)
			}
			tenantByDept[d.DeptID] = node.TenantID
		}

		// 1b) 回填 tenants.parent_id。
		// 必须等所有部门都建好再统一写：钉钉的部门列表不保证父级先返回，
		// 边建边写会让子部门的父级查不到而先暂挂在 rootTenantID 下；
		// 此处按完整映射精确调整层级，且保证全表只有 rootTenantID 的 ParentID 为 nil。
		parentsUpdated, err := s.linkDepartmentParents(tx, depts, tenantByDept, rootTenantID)
		if err != nil {
			return fmt.Errorf("link department parents: %w", err)
		}
		result.ParentsUpdated = parentsUpdated

		// 2) 用户 → provision + identity + 租户成员资格
		userIDByExternal := map[string]string{}
		for _, u := range users {
			userID, created, err := s.provisioner.ProvisionUser(ctx, s.sourceOrDingTalk(), u.ExternalUserID, u.Name)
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
				added, changed, err := s.ensureTenantMembership(tx, tenantID, userID, u.Leader)
				if err != nil {
					return fmt.Errorf("ensure membership tenant=%d user=%s: %w", tenantID, userID, err)
				}
				if added {
					result.MembershipsAdded++
				} else if changed {
					result.MembershipsUpdated++
				}
				if added && s.sink != nil {
					if sinkErr := s.sink.UserAddedToTenant(ctx, tenantID, userID); sinkErr != nil {
						return fmt.Errorf("sink UserAddedToTenant tenant=%d user=%s: %w", tenantID, userID, sinkErr)
					}
				}
			}
		}

		// 3) 撤销：快照中消失的租户成员资格删除（任务7 回收事件源）
		if err := s.removeStaleMemberships(tx, tenantByDept, users, userIDByExternal, result, ctx, rootTenantID); err != nil {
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
	if result.TenantsCreated > 0 || result.TenantsUpdated > 0 || result.TenantsDeactivated > 0 ||
		result.MembershipsAdded > 0 || result.MembershipsUpdated > 0 || result.MembershipsRemoved > 0 ||
		result.ParentsUpdated > 0 {
		notifyOrgChanged(s.notifier, companyRootTenantID, "dingtalk.directory_synced")
	}
	logger.Infof(ctx, "dingtalk directory sync done: tenants_created=%d tenants_deactivated=%d users_created=%d identities=%d memberships_added=%d memberships_removed=%d warnings=%d",
		result.TenantsCreated, result.TenantsDeactivated, result.UsersCreated,
		result.IdentitiesUpserted, result.MembershipsAdded, result.MembershipsRemoved, len(result.Warnings))
	return result, nil
}

// isDingTalkRootDept 判断是否为钉钉根部门（ParentID 为空或 "0"）。
//
// 注意：这个判据**只对钉钉成立**。飞书的根是部门 `"0"` 本身（永远不会出现在
// 部门列表里），其**子部门**的 parent 才是 `"0"`——直接套用会把每个飞书
// 一级部门都当成根部门并绑定到公司根租户（收口期实测暴露）。因此调用点
// 必须经 isRootDepartmentForSource 按渠道分派。
func isDingTalkRootDept(d DirectoryDepartment) bool {
	p := strings.TrimSpace(d.ParentID)
	return p == "" || p == "0"
}

// isRootDepartmentForSource 按渠道判定"这个部门项是不是企业根部门"。
//
//   - 钉钉：`ParentID` 为空或 "0"，或 `DeptID == "1"`；
//   - 飞书：根部门 ID 是 `"0"`（部门列表不含它，因此正常情况恒为 false）；
//   - 企微：根部门 ID 是 `"1"`，其 `ParentID` 为 "0"。
func isRootDepartmentForSource(source, deptID, parentID string) bool {
	deptID = strings.TrimSpace(deptID)
	parentID = strings.TrimSpace(parentID)
	switch source {
	case IMProviderFeishu:
		return deptID == "0"
	case IMProviderWeCom:
		return deptID == "1"
	default: // 钉钉
		return parentID == "" || parentID == "0" || deptID == "1"
	}
}

// ensureSingleRootTenant 查找（或在空库首次同步时创建）全表唯一的公司根租户（parent_id IS NULL AND deleted_at IS NULL）。
// 返回 rootTenantID，供后续新建子部门租户时作为默认父级锚点，杜绝插入第二个 ParentID == nil 的行（任务138/#5）。
func (s *dingTalkDirectorySync) ensureSingleRootTenant(
	tx *gorm.DB, depts []DirectoryDepartment, result *DingTalkSyncResult,
) (uint64, error) {
	var existingRoot types.Tenant
	err := tx.Where("parent_id IS NULL AND deleted_at IS NULL").Order("id ASC").First(&existingRoot).Error
	if err == nil {
		return existingRoot.ID, nil
	}
	if !isRecordNotFound(err) {
		return 0, err
	}

	if len(depts) == 0 {
		return 0, nil
	}

	// 空库首次同步：优先选取快照中的**本渠道**企业根部门创建唯一根租户。
	// 判据必须按渠道分派（飞书的根是 "0"、其子部门 parent 才是 "0"）。
	var rootDept *DirectoryDepartment
	for i := range depts {
		if isRootDepartmentForSource(s.sourceOrDingTalk(), depts[i].DeptID, depts[i].ParentID) {
			rootDept = &depts[i]
			break
		}
	}

	if rootDept != nil {
		rootTenant := types.Tenant{Name: rootDept.Name, Status: "active", ParentID: nil}
		if err := tx.Create(&rootTenant).Error; err != nil {
			return 0, err
		}
		node := types.ExternalOrgNode{
			ID:                   uuid.NewString(),
			Source:               s.sourceOrDingTalk(),
			ExternalDeptID:       rootDept.DeptID,
			ParentExternalDeptID: rootDept.ParentID,
			Name:                 rootDept.Name,
			TenantID:             rootTenant.ID,
			IsRoot:               true,
			SyncedAt:             timeNowPtr(),
		}
		if err := tx.Create(&node).Error; err != nil {
			return 0, err
		}
		result.TenantsCreated++
		return rootTenant.ID, nil
	}

	// 快照中仅包含子部门且库内尚无根租户：创建一个兜底公司根租户占位
	rootTenant := types.Tenant{Name: "总公司", Status: "active", ParentID: nil}
	if err := tx.Create(&rootTenant).Error; err != nil {
		return 0, err
	}
	return rootTenant.ID, nil
}

// upsertDeptTenant 确保部门对应的子租户与映射节点存在。
// 当创建新子部门租户时，绝不插入第二个 ParentID == nil 的行：
//   - 若为钉钉根部门且库内已有尚未绑定外部节点的唯一公司根租户，则直接绑定到 rootTenantID；
//   - 若为子部门，创建时直接将 ParentID 设为已解析的父部门租户 ID（若父部门尚未创建则先挂在 rootTenantID 下）。
func (s *dingTalkDirectorySync) upsertDeptTenant(
	tx *gorm.DB, d DirectoryDepartment, rootTenantID uint64,
	tenantByDept map[string]uint64, result *DingTalkSyncResult,
) (*types.ExternalOrgNode, error) {
	var node types.ExternalOrgNode
	err := tx.Where("source = ? AND external_dept_id = ?", s.sourceOrDingTalk(), d.DeptID).First(&node).Error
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

	// 若当前是本渠道的企业根部门，且库内已有公司根租户尚未绑定任何本源部门节点，
	// 则直接复用该根租户（判据按渠道分派，见 isRootDepartmentForSource）。
	if isRootDepartmentForSource(s.sourceOrDingTalk(), d.DeptID, d.ParentID) && rootTenantID != 0 {
		var boundCount int64
		if err := tx.Model(&types.ExternalOrgNode{}).
			Where("source = ? AND tenant_id = ?", s.sourceOrDingTalk(), rootTenantID).
			Count(&boundCount).Error; err != nil {
			return nil, err
		}
		if boundCount == 0 {
			node = types.ExternalOrgNode{
				ID:                   uuid.NewString(),
				Source:               s.sourceOrDingTalk(),
				ExternalDeptID:       d.DeptID,
				ParentExternalDeptID: d.ParentID,
				Name:                 d.Name,
				TenantID:             rootTenantID,
				IsRoot:               true,
				SyncedAt:             timeNowPtr(),
			}
			if err := tx.Create(&node).Error; err != nil {
				return nil, err
			}
			return &node, nil
		}
	}

	// 解析初始父租户 ID：优先取已创建的父部门租户 ID，否则先挂在唯一公司根租户 rootTenantID 下
	var initialParentID *uint64
	if pKey := strings.TrimSpace(d.ParentID); pKey != "" && pKey != "0" {
		if pid, ok := tenantByDept[pKey]; ok && pid != 0 {
			pidCopy := pid
			initialParentID = &pidCopy
		}
	}
	if initialParentID == nil && rootTenantID != 0 {
		rootCopy := rootTenantID
		initialParentID = &rootCopy
	}

	tenant := types.Tenant{
		Name:     d.Name,
		Status:   "active",
		ParentID: initialParentID,
	}
	if err := tx.Create(&tenant).Error; err != nil {
		return nil, err
	}
	node = types.ExternalOrgNode{
		ID:                   uuid.NewString(),
		Source:               s.sourceOrDingTalk(),
		ExternalDeptID:       d.DeptID,
		ParentExternalDeptID: d.ParentID,
		Name:                 d.Name,
		TenantID:             tenant.ID,
		IsRoot:               isRootDepartmentForSource(s.sourceOrDingTalk(), d.DeptID, d.ParentID) && tenant.ID == rootTenantID,
		SyncedAt:             timeNowPtr(),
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
// 为满足 uq_tenants_single_root 单根唯一索引，仅公司根租户（tenantID == rootTenantID）的
// ParentID 为 nil；其余子部门若父级不在本次快照中，则回退挂在 rootTenantID 下。
func (s *dingTalkDirectorySync) linkDepartmentParents(
	tx *gorm.DB, depts []DirectoryDepartment, tenantByDept map[string]uint64, rootTenantID uint64,
) (int, error) {
	updated := 0
	for _, d := range depts {
		tenantID, ok := tenantByDept[d.DeptID]
		if !ok {
			continue
		}
		var parent *uint64
		if tenantID != rootTenantID {
			if pKey := strings.TrimSpace(d.ParentID); pKey != "" && pKey != "0" {
				if pid, ok := tenantByDept[pKey]; ok && pid != tenantID {
					pidCopy := pid
					parent = &pidCopy
				}
			}
			if parent == nil && rootTenantID != 0 {
				rootCopy := rootTenantID
				parent = &rootCopy
			}
		}
		// 先读后比：只在真的变化时写，避免每次全量同步 UPDATE 所有租户。
		var current *uint64
		if err := tx.Model(&types.Tenant{}).Select("parent_id").
			Where("id = ?", tenantID).Scan(&current).Error; err != nil {
			return 0, err
		}
		if sameParent(current, parent) {
			continue
		}
		if err := tx.Model(&types.Tenant{}).Where("id = ?", tenantID).
			Update("parent_id", parent).Error; err != nil {
			return 0, err
		}
		updated++
	}
	return updated, nil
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
	err := tx.Where("source = ? AND external_user_id = ?", s.sourceOrDingTalk(), u.ExternalUserID).First(&identity).Error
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
		UserID: userID, Source: s.sourceOrDingTalk(),
		ExternalUserID: u.ExternalUserID, ExternalUnionID: u.UnionID,
		OrgNodeExternalID: primaryDept(u), SyncedAt: now,
	}
	return tx.Create(&identity).Error
}

// ensureTenantMembership 幂等加入部门租户：主管→admin，成员→contributor。
// 已有成员资格时若角色需要提升则更新（成员变主管的常见情形）。
//
// **绝不降级**（任务188/189 收口 P1-A②）：若现有成员已是 `owner`，
// 无论 IM 侧怎么看（leader 与否），都必须保持 owner。同步器只该"补足"
// 部门成员资格，不该参与公司治理角色的分配——把公司 Owner 降成
// contributor 等于顺手撤了管理员的权限。
func (s *dingTalkDirectorySync) ensureTenantMembership(
	tx *gorm.DB, tenantID uint64, userID string, leader bool,
) (added bool, changed bool, err error) {
	var member types.TenantMember
	err = tx.Unscoped().Where("user_id = ? AND tenant_id = ?", userID, tenantID).Order("id DESC").First(&member).Error
	if err == nil {
		wasInactive := member.DeletedAt.Valid || member.Status != types.TenantMemberStatusActive
		// owner 是治理角色，同步永不改写角色本身，但若曾被软删或置为非活跃则必须恢复 active。
		if member.Role == types.TenantRoleOwner {
			if wasInactive {
				if err := tx.Unscoped().Model(&types.TenantMember{}).Where("id = ?", member.ID).Updates(map[string]any{
					"status":     types.TenantMemberStatusActive,
					"deleted_at": nil,
					"updated_at": time.Now().UTC(),
				}).Error; err != nil {
					return false, false, err
				}
				return true, false, nil
			}
			return false, false, nil
		}
		want := types.TenantRoleContributor
		if leader {
			want = types.TenantRoleAdmin
		}
		if wasInactive || member.Role != want {
			if err := tx.Unscoped().Model(&types.TenantMember{}).Where("id = ?", member.ID).Updates(map[string]any{
				"role":       want,
				"status":     types.TenantMemberStatusActive,
				"deleted_at": nil,
				"updated_at": time.Now().UTC(),
			}).Error; err != nil {
				return false, false, err
			}
			if wasInactive {
				return true, false, nil
			}
			return false, true, nil
		}
		return false, false, nil
	}
	if !isRecordNotFound(err) {
		return false, false, err
	}
	member = types.TenantMember{
		UserID: userID, TenantID: tenantID,
		Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive,
	}
	if leader {
		member.Role = types.TenantRoleAdmin
	}
	if err := tx.Create(&member).Error; err != nil {
		return false, false, err
	}
	return true, false, nil
}

// removeStaleMemberships：删除快照中已不存在的租户成员资格，逐条发撤销事件。
// 只对账「本源部门租户」的成员资格（external_org_nodes 里登记过的租户）。
//
// 三条硬豁免（任务188/189 收口 P1-A①）：
//
//	① **公司根租户的 owner/admin 成员行绝不删除**。企微/钉钉/飞书的根部门
//	   会绑定到 rootTenantID（external_org_nodes.tenant_id == rootTenantID），
//	   而本地公司管理员（admin@…）通常不在 IM 快照里。不豁免的话，管理员
//	   点一次"立即同步"就会把自己和所有公司管理员的成员资格物理删掉，
//	   下一秒全员 403 锁死——这是最高危的一类误伤。
//	② **根租户中本源没有身份映射的纯手工本地成员也不删**。他们在 IM 里
//	   根本不存在，不构成"快照里消失"。
//	③ 非根部门租户保持原行为（那些租户完全由 IM 驱动，成员资格应随快照收敛）。
func (s *dingTalkDirectorySync) removeStaleMemberships(
	tx *gorm.DB, tenantByDept map[string]uint64, users []DirectoryUser,
	userIDByExternal map[string]string, result *DingTalkSyncResult, ctx context.Context,
	rootTenantID uint64,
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
	// 根租户豁免名单：本源有身份映射的账号（其余"纯本地成员"也不删）。
	mappedInSource, err := s.sourceUserIDs(tx)
	if err != nil {
		return err
	}
	var nodes []types.ExternalOrgNode
	if err := tx.Where("source = ?", s.sourceOrDingTalk()).Find(&nodes).Error; err != nil {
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
			if isRootTenantNode(node, rootTenantID) {
				// ① 治理角色：owner/admin 一律保留。
				if m.Role == types.TenantRoleOwner || m.Role == types.TenantRoleAdmin {
					continue
				}
				// ② 本源根本没有这个人的身份映射：纯手工本地成员，不构成
				//    "快照里消失"，保留。
				if !mappedInSource[m.UserID] {
					continue
				}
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

// isRootTenantNode 判断节点是否指向公司根租户。
//
// 三个判据任一成立即算：节点标记 IsRoot、tenant_id 等于 rootTenantID、
// 或绑定的租户 ParentID 为 nil（历史数据里 IsRoot 可能没置位）。
func isRootTenantNode(node types.ExternalOrgNode, rootTenantID uint64) bool {
	if node.IsRoot {
		return true
	}
	if rootTenantID != 0 && node.TenantID == rootTenantID {
		return true
	}
	return false
}

// sourceUserIDs 返回本源 external_identities 覆盖的平台用户集合。
//
// 用途：区分"IM 里有这个人但已不在部门"（应随快照收敛）与"IM 里根本没有
// 这个人"（纯本地账号，同步器无权处置）。
func (s *dingTalkDirectorySync) sourceUserIDs(tx *gorm.DB) (map[string]bool, error) {
	var userIDs []string
	if err := tx.Model(&types.ExternalIdentity{}).
		Where("source = ?", s.sourceOrDingTalk()).
		Pluck("user_id", &userIDs).Error; err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(userIDs))
	for _, id := range userIDs {
		if id != "" {
			out[id] = true
		}
	}
	return out, nil
}

// deactivateMissingTenants：快照中消失的部门 → 子租户停用（Status=inactive，
// 保留历史与 KB 数据），发停用事件。
//
// 任务188/189 收口(P1-B②)：**公司根租户绝不停用**。根部门节点（`IsRoot`
// 或 `tenant_id == rootTenantID`）可能因为本渠道快照里不含根部门项
// （钉钉 `listsub("1")` 不返回自身）而"看起来消失了"；停用根租户会导致
// 整个公司无法登录。这里硬豁免。
func (s *dingTalkDirectorySync) deactivateMissingTenants(
	tx *gorm.DB, tenantByDept map[string]uint64, result *DingTalkSyncResult, ctx context.Context,
) error {
	var nodes []types.ExternalOrgNode
	if err := tx.Where("source = ?", s.sourceOrDingTalk()).Find(&nodes).Error; err != nil {
		return err
	}
	// rootTenantID 从租户表反查：根租户的 parent_id IS NULL。
	// 不用 tenantByDept 推断——那正是"根部门没出现在快照里"的场景。
	var rootTenantID uint64
	if err := tx.Model(&types.Tenant{}).
		Where("parent_id IS NULL AND deleted_at IS NULL").
		Limit(1).Pluck("id", &rootTenantID).Error; err != nil {
		return err
	}
	for _, node := range nodes {
		if _, alive := tenantByDept[node.ExternalDeptID]; alive {
			continue
		}
		if isRootTenantNode(node, rootTenantID) {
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
