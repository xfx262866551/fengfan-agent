package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/models"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func TestParseModelTypeImageGenAliases(t *testing.T) {
	for _, raw := range []string{"imageGen", "imagegen", "image_gen", "ImageGen"} {
		got, ok := models.ParseModelType(raw)
		require.True(t, ok, "raw=%q", raw)
		assert.Equal(t, types.ModelTypeImageGen, got, "raw=%q", raw)
	}
}

func TestImageGenModelAutoCreatesDefaultPoolAndPromotesDefault(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Model{}, &types.ModelPool{}, &types.ModelPoolMember{}))

	modelRepo := repository.NewModelRepository(db)
	poolRepo := repository.NewModelPoolRepository(db)
	svc := NewModelService(modelRepo, nil, nil, nil, nil, nil, poolRepo)

	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))

	m1 := &types.Model{
		Name:   "gpt-image-1",
		Type:   types.ModelTypeImageGen,
		Source: types.ModelSourceRemote,
		Parameters: types.ModelParameters{
			BaseURL:  "https://api.openai.com/v1",
			APIKey:   "sk-1",
			Provider: "openai",
		},
	}
	require.NoError(t, svc.CreateModel(ctx, m1))
	require.NotEmpty(t, m1.ID)
	assert.True(t, m1.IsDefault, "首个出图模型自动入默认池时应同步标记 is_default=true")
	persistedM1, err := modelRepo.GetByID(ctx, 1, m1.ID)
	require.NoError(t, err)
	require.NotNil(t, persistedM1)
	assert.True(t, persistedM1.IsDefault, "is_default=true 必须已落库")

	// 首个出图模型自动创建默认出图模型池并入池，保证 Skill/Canvas 立即可出图。
	defPool, err := poolRepo.GetDefault(ctx, 1, types.ModelTypeImageGen)
	require.NoError(t, err)
	require.NotNil(t, defPool)
	assert.Equal(t, defaultImageGenPoolName, defPool.Name)
	assert.True(t, defPool.IsDefault)
	assert.True(t, defPool.Enabled)

	members, err := poolRepo.Members(ctx, defPool.ID)
	require.NoError(t, err)
	require.Len(t, members, 1)
	assert.Equal(t, m1.ID, members[0].ModelID)
	assert.Equal(t, 10, members[0].Priority)
	assert.True(t, members[0].Enabled)

	// 第二个出图模型创建时，默认池已有启用成员，不静默劫持流量也不篡改默认标记。
	m2 := &types.Model{
		Name:   "flux-pro",
		Type:   types.ModelTypeImageGen,
		Source: types.ModelSourceRemote,
		Parameters: types.ModelParameters{
			BaseURL:  "https://api.siliconflow.cn/v1",
			APIKey:   "sk-2",
			Provider: "siliconflow",
		},
	}
	require.NoError(t, svc.CreateModel(ctx, m2))
	assert.False(t, m2.IsDefault, "第二个出图模型创建时不应自动标记默认")
	members, err = poolRepo.Members(ctx, defPool.ID)
	require.NoError(t, err)
	require.Len(t, members, 1)

	// 将第二个出图模型「设为默认」后，自动加入默认出图池并提至最高优先级，保留原模型作容灾备用。
	isDef := true
	updated, err := svc.SetModelDefault(ctx, m2.ID, nil, &isDef)
	require.NoError(t, err)
	assert.True(t, updated.IsDefault)

	members, err = poolRepo.Members(ctx, defPool.ID)
	require.NoError(t, err)
	require.Len(t, members, 2)
	assert.Equal(t, m2.ID, members[0].ModelID, "设为默认的出图模型必须排在最高优先级")
	assert.Greater(t, members[0].Priority, members[1].Priority)
	assert.Equal(t, m1.ID, members[1].ModelID, "原有成员应保留为容灾备用")
}
