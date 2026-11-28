package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// 任务171/A67：自定义智能体「个人私密 / 部门共享」可见性与去模型化。

// visibilityAgentRepo 是一个够用的内存 repo：按 tenant 隔离存取，
// 记录最后一次写入，供断言创建/复制落库值。
type visibilityAgentRepo struct {
	interfaces.CustomAgentRepository
	byID      map[string]*types.CustomAgent
	byTenant  map[uint64][]*types.CustomAgent
	lastSaved *types.CustomAgent
}

func newVisibilityAgentRepo(agents ...*types.CustomAgent) *visibilityAgentRepo {
	r := &visibilityAgentRepo{
		byID:     map[string]*types.CustomAgent{},
		byTenant: map[uint64][]*types.CustomAgent{},
	}
	for _, a := range agents {
		r.byID[a.ID] = a
		r.byTenant[a.TenantID] = append(r.byTenant[a.TenantID], a)
	}
	return r
}

func (r *visibilityAgentRepo) CreateAgent(_ context.Context, agent *types.CustomAgent) error {
	clone := *agent
	r.byID[clone.ID] = &clone
	r.byTenant[clone.TenantID] = append(r.byTenant[clone.TenantID], &clone)
	r.lastSaved = &clone
	return nil
}

func (r *visibilityAgentRepo) GetAgentByID(_ context.Context, id string, tenantID uint64) (*types.CustomAgent, error) {
	agent, ok := r.byID[id]
	if !ok || agent.TenantID != tenantID {
		return nil, repository.ErrCustomAgentNotFound
	}
	clone := *agent
	return &clone, nil
}

func (r *visibilityAgentRepo) ListAgentsByTenantID(_ context.Context, tenantID uint64) ([]*types.CustomAgent, error) {
	out := make([]*types.CustomAgent, 0, len(r.byTenant[tenantID]))
	for _, a := range r.byTenant[tenantID] {
		clone := *a
		out = append(out, &clone)
	}
	return out, nil
}

func (r *visibilityAgentRepo) UpdateAgent(_ context.Context, agent *types.CustomAgent) error {
	clone := *agent
	r.byID[clone.ID] = &clone
	r.lastSaved = &clone
	return nil
}

func (r *visibilityAgentRepo) DeleteAgent(_ context.Context, id string, tenantID uint64) error {
	agent, ok := r.byID[id]
	if !ok || agent.TenantID != tenantID {
		return repository.ErrCustomAgentNotFound
	}
	delete(r.byID, id)
	return nil
}

// ctxWithCaller 造一个带租户 + 用户 + 角色的上下文。
func ctxWithCaller(t *testing.T, tenantID uint64, userID string, role types.TenantRole) context.Context {
	t.Helper()
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, tenantID)
	ctx = types.WithCaller(ctx, types.Caller{TenantID: tenantID, UserID: userID, Role: role})
	if userID != "" {
		ctx = context.WithValue(ctx, types.UserIDContextKey, userID)
	}
	return ctx
}

func newVisibilityService(repo *visibilityAgentRepo) *customAgentService {
	return &customAgentService{repo: repo}
}

// openVisibilityTestDB 开一个内存 SQLite，供 isSharedOrPublicAgent 这类需要
// *gorm.DB 的纯判定函数使用（建表由 AutoMigrate 的最小集承担）。
func openVisibilityTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.Migrator().AutoMigrate(&types.CustomAgent{}))
	return db
}

// ---------- 创建：默认值与角色红线 ----------

