package types

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务148/A74①（设计 §4.2① / 风险 R9）：同一上游模型的多家渠道必须能共存，
// 且发给厂商的是真实上游模型名。
//
// 背景：000157 迁移强制 (tenant_id, type, lower(name)) 唯一。若不改名，两家
// deepseek-chat 渠道写不进去；若改名成 "deepseek-chat-火山"，直接把它当上游
// 模型名发出去会被厂商 404，且能力目录也匹配不到。
//
// 解法：name 作渠道名（唯一索引照旧生效），parameters.upstream_model 存真实
// 型号，EffectiveUpstreamModel() 统一取值。

func upstreamChannel(name, upstream string) *Model {
	return &Model{
		ID:     "id-" + name,
		Name:   name,
		Type:   ModelTypeKnowledgeQA,
		Source: ModelSourceRemote,
		Parameters: ModelParameters{
			Provider:      "openai",
			UpstreamModel: upstream,
		},
	}
}

func TestEffectiveUpstreamModelPrefersExplicitValue(t *testing.T) {
	m := upstreamChannel("deepseek-chat-火山", "deepseek-chat")
	assert.Equal(t, "deepseek-chat", m.EffectiveUpstreamModel(),
		"显式 upstream_model 必须优先于渠道名")
}

func TestEffectiveUpstreamModelFallsBackToName(t *testing.T) {
	// 老记录（本任务之前创建）没有 upstream_model，必须 100% 兼容。
	m := &Model{ID: "legacy", Name: "glm-5.3-flash", Type: ModelTypeKnowledgeQA}
	assert.Equal(t, "glm-5.3-flash", m.EffectiveUpstreamModel())
}

func TestEffectiveUpstreamModelNilAndBlank(t *testing.T) {
	var m *Model
	assert.Equal(t, "", m.EffectiveUpstreamModel(), "nil model 不 panic")

	blank := &Model{Name: "real-model", Parameters: ModelParameters{UpstreamModel: "   "}}
	assert.Equal(t, "real-model", blank.EffectiveUpstreamModel(), "纯空白视为未设置")

	spaced := &Model{Name: "channel", Parameters: ModelParameters{UpstreamModel: "  deepseek-chat  "}}
	assert.Equal(t, "deepseek-chat", spaced.EffectiveUpstreamModel(), "两端空白要去掉")
}

// TestSameUpstreamModelChannelsCoexist 钉住「渠道名唯一、上游名相同」这个组合：
// 三条渠道的 name 互不相同（满足 000157 索引），而 EffectiveUpstreamModel 一致
// （发给厂商同一个模型）。这正是任务 84 唯一索引与任务 148 多供应商共存的前提。
func TestSameUpstreamModelChannelsCoexist(t *testing.T) {
	channels := []*Model{
		upstreamChannel("deepseek-chat-火山", "deepseek-chat"),
		upstreamChannel("deepseek-chat-百炼", "deepseek-chat"),
		upstreamChannel("deepseek-chat-硅基", "deepseek-chat"),
	}

	names := map[string]struct{}{}
	for _, m := range channels {
		require.NotContains(t, names, m.Name, "渠道名必须互不相同，才能通过 (tenant_id,type,lower(name)) 唯一索引")
		names[m.Name] = struct{}{}
		assert.Equal(t, "deepseek-chat", m.EffectiveUpstreamModel(),
			"三条渠道发给厂商的必须是同一个真实模型名")
	}
}

// TestEmbeddingChannelsShareUpstreamButKeepChannelNames 覆盖 bge-m3 多把 Key 场景：
// 同供应商多 Key 并行扩并发时，渠道名带 Key 后缀，上游名保持 BAAI/bge-m3。
func TestEmbeddingChannelsShareUpstreamButKeepChannelNames(t *testing.T) {
	mk := func(name string, dim int) *Model {
		return &Model{
			ID: "id-" + name, Name: name, Type: ModelTypeEmbedding, Source: ModelSourceRemote,
			Parameters: ModelParameters{
				Provider:      "openai",
				UpstreamModel: "BAAI/bge-m3",
				EmbeddingParameters: EmbeddingParameters{
					Dimension: dim,
				},
			},
		}
	}
	a, b := mk("bge-m3-硅基-Key1", 1024), mk("bge-m3-硅基-Key2", 1024)
	assert.NotEqual(t, a.Name, b.Name)
	assert.Equal(t, a.EffectiveUpstreamModel(), b.EffectiveUpstreamModel())
	assert.Equal(t, 1024, a.Parameters.EmbeddingParameters.Dimension)

	// 不同维度则不能被当成同款（池校验会拒绝）
	c := mk("bge-m3-其他-Key3", 768)
	assert.NotEqual(t, a.Parameters.EmbeddingParameters.Dimension, c.Parameters.EmbeddingParameters.Dimension)
}

// TestUpstreamModelJSONRoundTrip 确认字段真的落在 parameters JSON 里
// （老客户端忽略未知键，新客户端能读回来）。
func TestUpstreamModelJSONRoundTrip(t *testing.T) {
	raw := []byte(`{"provider":"openai","upstream_model":"deepseek-chat"}`)
	var params ModelParameters
	require.NoError(t, json.Unmarshal(raw, &params))
	assert.Equal(t, "deepseek-chat", params.UpstreamModel)

	m := &Model{Name: "deepseek-chat-火山", Parameters: params}
	assert.Equal(t, "deepseek-chat", m.EffectiveUpstreamModel())

	// 不带该键的旧载荷解析后为空，回退到 name。
	var legacy ModelParameters
	require.NoError(t, json.Unmarshal([]byte(`{"provider":"zhipu"}`), &legacy))
	assert.Empty(t, legacy.UpstreamModel)
	assert.Equal(t, "glm-4", (&Model{Name: "glm-4", Parameters: legacy}).EffectiveUpstreamModel())
}

// TestPoolRefHelpers 覆盖 pool:<id> 这一路由标记的解析。
func TestPoolRefHelpers(t *testing.T) {
	assert.True(t, IsPoolRef("pool:abc"))
	assert.False(t, IsPoolRef("pool:"), "空 id 不算池引用")
	assert.False(t, IsPoolRef("abc"))
	assert.False(t, IsPoolRef(""))
	assert.Equal(t, "abc", PoolIDFromRef("pool:abc"))
	assert.Equal(t, "", PoolIDFromRef("abc"))
	assert.Equal(t, "pool:", PoolRefPrefix)
}

// TestModelTypeImageGenIsValid 确认画图类型被类型白名单接受（任务148 扩展）。
func TestModelTypeImageGenIsValid(t *testing.T) {
	assert.Equal(t, ModelType("ImageGen"), ModelTypeImageGen)
	_, ok := validBuiltinModelTypes[ModelTypeImageGen]
	assert.True(t, ok, "ImageGen 必须在内置模型类型白名单里，否则 YAML 装载会拒绝画图通道")
}
