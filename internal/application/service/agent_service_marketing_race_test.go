package service

import (
	"context"
	"sync"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

type stubMarketingGenerator struct{}

func (stubMarketingGenerator) GenerateImage(
	_ context.Context, _ types.MarketingImageInput,
) (*types.MarketingImageResult, error) {
	return &types.MarketingImageResult{
		ImageBase64: "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==",
		MediaType:   "image/png",
		Model:       "test-model",
		Size:        "1K",
	}, nil
}

func (stubMarketingGenerator) ImageConfigured() bool { return true }

// TestAgentServiceMarketingImageLastConcurrentNoRace 验证任务 136 / 审计 #7：
//  1. NewAgentService 构造时已预初始化 marketingImageLast；
//  2. 即使单测直接构造 &agentService{} 并由多协程并发调用 registerTools，
//     lastImageCache() 也通过 sync.Once 保证线程安全、零竞态且共享同一缓存实例。
func TestAgentServiceMarketingImageLastConcurrentNoRace(t *testing.T) {
	var policy WorkspaceSandboxPolicy
	constructed := NewAgentService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		nil, policy, HostSandboxManager{}, nil, nil, nil,
		nil, nil, nil, nil, nil, nil,
	)
	impl, ok := constructed.(*agentService)
	require.True(t, ok)
	require.NotNil(t, impl.marketingImageLast, "NewAgentService must initialize marketingImageLast eagerly")

	// 直接构造 &agentService{}（未调构造函数）并发调用 registerTools 验证 sync.Once 兜底零竞态。
	rawSvc := &agentService{
		marketingImage: stubMarketingGenerator{},
	}
	const workers = 32
	var wg sync.WaitGroup
	wg.Add(workers)
	caches := make([]*tools.LastImageCache, workers)

	for i := 0; i < workers; i++ {
		idx := i
		go func() {
			defer wg.Done()
			reg := tools.NewToolRegistry()
			cfg := &types.AgentConfig{
				AllowedTools: []string{tools.ToolGenerateMarketingImage},
			}
			err := rawSvc.registerTools(context.Background(), reg, cfg, nil, nil, "sess-race")
			require.NoError(t, err)
			caches[idx] = rawSvc.lastImageCache()
		}()
	}
	wg.Wait()

	require.NotNil(t, caches[0])
	for i := 1; i < workers; i++ {
		require.Same(t, caches[0], caches[i], "all concurrent callers must share the exact same LastImageCache instance")
	}
}

// TestRegisterToolsDynamicallyTracksMarketingImagePoolAvailability 验证任务 D：
// 未配 env 且无默认 ImageGen 模型池时，即使 allowed_tools 包含 generate_marketing_image
// 也不注册；一旦通过模型服务创建出图模型自动入默认池，下一次会话无需重启即可动态注册。
func TestRegisterToolsDynamicallyTracksMarketingImagePoolAvailability(t *testing.T) {
	db := poolTestDBForService(t)
	require.NoError(t, db.AutoMigrate(&types.Model{}))

	modelRepo := repository.NewModelRepository(db)
	poolRepo := repository.NewModelPoolRepository(db)
	modelSvc := NewModelService(modelRepo, nil, nil, nil, nil, nil, poolRepo)

	marketingSvc := &marketingService{
		poolRepo:      poolRepo,
		modelRepo:     modelRepo,
		tenantService: &stubImageTenantSvc{rootID: 1},
		health:        pool.NewMemoryHealth(),
		alerter:       pool.NoopAlerter{},
	}
	agentSvc := &agentService{
		marketingImage: marketingSvc,
	}

	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))
	cfg := &types.AgentConfig{
		AllowedTools: []string{tools.ToolGenerateMarketingImage},
	}

	// 阶段 1：既无 env 也无默认出图池 → 动态隐藏工具
	regBefore := tools.NewToolRegistry()
	require.NoError(t, agentSvc.registerTools(ctx, regBefore, cfg, nil, nil, "sess-before"))
	require.False(t, toolRegistered(regBefore, tools.ToolGenerateMarketingImage),
		"generate_marketing_image must be withheld when neither env nor ImageGen pool is configured")

	// 阶段 2：在 Web UI 路径创建出图模型并自动入默认池 → 无需重启，下一次会话立即动态注册
	m := &types.Model{
		Name:   "agnes-image-2.1-flash",
		Type:   types.ModelTypeImageGen,
		Source: types.ModelSourceRemote,
		Parameters: types.ModelParameters{
			BaseURL:  "https://apihub.agnes-ai.com/v1",
			APIKey:   "sk-test-placeholder",
			Provider: "generic",
		},
	}
	require.NoError(t, modelSvc.CreateModel(ctx, m))
	require.True(t, m.IsDefault)

	regAfter := tools.NewToolRegistry()
	require.NoError(t, agentSvc.registerTools(ctx, regAfter, cfg, nil, nil, "sess-after"))
	require.True(t, toolRegistered(regAfter, tools.ToolGenerateMarketingImage),
		"generate_marketing_image must be dynamically registered once default ImageGen pool has an enabled member")
}
