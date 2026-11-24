package service

import (
	"context"
	"testing"
	"time"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestSessionApplyBudgetGuardAndModelFallback(t *testing.T) {
	svc, store, _, _, _ := newTestBudgetQuotaSvc()
	ctx := context.Background()
	adminCaller := types.Caller{TenantID: 1, UserID: "admin"}
	lisiCaller := types.Caller{TenantID: 11, UserID: "lisi"}

	q, err := svc.Create(ctx, adminCaller, BudgetQuotaCreateInput{
		ScopeType: "department", DepartmentTenantID: 11,
		MonthlyTokenLimit: 1000, OverLimitAction: "downgrade_pool", DowngradePoolID: "pool-lite",
	})
	require.NoError(t, err)
	store.usages = append(store.usages, &types.LLMUsage{
		ID: "u-over", TenantID: 11, UserID: "lisi", InputTokens: 1200,
		CreatedAt: time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC),
	})

	sess := &sessionService{budgetService: svc}
	reqCtx := types.WithCaller(context.Background(), lisiCaller)

	// 1) downgrade_pool：modelID 切换为 pool:<id>，同时保持原 modelTenantID=11 不被改写
	outCtx, outModelID, outTenantID, err := sess.applyBudgetGuard(reqCtx, "m-primary", 11)
	require.NoError(t, err)
	require.Equal(t, "pool:pool-lite", outModelID)
	require.Equal(t, uint64(11), outTenantID)
	require.NotNil(t, types.BudgetDecisionFromContext(outCtx))

	// 2) block：sessionService 与 GetChatModel 兜底均拦截返 429
	actBlock := string(types.BudgetActionBlock)
	_, err = svc.Update(ctx, adminCaller, q.ID, BudgetQuotaUpdateInput{OverLimitAction: &actBlock})
	require.NoError(t, err)

	_, _, _, err = sess.applyBudgetGuard(reqCtx, "m-primary", 11)
	var appErr *apperrors.AppError
	require.ErrorAs(t, err, &appErr)
	require.Equal(t, 429, appErr.HTTPCode)

	ms := &modelService{budgetService: svc}
	_, err = ms.GetChatModel(reqCtx, "m-primary")
	require.ErrorAs(t, err, &appErr)
	require.Equal(t, 429, appErr.HTTPCode)
}
