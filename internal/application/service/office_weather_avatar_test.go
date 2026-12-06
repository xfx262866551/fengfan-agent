package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubAvatarUserRepo struct {
	users map[string]*types.User
}

func (r *stubAvatarUserRepo) GetUserByID(_ context.Context, id string) (*types.User, error) {
	return r.users[id], nil
}
func (r *stubAvatarUserRepo) UpdateUser(_ context.Context, u *types.User) error {
	r.users[u.ID] = u
	return nil
}

type stubRootResolver struct{ root *types.Tenant }

func (s stubRootResolver) GetCompanyRootTenant(_ context.Context) (*types.Tenant, error) {
	return s.root, nil
}

type stubOrgNotifier struct {
	lastRoot   uint64
	lastReason string
}

func (n *stubOrgNotifier) NotifyOrgChanged(companyRootTenantID uint64, reason string) {
	n.lastRoot = companyRootTenantID
	n.lastReason = reason
}

func TestOfficeWeatherServiceCacheAndFallback(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"current_condition":[{"temp_C":"18.6","humidity":"62","precipMM":"0.0","cloudcover":"35","windspeedKmph":"12","weatherCode":"116"}]}`))
	}))
	defer srv.Close()

	svc := NewOfficeWeatherService()
	svc.wttrBaseURL = srv.URL
	svc.openMeteoURL = ""
	fixedNow := time.Date(2026, 12, 6, 14, 30, 0, 0, time.UTC)
	svc.nowFn = func() time.Time { return fixedNow }

	lat, lon := 31.24, 121.48
	snap1 := svc.GetWeather(context.Background(), &lat, &lon)
	require.False(t, snap1.Degraded)
	assert.Equal(t, 18.6, snap1.TemperatureC)
	assert.Equal(t, "clear", snap1.SceneWeather)
	assert.Equal(t, "少云", snap1.ConditionLabel)
	assert.Equal(t, "wttr", snap1.Source)
	assert.Equal(t, 1, hits)

	// 同一 0.2° 网格内命中缓存，不重复请求上游
	lat2, lon2 := 31.21, 121.44
	snap2 := svc.GetWeather(context.Background(), &lat2, &lon2)
	assert.Equal(t, 18.6, snap2.TemperatureC)
	assert.Equal(t, 1, hits)

	// 上游断网时优雅降级为季节估算，绝不抛错
	broken := NewOfficeWeatherService()
	broken.wttrBaseURL = "http://127.0.0.1:1"
	broken.openMeteoURL = "http://127.0.0.1:1"
	broken.httpClient = &http.Client{Timeout: 50 * time.Millisecond}
	fallback := broken.GetWeather(context.Background(), nil, nil)
	assert.True(t, fallback.Degraded)
	assert.Equal(t, "seasonal_estimate", fallback.Source)
	assert.NotEmpty(t, fallback.ConditionLabel)
}

func TestOfficeAvatarServiceWhitelistAndBroadcast(t *testing.T) {
	repo := &stubAvatarUserRepo{
		users: map[string]*types.User{
			"u-1": {ID: "u-1", Username: "苏视觉", IsActive: true},
		},
	}
	notifier := &stubOrgNotifier{}
	svc := NewOfficeAvatarService(repo, stubRootResolver{root: &types.Tenant{ID: 1}}, notifier)

	// 非白名单字符串必须拒绝（防路径穿越/XSS）
	_, err := svc.UpdateSelfAvatar(context.Background(), "u-1", "../evil.glb")
	require.Error(t, err)

	// 合法 Blender 手办形象通过并广播 org_changed
	got, err := svc.UpdateSelfAvatar(context.Background(), "u-1", "avatar-02-beret")
	require.NoError(t, err)
	assert.Equal(t, "avatar-02-beret", got)
	assert.Equal(t, "avatar-02-beret", repo.users["u-1"].AvatarVariant)
	assert.Equal(t, uint64(1), notifier.lastRoot)
	assert.Contains(t, notifier.lastReason, "member.avatar_updated:u-1")

	// 空字符串允许恢复为自动分配
	gotReset, err := svc.UpdateSelfAvatar(context.Background(), "u-1", "")
	require.NoError(t, err)
	assert.Equal(t, "", gotReset)
}

func TestUpdateProfileForbidsEditingOtherUserAvatar(t *testing.T) {
	svc := &tenantMemberService{}
	ctx := types.WithCaller(context.Background(), types.Caller{
		UserID:   "admin-1",
		TenantID: 1,
		Role:     types.TenantRoleOwner,
	})
	av := "avatar-03-blazer"
	_, err := svc.UpdateProfile(ctx, "emp-other", 1, types.MemberProfileUpdate{
		AvatarVariant: &av,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "仅限员工本人修改")
}
