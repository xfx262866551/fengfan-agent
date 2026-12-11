package service

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type stubOrgTenantTree struct {
	tenants map[uint64]*types.Tenant
	errOnID map[uint64]error
}

func (s *stubOrgTenantTree) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	if s.errOnID != nil {
		if err := s.errOnID[id]; err != nil {
			return nil, err
		}
	}
	return s.tenants[id], nil
}

func (s *stubOrgTenantTree) ListChildTenants(_ context.Context, parentID uint64) ([]*types.Tenant, error) {
	var out []*types.Tenant
	for _, t := range s.tenants {
		if t.ParentID != nil && *t.ParentID == parentID {
			out = append(out, t)
		}
	}
	return out, nil
}

func TestOrgHierarchyResolver_MultiLevelAndCycleProtection(t *testing.T) {
	p1 := uint64(1)
	p10 := uint64(10)
	p20 := uint64(20)
	// Cycle nodes: 91 -> 92 -> 91
	c91 := uint64(91)
	c92 := uint64(92)
	tree := &stubOrgTenantTree{tenants: map[uint64]*types.Tenant{
		1:  {ID: 1, Name: "Company"},
		10: {ID: 10, Name: "R&D", ParentID: &p1},
		20: {ID: 20, Name: "AI Platform", ParentID: &p10},
		30: {ID: 30, Name: "RAG Team", ParentID: &p20},
		91: {ID: 91, Name: "CycleA", ParentID: &c92},
		92: {ID: 92, Name: "CycleB", ParentID: &c91},
	}}

	r := NewOrgHierarchyResolver(tree)

	// Depth-3 sub-department resolves all the way to company root 1.
	rootID, deptID, chain, err := r.ResolveRootAndDepartment(context.Background(), 30)
	require.NoError(t, err)
	assert.Equal(t, uint64(1), rootID)
	assert.Equal(t, uint64(30), deptID)
	assert.Equal(t, []uint64{30, 20, 10, 1}, chain)

	// Recursive descendant company tenant IDs include ALL nested sub-departments (not just 1-hop).
	ids, err := r.ResolveCompanyTenantIDs(context.Background(), 1)
	require.NoError(t, err)
	assert.ElementsMatch(t, []uint64{1, 10, 20, 30}, ids)

	// Cycle protection terminates cleanly with chain[len-1] == rootID (never looping back to 91).
	cRoot, cDept, cChain, err := r.ResolveRootAndDepartment(context.Background(), 91)
	require.NoError(t, err)
	assert.Equal(t, uint64(92), cRoot)
	assert.Equal(t, uint64(91), cDept)
	assert.Equal(t, []uint64{91, 92}, cChain)

	// Zero ParentID (&0) must treat tenant as its own root, never returning rootID=0.
	zeroParent := uint64(0)
	tree.tenants[77] = &types.Tenant{ID: 77, Name: "ZeroParent", ParentID: &zeroParent}
	zRoot, zDept, zChain, err := r.ResolveRootAndDepartment(context.Background(), 77)
	require.NoError(t, err)
	assert.Equal(t, uint64(77), zRoot)
	assert.Equal(t, uint64(0), zDept)
	assert.Equal(t, []uint64{77}, zChain)

	// Mid-level department invalidation (dept 10) must evict BOTH company groupCache[1] AND sub-dept scopeCache[30].
	p99 := uint64(30)
	tree.tenants[40] = &types.Tenant{ID: 40, Name: "New SubTeam", ParentID: &p99}
	r.InvalidateTenant(10)
	ids2, err := r.ResolveCompanyTenantIDs(context.Background(), 1)
	require.NoError(t, err)
	assert.ElementsMatch(t, []uint64{1, 10, 20, 30, 40}, ids2)

	// Transient DB error mid-walk must return error and NOT cache partial result.
	tree.errOnID = map[uint64]error{10: apperrors.NewInternalServerError("db hiccup")}
	r.InvalidateAll()
	_, _, _, walkErr := r.ResolveRootAndDepartment(context.Background(), 30)
	require.Error(t, walkErr)
	tree.errOnID = nil
	recoveredRoot, _, _, recErr := r.ResolveRootAndDepartment(context.Background(), 30)
	require.NoError(t, recErr)
	assert.Equal(t, uint64(1), recoveredRoot)
}

