package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

// 任务189/A100（design D6）：三端 IM 通讯录单向同步（IM → 风帆）。
//
// **复用纪律**：本文件不重写对账逻辑，而是在既有 `dingTalkDirectorySync`
// 之上做两件事：
//  1. **source 参数化**：把硬编码的 `DirectorySourceDingtalk` 换成实例字段，
//     使同一套"部门→子租户 / 用户→账号+成员 / 快照消失→撤销+停用"逻辑
//     对 feishu / wecom 同样成立；
//  2. **追加可选能力**（全部 nil 安全）：
//     - `JobTitle` / `JobCategory` 回写（启发式推断，**不覆盖管理员手工值**）；
//     - 部门改名同步 `tenants.name`；
//     - IM 离职 → `users.is_active=false` + `tokens_revoked_after` 即时吊销；
//     - 同步提交后 `NotifyOrgChanged`（已有能力，沿用）。
//
// 兼容性：`newDingTalkDirectorySync` / `NewDingTalkDirectorySync` 签名与行为
// 保持不变（source 默认 dingtalk），既有单测无需改动。

// IMDirectorySource 是三端渠道在 `external_org_nodes.source` /
// `external_identities.source` 里的取值。
type IMDirectorySource string

const (
	IMDirectorySourceDingTalk IMDirectorySource = IMProviderDingTalk
	IMDirectorySourceFeishu   IMDirectorySource = IMProviderFeishu
	IMDirectorySourceWeCom    IMDirectorySource = IMProviderWeCom
)

// IsValidIMDirectorySource 判断渠道是否在白名单内（防拼写错误静默失效）。
func IsValidIMDirectorySource(source string) bool {
	switch IMDirectorySource(strings.TrimSpace(source)) {
	case IMDirectorySourceDingTalk, IMDirectorySourceFeishu, IMDirectorySourceWeCom:
		return true
	default:
		return false
	}
}

// IMOffboardSink 是"IM 侧离职 → 平台侧即时吊销"的窄接口。
//
// 由 `orgLifecycleService` 之外的轻量实现承担（见 im_directory_offboard.go）：
// 这里只要两个动作——置停用并写吊销水位、记审计。刻意不接收整行 User，
// 避免把"谁在什么时候离职"这种判断散到多个包。
type IMOffboardSink interface {
	// OffboardUser 把账号置为非活跃并写入 tokens_revoked_after 水位。
	// 返回 changed=false 表示账号本来就停用（幂等，不重复写审计）。
	OffboardUser(ctx context.Context, userID string, reason string) (changed bool, err error)
}

// IMDirectoryProfileWriter 负责把 IM 侧岗位信息回写到 tenant_members。
//
// 关键约束（requirements R6.1）：`job_category` **只在当前为空或 general 时**
// 由启发式推断写入，绝不覆盖管理员手工指定的分类。
type IMDirectoryProfileWriter interface {
	// UpsertProfileWithCategory 更新某成员在某租户下的岗位字段，
	// 返回是否发生了实际变化（供统计）。
	UpsertProfileWithCategory(
		tx *gorm.DB, tenantID uint64, userID, jobTitle, jobCategory string,
	) (bool, error)
}

// IMJobCategoryInferrer 从岗位称谓推断视觉大类（纯函数，便于单测）。
type IMJobCategoryInferrer func(jobTitle string) string

