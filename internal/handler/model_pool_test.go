package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// 任务148/A74：池管理接口的鉴权与错误映射。
//
// 两个必须有牙的点：
//  1. 非公司管理员不能建池/加成员（否则部门可以自组模型路径）；
//  2. Embedding 同款同维失败必须是 400（配置错误），不是 500。

func poolCallerContext(t *testing.T, tenant *types.Tenant, role types.TenantRole) *gin.Context {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	ctx := types.WithCaller(c.Request.Context(), types.Caller{
		TenantID: tenant.ID, UserID: "user-1", Role: role,
	})
	// 租户信息必须同时落到 request context（handler 读的是这个面）。
	// 真实链路里由 auth 中间件注入这两个键，测试照做。
	ctx = context.WithValue(ctx, types.TenantIDContextKey, tenant.ID)
	ctx = context.WithValue(ctx, types.TenantInfoContextKey, tenant)
	ctx = context.WithValue(ctx, types.TenantRoleContextKey, role)
	c.Request = c.Request.WithContext(ctx)
	c.Set(types.TenantIDContextKey.String(), tenant.ID)
	c.Set(types.TenantInfoContextKey.String(), tenant)
	return c
}

func TestPoolWriteRequiresCompanyAdmin(t *testing.T) {
	h := &ModelPoolHandler{}

	for _, tc := range []struct {
		name   string
		tenant *types.Tenant
		role   types.TenantRole
		want   bool
	}{
		{"公司根租户 owner", &types.Tenant{ID: 1}, types.TenantRoleOwner, true},
		{"公司根租户 admin", &types.Tenant{ID: 1}, types.TenantRoleAdmin, true},
		{"公司根租户 viewer", &types.Tenant{ID: 1}, types.TenantRoleViewer, false},
		{"部门 admin", &types.Tenant{ID: 11, ParentID: func() *uint64 { v := uint64(1); return &v }()},
			types.TenantRoleAdmin, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := poolCallerContext(t, tc.tenant, tc.role)
			// 把租户信息塞进 context（真实链路里由中间件注入）。
			_, ok := h.poolCompanyTenant(c)
			assert.Equal(t, tc.want, ok)
		})
	}

	t.Run("系统管理员可操作且非公司管理员读取也返回403", func(t *testing.T) {
		db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
		require.NoError(t, err)
		require.NoError(t, db.AutoMigrate(&types.Model{}, &types.ModelPool{}, &types.ModelPoolMember{}))
		repo := repository.NewModelPoolRepository(db)
		health := pool.NewMemoryHealth()
		ph := NewModelPoolHandler(repo, nil, health, nil, nil)

		deptTenant := &types.Tenant{ID: 11, ParentID: func() *uint64 { v := uint64(1); return &v }()}
		for _, fn := range []func(*gin.Context){ph.ListPools, ph.Members, ph.Health, ph.UpdatePool, ph.UpdateMember} {
			c := poolCallerContext(t, deptTenant, types.TenantRoleAdmin)
			fn(c)
			require.NotEmpty(t, c.Errors)
			appErr, isApp := apperrors.IsAppError(c.Errors.Last().Err)
			require.True(t, isApp)
			assert.Equal(t, apperrors.ErrForbidden, appErr.Code)
		}

		// SystemAdmin passes even under department tenant context.
		sysCtx := poolCallerContext(t, deptTenant, types.TenantRoleViewer)
		sysCtx.Request = sysCtx.Request.WithContext(
			context.WithValue(sysCtx.Request.Context(), types.SystemAdminContextKey, true),
		)
		_, ok := ph.poolCompanyTenant(sysCtx)
		assert.True(t, ok)

		// Root Admin can UpdatePool / UpdateMember and ClearCooldown checks member ownership.
		rootTenant := &types.Tenant{ID: 1}
		p := &types.ModelPool{
			TenantID: 1, Name: "p1", ModelType: types.ModelTypeKnowledgeQA,
			Strategy: types.ModelPoolStrategyPriorityWeighted, FailureThreshold: 2, CooldownSeconds: 60, Enabled: true,
		}
		require.NoError(t, repo.Create(context.Background(), p))
		require.NoError(t, db.Create(&types.Model{ID: "m1", TenantID: 1, Name: "M1", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote}).Error)
		mem := &types.ModelPoolMember{PoolID: p.ID, ModelID: "m1", Priority: 10, Weight: 1, Enabled: true}
		require.NoError(t, repo.AddMember(context.Background(), p, mem))

		// UpdatePool
		gin.SetMode(gin.TestMode)
		updW := httptest.NewRecorder()
		updC, _ := gin.CreateTestContext(updW)
		body, _ := json.Marshal(map[string]any{"name": "p1-renamed", "is_default": true, "default_for": "chat"})
		updC.Request = httptest.NewRequest(http.MethodPatch, "/"+p.ID, bytes.NewReader(body))
		updC.Request.Header.Set("Content-Type", "application/json")
		updC.Params = gin.Params{{Key: "id", Value: p.ID}}
		baseC := poolCallerContext(t, rootTenant, types.TenantRoleAdmin)
		updC.Request = updC.Request.WithContext(baseC.Request.Context())
		ph.UpdatePool(updC)
		assert.Equal(t, http.StatusOK, updW.Code)
		updatedPool, err := repo.Get(context.Background(), 1, p.ID)
		require.NoError(t, err)
		assert.Equal(t, "p1-renamed", updatedPool.Name)
		assert.True(t, updatedPool.IsDefault)
		assert.Equal(t, "chat", updatedPool.DefaultFor)

		// UpdateMember
		memW := httptest.NewRecorder()
		memC, _ := gin.CreateTestContext(memW)
		memBody, _ := json.Marshal(map[string]any{"priority": 5, "weight": 3, "enabled": false})
		memC.Request = httptest.NewRequest(http.MethodPatch, "/"+p.ID+"/members/"+mem.ID, bytes.NewReader(memBody))
		memC.Request.Header.Set("Content-Type", "application/json")
		memC.Request = memC.Request.WithContext(baseC.Request.Context())
		memC.Params = gin.Params{{Key: "id", Value: p.ID}, {Key: "member_id", Value: mem.ID}}
		ph.UpdateMember(memC)
		assert.Equal(t, http.StatusOK, memW.Code)
		gotMem, err := repo.GetMember(context.Background(), p.ID, mem.ID)
		require.NoError(t, err)
		assert.Equal(t, 5, gotMem.Priority)
		assert.Equal(t, 3, gotMem.Weight)
		assert.False(t, gotMem.Enabled)

		// ClearCooldown with foreign model_id -> 404; valid member -> 200 & clears.
		health.RecordFailure(context.Background(), "m1", pool.OutcomeRateLimited, "429", 1, time.Minute)
		health.RecordFailure(context.Background(), "foreign-model", pool.OutcomeRateLimited, "429", 1, time.Minute)

		badClrW := httptest.NewRecorder()
		badClrC, _ := gin.CreateTestContext(badClrW)
		badClrC.Request = httptest.NewRequest(http.MethodPost, "/", nil)
		badClrC.Request = badClrC.Request.WithContext(baseC.Request.Context())
		badClrC.Params = gin.Params{{Key: "id", Value: p.ID}, {Key: "model_id", Value: "foreign-model"}}
		ph.ClearCooldown(badClrC)
		require.NotEmpty(t, badClrC.Errors)
		appErr, _ := apperrors.IsAppError(badClrC.Errors.Last().Err)
		assert.Equal(t, apperrors.ErrNotFound, appErr.Code)
		assert.True(t, health.Snapshot(context.Background(), []string{"foreign-model"})["foreign-model"].Cooling)

		okClrW := httptest.NewRecorder()
		okClrC, _ := gin.CreateTestContext(okClrW)
		okClrC.Request = httptest.NewRequest(http.MethodPost, "/", nil)
		okClrC.Request = okClrC.Request.WithContext(baseC.Request.Context())
		okClrC.Params = gin.Params{{Key: "id", Value: p.ID}, {Key: "model_id", Value: "m1"}}
		ph.ClearCooldown(okClrC)
		assert.Equal(t, http.StatusOK, okClrW.Code)
		assert.False(t, health.Snapshot(context.Background(), []string{"m1"})["m1"].Cooling)

		// Another company root tenant deleting p.ID must get 404 and leave p + mem intact.
		otherRootC := poolCallerContext(t, &types.Tenant{ID: 2}, types.TenantRoleAdmin)
		delW := httptest.NewRecorder()
		delC, _ := gin.CreateTestContext(delW)
		delC.Request = httptest.NewRequest(http.MethodDelete, "/"+p.ID, nil)
		delC.Request = delC.Request.WithContext(otherRootC.Request.Context())
		delC.Params = gin.Params{{Key: "id", Value: p.ID}}
		ph.DeletePool(delC)
		require.NotEmpty(t, delC.Errors)
		delAppErr, _ := apperrors.IsAppError(delC.Errors.Last().Err)
		assert.Equal(t, apperrors.ErrNotFound, delAppErr.Code)
		remMembers, err := repo.Members(context.Background(), p.ID)
		require.NoError(t, err)
		assert.Len(t, remMembers, 1)
	})
}

