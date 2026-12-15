package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type gallerySettingRepo struct {
	interfaces.SystemSettingRepository
	row    *types.SystemSetting
	writes int
}

// Avoid changing process-wide settings via the async preload bridges.
func (*gallerySettingRepo) List(context.Context) ([]*types.SystemSetting, error) {
	return nil, errors.New("no settings preload in handler test")
}

func (r *gallerySettingRepo) Get(context.Context, string) (*types.SystemSetting, error) {
	return r.row, nil
}

func (r *gallerySettingRepo) Upsert(_ context.Context, row *types.SystemSetting) error {
	r.writes++
	r.row = row
	return nil
}

func TestGalleryPolicyUpdateHTTP(t *testing.T) {
	repo := &gallerySettingRepo{}
	svc := service.NewSystemSettingService(repo, nil, nil, nil)
	h := &SystemHandler{systemSettingSvc: svc}
	gallery := &KnowledgeHandler{systemSettingSvc: svc}
	router := gin.New()
	router.PUT("/system/admin/settings/:key", h.UpdateSystemSetting)
	ctx := context.WithValue(context.Background(), types.UserIDContextKey, "system-admin")
	put := func(value any, status int) {
		t.Helper()
		body, err := json.Marshal(gin.H{"value": value})
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPut, "/system/admin/settings/gallery.policy", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req.WithContext(ctx))
		require.Equal(t, status, rec.Code, rec.Body.String())
	}
	const previous = `{"sources":{"builtin":false}}`
	put(previous, http.StatusOK)
	require.NotContains(t, gallery.resolveGalleryConfig(ctx, "kb").AttributeSources, "builtin")
	for _, value := range []any{nil, 42, "not JSON", `{"sources":{"builtin":null}}`, `{"overrides":{"bad":{}}}`} {
		put(value, http.StatusBadRequest)
		require.Equal(t, 1, repo.writes)
		raw, err := repo.row.AsString()
		require.NoError(t, err)
		require.Equal(t, previous, raw)
	}
	put("", http.StatusOK)
	require.Contains(t, gallery.resolveGalleryConfig(ctx, "kb").AttributeSources, "builtin")
	put(previous, http.StatusOK)
	require.NotContains(t, gallery.resolveGalleryConfig(ctx, "kb").AttributeSources, "builtin")
}