// InferJobCategoryFromTitle 是默认的启发式推断（requirements R6.1 列举的映射）。
//
// 规则按"越具体越优先"排列：先看高管/设计/产品等强特征词，再看宽泛的
// 研发/销售。返回空串表示无法判断（调用方据此不写库，保持 general）。
func InferJobCategoryFromTitle(jobTitle string) string {
	title := strings.ToLower(strings.TrimSpace(jobTitle))
	if title == "" {
		return ""
	}
	type rule struct {
		category string
		keywords []string
	}
	// 顺序即优先级：executive 最先（"技术总监"应归 executive 而非 engineering）。
	rules := []rule{
		{string(types.JobCategoryExecutive), []string{
			"ceo", "cto", "coo", "cfo", "vp", "vice president", "president",
			"总经理", "总裁", "副总裁", "总监", "董事", "创始人", "合伙人", "首席",
		}},
		{string(types.JobCategoryDesign), []string{
			"design", "designer", "ux", "ui", "visual", "illustrat",
			"设计", "视觉", "交互", "美工",
		}},
		{string(types.JobCategoryProduct), []string{
			"product manager", "product owner", "pm ", " pm",
			"产品经理", "产品", "需求分析",
		}},
		{string(types.JobCategoryFinanceHR), []string{
			"finance", "financial", "account", "audit", "hr", "human resource", "recruit", "legal", "admin",
			"财务", "会计", "审计", "人事", "人力", "招聘", "法务", "行政",
		}},
		{string(types.JobCategorySales), []string{
			"sales", "business development", "bd", "marketing", "account executive",
			"销售", "商务", "市场", "客户经理", "渠道",
		}},
		{string(types.JobCategoryOps), []string{
			"ops", "operations", "sre", "devops", "support", "运维", "运营", "客服", "技术支持",
		}},
		{string(types.JobCategoryEngineering), []string{
			"engineer", "developer", "programmer", "architect", "scientist", "analyst", "qa", "test",
			"研发", "开发", "工程", "前端", "后端", "全栈", "算法", "测试", "架构", "数据",
		}},
	}
	for _, r := range rules {
		for _, kw := range r.keywords {
			if strings.Contains(title, kw) {
				return r.category
			}
		}
	}
	return ""
}

// IMDirectorySyncers 是"渠道 → 同步引擎"的聚合（容器装配与 status/trigger 共用）。
//
// 用命名 map 类型而不是裸 map：dig 需要可区分的类型键（裸 map 会与其它
// map 参数冲突），同时它也让"这是一个渠道集合"在类型层面可见。
type IMDirectorySyncers map[string]IMOffboardAwareSyncer

// NewIMDirectorySyncForContainer 构造泛化同步引擎并暴露 office 通知注入面。
//
// 返回的 target 与既有 `DirectoryOfficeChangeTarget` 同形（SetOrgChangeNotifier），
// 这样容器里不需要任何匿名接口断言（任务174 契约）。
func NewIMDirectorySyncForContainer(
	db *gorm.DB, source IMDirectorySource, directory DingTalkDirectory,
	provisioner UserProvisioner, sink DirectoryChangeSink,
	profiles IMDirectoryProfileWriter, offboard IMOffboardSink,
) (*imDirectorySync, DirectoryOfficeChangeTarget, error) {
	syncer, err := newIMDirectorySync(db, source, directory, provisioner, sink)
	if err != nil {
		return nil, nil, err
	}
	if profiles != nil {
		syncer.WithProfileWriter(profiles)
	}
	if offboard != nil {
		syncer.WithOffboardSink(offboard)
	}
	return syncer, syncer, nil
}

// SetOrgChangeNotifier 让 *imDirectorySync 满足 DirectoryOfficeChangeTarget
// （委托给内嵌的钉钉引擎，通知能力完全一致）。
func (s *imDirectorySync) SetOrgChangeNotifier(notifier OfficeOrgChangeNotifier) {
	if s == nil || s.dingTalkDirectorySync == nil {
		return
	}
	s.dingTalkDirectorySync.SetOrgChangeNotifier(notifier)
}

// IMTransactionalProvisioner 是可选能力：能在给定事务内建号。
//
// 为什么要这个：SQLite（以及任何单写库）下，外层事务持写锁时若 provisioner
// 用**另一条连接**写同一张表，就会互等锁直到 busy_timeout（实测 5s 后
// "database is locked"）。实现该接口的 provisioner 会复用外层 tx，
// 既避免死锁，也让"建号 + 建成员"真正原子。
type IMTransactionalProvisioner interface {
	ProvisionUserTx(
		ctx context.Context, tx *gorm.DB, source, externalUserID, displayName string,
	) (userID string, created bool, err error)
}

// provisionUser 优先走事务内实现，否则回退到普通 ProvisionUser。
func (s *imDirectorySync) provisionUser(
	ctx context.Context, tx *gorm.DB, u DirectoryUser,
) (string, bool, error) {
	if p, ok := s.provisioner.(IMTransactionalProvisioner); ok {
		return p.ProvisionUserTx(ctx, tx, string(s.source), u.ExternalUserID, u.Name)
	}
	return s.provisioner.ProvisionUser(ctx, string(s.source), u.ExternalUserID, u.Name)
}

