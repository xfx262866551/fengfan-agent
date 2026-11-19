package handler

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type stubCopyModelService struct {
	interfaces.ModelService
	sourceID    string
	displayName string
	name        string
	model       *types.Model
}

func (s *stubCopyModelService) CopyModel(
	_ context.Context, sourceID, displayName, name string,
) (*types.Model, error) {
	s.sourceID = sourceID
	s.displayName = displayName
	s.name = name
	return s.model, nil
}

func newCopyModelRouter(stub *stubCopyModelService) *gin.Engine {
	h := NewModelHandler(stub, nil)
	router := gin.New()
	router.POST("/models/:id/copy", func(c *gin.Context) {
		c.Set(types.TenantIDContextKey.String(), uint64(7))
		h.CopyModel(c)
	})
	return router
}

func postCopyModel(router *gin.Engine, payload string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/models/src/copy", bytes.NewBufferString(payload))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(context.WithValue(req.Context(), types.TenantIDContextKey, uint64(7)))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestCopyModelResponseOmitsCredentials(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &stubCopyModelService{
		model: &types.Model{
			ID:          "copy-1",
			Name:        "gpt-4o-2",
			DisplayName: "生产 GPT 副本",
			Type:        types.ModelTypeKnowledgeQA,
			Source:      types.ModelSourceRemote,
			Status:      types.ModelStatusActive,
			Parameters: types.ModelParameters{
				BaseURL: "https://api.example.com/v1",
			},
		},
	}
	rec := postCopyModel(newCopyModelRouter(stub), `{"name":"gpt-4o-2","display_name":"生产 GPT 副本"}`)

	require.Equal(t, http.StatusCreated, rec.Code)
	body := rec.Body.String()
	require.Contains(t, body, `"name":"gpt-4o-2"`)
	require.Contains(t, body, `"display_name":"生产 GPT 副本"`)
	require.Contains(t, body, `"api_key":{"configured":false}`)
	require.Equal(t, "src", stub.sourceID)
	require.Equal(t, "gpt-4o-2", stub.name)
	require.Equal(t, "生产 GPT 副本", stub.displayName)
}

// 任务85：前端只填一个名字时，display_name 省略即等于 name。
func TestCopyModelDefaultsDisplayNameToName(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &stubCopyModelService{model: &types.Model{
		ID: "copy-1", Name: "gpt-4o-2", DisplayName: "gpt-4o-2",
		Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive,
		Parameters: types.ModelParameters{BaseURL: "https://api.example.com/v1"},
	}}
	rec := postCopyModel(newCopyModelRouter(stub), `{"name":"gpt-4o-2"}`)

	require.Equal(t, http.StatusCreated, rec.Code)
	require.Equal(t, "gpt-4o-2", stub.name)
	require.Equal(t, "gpt-4o-2", stub.displayName)
}
