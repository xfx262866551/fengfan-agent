package service

import (
	"context"
	"sync"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/tools"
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