func TestMapPoolErrorProducesBadRequestForConfigurationMistakes(t *testing.T) {
	for _, inner := range []error{
		repository.ErrModelPoolEmbeddingModelMismatch,
		repository.ErrModelPoolEmbeddingDimensionMismatch,
		repository.ErrModelPoolTypeMismatch,
		repository.ErrModelPoolMemberNotFound,
		repository.ErrModelPoolInvalid,
	} {
		mapped := mapPoolError(inner)
		appErr, ok := apperrors.IsAppError(mapped)
		require.True(t, ok, "必须映射成 AppError，got %T", mapped)
		assert.Equal(t, apperrors.ErrBadRequest, appErr.Code,
			"%v 是配置错误，必须是 400", inner)
	}
}

func TestMapPoolErrorKeepsUnknownAsServerError(t *testing.T) {
	mapped := mapPoolError(errors.New("db connection lost"))
	appErr, ok := apperrors.IsAppError(mapped)
	require.True(t, ok)
	assert.NotEqual(t, apperrors.ErrBadRequest, appErr.Code, "未知错误不应伪装成用户错误")
}

func TestValidPoolModelTypeCoversImageGen(t *testing.T) {
	for _, mt := range []types.ModelType{
		types.ModelTypeKnowledgeQA, types.ModelTypeEmbedding, types.ModelTypeRerank,
		types.ModelTypeVLLM, types.ModelTypeASR, types.ModelTypeImageGen,
	} {
		assert.True(t, validPoolModelType(mt), "%s 应可建池", mt)
	}
	assert.False(t, validPoolModelType("Bogus"))
}

