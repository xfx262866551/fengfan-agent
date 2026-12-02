package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 任务189/A100：三端 IM 通讯录单向同步。
//
// 本文件的重点（requirements R6 / A100）：
//  1. **来源隔离**：只对本 source 的映射做增改停，纯手工部门零误伤；
//  2. **岗位同步**：job_title 跟随 IM，job_category 只在空/general 时推断，
//     绝不覆盖管理员手工值；
//  3. **离职即时吊销**：IM 离职 → is_active=false + tokens_revoked_after 水位；
//  4. **部门改名**：IM 改名同步 tenants.name；
//  5. **org_changed**：有变更时提交后触发通知（3D 园区实时刷新）。
//
// 三条渠道用同一组用例跑（表驱动），证明引擎真正 source 无关。

// imSyncTestDB 建库（含 users / tenant_members 的岗位列）。
//
// 逐个 AutoMigrate 而不是一次传全部：gorm 在批量迁移里遇到某个模型失败时
// 只返回该模型的错误，前面的模型仍可能没建（曾表现为 "no such table: users"）。
// 逐个调用能让失败点精确到模型。
func imSyncTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	// 用**临时文件**库而不是 `:memory:`：后者在 gorm 连接池下每条新连接都是
	// 独立空库，AutoMigrate 在连接 A 建表、provisioner 在连接 B 插入就会报
	// "no such table: users"（本次实测踩到）。文件库让所有连接看到同一份数据。
	//
	// `_busy_timeout=5000` 与 WAL：gorm 的连接池会在同一库上并发写，
	// 默认 SQLite 立刻返回 "database is locked"；给 5s 重试窗口后即可串行通过。
	// 也不要用 `cache=shared` + MaxOpenConns(1)：同步引擎在事务里还有嵌套查询，
	// 单连接会把它们串成死锁（实测卡住 10 分钟）。
	dsn := filepath.Join(t.TempDir(), "im_sync_test.db") + "?_busy_timeout=5000&_journal_mode=WAL"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	// 测试结束必须关闭连接，否则 Windows 上 TempDir 清理会因文件占用失败。
	if sqlDB, dbErr := db.DB(); dbErr == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	for _, model := range []any{
		&types.Tenant{}, &types.TenantMember{}, &types.User{},
		&types.ExternalOrgNode{}, &types.ExternalIdentity{},
	} {
		require.NoError(t, db.AutoMigrate(model), "migrate %T", model)
	}
	// 断言关键表确实建出来了：AutoMigrate 在某些驱动下会"静默跳过"
	// 含复杂字段的模型（曾导致 users 表缺失，报错却指向 provision user）。
	for _, table := range []string{"tenants", "tenant_members", "users", "external_org_nodes", "external_identities"} {
		require.True(t, db.Migrator().HasTable(table), "表 %s 必须存在", table)
	}
	require.NoError(t, db.Exec(
		`CREATE UNIQUE INDEX uq_tenants_single_root ON tenants ((1)) WHERE parent_id IS NULL AND deleted_at IS NULL;`,
	).Error)
	return db
}

// imSyncProvisioner 建档并同时落 users 行（离职吊销要更新真实用户表）。
type imSyncProvisioner struct {
	db    *gorm.DB
	ids   map[string]string
	count int
}

func (p *imSyncProvisioner) ProvisionUser(
	_ context.Context, source, externalUserID, displayName string,
) (string, bool, error) {
	return p.provision(nil, source, externalUserID, displayName)
}

// ProvisionUserTx 让测试 provisioner 复用外层事务（避免 SQLite 单写库互锁）。
func (p *imSyncProvisioner) ProvisionUserTx(
	_ context.Context, tx *gorm.DB, source, externalUserID, displayName string,
) (string, bool, error) {
	return p.provision(tx, source, externalUserID, displayName)
}

func (p *imSyncProvisioner) provision(
	tx *gorm.DB, source, externalUserID, displayName string,
) (string, bool, error) {
	if id, ok := p.ids[externalUserID]; ok {
		return id, false, nil
	}
	p.count++
	id := "user-" + source + "-" + externalUserID
	p.ids[externalUserID] = id
	db := p.db
	if tx != nil {
		db = tx
	}
	if err := db.Create(&types.User{
		ID: id, Username: source + "_" + externalUserID,
		Email: id + "@directory.local", IsActive: true,
	}).Error; err != nil {
		return "", false, err
	}
	return id, true, nil
}

// imSyncNotifier 记录 org_changed 通知。
//
// 同时实现 OfficeOrgChangeNotifier 与"能被 3D 快照读到的版本源"两种用途：
// 前者用于断言通知确实发出，后者用于断言 org_version 真的推进了
// （3D 园区的 layoutSignature 依赖它，光有通知没有版本推进等于没刷新）。
type imSyncNotifier struct {
	calls  []string
	reason []string
	// orgVersion 模拟 TeamPresenceAggregator 的单调版本。
	orgVersion uint64
}

func (n *imSyncNotifier) NotifyOrgChanged(companyTenantID uint64, reason string) {
	n.calls = append(n.calls, reason)
	n.reason = append(n.reason, reason)
	n.orgVersion++
}

// imSyncAuditRecorder 记录审计。
type imSyncAuditRecorder struct {
	actions []string
}

func (a *imSyncAuditRecorder) Log(_ context.Context, entry *types.AuditLog) error {
	a.actions = append(a.actions, string(entry.Action))
	return nil
}

// imSyncOffboardStub 记录吊销调用（不落库，专注引擎行为）。
type imSyncOffboardStub struct {
	userIDs []string
	reasons []string
}

func (s *imSyncOffboardStub) OffboardUser(
	_ context.Context, userID, reason string,
) (bool, error) {
	s.userIDs = append(s.userIDs, userID)
	s.reasons = append(s.reasons, reason)
	return true, nil
}

