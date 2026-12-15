package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestDocumentWorkflowExportWatermarkJSON(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	raw, err := db.DB()
	require.NoError(t, err)
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = raw.Close() })
	require.NoError(t, db.AutoMigrate(&types.DocumentWorkflow{}, &types.DocumentWorkflowVersion{}))
	svc, wiring := service.NewDocumentWorkflowServiceForContainer(
		repository.NewDocumentWorkflowRepository(db), nil, nil, nil)
	settings := &stubWatermarkSettings{enabled: true}
	wiring.SetSystemSettings(settings)
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(42))
	author := types.WithCaller(ctx, types.Caller{TenantID: 42, UserID: "author", Role: types.TenantRoleOwner})
	admin := types.WithCaller(ctx, types.Caller{TenantID: 42, UserID: "reviewer", Role: types.TenantRoleAdmin})
	admin = context.WithValue(admin, types.UserContextKey, &types.User{ID: "reviewer", Username: "李明"})
	const original = "# 通知\n\n下周一开会。"
	detail, err := svc.Create(author, types.DocumentWorkflowDraftInput{
		Title: "通知", DocType: "gongwen", Content: original,
	})
	require.NoError(t, err)
	id := detail.Workflow.ID
	router := gin.New()
	router.GET("/document-workflows/:wf_id/export", NewDocumentWorkflowHandler(svc).Export)
	export := func(caller context.Context, status int) map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/document-workflows/"+id+"/export", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req.WithContext(caller))
		require.Equal(t, status, w.Code, w.Body.String())
		require.Contains(t, w.Header().Get("Content-Type"), "application/json")
		if status != http.StatusOK {
			require.NotContains(t, w.Body.String(), original)
			require.NotContains(t, w.Body.String(), "watermark")
			return nil
		}
		var resp struct{ Data map[string]any }
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		return resp.Data
	}

	export(admin, http.StatusConflict)
	_, err = svc.Submit(author, id)
	require.NoError(t, err)
	export(admin, http.StatusConflict)
	_, err = svc.Review(admin, id, true, "")
	require.NoError(t, err)
	require.Contains(t, export(author, http.StatusOK)["watermark"], "author")
	_, err = svc.Publish(author, id)
	require.NoError(t, err)
	data := export(admin, http.StatusOK)
	require.Regexp(t, "^【安全水印 · 李明 · [0-9T:Z-]+】$", data["watermark"])
	require.Equal(t, data["watermark"].(string)+"\n\n"+original, data["content"])

	settings.enabled = false
	plain := export(admin, http.StatusOK)
	require.NotContains(t, plain, "watermark")
	require.Equal(t, original, plain["content"])
	var snapshot types.DocumentWorkflowVersion
	require.NoError(t, db.First(&snapshot, "workflow_id = ?", id).Error)
	require.Equal(t, original, snapshot.Content)

	_, err = svc.SaveDraft(author, id, types.DocumentWorkflowDraftInput{Content: "新草稿"})
	require.NoError(t, err)
	export(admin, http.StatusConflict)
}