type poolModelLookup struct {
	interfaces.ModelRepository
	loaded []string
}

func (r *poolModelLookup) GetByID(_ context.Context, tenantID uint64, id string) (*types.Model, error) {
	r.loaded = append(r.loaded, id)
	return &types.Model{
		ID: id, TenantID: tenantID, Name: id, Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceLocal,
	}, nil
}

func TestDefaultPoolMemberToggle(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, db.AutoMigrate(&types.Model{}, &types.ModelPool{}, &types.ModelPoolMember{}))
	repo := repository.NewModelPoolRepository(db)
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))
	p := &types.ModelPool{TenantID: 1, Name: "default", ModelType: types.ModelTypeKnowledgeQA, Enabled: true, IsDefault: true}
	require.NoError(t, repo.Create(ctx, p))
	models := &poolModelLookup{}
	svc := service.NewModelServiceWithHealth(models, nil, nil, nil, nil, nil, nil, nil, nil, repo)
	_, err = svc.GetChatModel(ctx, "primary")
	require.ErrorIs(t, err, service.ErrModelPoolNotFound)
	var primary *types.ModelPoolMember
	for id, priority := range map[string]int{"primary": 10, "backup": 1} {
		model, err := models.GetByID(ctx, 1, id)
		require.NoError(t, err)
		require.NoError(t, db.Create(model).Error)
		m := &types.ModelPoolMember{PoolID: p.ID, ModelID: id, Priority: priority, Weight: 1, Enabled: true}
		require.NoError(t, repo.AddMember(ctx, p, m))
		if id == "primary" {
			primary = m
		}
	}
	h := NewModelPoolHandler(repo, nil, pool.NewMemoryHealth(), nil, nil)
	for _, enabled := range []bool{false, true} {
		c := poolCallerContext(t, &types.Tenant{ID: 1}, types.TenantRoleAdmin)
		body, err := json.Marshal(map[string]bool{"enabled": enabled})
		require.NoError(t, err)
		c.Request = httptest.NewRequest(http.MethodPatch, "/", bytes.NewReader(body)).WithContext(c.Request.Context())
		c.Params = gin.Params{{Key: "id", Value: p.ID}, {Key: "member_id", Value: primary.ID}}
		h.UpdateMember(c)
		require.Empty(t, c.Errors)
		models.loaded = nil
		pooled, err := svc.GetChatModel(ctx, "primary")
		require.NoError(t, err)
		require.Equal(t, types.PoolRefPrefix+p.ID, pooled.GetModelID())
		want := []string{"backup"}
		if enabled {
			want = append(want, "primary")
		}
		require.ElementsMatch(t, want, models.loaded)
	}
}