func TestCreateAgentVisibilityDefaultsToPrivateForEveryone(t *testing.T) {
	for _, tc := range []struct {
		name string
		role types.TenantRole
	}{
		{"viewer", types.TenantRoleViewer},
		{"contributor", types.TenantRoleContributor},
		{"admin", types.TenantRoleAdmin},
		{"owner", types.TenantRoleOwner},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newVisibilityAgentRepo()
			svc := newVisibilityService(repo)
			ctx := ctxWithCaller(t, 11, "user-me", tc.role)

			created, err := svc.CreateAgent(ctx, &types.CustomAgent{Name: "草稿助手"})
			require.NoError(t, err)
			assert.Equal(t, types.AgentVisibilityPrivate, created.Visibility,
				"publishing to the department must be an explicit act, never a default")
			assert.Equal(t, "user-me", created.CreatedBy)
		})
	}
}

func TestCreateAgentNormalEmployeeCannotShareToDepartment(t *testing.T) {
	repo := newVisibilityAgentRepo()
	svc := newVisibilityService(repo)
	ctx := ctxWithCaller(t, 11, "user-me", types.TenantRoleContributor)

	_, err := svc.CreateAgent(ctx, &types.CustomAgent{
		Name:       "想共享",
		Visibility: types.AgentVisibilityDepartment,
	})

	require.Error(t, err)
	var appErr *werrors.AppError
	require.True(t, errors.As(err, &appErr), "want an AppError, got %T", err)
	assert.Equal(t, 403, appErr.HTTPCode)
	assert.Nil(t, repo.lastSaved, "a rejected create must not persist anything")
}

func TestCreateAgentAdminAndOwnerMayShareToDepartment(t *testing.T) {
	for _, tc := range []struct {
		name string
		role types.TenantRole
	}{
		{"admin", types.TenantRoleAdmin},
		{"owner", types.TenantRoleOwner},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newVisibilityAgentRepo()
			svc := newVisibilityService(repo)
			ctx := ctxWithCaller(t, 11, "user-me", tc.role)

			created, err := svc.CreateAgent(ctx, &types.CustomAgent{
				Name:       "部门制度助手",
				Visibility: types.AgentVisibilityDepartment,
			})
			require.NoError(t, err)
			assert.Equal(t, types.AgentVisibilityDepartment, created.Visibility)
		})
	}
}

func TestCreateAgentRejectsUnknownVisibility(t *testing.T) {
	repo := newVisibilityAgentRepo()
	svc := newVisibilityService(repo)
	ctx := ctxWithCaller(t, 11, "user-me", types.TenantRoleAdmin)

	_, err := svc.CreateAgent(ctx, &types.CustomAgent{Name: "x", Visibility: "team"})
	assert.ErrorIs(t, err, ErrAgentVisibilityInvalid)
	assert.Nil(t, repo.lastSaved)
}

// API-key / 系统路径（CreatedBy == ""）创建的是租户级资产：保持 department 可见，
// 否则一个没有创建者的 private 智能体谁都够不到。
func TestCreateAgentSyntheticCreatorStaysDepartmentVisible(t *testing.T) {
	repo := newVisibilityAgentRepo()
	svc := newVisibilityService(repo)
	// 故意不设 UserIDContextKey：模拟 X-API-Key 合成用户。
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11))

	created, err := svc.CreateAgent(ctx, &types.CustomAgent{Name: "api 助手"})
	require.NoError(t, err)
	assert.Empty(t, created.CreatedBy)
	assert.Equal(t, types.AgentVisibilityDepartment, created.Visibility)
}

// ---------- 创建/更新：普通员工不得越权指定模型 ----------

func TestCreateAgentStripsModelOverridesForNonAdmins(t *testing.T) {
	repo := newVisibilityAgentRepo()
	svc := newVisibilityService(repo)
	ctx := ctxWithCaller(t, 11, "user-me", types.TenantRoleContributor)

	created, err := svc.CreateAgent(ctx, &types.CustomAgent{
		Name: "助手",
		Config: types.CustomAgentConfig{
			ModelID:                "m-chat",
			RerankModelID:          "m-rerank",
			VLMModelID:             "m-vlm",
			ASRModelID:             "m-asr",
			QueryUnderstandModelID: "m-qu",
			QuestionSuggestions: &types.QuestionSuggestionConfig{
				FollowUps: types.FollowUpSuggestionConfig{ModelID: "m-follow"},
			},
		},
	})
	require.NoError(t, err)
	assert.False(t, created.Config.HasAgentModelOverrides(),
		"a normal employee must not pin models; the agent follows the company default")
}