type imDirectorySyncResult struct {
	*DingTalkSyncResult
	// ProfilesUpdated 是岗位字段实际被写入的成员数。
	ProfilesUpdated int
	// Offboarded 是因 IM 离职而被停用并吊销的账号数。
	Offboarded int
	// RenamedTenants 是部门改名同步到 tenants.name 的数量。
	RenamedTenants int
}

// imDirectorySync 是泛化后的三端同步引擎。
type imDirectorySync struct {
	*dingTalkDirectorySync
	source     IMDirectorySource
	offboard   IMOffboardSink
	profiles   IMDirectoryProfileWriter
	infer      IMJobCategoryInferrer
	rdb        *redis.Client
	mu         sync.Mutex
	lastRun    time.Time
	lastResult *imDirectorySyncResult
	lastErr    string
}

// newIMDirectorySync 构造泛化引擎（source 必填且必须在白名单内）。
func newIMDirectorySync(
	db *gorm.DB, source IMDirectorySource, directory DingTalkDirectory,
	provisioner UserProvisioner, sink DirectoryChangeSink,
) (*imDirectorySync, error) {
	if !IsValidIMDirectorySource(string(source)) {
		return nil, fmt.Errorf("im directory sync: unsupported source %q", source)
	}
	base := newDingTalkDirectorySync(db, directory, provisioner, sink)
	// 关键：把引擎内部的 source 从钉钉常量替换为实例字段。
	// 这样同一个文件里的 SQL 条件（source = ?）会自动按渠道隔离。
	base.source = string(source)
	return &imDirectorySync{
		dingTalkDirectorySync: base,
		source:                source,
		infer:                 InferJobCategoryFromTitle,
	}, nil
}

// WithOffboardSink 注入离职吊销实现（nil = 不吊销，仅记录警告）。
func (s *imDirectorySync) WithOffboardSink(sink IMOffboardSink) *imDirectorySync {
	if s == nil {
		return s
	}
	s.offboard = sink
	return s
}

// WithProfileWriter 注入岗位回写实现（nil = 不回写）。
func (s *imDirectorySync) WithProfileWriter(writer IMDirectoryProfileWriter) *imDirectorySync {
	if s == nil {
		return s
	}
	s.profiles = writer
	return s
}

// WithRedisClient 注入可选 Redis 客户端，用于多副本共享最近一次同步状态快照（PROD-P2-04）。
func (s *imDirectorySync) WithRedisClient(rdb *redis.Client) *imDirectorySync {
	if s == nil {
		return s
	}
	s.rdb = rdb
	return s
}

// WithJobCategoryInferrer 覆盖默认推断函数（单测用；nil 恢复默认）。
func (s *imDirectorySync) WithJobCategoryInferrer(infer IMJobCategoryInferrer) *imDirectorySync {
	if s == nil {
		return s
	}
	if infer == nil {
		s.infer = InferJobCategoryFromTitle
		return s
	}
	s.infer = infer
	return s
}

// Source 返回渠道标识。
func (s *imDirectorySync) Source() string {
	if s == nil {
		return ""
	}
	return string(s.source)
}

