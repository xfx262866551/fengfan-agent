package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务83/A64⑦：PUT /models/:id 的 default-only 分支 —— 「设为默认」入口。

type stubModelDefaultService struct {
	interfaces.ModelService
	setCalls  []modelDefaultCall
	setResult *types.Model
	setErr    error
	updated   *types.Model
}

type modelDefaultCall struct {
	id         string
	defaultFor []string
	isDefault  *bool
}

func (s *stubModelDefaultService) SetModelDefault(
	_ context.Context, id string, defaultFor []string, isDefault *bool,
) (*types.Model, error) {
	s.setCalls = append(s.setCalls, modelDefaultCall{id: id, defaultFor: defaultFor, isDefault: isDefault})
	if s.setErr != nil {
		return nil, s.setErr
	}
	return s.setResult, nil
}

func (s *stubModelDefaultService) UpdateModel(_ context.Context, model *types.Model) error {
	s.updated = model
	return nil
}

func (s *stubModelDefaultService) GetModelByID(context.Context, string) (*types.Model, error) {
	return s.setResult, nil
}

type recordingAuditLog struct {
	interfaces.AuditLogService
	entries []*types.AuditLog
}

func (a *recordingAuditLog) Log(_ context.Context, entry *types.AuditLog) error {
	a.entries = append(a.entries, entry)
	return nil
}

func defaultModelRouter(svc *stubModelDefaultService, audit *recordingAuditLog) (*gin.Engine, func()) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(middleware.ErrorHandler())
	router.PUT("/api/v1/models/:id", func(c *gin.Context) {
		ctx := context.WithValue(c.Request.Context(), types.TenantIDContextKey, uint64(1))
		ctx = context.WithValue(ctx, types.UserIDContextKey, "user-9")
		ctx = context.WithValue(ctx, types.TenantRoleContextKey, types.TenantRoleAdmin)
		c.Request = c.Request.WithContext(ctx)
		NewModelHandler(svc, audit).UpdateModel(c)
	})
	return router, func() {}
}

func putDefaultBody(t *testing.T, router *gin.Engine, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/models/chat-1", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestUpdateModelDefaultOnlyCallsSetModelDefaultAndAudits(t *testing.T) {
	svc := &stubModelDefaultService{setResult: &types.Model{
		ID: "chat-1", Name: "GLM", Type: types.ModelTypeKnowledgeQA,
		IsDefault: true, DefaultFor: []string{string(types.ModelTypeKnowledgeQA)},
	}}
	audit := &recordingAuditLog{}
	router, done := defaultModelRouter(svc, audit)
	defer done()

	rec := putDefaultBody(t, router, `{"is_default":true}`)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, svc.setCalls, 1)
	assert.Equal(t, "chat-1", svc.setCalls[0].id)
	assert.Nil(t, svc.setCalls[0].defaultFor)
	require.NotNil(t, svc.setCalls[0].isDefault)
	assert.True(t, *svc.setCalls[0].isDefault)
	assert.Nil(t, svc.updated, "the default-only action must not rewrite the whole row")

	require.Len(t, audit.entries, 1)
	entry := audit.entries[0]
	assert.Equal(t, types.AuditActionModelDefaultChanged, entry.Action)
	assert.Equal(t, "user-9", entry.ActorUserID)
	assert.Equal(t, uint64(1), entry.TenantID)
	assert.Equal(t, "chat-1", entry.TargetID)
	assert.Equal(t, "model", entry.TargetType)
	var details map[string]interface{}
	require.NoError(t, json.Unmarshal([]byte(entry.Details), &details))
	assert.Equal(t, "GLM", details["model_name"])
	assert.Equal(t, true, details["is_default"])
}

func TestUpdateModelDefaultOnlyPassesDefaultFor(t *testing.T) {
	svc := &stubModelDefaultService{setResult: &types.Model{ID: "chat-1", Name: "GLM"}}
	router, done := defaultModelRouter(svc, &recordingAuditLog{})
	defer done()

	rec := putDefaultBody(t, router, `{"default_for":["KnowledgeQA","Utility"]}`)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, svc.setCalls, 1)
	assert.Equal(t, []string{"KnowledgeQA", "Utility"}, svc.setCalls[0].defaultFor)
	assert.Nil(t, svc.setCalls[0].isDefault)
}

// 负对照：CLI 的整行更新永远带 is_default:false。它不能走「设为默认」分支，
// 否则一次改名就把公司默认模型清掉。
func TestFullModelUpdateIgnoresIsDefaultFlag(t *testing.T) {
	svc := &stubModelDefaultService{setResult: &types.Model{ID: "chat-1", Name: "GLM"}}
	router, done := defaultModelRouter(svc, &recordingAuditLog{})
	defer done()

	rec := putDefaultBody(t, router, `{
		"name":"GLM", "display_name":"生产 GLM", "description":"",
		"parameters":{}, "is_default":false
	}`)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Empty(t, svc.setCalls, "full updates must not touch workspace defaults")
	require.NotNil(t, svc.updated)
	assert.Equal(t, "生产 GLM", svc.updated.DisplayName)
}

// 负对照：部门租户直调 API → 403（服务层的 requireCompanyModelWrite 拒绝）。
func TestUpdateModelDefaultOnlyPropagatesForbidden(t *testing.T) {
	svc := &stubModelDefaultService{setErr: errors.NewForbiddenError("仅公司管理员可配置模型；请联系管理员")}
	audit := &recordingAuditLog{}
	router, done := defaultModelRouter(svc, audit)
	defer done()

	rec := putDefaultBody(t, router, `{"is_default":true}`)

	assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	assert.Empty(t, audit.entries, "a rejected change must not be audited as success")
}
