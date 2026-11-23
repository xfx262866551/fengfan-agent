package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务148/A74③：出图同样纳入容灾池。
//
// 与聊天池的关键差异：出图是**一次性请求**，没有 SSE 首包，因此不存在
// 「首包后不得切换」——只要还没拿到可用图片字节就允许换通道。这条差异必须
// 被测试钉住，否则会被误以为也要守「首包后不切」约束。

func channel(id string, priority, weight int) imageChannel {
	return imageChannel{
		modelID: id, name: "chan-" + id, baseURL: "https://" + id + ".example",
		priority: priority, weight: weight, upstream: "img-model",
	}
}

func TestOrderedImageChannelsSingleChannelUnchanged(t *testing.T) {
	// 单通道（只有环境变量）时顺序必须原样返回——保证升级前后行为一致。
	svc := &marketingService{
		channels: []imageChannel{{baseURL: "https://env.example", name: "env:MARKETING_IMAGE"}},
		health:   pool.NewMemoryHealth(),
	}
	got := svc.orderedChannels(t.Context())
	require.Len(t, got, 1)
	assert.Equal(t, "https://env.example", got[0].baseURL)
}

func TestOrderedImageChannelsGroupsByPriorityThenWeight(t *testing.T) {
	svc := &marketingService{
		channels: []imageChannel{
			channel("backup", 1, 1),
			channel("primary-light", 10, 1),
			channel("primary-heavy", 10, 5),
		},
		health: pool.NewMemoryHealth(),
	}
	got := svc.orderedChannels(t.Context())
	require.Len(t, got, 3)
	assert.Equal(t, "primary-heavy", got[0].modelID, "priority 降序，同组 weight 降序")
	assert.Equal(t, "primary-light", got[1].modelID)
	assert.Equal(t, "backup", got[2].modelID, "备用通道排最后")
}

func TestOrderedImageChannelsSkipsCoolingMembers(t *testing.T) {
	health := pool.NewMemoryHealth()
	svc := &marketingService{
		channels: []imageChannel{channel("primary", 10, 1), channel("standby", 1, 1)},
		health:   health,
	}
	// 主力 429 → 短冷却
	health.RecordFailure(t.Context(), "primary", pool.OutcomeRateLimited, "429", 1,
		60*1_000_000*1_000)
	got := svc.orderedChannels(t.Context())
	require.Len(t, got, 1)
	assert.Equal(t, "standby", got[0].modelID, "冷却中的通道必须被跳过")
}

func TestOrderedImageChannelsProbesWhenAllCooling(t *testing.T) {
	health := pool.NewMemoryHealth()
	svc := &marketingService{
		channels: []imageChannel{channel("a", 10, 1), channel("b", 1, 1)},
		health:   health,
	}
	health.RecordFailure(t.Context(), "a", pool.OutcomeUnauthorized, "401", 1, 60_000_000_000)
	health.RecordFailure(t.Context(), "b", pool.OutcomeUnauthorized, "401", 1, 60_000_000_000)
	got := svc.orderedChannels(t.Context())
	require.Len(t, got, 1, "全池冷却时仍要挑一个试探，避免整段不能出图")
}

func TestClassifyImageErrorMapsCooldownClasses(t *testing.T) {
	for msg, want := range map[string]pool.Outcome{
		"image endpoint returned HTTP 429: rate limited": pool.OutcomeRateLimited,
		"image endpoint returned HTTP 503: busy":         pool.OutcomeUnavailable,
		"image endpoint returned HTTP 401: bad key":      pool.OutcomeUnauthorized,
		"image endpoint returned HTTP 402: unpaid":       pool.OutcomeUnauthorized,
		"image request failed":                           pool.OutcomeUnavailable,
	} {
		got := classifyImageError(errors.New(msg))
		assert.Equal(t, want, got, msg)
	}
	// 请求本身不合法 → 致命，换通道也没用
	invalid := errors.Join(ErrMarketingInvalid, errors.New("size too large"))
	assert.Equal(t, pool.OutcomeFatal, classifyImageError(invalid))
}

func TestImageChannelHealthKeyIsNeverAPoolID(t *testing.T) {
	// 池成员用 models.id；环境变量通道用固定前缀。两者都不得是 "pool:<id>"。
	member := channel("model-123", 10, 1)
	assert.Equal(t, "model-123", member.healthKey())

	env := imageChannel{baseURL: "https://env.example", name: "env:MARKETING_IMAGE"}
	key := env.healthKey()
	assert.NotContains(t, key, "pool:", "冷却键不得使用池标识")
	assert.Contains(t, key, "env:")
}

func TestSetImagePoolChannelsPutsPoolFirst(t *testing.T) {
	svc := &marketingService{health: pool.NewMemoryHealth()}
	env := []ImageChannel{{BaseURL: "https://env.example", Name: "env"}}
	members := []ImageChannel{
		{ModelID: "m1", Name: "chan-m1", BaseURL: "https://m1.example", Priority: 10, Weight: 1},
		{ModelID: "m2", Name: "chan-m2", BaseURL: "https://m2.example", Priority: 1, Weight: 1},
	}
	svc.SetImagePoolChannels(env, members)

	require.Len(t, svc.channels, 3)
	assert.Equal(t, "m1", svc.channels[0].modelID, "池成员优先于环境变量兜底")
	assert.Equal(t, "m2", svc.channels[1].modelID)
	assert.Equal(t, "https://env.example", svc.channels[2].baseURL, "池之后才是环境变量")

	// 池为空时退回只有环境变量（与改动前一致）
	svc2 := &marketingService{health: pool.NewMemoryHealth()}
	svc2.SetImagePoolChannels(env, nil)
	require.Len(t, svc2.channels, 1)
	assert.Equal(t, "https://env.example", svc2.channels[0].baseURL)
}

