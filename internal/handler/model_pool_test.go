package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
			_, ok := h.poolWriteTenant(c)
			assert.Equal(t, tc.want, ok)
		})
	}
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