// newIMSyncHarness 构造泛化引擎。
func newIMSyncHarness(
	t *testing.T, source IMDirectorySource, dir DingTalkDirectory,
) (*imDirectorySync, *gorm.DB, *imSyncProvisioner, *imSyncNotifier, *imSyncOffboardStub, *fakeChangeSink) {
	t.Helper()
	db := imSyncTestDB(t)
	prov := &imSyncProvisioner{db: db, ids: map[string]string{}}
	sink := &fakeChangeSink{}
	syncer, err := newIMDirectorySync(db, source, dir, prov, sink)
	require.NoError(t, err)
	notifier := &imSyncNotifier{}
	syncer.SetOrgChangeNotifier(notifier)
	syncer.WithProfileWriter(NewIMDirectoryProfileWriter(db))
	offboard := &imSyncOffboardStub{}
	syncer.WithOffboardSink(offboard)
	return syncer, db, prov, notifier, offboard, sink
}

// imSyncSnapshot 是每个渠道都会跑的一组快照。
func imSyncSnapshot() *fakeDirectory {
	return &fakeDirectory{
		depts: []DirectoryDepartment{
			{DeptID: "1", ParentID: "", Name: "风帆科技"},
			{DeptID: "10", ParentID: "1", Name: "研发部"},
			{DeptID: "20", ParentID: "1", Name: "市场部"},
		},
		users: []DirectoryUser{
			{ExternalUserID: "boss", Name: "老板", DeptIDs: []string{"1"}, Leader: true,
				JobTitle: "总经理"},
			{ExternalUserID: "dev1", Name: "研发甲", DeptIDs: []string{"10"},
				JobTitle: "高级后端工程师", Email: "dev1@corp.local"},
			{ExternalUserID: "mkt1", Name: "市场乙", DeptIDs: []string{"20"}, Leader: true,
				JobTitle: "销售总监"},
		},
	}
}

func TestIMDirectorySyncAllProvidersBuildOrg(t *testing.T) {
	for _, source := range []IMDirectorySource{
		IMDirectorySourceDingTalk, IMDirectorySourceFeishu, IMDirectorySourceWeCom,
	} {
		t.Run(string(source), func(t *testing.T) {
			syncer, db, _, notifier, _, _ := newIMSyncHarness(t, source, imSyncSnapshot())
			result, err := syncer.Sync(context.Background())
			require.NoError(t, err)

			assert.Equal(t, 3, result.TenantsCreated, "根 + 2 个部门")
			assert.Equal(t, 3, result.UsersCreated)
			assert.Equal(t, 3, result.MembershipsAdded,
				"boss→根租户, dev1→研发部, mkt1→市场部（每人一个部门）")
			assert.Equal(t, 3, result.ProfilesUpdated, "三个人的岗位都应回写")

			// 映射表的 source 必须是当前渠道（来源隔离的根基）。
			var nodes []types.ExternalOrgNode
			require.NoError(t, db.Where("source = ?", string(source)).Find(&nodes).Error)
			assert.NotEmpty(t, nodes)
			for _, n := range nodes {
				assert.Equal(t, string(source), n.Source)
			}
			// 其它渠道不得有任何映射（避免交叉污染）。
			for _, other := range []string{IMProviderDingTalk, IMProviderFeishu, IMProviderWeCom} {
				if other == string(source) {
					continue
				}
				var count int64
				require.NoError(t, db.Model(&types.ExternalOrgNode{}).
					Where("source = ?", other).Count(&count).Error)
				assert.Zero(t, count, "渠道 %s 不应出现 %s 的映射", source, other)
			}

			// 岗位回写：job_title 跟随 IM，分类由启发式推断。
			var dev types.TenantMember
			require.NoError(t, db.Where("user_id = ?", "user-"+string(source)+"-dev1").
				First(&dev).Error)
			assert.Equal(t, "高级后端工程师", string(dev.JobTitle))
			assert.Equal(t, string(types.JobCategoryEngineering), string(dev.JobCategory),
				"研发岗应推断为 engineering")

			var boss types.TenantMember
			require.NoError(t, db.Where("user_id = ?", "user-"+string(source)+"-boss").
				First(&boss).Error)
			assert.Equal(t, string(types.JobCategoryExecutive), string(boss.JobCategory),
				"总经理应优先推断为 executive 而不是 general")

			// org_changed 必须被触发（3D 园区实时刷新）。
			assert.NotEmpty(t, notifier.calls, "有变更时必须推送 org_changed")
			assert.Equal(t, string(source)+".directory_synced", notifier.calls[0])
		})
	}
}

func TestIMDirectorySyncNeverOverwritesManualJobCategory(t *testing.T) {
	// 管理员手工把某人设为 design，后续 IM 同步不得改回推断值。
	syncer, db, prov, _, _, _ := newIMSyncHarness(t, IMDirectorySourceFeishu, imSyncSnapshot())
	_, err := syncer.Sync(context.Background())
	require.NoError(t, err)

	userID := prov.ids["dev1"]
	var member types.TenantMember
	require.NoError(t, db.Where("user_id = ?", userID).First(&member).Error)
	// 模拟管理员手工改分类。
	require.NoError(t, db.Model(&types.TenantMember{}).
		Where("user_id = ?", userID).
		Update("job_category", string(types.JobCategoryDesign)).Error)

	// 再同步一次（IM 侧岗位不变）。
	_, err = syncer.Sync(context.Background())
	require.NoError(t, err)
	require.NoError(t, db.Where("user_id = ?", userID).First(&member).Error)
	assert.Equal(t, string(types.JobCategoryDesign), string(member.JobCategory),
		"手工指定的分类绝不能被同步覆盖")
}