func TestClassifyImageErrorFatalAndCancel(t *testing.T) {
	assert.Equal(t, pool.OutcomeFatal, classifyImageError(context.Canceled))
	assert.Equal(t, pool.OutcomeFatal, classifyImageError(errors.New("image endpoint returned HTTP 400: bad prompt")))
	assert.Equal(t, pool.OutcomeFatal, classifyImageError(errors.New("image endpoint returned HTTP 404: missing route")))
	assert.Equal(t, pool.OutcomeFatal, classifyImageError(errors.New("image endpoint returned HTTP 422: unprocessable")))
}

type stubImageModelRepo struct {
	interfaces.ModelRepository
	byID map[string]*types.Model
}

func (r *stubImageModelRepo) GetByID(_ context.Context, _ uint64, id string) (*types.Model, error) {
	return r.byID[id], nil
}

type stubImageTenantSvc struct {
	interfaces.TenantService
	rootID uint64
}

func (s *stubImageTenantSvc) GetCompanyRootTenant(context.Context) (*types.Tenant, error) {
	return &types.Tenant{ID: s.rootID}, nil
}

type captureImageRecorder struct {
	mu   sync.Mutex
	recs []pool.UsageRecord
}

func (c *captureImageRecorder) RecordUsage(_ context.Context, r pool.UsageRecord) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.recs = append(c.recs, r)
}

func TestMarketingLiveImageGenPoolConfiguredAndFailover(t *testing.T) {
	db := poolTestDBForService(t)
	require.NoError(t, db.AutoMigrate(&types.Model{}))
	poolRepo := repository.NewModelPoolRepository(db)
	ctx := context.Background()

	// 1x1 PNG bytes
	pngB64 := base64.StdEncoding.EncodeToString([]byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a})
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"rate limited"}`))
	}))
	defer failSrv.Close()
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]string{{"b64_json": pngB64}},
		})
	}))
	defer okSrv.Close()

	require.NoError(t, db.Create(&types.Model{
		ID: "img-primary", TenantID: 1, Name: "PrimaryImg", Type: types.ModelTypeImageGen, Source: types.ModelSourceRemote,
	}).Error)
	require.NoError(t, db.Create(&types.Model{
		ID: "img-backup", TenantID: 1, Name: "BackupImg", Type: types.ModelTypeImageGen, Source: types.ModelSourceRemote,
	}).Error)

	p := &types.ModelPool{
		TenantID: 1, Name: "出图池", ModelType: types.ModelTypeImageGen,
		IsDefault: true, Strategy: types.ModelPoolStrategyPriorityWeighted,
		FailureThreshold: 1, CooldownSeconds: 60, Enabled: true,
	}
	require.NoError(t, poolRepo.Create(ctx, p))
	require.NoError(t, poolRepo.AddMember(ctx, p, &types.ModelPoolMember{
		PoolID: p.ID, ModelID: "img-primary", Priority: 10, Weight: 1, Enabled: true,
	}))
	require.NoError(t, poolRepo.AddMember(ctx, p, &types.ModelPoolMember{
		PoolID: p.ID, ModelID: "img-backup", Priority: 1, Weight: 1, Enabled: true,
	}))

	modelRepo := &stubImageModelRepo{byID: map[string]*types.Model{
		"img-primary": {
			ID: "img-primary", Name: "PrimaryImg",
			Parameters: types.ModelParameters{BaseURL: failSrv.URL, Provider: "openai", UpstreamModel: "gpt-image-1"},
		},
		"img-backup": {
			ID: "img-backup", Name: "BackupImg",
			Parameters: types.ModelParameters{BaseURL: okSrv.URL, Provider: "openai", UpstreamModel: "gpt-image-1"},
		},
	}}

	health := pool.NewMemoryHealth()
	rec := &captureImageRecorder{}
	svc := &marketingService{
		client:        http.DefaultClient,
		poolRepo:      poolRepo,
		modelRepo:     modelRepo,
		tenantService: &stubImageTenantSvc{rootID: 1},
		health:        health,
		alerter:       pool.NoopAlerter{},
		metering:      rec,
	}

	assert.True(t, svc.ImageConfigured(), "live ImageGen default pool must make ImageConfigured() true even without env")
	res, err := svc.GenerateImage(ctx, types.MarketingImageInput{Prompt: "a red sailboat"})
	require.NoError(t, err)
	assert.Equal(t, "img-backup", res.ResolvedModelID)
	assert.True(t, health.Snapshot(ctx, []string{"img-primary"})["img-primary"].Cooling,
		"shared HealthStore must reflect primary cooldown")

	rec.mu.Lock()
	defer rec.mu.Unlock()
	require.Len(t, rec.recs, 2)
	assert.Equal(t, "img-primary", rec.recs[0].MemberID)
	assert.Equal(t, p.ID, rec.recs[0].PoolID)
	assert.Equal(t, "img-backup", rec.recs[1].MemberID)
	assert.Equal(t, "img-primary", rec.recs[1].FailoverFrom)
}