func TestCreateAgentKeepsModelOverridesForAdmins(t *testing.T) {
	repo := newVisibilityAgentRepo()
	svc := newVisibilityService(repo)
	ctx := ctxWithCaller(t, 11, "user-me", types.TenantRoleAdmin)

	created, err := svc.CreateAgent(ctx, &types.CustomAgent{
		Name:   "助手",
		Config: types.CustomAgentConfig{ModelID: "m-chat", RerankModelID: "m-rerank"},
	})
	require.NoError(t, err)
	assert.True(t, created.Config.HasAgentModelOverrides())
	assert.Equal(t, "m-chat", created.Config.ModelID)
}

func TestUpdateAgentStripsModelOverridesForNonAdmins(t *testing.T) {
	source := &types.CustomAgent{
		ID: "ag-1", TenantID: 11, CreatedBy: "user-me", Visibility: types.AgentVisibilityPrivate,
	}
	repo := newVisibilityAgentRepo(source)
	svc := newVisibilityService(repo)
	ctx := ctxWithCaller(t, 11, "user-me", types.TenantRoleContributor)

	updated, err := svc.UpdateAgent(ctx, &types.CustomAgent{
		ID: "ag-1", Name: "改名",
		Config: types.CustomAgentConfig{
			ModelID:       "m-chat",
			RerankModelID: "m-rerank",
			QuestionSuggestions: &types.QuestionSuggestionConfig{
				FollowUps: types.FollowUpSuggestionConfig{ModelID: "m-follow"},
			},
		},
	}, nil, nil)
	require.NoError(t, err)
	assert.False(t, updated.Config.HasAgentModelOverrides())
	assert.Equal(t, "改名", updated.Name)
}

// ---------- 隔离：列表与逐个读取 ----------

func privateAgent(id, creator string) *types.CustomAgent {
	return &types.CustomAgent{
		ID: id, TenantID: 11, CreatedBy: creator, Visibility: types.AgentVisibilityPrivate,
	}
}

func departmentAgent(id, creator string) *types.CustomAgent {
	return &types.CustomAgent{
		ID: id, TenantID: 11, CreatedBy: creator, Visibility: types.AgentVisibilityDepartment,
	}
}

func TestListAgentsHidesOtherMembersPrivateAgents(t *testing.T) {
	repo := newVisibilityAgentRepo(
		privateAgent("mine", "user-me"),
		privateAgent("theirs", "user-other"),
		departmentAgent("shared", "user-other"),
		&types.CustomAgent{ID: types.BuiltinQuickAnswerID, TenantID: 11, IsBuiltin: true},
	)
	svc := newVisibilityService(repo)
	ctx := ctxWithCaller(t, 11, "user-me", types.TenantRoleContributor)

	agents, err := svc.ListAgents(ctx)
	require.NoError(t, err)

	got := map[string]bool{}
	for _, a := range agents {
		got[a.ID] = true
	}
	assert.True(t, got["mine"], "my own private agent stays visible")
	assert.True(t, got["shared"], "department agents stay workspace-visible")
	assert.True(t, got[types.BuiltinQuickAnswerID], "built-ins ignore visibility")
	assert.False(t, got["theirs"], "another member's private agent must not be listed")
}

// 管理员也不是例外：private 是「仅创建者」，不是「仅创建者和管理员」。
func TestListAgentsHidesPrivateAgentsFromOtherAdmins(t *testing.T) {
	repo := newVisibilityAgentRepo(privateAgent("theirs", "user-other"))
	svc := newVisibilityService(repo)
	ctx := ctxWithCaller(t, 11, "admin-other", types.TenantRoleAdmin)

	agents, err := svc.ListAgents(ctx)
	require.NoError(t, err)
	for _, a := range agents {
		assert.NotEqual(t, "theirs", a.ID, "another admin must not see a private agent")
	}
}

