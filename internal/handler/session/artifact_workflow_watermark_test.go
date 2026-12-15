package session

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type workflowWatermarkSettings struct {
	interfaces.SystemSettingService
	enabled bool
}

func (s *workflowWatermarkSettings) GetBool(_ context.Context, key, env string, fallback bool) bool {
	if key == "enterprise.security_watermark_enabled" && env == "WEKNORA_SECURITY_WATERMARK_ENABLED" {
		return s.enabled
	}
	return fallback
}

func TestDownloadWorkflowArtifactWatermarkMarkdown(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	raw, err := db.DB()
	require.NoError(t, err)
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = raw.Close() })
	require.NoError(t, db.AutoMigrate(&types.DocumentWorkflow{}, &types.DocumentWorkflowVersion{}))
	svc, wiring := service.NewDocumentWorkflowServiceForContainer(
		repository.NewDocumentWorkflowRepository(db), nil, nil, nil)
	settings := &workflowWatermarkSettings{enabled: true}
	wiring.SetSystemSettings(settings)
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(42))
	author := types.WithCaller(ctx, types.Caller{TenantID: 42, UserID: "author", Role: types.TenantRoleOwner})
	admin := types.WithCaller(ctx, types.Caller{TenantID: 42, UserID: "reviewer", Role: types.TenantRoleAdmin})
	const original = "# Report\n\nApproved body."
	detail, err := svc.Create(author, types.DocumentWorkflowDraftInput{Title: "Report", Content: original})
	require.NoError(t, err)
	id := detail.Workflow.ID
	h := &Handler{
		docWorkflowGate: svc,
		sessionService: &stubSessionServiceForArtifacts{
			getSession: func(context.Context, string) (*types.Session, error) {
				return &types.Session{ID: "s", TenantID: 42}, nil
			},
		},
		messageService: &stubMessageServiceForArtifacts{
			getMessage: func(context.Context, string, string) (*types.Message, error) {
				return &types.Message{ID: "m", Artifacts: types.MessageArtifacts{{
					URL: "local://draft.md", FileName: "notice.md",
					SourcePath: "tool://submit_document_workflow/" + id + ".md",
				}}}, nil
			},
		},
	}
	router := newArtifactTestRouter(h)
	download := func(status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/sessions/s/messages/m/artifacts/0/download", nil)
		router.ServeHTTP(w, req.WithContext(author))
		require.Equal(t, status, w.Code, w.Body.String())
		if status == http.StatusOK {
			require.Contains(t, w.Header().Get("Content-Type"), "text/markdown")
		}
		return w.Body.String()
	}
	_, err = svc.Submit(author, id)
	require.NoError(t, err)
	require.NotContains(t, download(http.StatusConflict), "Approved body")
	_, err = svc.Review(admin, id, true, "")
	require.NoError(t, err)
	marked := download(http.StatusOK)
	require.Contains(t, marked, "【安全水印 · author · ")
	require.Contains(t, marked, "】\n\n"+original)
	settings.enabled = false
	require.Equal(t, original, download(http.StatusOK))
}