func TestIMDirectorySyncUpdatesJobTitleFromIM(t *testing.T) {
	// job_title 相反：它是源端事实，IM 改了就该跟随。
	dir := imSyncSnapshot()
	syncer, db, prov, _, _, _ := newIMSyncHarness(t, IMDirectorySourceWeCom, dir)
	_, err := syncer.Sync(context.Background())
	require.NoError(t, err)

	// IM 侧调岗：dev1 → 技术总监。
	for i := range dir.users {
		if dir.users[i].ExternalUserID == "dev1" {
			dir.users[i].JobTitle = "技术总监"
		}
	}
	_, err = syncer.Sync(context.Background())
	require.NoError(t, err)

	var member types.TenantMember
	require.NoError(t, db.Where("user_id = ?", prov.ids["dev1"]).First(&member).Error)
	assert.Equal(t, "技术总监", string(member.JobTitle), "job_title 必须跟随 IM")
}

func TestIMDirectorySyncRenamesDepartment(t *testing.T) {
	dir := imSyncSnapshot()
	syncer, db, _, notifier, _, _ := newIMSyncHarness(t, IMDirectorySourceDingTalk, dir)
	_, err := syncer.Sync(context.Background())
	require.NoError(t, err)

	var before types.Tenant
	require.NoError(t, db.Where("name = ?", "研发部").First(&before).Error)

	// IM 侧改名。
	for i := range dir.depts {
		if dir.depts[i].DeptID == "10" {
			dir.depts[i].Name = "技术研发中心"
		}
	}
	notifier.calls = nil
	result, err := syncer.Sync(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, result.RenamedTenants)

	var after types.Tenant
	require.NoError(t, db.Where("id = ?", before.ID).First(&after).Error)
	assert.Equal(t, "技术研发中心", after.Name, "部门改名必须同步 tenants.name")
	assert.NotEmpty(t, notifier.calls, "改名后必须推送 org_changed")
}

func TestIMDirectorySyncOffboardsResignedUser(t *testing.T) {
	dir := imSyncSnapshot()
	syncer, _, prov, _, offboard, _ := newIMSyncHarness(t, IMDirectorySourceFeishu, dir)
	_, err := syncer.Sync(context.Background())
	require.NoError(t, err)

	// IM 侧：dev1 离职。
	for i := range dir.users {
		if dir.users[i].ExternalUserID == "dev1" {
			dir.users[i].Inactive = true
		}
	}
	result, err := syncer.Sync(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, result.Offboarded)
	require.Len(t, offboard.userIDs, 1)
	assert.Equal(t, prov.ids["dev1"], offboard.userIDs[0])
	assert.Contains(t, offboard.reasons[0], "im_sync:feishu", "吊销原因必须标明渠道")
}

func TestIMDirectorySyncInactiveUserIsNotActiveByDefault(t *testing.T) {
	// 关键回归：既有钉钉适配器从不设置 Inactive，因此默认必须在职。
	// 若这里失败，说明 Inactive 的零值语义被改坏了（会把全体钉钉用户误判离职）。
	dir := &fakeDirectory{
		depts: []DirectoryDepartment{{DeptID: "1", ParentID: "", Name: "总公司"}},
		users: []DirectoryUser{{ExternalUserID: "u1", Name: "某人", DeptIDs: []string{"1"}}},
	}
	syncer, _, _, _, offboard, _ := newIMSyncHarness(t, IMDirectorySourceDingTalk, dir)
	result, err := syncer.Sync(context.Background())
	require.NoError(t, err)
	assert.Zero(t, result.Offboarded, "未标记 Inactive 的用户不得被吊销")
	assert.Empty(t, offboard.userIDs)
}

func TestIMDirectorySyncNeverDeactivatesManualDepartment(t *testing.T) {
	// 来源隔离红线：手工创建的部门（无 external_org_nodes 映射）绝不能被停用。
	db := imSyncTestDB(t)
	root := types.Tenant{Name: "风帆科技", Status: "active"}
	require.NoError(t, db.Create(&root).Error)
	manual := types.Tenant{Name: "手工创建的部门", Status: "active", ParentID: &root.ID}
	require.NoError(t, db.Create(&manual).Error)

	dir := &fakeDirectory{
		depts: []DirectoryDepartment{{DeptID: "1", ParentID: "", Name: "风帆科技"}},
		users: []DirectoryUser{},
	}
	prov := &imSyncProvisioner{db: db, ids: map[string]string{}}
	syncer, err := newIMDirectorySync(db, IMDirectorySourceFeishu, dir, prov, &fakeChangeSink{})
	require.NoError(t, err)
	syncer.WithProfileWriter(NewIMDirectoryProfileWriter(db))

	_, err = syncer.Sync(context.Background())
	require.NoError(t, err)

	var reloaded types.Tenant
	require.NoError(t, db.Where("id = ?", manual.ID).First(&reloaded).Error)
	assert.Equal(t, "active", reloaded.Status, "手工部门绝不能被 IM 同步停用")
	assert.Equal(t, "手工创建的部门", reloaded.Name, "手工部门名也不能被改")
}

