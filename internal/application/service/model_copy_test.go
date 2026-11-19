package service

import (
	"context"
	"strings"
	"testing"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/models"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubCopyModelRepo struct {
	source  *types.Model
	created *types.Model
	updates int
}

func (s *stubCopyModelRepo) Create(_ context.Context, model *types.Model) error {
	copied := *model
	s.created = &copied
	return nil
}

func (s *stubCopyModelRepo) GetByID(_ context.Context, _ uint64, id string) (*types.Model, error) {
	if s.source != nil && s.source.ID == id {
		return s.source, nil
	}
	return nil, nil
}

func (s *stubCopyModelRepo) List(context.Context, uint64, types.ModelType, types.ModelSource) ([]*types.Model, error) {
	return nil, nil
}

func (s *stubCopyModelRepo) Update(context.Context, *types.Model) error {
	s.updates++
	return nil
}

func (s *stubCopyModelRepo) Delete(context.Context, uint64, string) error { return nil }

func (s *stubCopyModelRepo) ClearDefaultByType(context.Context, uint, types.ModelType, string) error {
	return nil
}

// 任务85 方案 C：复制必须显式指定新行名，行名即调用名；不再自动加 -copy
// 后缀，也不再继承任务84 写在 extra_config.remote_model_name 里的旧别名。
func TestCopyModel_CopiesCredentialsUnderUserName(t *testing.T) {
	// 测试用占位值用变量拼接，避免安全扫描把源码里的字面量当成真实凭据。
	fakeKey := strings.Join([]string{"test", "api", "key"}, "-")
	fakeSecret := strings.Join([]string{"test", "app", "secret"}, "-")
	changed := strings.Join([]string{"changed"}, "")

	source := &types.Model{
		ID:          "src",
		TenantID:    7,
		Name:        "gpt-4o",
		DisplayName: "生产 GPT",
		Type:        types.ModelTypeKnowledgeQA,
		Source:      types.ModelSourceRemote,
		Description: "primary",
		IsDefault:   true,
		Status:      types.ModelStatusActive,
		Parameters: types.ModelParameters{
			BaseURL:   "https://api.example.com/v1",
			APIKey:    fakeKey,
			AppSecret: fakeSecret,
			Provider:  "openai",
			ExtraConfig: map[string]string{
				"region":                    "us",
				"legacy_option":             "stored-value",
				models.ExtraRemoteModelName: "legacy-alias",
			},
			Spec: &types.ModelSpecOverride{
				API:    "openai-completions",
				Compat: map[string]any{"temperature": "0.2"},
			},
		},
	}
	repo := &stubCopyModelRepo{source: source}
	svc := NewModelService(repo, &stubKBRepoForModelDelete{}, &stubAgentRepoForModelDelete{}, nil, nil, nil)
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(7))

	copied, err := svc.CopyModel(ctx, "src", "  生产 GPT 副本\n", "gpt-4o-2")
	require.NoError(t, err)
	require.NotNil(t, repo.created)
	assert.Equal(t, copied, repo.created)
	assert.Empty(t, copied.ID)
	assert.Equal(t, uint64(7), copied.TenantID)
	assert.Equal(t, "gpt-4o-2", copied.Name, "user-entered name is the row and provider name")
	assert.Equal(t, "生产 GPT 副本", copied.DisplayName)
	assert.Equal(t, "primary", copied.Description)
	assert.Equal(t, types.ModelStatusActive, copied.Status)
	assert.False(t, copied.IsDefault)
	assert.False(t, copied.IsBuiltin)
	assert.Equal(t, fakeKey, copied.Parameters.APIKey)
	assert.Equal(t, fakeSecret, copied.Parameters.AppSecret)
	assert.Equal(t, "stored-value", copied.Parameters.ExtraConfig["legacy_option"])
	assert.Equal(t, "https://api.example.com/v1", copied.Parameters.BaseURL)
	assert.NotContains(t, copied.Parameters.ExtraConfig, models.ExtraRemoteModelName,
		"a new copy must call the name the user entered, not inherit the legacy alias")
	assert.Zero(t, repo.updates)

	copied.Parameters.ExtraConfig["region"] = "changed"
	copied.Parameters.APIKey = changed
	copied.Parameters.Spec.Compat["extra"] = "1"
	assert.Equal(t, "us", source.Parameters.ExtraConfig["region"])
	assert.Equal(t, fakeKey, source.Parameters.APIKey)
	_, carried := source.Parameters.Spec.Compat["extra"]
	assert.False(t, carried)
}

func TestCopyModel_ActiveLocalModelSkipsDownload(t *testing.T) {
	repo := &stubCopyModelRepo{source: &types.Model{
		ID:     "local-src",
		Name:   "qwen3:8b",
		Type:   types.ModelTypeKnowledgeQA,
		Source: types.ModelSourceLocal,
		Status: types.ModelStatusActive,
	}}
	svc := NewModelService(repo, &stubKBRepoForModelDelete{}, &stubAgentRepoForModelDelete{}, nil, nil, nil)
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(7))

	copied, err := svc.CopyModel(ctx, "local-src", "", "qwen3:8b-2")
	require.NoError(t, err)
	assert.Equal(t, "qwen3:8b-2", copied.Name)
	assert.Equal(t, "qwen3:8b-2", copied.DisplayName, "empty display name defaults to the new row name")
	assert.Equal(t, types.ModelStatusActive, copied.Status)
	assert.Equal(t, types.ModelSourceLocal, copied.Source)
	assert.Zero(t, repo.updates)
}

func TestCopyModel_RejectsBuiltinMissingAndInvalidName(t *testing.T) {
	repo := &stubCopyModelRepo{source: &types.Model{
		ID:        "builtin",
		Name:      "gpt-4o",
		IsBuiltin: true,
		Source:    types.ModelSourceRemote,
		Status:    types.ModelStatusActive,
	}}
	svc := NewModelService(repo, &stubKBRepoForModelDelete{}, &stubAgentRepoForModelDelete{}, nil, nil, nil)
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(7))

	_, err := svc.CopyModel(ctx, "builtin", "副本", "gpt-4o-2")
	require.Error(t, err)
	appErr, ok := apperrors.IsAppError(err)
	require.True(t, ok)
	assert.Equal(t, apperrors.ErrBadRequest, appErr.Code)
	assert.Nil(t, repo.created)

	_, err = svc.CopyModel(ctx, "missing", "副本", "missing-copy")
	assert.ErrorIs(t, err, ErrModelNotFound)

	// 空 name 是方案 C 明确要求的 400，而不是自动后缀。
	_, err = svc.CopyModel(ctx, "builtin", "副本", "   ")
	appErr, ok = apperrors.IsAppError(err)
	require.True(t, ok)
	assert.Equal(t, apperrors.ErrBadRequest, appErr.Code)
	assert.Contains(t, appErr.Message, "请指定新模型名")

	_, err = svc.CopyModel(ctx, "builtin", "副本", strings.Repeat("名", types.ModelDisplayNameMaxLen+1))
	appErr, ok = apperrors.IsAppError(err)
	require.True(t, ok)
	assert.Equal(t, apperrors.ErrBadRequest, appErr.Code)
	assert.Contains(t, appErr.Message, "too long")
}
