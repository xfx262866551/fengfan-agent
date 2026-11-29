package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务172/A67：个人技能 HTTP 层的两件事——正常 CRUD，以及「他人 ID 与不存在
// 的 ID 必须同答 404」这条隔离红线在 HTTP 边界上同样成立。

type stubPersonalSkillService struct {
	service.PersonalSkillReader
	created   service.PersonalSkillWrite
	createErr error

	rows      []*types.PersonalSkill
	listErr   error
	got       *types.PersonalSkill
	getErr    error
	updatedID string
	updated   service.PersonalSkillWrite
	updateErr error

	setEnabledID string
	setEnabled   bool
	setErr       error

	deletedID string
	deleteErr error
}

func (s *stubPersonalSkillService) CreateSkill(
	_ context.Context, in service.PersonalSkillWrite,
) (*types.PersonalSkill, error) {
	s.created = in
	if s.createErr != nil {
		return nil, s.createErr
	}
	return &types.PersonalSkill{ID: "new-1", Name: in.Name, Enabled: true}, nil
}

func (s *stubPersonalSkillService) ListSkills(context.Context) ([]*types.PersonalSkill, error) {
	return s.rows, s.listErr
}

func (s *stubPersonalSkillService) GetSkill(_ context.Context, id string) (*types.PersonalSkill, error) {
	if s.getErr != nil {
		return nil, s.getErr
	}
	return &types.PersonalSkill{ID: id, Name: "mine", Enabled: true}, nil
}

func (s *stubPersonalSkillService) UpdateSkill(
	_ context.Context, id string, in service.PersonalSkillWrite,
) (*types.PersonalSkill, error) {
	s.updatedID = id
	s.updated = in
	if s.getErr != nil {
		return nil, s.getErr
	}
	if s.updateErr != nil {
		return nil, s.updateErr
	}
	return &types.PersonalSkill{ID: id, Name: in.Name, Enabled: true}, nil
}

func (s *stubPersonalSkillService) SetEnabled(
	_ context.Context, id string, enabled bool,
) (*types.PersonalSkill, error) {
	s.setEnabledID = id
	s.setEnabled = enabled
	if s.getErr != nil {
		return nil, s.getErr
	}
	if s.setErr != nil {
		return nil, s.setErr
	}
	return &types.PersonalSkill{ID: id, Name: "mine", Enabled: enabled}, nil
}

func (s *stubPersonalSkillService) DeleteSkill(_ context.Context, id string) error {
	s.deletedID = id
	// 与 GetSkill 同一把闸：他人 ID 走的是同一条 not-found。
	if s.getErr != nil {
		return s.getErr
	}
	return s.deleteErr
}

// werrConflict 构造一个 409 AppError，用来验证 handler 的状态码映射。
func werrConflict(msg string) error {
	return apperrors.NewConflictError(msg)
}

func errorsNewBadRequest(msg string) error {
	return apperrors.NewBadRequestError(msg)
}

func (s *stubPersonalSkillService) ParseSkillMarkdown(
	_ context.Context, raw string,
) (*service.PersonalSkillWrite, error) {
	if raw == "" {
		return nil, errorsNewBadRequest("paste a SKILL.md to import")
	}
	return &service.PersonalSkillWrite{Name: "pasted", Instructions: raw}, nil
}

func personalSkillRouter(t *testing.T, svc *stubPersonalSkillService, role types.TenantRole) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		c.Set(types.TenantIDContextKey.String(), uint64(11))
		c.Set(types.UserIDContextKey.String(), "user-a")
		ctx := types.WithCaller(c.Request.Context(), types.Caller{
			TenantID: 11, UserID: "user-a", Role: role,
		})
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	h := NewPersonalSkillHandler(svc)
	r.GET("/personal-skills", h.ListPersonalSkills)
	r.GET("/personal-skills/:id", h.GetPersonalSkill)
	r.POST("/personal-skills", h.CreatePersonalSkill)
	r.PUT("/personal-skills/:id", h.UpdatePersonalSkill)
	r.PATCH("/personal-skills/:id", h.PatchPersonalSkill)
	r.DELETE("/personal-skills/:id", h.DeletePersonalSkill)
	r.POST("/personal-skills/import", h.ImportPersonalSkillMarkdown)
	return r
}