func TestIMDirectorySyncSourceIsolationAcrossProviders(t *testing.T) {
	// 同一外部 ID 在飞书与企微下是两套独立组织：互不覆盖、互不停用。
	feishuDir := &fakeDirectory{
		depts: []DirectoryDepartment{
			{DeptID: "1", ParentID: "", Name: "风帆科技"},
			{DeptID: "10", ParentID: "1", Name: "飞书研发部"},
		},
		users: []DirectoryUser{{ExternalUserID: "u1", Name: "甲", DeptIDs: []string{"10"}}},
	}
	wecomDir := &fakeDirectory{
		depts: []DirectoryDepartment{
			{DeptID: "1", ParentID: "", Name: "风帆科技"},
			{DeptID: "10", ParentID: "1", Name: "企微研发部"},
		},
		users: []DirectoryUser{{ExternalUserID: "u1", Name: "甲", DeptIDs: []string{"10"}}},
	}
	db := imSyncTestDB(t)
	prov := &imSyncProvisioner{db: db, ids: map[string]string{}}

	feishu, err := newIMDirectorySync(db, IMDirectorySourceFeishu, feishuDir, prov, &fakeChangeSink{})
	require.NoError(t, err)
	_, err = feishu.Sync(context.Background())
	require.NoError(t, err)

	wecom, err := newIMDirectorySync(db, IMDirectorySourceWeCom, wecomDir, prov, &fakeChangeSink{})
	require.NoError(t, err)
	_, err = wecom.Sync(context.Background())
	require.NoError(t, err)

	// 两套部门各自存在，互不停用。
	var tenants []types.Tenant
	require.NoError(t, db.Find(&tenants).Error)
	names := map[string]string{}
	for _, tn := range tenants {
		names[tn.Name] = tn.Status
	}
	assert.Equal(t, "active", names["飞书研发部"], "飞书部门不能被企微同步停用")
	assert.Equal(t, "active", names["企微研发部"], "企微部门不能被飞书同步停用")
}

func TestInferJobCategoryFromTitle(t *testing.T) {
	cases := map[string]string{
		"高级后端工程师":          string(types.JobCategoryEngineering),
		"前端开发":             string(types.JobCategoryEngineering),
		"算法工程师":            string(types.JobCategoryEngineering),
		"UI 设计师":           string(types.JobCategoryDesign),
		"视觉设计":             string(types.JobCategoryDesign),
		"产品经理":             string(types.JobCategoryProduct),
		"财务经理":             string(types.JobCategoryFinanceHR),
		"HRBP":             string(types.JobCategoryFinanceHR),
		"法务专员":             string(types.JobCategoryFinanceHR),
		"销售经理":             string(types.JobCategorySales),
		"市场推广":             string(types.JobCategorySales),
		"运维工程师":            string(types.JobCategoryOps),
		"客服主管":             string(types.JobCategoryOps),
		"技术总监":             string(types.JobCategoryExecutive),
		"CEO":              string(types.JobCategoryExecutive),
		"总经理":              string(types.JobCategoryExecutive),
		"":                 "",
		"某种奇怪的头衔":          "",
		"Backend Engineer": string(types.JobCategoryEngineering),
	}
	for title, want := range cases {
		assert.Equal(t, want, InferJobCategoryFromTitle(title), "title=%q", title)
	}
}

// 任务189/A100 集成：同步完成后，3D 办公园区依赖的 org_version 必须推进，
// 且新部门能以 zone 的形式出现在态势快照里。
//
// 这是"同步 → org_changed → 3D 园区实时长出部门"的端到端断言：
// 只断言"notifier 被调用"不够——真正让前端重建的是 org_version 变化。
func TestIMDirectorySyncDrivesOrgVersionFor3D(t *testing.T) {
	db := imSyncTestDB(t)
	prov := &imSyncProvisioner{db: db, ids: map[string]string{}}
	dir := imSyncSnapshot()
	syncer, err := newIMDirectorySync(db, IMDirectorySourceFeishu, dir, prov, &fakeChangeSink{})
	require.NoError(t, err)
	syncer.WithProfileWriter(NewIMDirectoryProfileWriter(db))

	// 用真实聚合器：它维护单调 org_version 并 fanout 给 SSE 订阅者。
	presence := NewTeamPresenceAggregatorForContainer()
	syncer.SetOrgChangeNotifier(presence)
	before := presence.OrgVersion()

	_, err = syncer.Sync(context.Background())
	require.NoError(t, err)
	after := presence.OrgVersion()
	assert.Greater(t, after, before, "同步有变更时 org_version 必须推进（3D 园区据此重建）")

	// 无变更的第二次同步不应再推进版本（避免每 24h 白刷一次 3D）。
	_, err = syncer.Sync(context.Background())
	require.NoError(t, err)
	assert.Equal(t, after, presence.OrgVersion(),
		"内容无变化的同步不得推进 org_version（否则 3D 园区会被无谓重建）")
}

func TestIMDirectorySyncSingleflightRejectsConcurrent(t *testing.T) {
	sf := NewIMDirectorySyncSingleflight()
	release := sf.TryAcquire("feishu")
	require.NotNil(t, release, "首次获取必须成功")
	assert.Nil(t, sf.TryAcquire("feishu"), "同渠道并发必须被拒绝（→ 409）")
	// 不同渠道互不影响。
	other := sf.TryAcquire("wecom")
	require.NotNil(t, other)
	other()
	release()
	// 释放后可再次获取。
	again := sf.TryAcquire("feishu")
	require.NotNil(t, again, "释放后必须能再次获取")
	again()
}

// TestIMDirectoryRunnerSkipsProviderHeldByManualTrigger（返工 P1-5①）：
// 定时对账与手动 trigger 必须共用同一把渠道级互斥，否则会并发写同一批
// 成员行并把 org_changed 广播两次。
func TestIMDirectoryRunnerSkipsProviderHeldByManualTrigger(t *testing.T) {
	calls := make(chan string, 4)
	syncer := &imSyncRunnerProbe{provider: IMProviderFeishu, onSync: func() { calls <- "sync" }}
	sf := NewIMDirectorySyncSingleflight()

	// 模拟"管理员正在手动同步飞书"：先把锁占住。
	release := sf.TryAcquire(IMProviderFeishu)
	require.NotNil(t, release)

	runner := NewIMDirectorySyncRunner(
		map[string]IMOffboardAwareSyncer{IMProviderFeishu: syncer},
	).WithSingleflight(sf)
	runner.runOnce()

	select {
	case <-calls:
		t.Fatal("手动同步占用中时，定时侧不得再发起同步")
	default:
		// 期望：本轮直接跳过。
	}

	// 释放后定时侧应当能正常跑。
	release()
	runner.runOnce()
	select {
	case <-calls:
	case <-time.After(2 * time.Second):
		t.Fatal("释放互斥后定时同步必须执行")
	}
}

