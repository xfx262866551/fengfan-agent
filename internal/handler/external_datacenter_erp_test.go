package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubERPDataSourceService struct {
	service.ExternalDataSourceService
	seedFn    func(ctx context.Context, tenantID uint64) (*types.ExternalDataSource, error)
	tablesFn  func(ctx context.Context, tenantID uint64, id string) ([]*types.ExternalDBTable, error)
	columnsFn func(ctx context.Context, tenantID uint64, id string) ([]*types.ExternalDBColumn, error)
}

func (s *stubERPDataSourceService) SeedDemoERPDataCenter(
	ctx context.Context, tenantID uint64,
) (*types.ExternalDataSource, error) {
	return s.seedFn(ctx, tenantID)
}

func (s *stubERPDataSourceService) ListTables(
	ctx context.Context, tenantID uint64, id string,
) ([]*types.ExternalDBTable, error) {
	if s.tablesFn != nil {
		return s.tablesFn(ctx, tenantID, id)
	}
	return nil, nil
}

func (s *stubERPDataSourceService) ListColumns(
	ctx context.Context, tenantID uint64, id string,
) ([]*types.ExternalDBColumn, error) {
	if s.columnsFn != nil {
		return s.columnsFn(ctx, tenantID, id)
	}
	return nil, nil
}

func callSeedERPHandler(h *ExternalDataSourceHandler, callerTenant uint64) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/seed-erp-demo", h.SeedDemoERPDataCenter)

	req := httptest.NewRequest(http.MethodPost, "/seed-erp-demo", nil)
	if callerTenant > 0 {
		ctx := types.WithCaller(req.Context(), types.Caller{
			TenantID: callerTenant,
			UserID:   "u-admin",
			Role:     types.TenantRoleAdmin,
		})
		req = req.WithContext(ctx)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestSeedDemoERPDataCenterHandler_SuccessAndStats(t *testing.T) {
	svc := &stubERPDataSourceService{
		seedFn: func(_ context.Context, tenantID uint64) (*types.ExternalDataSource, error) {
			require.Equal(t, uint64(1), tenantID)
			yes := true
			return &types.ExternalDataSource{
				ID:         "ds-erp-1",
				TenantID:   1,
				Name:       "风帆 ERP 产供销与财务数据中台（只读演练库）",
				Driver:     types.ExternalDBPostgres,
				Host:       "127.0.0.1",
				Port:       5432,
				Database:   "WeKnora",
				Username:   "erp_readonly",
				Enabled:    true,
				LastTestOK: &yes,
			}, nil
		},
		tablesFn: func(context.Context, uint64, string) ([]*types.ExternalDBTable, error) {
			return []*types.ExternalDBTable{
				{Name: "erp_inventory", Enabled: true},
				{Name: "erp_sales_orders", Enabled: true},
				{Name: "erp_purchase_orders", Enabled: true},
				{Name: "erp_ar_ap_ledger", Enabled: true},
			}, nil
		},
		columnsFn: func(context.Context, uint64, string) ([]*types.ExternalDBColumn, error) {
			return []*types.ExternalDBColumn{
				{Table: "erp_inventory", ColumnName: "material_code", BusinessName: "物料编码", Sensitive: false},
				{Table: "erp_inventory", ColumnName: "unit_cost_yuan", BusinessName: "单位采购成本(元)", Sensitive: true},
				{Table: "erp_purchase_orders", ColumnName: "contract_discount_rate", BusinessName: "合同协议折扣率", Sensitive: true},
			}, nil
		},
	}

	h := NewExternalDataSourceHandler(svc, nil)
	w := callSeedERPHandler(h, 1)
	require.Equal(t, http.StatusOK, w.Code)

	var body struct {
		Success bool `json:"success"`
		Data    struct {
			Datasource       types.ExternalDataSourceView `json:"datasource"`
			EnabledTables    int                          `json:"enabled_tables"`
			DictFields       int                          `json:"dict_fields"`
			SensitiveColumns int                          `json:"sensitive_columns"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.True(t, body.Success)
	assert.Equal(t, "ds-erp-1", body.Data.Datasource.ID)
	assert.Equal(t, 4, body.Data.EnabledTables)
	assert.Equal(t, 3, body.Data.DictFields)
	assert.Equal(t, 2, body.Data.SensitiveColumns)
}

func TestSeedDemoERPDataCenterHandler_Errors(t *testing.T) {
	// 1. 缺租户上下文 -> 401
	w := callSeedERPHandler(NewExternalDataSourceHandler(&stubERPDataSourceService{}, nil), 0)
	assert.Equal(t, http.StatusUnauthorized, w.Code)

	// 2. 部门管理员 403
	svcForbidden := &stubERPDataSourceService{
		seedFn: func(context.Context, uint64) (*types.ExternalDataSource, error) {
			return nil, apperrors.NewForbiddenError("仅公司管理员可配置外部数据源")
		},
	}
	w = callSeedERPHandler(NewExternalDataSourceHandler(svcForbidden, nil), 9)
	assert.Equal(t, http.StatusForbidden, w.Code)

	// 3. 缺环境变量 -> 400
	svcInvalid := &stubERPDataSourceService{
		seedFn: func(context.Context, uint64) (*types.ExternalDataSource, error) {
			return nil, service.ErrExternalDSInvalid
		},
	}
	w = callSeedERPHandler(NewExternalDataSourceHandler(svcInvalid, nil), 1)
	assert.Equal(t, http.StatusBadRequest, w.Code)

	// 4. 服务未实现 erpDemoSeeder -> 501
	type nonERPSvc struct {
		service.ExternalDataSourceService
	}
	w = callSeedERPHandler(NewExternalDataSourceHandler(&nonERPSvc{}, nil), 1)
	assert.Equal(t, http.StatusNotImplemented, w.Code)

	// 5. 任务137/#6：生产环境禁用演练装载（ENABLE_DEMO_SEED=false 或 GIN_MODE=release 未开启）-> 403
	t.Setenv("GIN_MODE", "release")
	t.Setenv("ENABLE_DEMO_SEED", "")
	w = callSeedERPHandler(NewExternalDataSourceHandler(&stubERPDataSourceService{}, nil), 1)
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), "ENABLE_DEMO_SEED=true")
}