// LastRun 返回上次同步的时间/统计/错误摘要（供 status 接口；不含任何凭据）。
func (s *imDirectorySync) LastRun() (time.Time, *imDirectorySyncResult, string) {
	if s == nil {
		return time.Time{}, nil, ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastRun, s.lastResult, s.lastErr
}

// Sync 执行一次全量对账（在既有事务之上追加岗位/改名/离职处理）。
func (s *imDirectorySync) Sync(ctx context.Context) (*imDirectorySyncResult, error) {
	if s == nil || s.dingTalkDirectorySync == nil {
		return nil, fmt.Errorf("im directory sync: not configured")
	}
	depts, err := s.directory.FetchDepartments(ctx)
	if err != nil {
		s.recordFailure(err)
		return nil, fmt.Errorf("fetch departments: %w", err)
	}
	users, err := s.directory.FetchUsers(ctx)
	if err != nil {
		s.recordFailure(err)
		return nil, fmt.Errorf("fetch users: %w", err)
	}

	result := &imDirectorySyncResult{DingTalkSyncResult: &DingTalkSyncResult{}}
	var companyRootTenantID uint64
	var pendingOffboard []string
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		rootTenantID, err := s.ensureSingleRootTenant(tx, depts, result.DingTalkSyncResult)
		if err != nil {
			return fmt.Errorf("ensure single root tenant: %w", err)
		}
		companyRootTenantID = rootTenantID

		// 任务189 返工(P1-4)：**必须在 removeStaleMemberships 之前**抓取根租户
		// 活跃 Owner/Admin 名单。原因：那个函数会删掉"快照里已消失"的成员资格，
		// 等到 orphan 判定时再查就查不到了——公司 Owner 会因为没有成员资格而被
		// 当成离职账号吊销，这是灾难性的误伤。这里预先取快照做硬豁免。
		protectedRootAdmins, err := s.rootTenantActiveAdmins(tx, rootTenantID)
		if err != nil {
			return fmt.Errorf("snapshot root tenant admins: %w", err)
		}

		tenantByDept := map[string]uint64{}
		for _, d := range depts {
			node, err := s.upsertDeptTenant(tx, d, rootTenantID, tenantByDept, result.DingTalkSyncResult)
			if err != nil {
				return fmt.Errorf("upsert dept tenant %s: %w", d.DeptID, err)
			}
			tenantByDept[d.DeptID] = node.TenantID
		}
		// 任务188/189 收口(P1-B②)：把本渠道的**企业根部门**外部 ID 映射到
		// rootTenantID，让直属总部的在职员工能加入公司租户（3D 总部专区），
		// 而不是因为 DeptIDs 里只有根 ID 被误判"无有效部门"当场吊销。
		//
		// 为什么需要显式补：飞书 `department_id=0` 与企微 `department_id=1`
		// 是**非递归**查询，拉到的直属成员只带根 ID；而钉钉 `listsub("1")`
		// 只返回子部门、快照里根本没有 "1" 这个部门项——三端都不能保证
		// depts 里出现根部门，因此这里按渠道常量兜底补齐。
		if rootTenantID != 0 {
			for _, rootDeptID := range s.rootDeptExternalIDs() {
				if _, exists := tenantByDept[rootDeptID]; !exists {
					tenantByDept[rootDeptID] = rootTenantID
				}
			}
		}
		parentsUpdated, err := s.linkDepartmentParents(tx, depts, tenantByDept, rootTenantID)
		if err != nil {
			return fmt.Errorf("link department parents: %w", err)
		}
		result.ParentsUpdated = parentsUpdated

		// 部门改名：external_org_nodes 已有映射且名称变化时同步 tenants.name。
		renamed, err := s.syncDepartmentNames(tx, depts, tenantByDept)
		if err != nil {
			return fmt.Errorf("sync department names: %w", err)
		}
		result.RenamedTenants = renamed

		userIDByExternal := map[string]string{}
		for _, u := range users {
			userID, created, err := s.provisionUser(ctx, tx, u)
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
				// 岗位回写（job_title 总是跟随 IM；job_category 仅在空/general 时推断）。
				if s.profiles != nil {
					updated, profErr := s.writeProfile(tx, tenantID, userID, u)
					if profErr != nil {
						return fmt.Errorf("profile tenant=%d user=%s: %w", tenantID, userID, profErr)
					}
					if updated {
						result.ProfilesUpdated++
					}
				}
			}
			// IM 侧显式离职：记入待吊销（事务提交后再执行，避免回滚后账号被误停用）。
			if u.Inactive {
				pendingOffboard = append(pendingOffboard, userID)
			}
		}

		if err := s.removeStaleMemberships(tx, tenantByDept, users, userIDByExternal, result.DingTalkSyncResult, ctx, rootTenantID); err != nil {
			return err
		}
		if err := s.deactivateMissingTenants(tx, tenantByDept, result.DingTalkSyncResult, ctx); err != nil {
			return err
		}
		// 移出全部有效部门（IM 里还在但已不属于任何同步部门）同样视为离职候选。
		orphaned, err := s.orphanedUserIDs(tx, tenantByDept, users, userIDByExternal, protectedRootAdmins)
		if err != nil {
			return fmt.Errorf("resolve orphaned users: %w", err)
		}
		pendingOffboard = append(pendingOffboard, orphaned...)
		return nil
	})
	if err != nil {
		s.recordFailure(err)
		return nil, err
	}

	// 事务提交后再吊销：回滚时绝不留下"人还在但 token 已失效"的中间态。
	if len(pendingOffboard) > 0 {
		result.Offboarded = s.offboardUsers(ctx, pendingOffboard)
	}

	if result.TenantsCreated > 0 || result.TenantsUpdated > 0 || result.TenantsDeactivated > 0 ||
		result.MembershipsAdded > 0 || result.MembershipsUpdated > 0 || result.MembershipsRemoved > 0 ||
		result.ParentsUpdated > 0 || result.ProfilesUpdated > 0 || result.RenamedTenants > 0 ||
		result.Offboarded > 0 {
		notifyOrgChanged(s.notifier, companyRootTenantID, string(s.source)+".directory_synced")
	}
	s.recordSuccess(result)
	logger.Infof(ctx,
		"im directory sync(%s) done: tenants(+%d/~%d/-%d) users(+%d) members(+%d/-%d) profiles=%d renamed=%d offboarded=%d warnings=%d",
		s.source, result.TenantsCreated, result.TenantsUpdated, result.TenantsDeactivated,
		result.UsersCreated, result.MembershipsAdded, result.MembershipsRemoved,
		result.ProfilesUpdated, result.RenamedTenants, result.Offboarded, len(result.Warnings))
	return result, nil
}