func TestModelGateway_PreFlightBlockDowngradeAndDirectPinning(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:p2_model_gateway?mode=memory&cache=shared"), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	require.NoError(t, db.AutoMigrate(
		&types.Tenant{},
		&types.BudgetQuota{},
		&types.BudgetAlertEvent{},
		&types.LLMUsage{},
	))

	now := time.Now().UTC()
	rootID := uint64(1)
	dept1 := uint64(10)
	dept2 := uint64(20)
	require.NoError(t, db.Create(&types.Tenant{ID: 1, Name: "总部", Status: types.DepartmentStatusActive}).Error)
	require.NoError(t, db.Create(&types.Tenant{
		ID: 10, Name: "研发部", ParentID: &rootID, Status: types.DepartmentStatusActive,
	}).Error)
	require.NoError(t, db.Create(&types.Tenant{
		ID: 20, Name: "AI子组", ParentID: &dept1, Status: types.DepartmentStatusActive,
	}).Error)
	require.NoError(t, db.Create(&types.BudgetQuota{
		ID:                "q-comp-block",
		RootTenantID:      1,
		ScopeType:         string(types.BudgetScopeCompany),
		ScopeID:           "1",
		MonthlyTokenLimit: 1000,
		OverLimitAction:   string(types.BudgetActionBlock),
		Enabled:           true,
		CreatedByUserID:   "admin",
		CreatedAt:         now,
		UpdatedAt:         now,
	}).Error)
	// Usage incurred in depth-2 sub-department (tenant 20) must count toward company root (tenant 1) budget!
	require.NoError(t, db.Create(&types.LLMUsage{
		ID:          "u-subdept-1",
		TenantID:    dept2,
		UserID:      "emp-sub",
		ModelID:     "m-chat",
		ModelType:   string(types.ModelTypeKnowledgeQA),
		Scene:       types.SceneChatRAG,
		InputTokens: 1200,
		CreatedAt:   now,
	}).Error)

	budgetSvc := NewBudgetQuotaService(
		repository.NewBudgetQuotaRepository(db),
		repository.NewTenantRepository(db),
		nil, nil, nil, nil, nil,
	)
	t.Cleanup(func() { _ = budgetSvc.Close() })

	gw := NewModelGateway(budgetSvc, nil)

	// 1) Interactive caller in depth-2 sub-department is blocked with HTTP 429 by
	// unified ModelGateway + OrgHierarchyResolver.
	callerCtx := types.WithCaller(context.Background(), types.Caller{TenantID: dept2, UserID: "emp-sub"})
	_, _, err = gw.PreFlight(callerCtx, ModelAccessRequest{
		ModelType:            types.ModelTypeKnowledgeQA,
		ModelID:              "m-chat",
		AllowDowngrade:       true,
		RespectDirectPinning: true,
	})
	var appErr *apperrors.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, 429, appErr.HTTPCode)

	// 2) DirectModelPinning bypasses evaluation when RespectDirectPinning=true.
	pinnedCtx := types.WithDirectModelPinning(callerCtx)
	_, pinDec, pinErr := gw.PreFlight(pinnedCtx, ModelAccessRequest{
		ModelType:            types.ModelTypeKnowledgeQA,
		ModelID:              "m-chat",
		AllowDowngrade:       true,
		RespectDirectPinning: true,
	})
	require.NoError(t, pinErr)
	assert.Equal(t, "m-chat", pinDec.EffectiveModelID)

	// 3) Existing downgrade decision in ctx rewrites model ID to pool:<id>.
	downgradeCtx := types.WithBudgetDecision(callerCtx, &types.BudgetDecision{
		Action:          types.BudgetActionDowngradePool,
		DowngradePoolID: "pool-lite",
	})
	_, dgDec, dgErr := gw.PreFlight(downgradeCtx, ModelAccessRequest{
		ModelType:      types.ModelTypeKnowledgeQA,
		ModelID:        "m-heavy",
		AllowDowngrade: true,
	})
	require.NoError(t, dgErr)
	assert.Equal(t, types.PoolRefPrefix+"pool-lite", dgDec.EffectiveModelID)

	// 4) EnhancePrompt enforces ModelGateway pre-flight and preserves HTTP 429 (never swallows to 400).
	mkt := newMarketingService(nil, nil, nil)
	mkt.SetModelGateway(gw)
	_, enhErr := mkt.EnhancePrompt(callerCtx, types.MarketingPromptInput{
		Brief:   "企业知识库产品发布海报",
		Channel: "poster",
	})
	var enhAppErr *apperrors.AppError
	require.ErrorAs(t, enhErr, &enhAppErr)
	assert.Equal(t, 429, enhAppErr.HTTPCode)

	// 5) SetModelGateway(nil) cleanly detaches governance without falling back to stale s.budget.
	mkt.SetModelGateway(nil)
	assert.Nil(t, mkt.getModelGateway())
}