func TestGetAgentByIDBlocksOtherMembersPrivateAgent(t *testing.T) {
	repo := newVisibilityAgentRepo(privateAgent("theirs", "user-other"))
	svc := newVisibilityService(repo)
	ctx := ctxWithCaller(t, 11, "user-me", types.TenantRoleContributor)

	_, err := svc.GetAgentByID(ctx, "theirs")
	assert.ErrorIs(t, err, ErrAgentNotFound,
		"answering 'not found' rather than 403 keeps the agent's existence private")
}

func TestGetAgentByIDAllowsOwnerAndDepartmentAgents(t *testing.T) {
	repo := newVisibilityAgentRepo(
		privateAgent("mine", "user-me"),
		departmentAgent("shared", "user-other"),
		&types.CustomAgent{ID: types.BuiltinQuickAnswerID, TenantID: 11, IsBuiltin: true, Visibility: types.AgentVisibilityPrivate},
	)
	svc := newVisibilityService(repo)
	ctx := ctxWithCaller(t, 11, "user-me", types.TenantRoleContributor)

	for _, id := range []string{"mine", "shared", types.BuiltinQuickAnswerID} {
		agent, err := svc.GetAgentByID(ctx, id)
		require.NoError(t, err, id)
		assert.Equal(t, id, agent.ID)
	}
}

// API-key 合成用户的智能体没有创建者，按租户级资产处理，不因 private 而失联。
func TestGetAgentByIDAllowsTenantOwnedPrivateAgent(t *testing.T) {
	repo := newVisibilityAgentRepo(&types.CustomAgent{
		ID: "api-agent", TenantID: 11, CreatedBy: "", Visibility: types.AgentVisibilityPrivate,
	})
	svc := newVisibilityService(repo)
	ctx := ctxWithCaller(t, 11, "user-me", types.TenantRoleContributor)

	_, err := svc.GetAgentByID(ctx, "api-agent")
	assert.NoError(t, err)
}

func TestUpdateAgentBlocksOtherMembersPrivateAgent(t *testing.T) {
	repo := newVisibilityAgentRepo(privateAgent("theirs", "user-other"))
	svc := newVisibilityService(repo)
	ctx := ctxWithCaller(t, 11, "user-me", types.TenantRoleContributor)

	_, err := svc.UpdateAgent(ctx, &types.CustomAgent{ID: "theirs", Name: "劫持"}, nil, nil)
	assert.ErrorIs(t, err, ErrAgentNotFound)
	assert.Nil(t, repo.lastSaved, "a blocked update must not write")
}

func TestDeleteAgentBlocksOtherMembersPrivateAgent(t *testing.T) {
	repo := newVisibilityAgentRepo(privateAgent("theirs", "user-other"))
	svc := newVisibilityService(repo)
	ctx := ctxWithCaller(t, 11, "user-me", types.TenantRoleContributor)

	err := svc.DeleteAgent(ctx, "theirs")
	assert.ErrorIs(t, err, ErrAgentNotFound)
	_, still := repo.byID["theirs"]
	assert.True(t, still, "a blocked delete must not remove the row")
}

func TestCopyAgentBlocksOtherMembersPrivateAgent(t *testing.T) {
	repo := newVisibilityAgentRepo(privateAgent("theirs", "user-other"))
	svc := newVisibilityService(repo)
	ctx := ctxWithCaller(t, 11, "user-me", types.TenantRoleContributor)

	_, err := svc.CopyAgent(ctx, "theirs")
	assert.ErrorIs(t, err, ErrAgentNotFound)
	assert.Nil(t, repo.lastSaved)
}

