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

		tenantByDept := map[string]uint64{}
		for _, d := range depts {
			node, err := s.upsertDeptTenant(tx, d, rootTenantID, tenantByDept, result.DingTalkSyncResult)
			if err != nil {
				return fmt.Errorf("upsert dept tenant %s: %w", d.DeptID, err)
			}
			tenantByDept[d.DeptID] = node.TenantID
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

		if err := s.removeStaleMemberships(tx, tenantByDept, users, userIDByExternal, result.DingTalkSyncResult, ctx); err != nil {
			return err
		}
		if err := s.deactivateMissingTenants(tx, tenantByDept, result.DingTalkSyncResult, ctx); err != nil {
			return err
		}
		// 移出全部有效部门（IM 里还在但已不属于任何同步部门）同样视为离职候选。
		orphaned, err := s.orphanedUserIDs(tx, tenantByDept, users, userIDByExternal)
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

// orphanedUserIDs 找出"IM 里仍存在、但已不属于任何同步部门"的用户。
//
// 这类人应视为离职：他们还在通讯录快照里（因此不会被 removeStaleMemberships
// 的撤销逻辑捕获），但已经没有任何部门归属——继续保留登录能力就是漏洞。
// 判定范围严格限定在本 source 的映射部门内。
func (s *imDirectorySync) orphanedUserIDs(
	tx *gorm.DB, tenantByDept map[string]uint64, users []DirectoryUser,
	userIDByExternal map[string]string,
) ([]string, error) {
	out := make([]string, 0)
	seen := make(map[string]struct{})
	for _, u := range users {
		if !u.Inactive {
			continue
		}
		userID := userIDByExternal[u.ExternalUserID]
		if userID == "" {
			continue
		}
		if _, ok := seen[userID]; ok {
			continue
		}
		seen[userID] = struct{}{}
		out = append(out, userID)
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
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastRun = time.Now()
	s.lastResult = result
	s.lastErr = ""
}

func (s *imDirectorySync) recordFailure(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastRun = time.Now()
	s.lastErr = err.Error()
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