// writeProfile 回写岗位字段，返回是否发生了实际变化。
func (s *imDirectorySync) writeProfile(
	tx *gorm.DB, tenantID uint64, userID string, u DirectoryUser,
) (bool, error) {
	jobTitle := strings.TrimSpace(u.JobTitle)
	inferred := strings.TrimSpace(u.JobCategory)
	if inferred == "" && jobTitle != "" && s.infer != nil {
		inferred = s.infer(jobTitle)
	}
	return s.profiles.UpsertProfileWithCategory(tx, tenantID, userID, jobTitle, inferred)
}

// syncDepartmentNames 把 IM 部门改名同步到 tenants.name。
//
// 只处理**已在本 source 下建立映射**的部门：手工创建的部门没有
// external_org_nodes 行，因此永远不会被这里改名（来源隔离红线）。
func (s *imDirectorySync) syncDepartmentNames(
	tx *gorm.DB, depts []DirectoryDepartment, tenantByDept map[string]uint64,
) (int, error) {
	renamed := 0
	for _, d := range depts {
		tenantID, ok := tenantByDept[d.DeptID]
		if !ok || tenantID == 0 {
			continue
		}
		name := strings.TrimSpace(d.Name)
		if name == "" {
			continue
		}
		var current types.Tenant
		if err := tx.Select("id, name").Where("id = ?", tenantID).First(&current).Error; err != nil {
			if isRecordNotFound(err) {
				continue
			}
			return renamed, err
		}
		if current.Name == name {
			continue
		}
		if err := tx.Model(&types.Tenant{}).Where("id = ?", tenantID).
			Update("name", name).Error; err != nil {
			return renamed, err
		}
		renamed++
	}
	return renamed, nil
}

// rootDeptExternalIDs 返回本渠道"企业根部门"的外部 ID 候选（任务188/189 收口 P1-B②）。
//
// 三端形态不同，但语义相同——都表示"直属总公司、不属于任何子部门"：
//   - 飞书：`0` 是根部门，`department_id=0` 非递归列出直属成员；
//   - 企微：`1` 是根部门，`fetch_child=0` 只列直属成员；
//   - 钉钉：`1` 是根部门，`listsub("1")` 不返回自身。
//
// 这些 ID 必须映射到 rootTenantID，否则直属总部的员工会因"没有有效部门"
// 被引擎判成离职并在建号当轮吊销。
func (s *imDirectorySync) rootDeptExternalIDs() []string {
	switch string(s.source) {
	case IMProviderFeishu:
		return []string{"0"}
	case IMProviderWeCom:
		return []string{"1"}
	case IMProviderDingTalk:
		return []string{"1"}
	default:
		return nil
	}
}