// imSyncRunnerProbe 是同步面替身：记录调用并返回零结果。
type imSyncRunnerProbe struct {
	provider string
	onSync   func()
}

func (p *imSyncRunnerProbe) Source() string { return p.provider }

func (p *imSyncRunnerProbe) Sync(context.Context) (*imDirectorySyncResult, error) {
	if p.onSync != nil {
		p.onSync()
	}
	return &imDirectorySyncResult{DingTalkSyncResult: &DingTalkSyncResult{}}, nil
}

func (p *imSyncRunnerProbe) LastRun() (time.Time, *imDirectorySyncResult, string) {
	return time.Time{}, nil, ""
}

func TestIMDirectorySyncTriggerValidatesProvider(t *testing.T) {
	sf := NewIMDirectorySyncSingleflight()
	audit := &imSyncAuditRecorder{}
	syncer, _, _, _, _, _ := newIMSyncHarness(t, IMDirectorySourceFeishu, imSyncSnapshot())
	svc := NewIMDirectorySyncTriggerService(
		IMDirectorySyncers{IMProviderFeishu: syncer}, sf, NewIMSSOAuditSink(audit))

	// 非法渠道 → ErrOfficeInvalid（handler 映射 400）。
	_, err := svc.Trigger(context.Background(), "slack", "admin", 1)
	assert.ErrorIs(t, err, ErrOfficeInvalid)

	// 未配置渠道 → 同样 ErrOfficeInvalid（不暴露"哪个渠道配了凭据"）。
	_, err = svc.Trigger(context.Background(), "wecom", "admin", 1)
	assert.ErrorIs(t, err, ErrOfficeInvalid)

	// 合法渠道 → 执行并写审计。
	result, err := svc.Trigger(context.Background(), "feishu", "admin", 1)
	require.NoError(t, err)
	assert.Equal(t, "feishu", result.Provider)
	assert.Contains(t, audit.actions, string(types.AuditActionIMSyncTriggered))
}

func TestIMDirectorySyncStatusNeverLeaksCredentials(t *testing.T) {
	syncer, _, _, _, _, _ := newIMSyncHarness(t, IMDirectorySourceFeishu, imSyncSnapshot())
	_, err := syncer.Sync(context.Background())
	require.NoError(t, err)

	reader := NewIMDirectorySyncStatusReader(func(provider string) IMOffboardAwareSyncer {
		if provider == IMProviderFeishu {
			return syncer
		}
		return nil
	})
	status := reader.Status(IMProviderFeishu)
	assert.Equal(t, IMProviderFeishu, status.Provider)
	assert.NotEmpty(t, status.LastSyncAt, "同步后必须有时间戳")
	assert.Empty(t, status.LastError)
	require.NotNil(t, status.Summary)
	assert.Equal(t, 3, status.Summary["tenants_created"])

	// 三个渠道都要有状态项（未配置的 configured=false）。
	all := reader.All()
	require.Len(t, all, 3)
	assert.Equal(t, IMProviderDingTalk, all[0].Provider)
	assert.Equal(t, IMProviderFeishu, all[1].Provider)
	assert.Equal(t, IMProviderWeCom, all[2].Provider)
}

// imSyncOffboardSinkDB 是落库版吊销（验证 is_active + 水位 + 审计）。
func TestIMDirectoryOffboardSinkSetsInactiveAndRevokes(t *testing.T) {
	db := imSyncTestDB(t)
	user := types.User{ID: "u-left", Username: "离职者", Email: "left@corp.local", IsActive: true}
	require.NoError(t, db.Create(&user).Error)
	audit := &imSyncAuditRecorder{}
	marked := make([]string, 0, 1)

	sink := NewIMDirectoryOffboardSink(db, audit,
		func(_ context.Context, userID string, _ time.Time) error {
			marked = append(marked, userID)
			return nil
		})
	changed, err := sink.OffboardUser(context.Background(), "u-left", "im_sync:feishu")
	require.NoError(t, err)
	assert.True(t, changed)

	var reloaded types.User
	require.NoError(t, db.Where("id = ?", "u-left").First(&reloaded).Error)
	assert.False(t, reloaded.IsActive, "IM 离职必须置为非活跃")
	require.NotNil(t, reloaded.TokensRevokedAfter, "必须写入吊销水位（旧 JWT 立即 401）")
	assert.WithinDuration(t, time.Now(), *reloaded.TokensRevokedAfter, 5*time.Second)
	assert.Equal(t, []string{"u-left"}, marked, "必须刷新吊销缓存")
	assert.Contains(t, audit.actions, string(types.AuditActionIMSyncUserOffboarded))

	// 幂等：再次吊销不再改水位、不重复审计。
	before := *reloaded.TokensRevokedAfter
	time.Sleep(10 * time.Millisecond)
	changed, err = sink.OffboardUser(context.Background(), "u-left", "im_sync:feishu")
	require.NoError(t, err)
	assert.False(t, changed, "已停用账号不得重复推进水位")
	require.NoError(t, db.Where("id = ?", "u-left").First(&reloaded).Error)
	assert.Equal(t, before.Unix(), reloaded.TokensRevokedAfter.Unix(), "水位不得被二次推进")
	assert.Len(t, audit.actions, 1, "幂等调用不得重复写审计")
}