func TestGetSuggestedQuestionsBlocksOtherMembersPrivateAgent(t *testing.T) {
	repo := newVisibilityAgentRepo(privateAgent("theirs", "user-other"))
	svc := newVisibilityService(repo)
	ctx := ctxWithCaller(t, 11, "user-me", types.TenantRoleContributor)

	_, err := svc.GetSuggestedQuestions(ctx, "theirs", nil, nil, nil, 0)
	assert.ErrorIs(t, err, ErrAgentNotFound)
}

// 跨租户读取（共享接收方走的路径）同样被 private 挡住。
func TestGetAgentByIDAndTenantBlocksPrivateAgent(t *testing.T) {
	repo := newVisibilityAgentRepo(privateAgent("theirs", "user-other"))
	svc := newVisibilityService(repo)
	ctx := ctxWithCaller(t, 99, "receiver", types.TenantRoleContributor)

	_, err := svc.GetAgentByIDAndTenant(ctx, "theirs", 11)
	assert.ErrorIs(t, err, ErrAgentNotFound)
}

// ---------- 更新：可见性切换的角色红线 ----------

func TestUpdateAgentVisibilityRules(t *testing.T) {
	toPrivate := types.AgentVisibilityPrivate
	toDepartment := types.AgentVisibilityDepartment

	t.Run("non-admin cannot publish to department", func(t *testing.T) {
		repo := newVisibilityAgentRepo(privateAgent("ag-1", "user-me"))
		svc := newVisibilityService(repo)
		ctx := ctxWithCaller(t, 11, "user-me", types.TenantRoleContributor)

		_, err := svc.UpdateAgent(ctx, &types.CustomAgent{ID: "ag-1", Name: "x"}, nil, &toDepartment)
		require.Error(t, err)
		var appErr *werrors.AppError
		require.True(t, errors.As(err, &appErr))
		assert.Equal(t, 403, appErr.HTTPCode)
	})

	t.Run("admin can publish their own agent to department", func(t *testing.T) {
		// 管理员能切自己可见的智能体。注意：private 对「其他人」一律不可见，
		// 管理员也不例外——所以这里 admin 切的是自己创建的那个。
		repo := newVisibilityAgentRepo(privateAgent("ag-1", "admin-other"))
		svc := newVisibilityService(repo)
		ctx := ctxWithCaller(t, 11, "admin-other", types.TenantRoleAdmin)

		updated, err := svc.UpdateAgent(ctx, &types.CustomAgent{ID: "ag-1", Name: "x"}, nil, &toDepartment)
		require.NoError(t, err)
		assert.Equal(t, types.AgentVisibilityDepartment, updated.Visibility)
	})

	t.Run("another admin cannot touch a private agent at all", func(t *testing.T) {
		// 与上一条对照：同角色、不同创建者 → 隐私守卫先拦下，
		// 根本走不到可见性判定。private 是「仅创建者」，不是「仅创建者和管理员」。
		repo := newVisibilityAgentRepo(privateAgent("ag-1", "user-me"))
		svc := newVisibilityService(repo)
		ctx := ctxWithCaller(t, 11, "admin-other", types.TenantRoleAdmin)

		_, err := svc.UpdateAgent(ctx, &types.CustomAgent{ID: "ag-1", Name: "x"}, nil, &toDepartment)
		assert.ErrorIs(t, err, ErrAgentNotFound)
	})

	t.Run("non-admin may still tighten to private", func(t *testing.T) {
		repo := newVisibilityAgentRepo(departmentAgent("ag-1", "user-me"))
		svc := newVisibilityService(repo)
		ctx := ctxWithCaller(t, 11, "user-me", types.TenantRoleContributor)

		updated, err := svc.UpdateAgent(ctx, &types.CustomAgent{ID: "ag-1", Name: "x"}, nil, &toPrivate)
		require.NoError(t, err)
		assert.Equal(t, types.AgentVisibilityPrivate, updated.Visibility)
	})

	t.Run("nil visibility keeps the stored value", func(t *testing.T) {
		repo := newVisibilityAgentRepo(departmentAgent("ag-1", "user-me"))
		svc := newVisibilityService(repo)
		ctx := ctxWithCaller(t, 11, "user-me", types.TenantRoleContributor)

		updated, err := svc.UpdateAgent(ctx, &types.CustomAgent{ID: "ag-1", Name: "x"}, nil, nil)
		require.NoError(t, err)
		assert.Equal(t, types.AgentVisibilityDepartment, updated.Visibility)
	})

	t.Run("illegal visibility is rejected", func(t *testing.T) {
		repo := newVisibilityAgentRepo(privateAgent("ag-1", "user-me"))
		svc := newVisibilityService(repo)
		ctx := ctxWithCaller(t, 11, "user-me", types.TenantRoleAdmin)

		bad := "team"
		_, err := svc.UpdateAgent(ctx, &types.CustomAgent{ID: "ag-1", Name: "x"}, nil, &bad)
		assert.ErrorIs(t, err, ErrAgentVisibilityInvalid)
	})
}