// rootTenantActiveAdmins 返回公司根租户里 active 的 Owner/Admin 集合。
//
// 用途：orphan 判定前的**硬豁免名单**。公司根租户的管理者即便这一轮没出现在
// IM 快照里（例如被误删、或只把根部门建在别处），也绝不能被同步当成离职账号
// 吊销——那会让整个公司失去管理员。名单在删除成员资格之前取快照，
// 原因见调用点注释。
func (s *imDirectorySync) rootTenantActiveAdmins(
	tx *gorm.DB, rootTenantID uint64,
) (map[string]struct{}, error) {
	protected := make(map[string]struct{})
	if rootTenantID == 0 {
		return protected, nil
	}
	var ids []string
	err := tx.Model(&types.TenantMember{}).
		Where("tenant_id = ? AND status = ? AND role IN ?",
			rootTenantID, types.TenantMemberStatusActive,
			[]types.TenantRole{types.TenantRoleOwner, types.TenantRoleAdmin}).
		Pluck("user_id", &ids).Error
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		protected[id] = struct{}{}
	}
	return protected, nil
}

// orphanedUserIDs 找出"应当视为已离职"的用户集合（任务189 返工 P1-4）。
//
// 三类人都必须进入待吊销名单：
//
//	① IM 侧显式离职（`Inactive=true`）——快照里还在但状态已离职；
//	② **从快照里完全消失**——钉钉/企微的离职删人行为是直接从 FetchUsers
//	   结果里去掉，快照里根本看不到这行，因此不能只扫 `users`；
//	③ 仍在快照里但已**不属于任何有效同步部门**（部门被移出/清空）。
//
// 前两版只扫了 ①，导致 ② / ③ 的账号旧 JWT 仍能继续用（:18081 复核实测）。
//
// 防误伤（这是本函数最关键的部分，宁可少吊销也不能错杀）：
//   - 候选**只取本 source 的 `external_identities` 行**——其他渠道同步来的
//     账号、纯手工创建的账号根本不在候选集里；
//   - 候选必须**当前已没有任何 active 的 `tenant_members` 行**。手工部门的
//     活跃成员、跨源仍活跃的成员、公司根租户的活跃 Owner 都会因这条而排除；
//   - 系统管理员与仍处于 active 的账号直接跳过（吊销是幂等 UPDATE，但这里
//     先筛掉能让统计更准确，也避免无意义地写审计）。
func (s *imDirectorySync) orphanedUserIDs(
	tx *gorm.DB, tenantByDept map[string]uint64, users []DirectoryUser,
	userIDByExternal map[string]string, protectedRootAdmins map[string]struct{},
) ([]string, error) {
	candidates := make(map[string]struct{})

	// ① + ③：快照内用户——显式离职，或没有任何落在有效同步部门里的归属。
	for _, u := range users {
		userID := userIDByExternal[u.ExternalUserID]
		if userID == "" {
			continue
		}
		if u.Inactive {
			candidates[userID] = struct{}{}
			continue
		}
		hasValidDept := false
		for _, deptID := range u.DeptIDs {
			if _, ok := tenantByDept[deptID]; ok {
				hasValidDept = true
				break
			}
		}
		if !hasValidDept {
			candidates[userID] = struct{}{}
		}
	}

	// ②：快照里已消失、但本 source 仍有外部身份映射的账号。
	//
	// `external_identities` 是本渠道与平台账号的绑定事实；只要这行还在，
	// 就说明"这个人曾经由本渠道同步进来"。若这一轮快照里再也找不到他，
	// 且他在本渠道没有任何活跃成员资格，就是离职删人的典型形态。
	var identities []types.ExternalIdentity
	if err := tx.Where("source = ?", string(s.source)).Find(&identities).Error; err != nil {
		return nil, err
	}
	for _, identity := range identities {
		if identity.UserID == "" {
			continue
		}
		if _, stillPresent := userIDByExternal[identity.ExternalUserID]; stillPresent {
			// 快照里还在：由 ① / ③ 判定，避免在这里重复推断。
			continue
		}
		candidates[identity.UserID] = struct{}{}
	}

	if len(candidates) == 0 {
		return nil, nil
	}

	// 统一的防误伤闸门：候选必须已无任何 active 成员资格，且不是系统管理员。
	// 一次批量查询即可（候选数量级是"本渠道全部账号"，不会爆）。
	ids := make([]string, 0, len(candidates))
	for id := range candidates {
		ids = append(ids, id)
	}
	var stillActive []string
	if err := tx.Model(&types.TenantMember{}).
		Where("user_id IN ? AND status = ?", ids, types.TenantMemberStatusActive).
		Distinct("user_id").
		Pluck("user_id", &stillActive).Error; err != nil {
		return nil, err
	}
	activeSet := make(map[string]struct{}, len(stillActive))
	for _, id := range stillActive {
		activeSet[id] = struct{}{}
	}

	var systemAdmins []string
	if err := tx.Model(&types.User{}).
		Where("id IN ? AND is_system_admin = ?", ids, true).
		Pluck("id", &systemAdmins).Error; err != nil {
		return nil, err
	}
	for _, id := range systemAdmins {
		activeSet[id] = struct{}{}
	}
	// 根租户 Owner/Admin 硬豁免（快照取自 removeStaleMemberships 之前）。
	for id := range protectedRootAdmins {
		activeSet[id] = struct{}{}
	}

	out := make([]string, 0, len(candidates))
	for _, id := range ids {
		if _, protected := activeSet[id]; protected {
			continue
		}
		out = append(out, id)
	}
	return out, nil
}