// ---------------------------------------------------------------------------
// 任务189 终验返工
// ---------------------------------------------------------------------------

// TestIMDirectorySnapshotDisappearanceOffboardsUser（返工 P1-4）：
// 钉钉/企微的离职删人表现为"从 FetchUsers 结果里直接消失"，快照里根本
// 看不到这一行。旧实现只扫快照内的 Inactive，这类人的旧 JWT 仍能继续用。
func TestIMDirectorySnapshotDisappearanceOffboardsUser(t *testing.T) {
	dir := imSyncSnapshot()
	syncer, _, prov, _, offboard, _ := newIMSyncHarness(t, IMDirectorySourceWeCom, dir)
	_, err := syncer.Sync(context.Background())
	require.NoError(t, err)

	devUserID := prov.ids["dev1"]
	require.NotEmpty(t, devUserID)

	// IM 侧把 dev1 整个删掉（不是标记离职，是快照里不再出现）。
	kept := make([]DirectoryUser, 0, len(dir.users))
	for _, u := range dir.users {
		if u.ExternalUserID != "dev1" {
			kept = append(kept, u)
		}
	}
	dir.users = kept

	result, err := syncer.Sync(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, result.Offboarded, "快照消失的在职员工必须被吊销")
	require.Len(t, offboard.userIDs, 1)
	assert.Equal(t, devUserID, offboard.userIDs[0])
	assert.Contains(t, offboard.reasons[0], "im_sync:wecom")
}