// ---------- 复制：副本一律个人私密，不污染部门列表 ----------

func TestCopyAgentCloneIsPrivateAndOwnedByCaller(t *testing.T) {
	repo := newVisibilityAgentRepo(departmentAgent("src", "someone-else"))
	svc := newVisibilityService(repo)
	ctx := ctxWithCaller(t, 11, "user-me", types.TenantRoleContributor)

	clone, err := svc.CopyAgent(ctx, "src")
	require.NoError(t, err)
	assert.Equal(t, types.AgentVisibilityPrivate, clone.Visibility,
		"copying a department agent must not inject a new row into the shared list")
	assert.Equal(t, "user-me", clone.CreatedBy)
	assert.NotEqual(t, "src", clone.ID)
	assert.Contains(t, clone.Name, "副本")
}

func TestCopyAgentCloneStripsModelOverridesForNonAdmins(t *testing.T) {
	src := departmentAgent("src", "someone-else")
	src.Config = types.CustomAgentConfig{ModelID: "m-chat", RerankModelID: "m-rerank"}
	repo := newVisibilityAgentRepo(src)
	svc := newVisibilityService(repo)
	ctx := ctxWithCaller(t, 11, "user-me", types.TenantRoleContributor)

	clone, err := svc.CopyAgent(ctx, "src")
	require.NoError(t, err)
	assert.False(t, clone.Config.HasAgentModelOverrides())
}

// ---------- 离职/调岗联动（任务157 扩展） ----------

// department 智能体是部门公共资产：creator 离职也留在原部门。
// private 智能体是个人资产：随离职移交/归档。
// 这里只断言 isSharedOrPublicAgent 的判定口径（事务内的处置逻辑由既有
// org_lifecycle 测试覆盖）。
func TestIsSharedOrPublicAgentTreatsDepartmentAsPublicAsset(t *testing.T) {
	db := openVisibilityTestDB(t)

	dept := departmentAgent("ag-dept", "user-me")
	shared, err := isSharedOrPublicAgent(db, dept)
	require.NoError(t, err)
	assert.True(t, shared, "a department agent is a workspace asset and must stay put")

	private := privateAgent("ag-priv", "user-me")
	shared, err = isSharedOrPublicAgent(db, private)
	require.NoError(t, err)
	assert.False(t, shared, "a private agent is personal property and follows its owner")

	builtin := &types.CustomAgent{ID: types.BuiltinQuickAnswerID, IsBuiltin: true, Visibility: types.AgentVisibilityPrivate}
	shared, err = isSharedOrPublicAgent(db, builtin)
	require.NoError(t, err)
	assert.True(t, shared, "built-ins are workspace fixtures")
}