// offboardUsers 逐个停用并吊销，返回成功数量（失败只记日志，不中断同步）。
func (s *imDirectorySync) offboardUsers(ctx context.Context, userIDs []string) int {
	if s.offboard == nil {
		if len(userIDs) > 0 {
			logger.Warnf(ctx, "im directory sync(%s): %d users offboarded in IM but no offboard sink configured",
				s.source, len(userIDs))
		}
		return 0
	}
	count := 0
	seen := make(map[string]struct{}, len(userIDs))
	for _, userID := range userIDs {
		if userID == "" {
			continue
		}
		if _, ok := seen[userID]; ok {
			continue
		}
		seen[userID] = struct{}{}
		changed, err := s.offboard.OffboardUser(ctx, userID, "im_sync:"+string(s.source))
		if err != nil {
			logger.Warnf(ctx, "im directory sync(%s): offboard %s failed: %v", s.source, userID, err)
			continue
		}
		if changed {
			count++
		}
	}
	return count
}

// recordSuccess / recordFailure 维护 status 接口需要的摘要（并发安全）。
func (s *imDirectorySync) recordSuccess(result *imDirectorySyncResult) {
	now := time.Now().UTC()
	s.mu.Lock()
	s.lastRun = now
	s.lastResult = result
	s.lastErr = ""
	rdb := s.rdb
	provider := string(s.source)
	s.mu.Unlock()
	if rdb != nil {
		persistIMDirectorySyncStatus(rdb, provider, now, result, "")
	}
}

func (s *imDirectorySync) recordFailure(err error) {
	now := time.Now().UTC()
	// 任务189 返工(P1-1)：lastErr 经 GET /im-sync/status 的 last_error 直返
	// 前端。企微/钉钉把凭据放在查询串，*url.Error 会把完整 URL 带进错误文本，
	// 这里必须强制脱敏——绝不把明文密钥写进可读面。
	redacted := secutils.RedactSecrets(err.Error())
	s.mu.Lock()
	s.lastRun = now
	s.lastErr = redacted
	rdb := s.rdb
	provider := string(s.source)
	lastResult := s.lastResult
	s.mu.Unlock()
	if rdb != nil {
		persistIMDirectorySyncStatus(rdb, provider, now, lastResult, redacted)
	}
}

// profileSummary 把统计序列化成白名单 JSON（**绝不含凭据**）。
func (r *imDirectorySyncResult) profileSummary() map[string]any {
	if r == nil {
		return nil
	}
	return map[string]any{
		"tenants_created":     r.TenantsCreated,
		"tenants_updated":     r.TenantsUpdated,
		"tenants_deactivated": r.TenantsDeactivated,
		"users_created":       r.UsersCreated,
		"members_added":       r.MembershipsAdded,
		"members_removed":     r.MembershipsRemoved,
		"members_updated":     r.MembershipsUpdated,
		"profiles_updated":    r.ProfilesUpdated,
		"renamed_tenants":     r.RenamedTenants,
		"offboarded":          r.Offboarded,
		"warnings":            len(r.Warnings),
	}
}

// jsonSummary 是 profileSummary 的 JSON 形式（status 接口直接用）。
func (r *imDirectorySyncResult) jsonSummary() types.JSON {
	summary := r.profileSummary()
	if summary == nil {
		return nil
	}
	raw, err := json.Marshal(summary)
	if err != nil {
		return nil
	}
	return types.JSON(raw)
}