// TestIMDirectorySnapshotDisappearanceSparesManualAndRoot（返工 P1-4 负对照）：
// 同样的"快照消失"场景下，手工部门成员、跨源仍活跃成员、公司根租户 Owner
// 与系统管理员**零误伤**。
// TestIMDirectorySnapshotDisappearanceSparesManualAndRoot（收口 P1-C）：
// 快照消失场景下，四类受保护账号零误伤，同时必须证明**吊销器真的开火了**。
//
// 上一版这条测试是**假阳性**：没有注入 offboard sink，`s.offboard == nil`
// 时 `offboardUsers` 直接 return 0，`users.is_active` 永远不会变——任何
// "脏删除"都测不出来（复核者实测确认 rootOwner 的 tenant_members 行已被
// 物理删空而测试仍绿）。本版三处加强：
//  1. 注入真实落库的 NewIMDirectoryOffboardSink，吊销会真的改库；
//  2. 预置一名真正从快照消失的普通员工，先断言 Offboarded==1 且 IsActive==false
//     （证明吊销链路端到端通了）；
//  3. 四类受保护账号不仅 IsActive，**成员行也必须完好**（rootOwner 还必须
//     保持 Role==owner、Status==active）。
func TestIMDirectorySnapshotDisappearanceSparesManualAndRoot(t *testing.T) {
	db := imSyncTestDB(t)
	root := types.Tenant{Name: "风帆科技", Status: "active"}
	require.NoError(t, db.Create(&root).Error)
	manualDept := types.Tenant{Name: "手工部门", Status: "active", ParentID: &root.ID}
	require.NoError(t, db.Create(&manualDept).Error)
	// 企微同步出来的子部门（会登记 external_org_nodes，因此在本源对账范围内）。
	wecomDept := types.Tenant{Name: "企微研发部", Status: "active", ParentID: &root.ID}
	require.NoError(t, db.Create(&wecomDept).Error)
	require.NoError(t, db.Create(&types.ExternalOrgNode{
		ID: "node-wecom-10", Source: string(IMDirectorySourceWeCom),
		ExternalDeptID: "10", ParentExternalDeptID: "1",
		Name: "企微研发部", TenantID: wecomDept.ID,
	}).Error)

	// 四种受保护账号 + 一名真正会消失的普通员工。
	manualMember := types.User{ID: "u-manual", Username: "手工成员", Email: "m@corp.local", IsActive: true}
	rootOwner := types.User{ID: "u-root-owner", Username: "公司老板", Email: "o@corp.local", IsActive: true}
	crossSource := types.User{ID: "u-cross", Username: "跨源成员", Email: "c@corp.local", IsActive: true}
	sysAdmin := types.User{ID: "u-sys", Username: "系统管理员", Email: "s@corp.local", IsActive: true, IsSystemAdmin: true}
	vanishedMember := types.User{ID: "u-vanished", Username: "离职者", Email: "v@corp.local", IsActive: true}
	for _, u := range []types.User{manualMember, rootOwner, crossSource, sysAdmin, vanishedMember} {
		require.NoError(t, db.Create(&u).Error)
	}
	// 手工部门的活跃成员资格（不在任何 IM 源里）。
	require.NoError(t, db.Create(&types.TenantMember{
		UserID: manualMember.ID, TenantID: manualDept.ID,
		Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive,
	}).Error)
	// 公司根租户的活跃 Owner（这条行必须活下来，否则公司立刻锁死）。
	require.NoError(t, db.Create(&types.TenantMember{
		UserID: rootOwner.ID, TenantID: root.ID,
		Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive,
	}).Error)
	// 跨源仍活跃：飞书同步进来的账号，成员资格在飞书部门下。
	feishuDept := types.Tenant{Name: "飞书部门", Status: "active", ParentID: &root.ID}
	require.NoError(t, db.Create(&feishuDept).Error)
	require.NoError(t, db.Create(&types.TenantMember{
		UserID: crossSource.ID, TenantID: feishuDept.ID,
		Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive,
	}).Error)
	// 离职者：企微子部门成员资格（本轮快照里会消失）。
	require.NoError(t, db.Create(&types.TenantMember{
		UserID: vanishedMember.ID, TenantID: wecomDept.ID,
		Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive,
	}).Error)
	// 这五人都带企微来源的身份映射（模拟"曾经由企微同步进来"）。
	userIDByExt := map[string]string{
		"manual": manualMember.ID, "rooto": rootOwner.ID,
		"cross": crossSource.ID, "syso": sysAdmin.ID,
		"vanished": vanishedMember.ID,
	}
	for ext := range userIDByExt {
		require.NoError(t, db.Create(&types.ExternalIdentity{
			ID: "id-" + ext, UserID: userIDByExt[ext], Source: string(IMDirectorySourceWeCom),
			ExternalUserID: ext,
		}).Error)
	}

	// 本轮快照：vanished 不在其中（企微删人 = 直接从 FetchUsers 消失）。
	dir := &fakeDirectory{
		depts: []DirectoryDepartment{
			{DeptID: "1", ParentID: "", Name: "风帆科技"},
			{DeptID: "10", ParentID: "1", Name: "企微研发部"},
		},
		users: []DirectoryUser{
			{ExternalUserID: "keep", Name: "在职者", DeptIDs: []string{"10"}},
		},
	}
	prov := &imSyncProvisioner{db: db, ids: map[string]string{}}
	syncer, err := newIMDirectorySync(db, IMDirectorySourceWeCom, dir, prov, &fakeChangeSink{})
	require.NoError(t, err)
	syncer.WithProfileWriter(NewIMDirectoryProfileWriter(db))
	// 关键：注入**真实落库**的吊销器（上一版漏了这步，导致测试空跑）。
	audit := &imSyncAuditRecorder{}
	syncer.WithOffboardSink(NewIMDirectoryOffboardSink(db, audit, nil))

	result, err := syncer.Sync(context.Background())
	require.NoError(t, err)

	// ① 先证明吊销器真的开火了：快照消失的在职员工必须被停用。
	assert.Equal(t, 1, result.Offboarded, "快照消失的在职员工必须被吊销")
	var vanished types.User
	require.NoError(t, db.Where("id = ?", vanishedMember.ID).First(&vanished).Error)
	assert.False(t, vanished.IsActive, "吊销器必须真的把 is_active 置 false")
	require.NotNil(t, vanished.TokensRevokedAfter, "必须写入令牌吊销水位")
	assert.Contains(t, audit.actions, string(types.AuditActionIMSyncUserOffboarded))

	// ② 四类受保护账号：账号存活。
	for _, tc := range []struct {
		name   string
		userID string
		reason string
	}{
		{"手工部门成员", manualMember.ID, "手工部门活跃成员不得被 IM 同步停用"},
		{"公司根 Owner", rootOwner.ID, "根租户活跃 Owner 是硬豁免，绝不能被吊销"},
		{"跨源活跃成员", crossSource.ID, "其他渠道仍活跃的账号不得被本渠道吊销"},
		{"系统管理员", sysAdmin.ID, "系统管理员不受 IM 同步吊销"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got types.User
			require.NoError(t, db.Where("id = ?", tc.userID).First(&got).Error)
			assert.True(t, got.IsActive, tc.reason)
		})
	}

	// ③ 成员行也必须完好（这是上一版漏掉的关键断言）。
	var ownerRow types.TenantMember
	require.NoError(t,
		db.Where("user_id = ? AND tenant_id = ?", rootOwner.ID, root.ID).First(&ownerRow).Error,
		"公司根租户 Owner 的成员行被物理删除了——同步一次就会让全公司 403 锁死")
	assert.Equal(t, types.TenantRoleOwner, ownerRow.Role, "Owner 角色绝不能被降级")
	assert.Equal(t, types.TenantMemberStatusActive, ownerRow.Status, "Owner 成员必须保持 active")

	var manualRow types.TenantMember
	require.NoError(t, db.Where("user_id = ? AND tenant_id = ?", manualMember.ID, manualDept.ID).
		First(&manualRow).Error, "手工部门成员的成员行必须完好")
	assert.Equal(t, types.TenantMemberStatusActive, manualRow.Status)

	var crossRow types.TenantMember
	require.NoError(t, db.Where("user_id = ? AND tenant_id = ?", crossSource.ID, feishuDept.ID).
		First(&crossRow).Error, "跨源活跃成员的成员行必须完好")
	assert.Equal(t, types.TenantMemberStatusActive, crossRow.Status)
}