func doPersonalSkillJSON(r *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	var reader *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestPersonalSkillHandlerCRUD(t *testing.T) {
	svc := &stubPersonalSkillService{rows: []*types.PersonalSkill{
		{ID: "a", Name: "mine", Enabled: true},
	}}
	r := personalSkillRouter(t, svc, types.TenantRoleContributor)

	rec := doPersonalSkillJSON(r, http.MethodGet, "/personal-skills", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"name":"mine"`)

	rec = doPersonalSkillJSON(r, http.MethodGet, "/personal-skills/a", nil)
	require.Equal(t, http.StatusOK, rec.Code)

	rec = doPersonalSkillJSON(r, http.MethodPost, "/personal-skills", PersonalSkillRequest{
		Name: "new-flow", Description: "d", Instructions: "i",
	})
	require.Equal(t, http.StatusCreated, rec.Code)
	assert.Equal(t, "new-flow", svc.created.Name)

	rec = doPersonalSkillJSON(r, http.MethodPut, "/personal-skills/a", PersonalSkillRequest{
		Name: "renamed", Instructions: "i2",
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "a", svc.updatedID)
	assert.Equal(t, "renamed", svc.updated.Name)

	rec = doPersonalSkillJSON(r, http.MethodPatch, "/personal-skills/a", map[string]any{"enabled": false})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "a", svc.setEnabledID)
	assert.False(t, svc.setEnabled)

	rec = doPersonalSkillJSON(r, http.MethodDelete, "/personal-skills/a", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "a", svc.deletedID)
}

// 他人 ID 与不存在的 ID 同为 404：不确认"这个 ID 存在但不属于你"。
func TestPersonalSkillHandlerHidesForeignIDAsNotFound(t *testing.T) {
	svc := &stubPersonalSkillService{getErr: service.ErrPersonalSkillNotFound}
	r := personalSkillRouter(t, svc, types.TenantRoleContributor)

	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		var body any = PersonalSkillRequest{Name: "hijack", Instructions: "x"}
		if method == http.MethodPatch {
			body = map[string]any{"enabled": true}
		}
		rec := doPersonalSkillJSON(r, method, "/personal-skills/someone-elses-id", body)
		assert.Equal(t, http.StatusNotFound, rec.Code, "%s must answer 404", method)
		assert.NotContains(t, rec.Body.String(), "belongs to",
			"the response must not hint that the row exists")
	}
}

// 与企业内置技能重名是 409，不是 400——那是冲突，不是格式错误。
func TestPersonalSkillHandlerMapsConflict(t *testing.T) {
	svc := &stubPersonalSkillService{createErr: werrConflict("personal skill name is already taken")}
	r := personalSkillRouter(t, svc, types.TenantRoleContributor)
	rec := doPersonalSkillJSON(r, http.MethodPost, "/personal-skills", PersonalSkillRequest{
		Name: "office-gongwen", Instructions: "x",
	})
	require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
}

// 单人上限是 400。
func TestPersonalSkillHandlerMapsLimit(t *testing.T) {
	svc := &stubPersonalSkillService{createErr: service.ErrPersonalSkillLimitReached}
	r := personalSkillRouter(t, svc, types.TenantRoleContributor)
	rec := doPersonalSkillJSON(r, http.MethodPost, "/personal-skills", PersonalSkillRequest{
		Name: "one-too-many", Instructions: "x",
	})
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
}

// 粘贴解析不落库，只回三个字段。
func TestPersonalSkillHandlerImportMarkdown(t *testing.T) {
	svc := &stubPersonalSkillService{}
	r := personalSkillRouter(t, svc, types.TenantRoleViewer)
	rec := doPersonalSkillJSON(r, http.MethodPost, "/personal-skills/import", map[string]string{
		"markdown": "---\nname: pasted\ndescription: d\n---\n\n正文",
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"name":"pasted"`)
}