// TestIMDirectoryRootDeptEmployeesStayActive（收口 P1-C 新增）：
// **三端直属企业根部门的在职员工**必须加入 rootTenantID（总部专区）、
// 回写岗位，且绝不被误判离职。
//
// 三端的根部门形态各不相同，每条都必须覆盖：
//   - 飞书：`department_id=0` 非递归，直属成员 DeptIDs 只有 `"0"`，
//     且 depts 里可能没有 `"0"` 这一项；
//   - 企微：`department_id=1&fetch_child=0`，直属成员只有 `"1"`；
//   - 钉钉：`listsub("1")` 不含自身，直属成员 `DeptIDs: ["1"]` 而 depts
//     只有子部门。
//
// 修复前这三类人既进不了 rootTenantID，又立刻命中 orphan 分支 ③
// （无有效部门），在建号当轮就被 is_active=false 封号。
func TestIMDirectoryRootDeptEmployeesStayActive(t *testing.T) {
	cases := []struct {
		name      string
		source    IMDirectorySource
		depts     []DirectoryDepartment
		rootDept  string
		childDept string
	}{
		{
			name:   "飞书：直属根部门 0",
			source: IMDirectorySourceFeishu,
			depts: []DirectoryDepartment{
				// 刻意不含 "0"：真实场景里 non-recursive 查询可能不给根部门项。
				{DeptID: "od-1", ParentID: "0", Name: "研发部"},
			},
			rootDept:  "0",
			childDept: "od-1",
		},
		{
			name:   "企微：直属根部门 1",
			source: IMDirectorySourceWeCom,
			depts: []DirectoryDepartment{
				{DeptID: "1", ParentID: "0", Name: "风帆科技"},
				{DeptID: "10", ParentID: "1", Name: "研发部"},
			},
			rootDept:  "1",
			childDept: "10",
		},
		{
			name:   "钉钉：listsub 不含根部门 1",
			source: IMDirectorySourceDingTalk,
			depts: []DirectoryDepartment{
				// 刻意不含 "1"：listsub("1") 只返回子部门。
				{DeptID: "10", ParentID: "1", Name: "研发部"},
			},
			rootDept:  "1",
			childDept: "10",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := &fakeDirectory{
				depts: tc.depts,
				users: []DirectoryUser{
					// 直属总部的在职高管：只带根部门 ID。
					{ExternalUserID: "hq-boss", Name: "总部高管", DeptIDs: []string{tc.rootDept},
						JobTitle: "副总经理"},
					// 子部门员工：正常归属，作为对照证明没把所有人都塞进根租户。
					{ExternalUserID: "dev1", Name: "研发甲", DeptIDs: []string{tc.childDept},
						JobTitle: "后端工程师"},
				},
			}
			syncer, db, prov, _, offboard, _ := newIMSyncHarness(t, tc.source, dir)
			result, err := syncer.Sync(context.Background())
			require.NoError(t, err)

			// ① 绝不能被误吊销。
			assert.Zero(t, result.Offboarded, "直属根部门的在职员工不得被吊销")
			assert.Empty(t, offboard.userIDs)

			hqUserID := prov.ids["hq-boss"]
			require.NotEmpty(t, hqUserID)
			var hq types.User
			require.NoError(t, db.Where("id = ?", hqUserID).First(&hq).Error)
			assert.True(t, hq.IsActive, "直属总部的在职员工必须保持活跃")

			// ② 必须已在公司根租户下生成 active 成员资格。
			var rootTenant types.Tenant
			require.NoError(t, db.Where("parent_id IS NULL AND deleted_at IS NULL").
				First(&rootTenant).Error)
			var member types.TenantMember
			require.NoError(t, db.Where("user_id = ? AND tenant_id = ?", hqUserID, rootTenant.ID).
				First(&member).Error,
				"直属根部门员工必须加入公司根租户（3D 总部专区）")
			assert.Equal(t, types.TenantMemberStatusActive, member.Status)

			// ③ 岗位称谓必须回写到总部成员行。
			assert.Equal(t, "副总经理", member.JobTitle,
				"直属根部门员工的岗位称谓必须落库（3D 岗位道具依赖它）")

			// ④ 子部门员工仍留在子部门，没有被塞进根租户。
			var childMember types.TenantMember
			require.NoError(t, db.Where("user_id = ? AND tenant_id != ?",
				prov.ids["dev1"], rootTenant.ID).First(&childMember).Error,
				"子部门员工应留在自己的部门租户下")
		})
	}
}

// TestIMDirectoryUserWithNoValidDepartmentOffboards（返工 P1-4 ③）：
// 人还在快照里、但已不属于任何有效同步部门 → 视为离职。
func TestIMDirectoryUserWithNoValidDepartmentOffboards(t *testing.T) {
	dir := imSyncSnapshot()
	syncer, _, prov, _, offboard, _ := newIMSyncHarness(t, IMDirectorySourceFeishu, dir)
	_, err := syncer.Sync(context.Background())
	require.NoError(t, err)

	// dev1 被移出全部部门（快照里仍在，DeptIDs 为空）。
	for i := range dir.users {
		if dir.users[i].ExternalUserID == "dev1" {
			dir.users[i].DeptIDs = nil
		}
	}
	result, err := syncer.Sync(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, result.Offboarded, "无任何有效部门归属的在职员工必须被吊销")
	require.Len(t, offboard.userIDs, 1)
	assert.Equal(t, prov.ids["dev1"], offboard.userIDs[0])
}

// TestIMDirectoryStatusConfiguredReflectsSyncerNotSSOCreds（返工 P1-5②）：
// 企微通讯录同步只需要 corp_id + app_secret（不需要 agent_id），
// 若用 SSO 的就绪判据会让"只配同步凭据"的企微被误报 configured:false。
func TestIMDirectoryStatusConfiguredReflectsSyncerNotSSOCreds(t *testing.T) {
	// 清空所有 SSO 相关环境变量，确保 imSSOCredentialReady 全部为 false。
	t.Setenv(WeComCorpIDEnv, "")
	t.Setenv(WeComAgentIDEnv, "")
	t.Setenv(WeComAppSecretEnv, "")
	t.Setenv(FeishuAppIDEnv, "")
	t.Setenv(FeishuAppSecretEnv, "")

	dir := &fakeDirectory{
		depts: []DirectoryDepartment{{DeptID: "1", ParentID: "", Name: "风帆科技"}},
		users: []DirectoryUser{},
	}
	syncer, _, _, _, _, _ := newIMSyncHarness(t, IMDirectorySourceWeCom, dir)

	reader := NewIMDirectorySyncStatusReader(func(provider string) IMOffboardAwareSyncer {
		if provider == IMProviderWeCom {
			return syncer
		}
		return nil
	})
	status := reader.Status(IMProviderWeCom)
	assert.True(t, status.Configured,
		"syncer 存在即代表该渠道可同步；不得用 SSO 凭据就绪度判定")
	assert.False(t, reader.Status(IMProviderFeishu).Configured,
		"没有 syncer 的渠道必须 configured:false")
}
