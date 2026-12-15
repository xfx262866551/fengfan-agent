package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

func TestValidateWorkerConcurrencyMinimums(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		value   any
		wantErr bool
	}{
		{name: "core zero", key: "asynq.core_concurrency", value: 0, wantErr: true},
		{name: "core minimum", key: "asynq.core_concurrency", value: 1},
		{name: "postprocess minimum", key: "asynq.postprocess_concurrency", value: 1},
		{name: "enrichment minimum", key: "asynq.enrichment_concurrency", value: 1},
		{name: "maintenance minimum", key: "asynq.maintenance_concurrency", value: 1},
		{name: "shared minimum", key: "asynq.shared_concurrency", value: 1},
		{name: "wiki zero", key: "asynq.wiki_concurrency", value: 0, wantErr: true},
		{name: "wiki minimum", key: "asynq.wiki_concurrency", value: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateRegistryEntry(tt.key, tt.value)
			if tt.wantErr && err == nil {
				t.Fatal("expected validation error")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("unexpected validation error: %v", err)
			}
		})
	}
}

type registrationSettingRepo struct {
	interfaces.SystemSettingRepository
	row *types.SystemSetting
}

func (r *registrationSettingRepo) Get(context.Context, string) (*types.SystemSetting, error) {
	return r.row, nil
}

func (r *registrationSettingRepo) Upsert(_ context.Context, row *types.SystemSetting) error {
	r.row = row
	return nil
}

func TestValidateRegistrationModes(t *testing.T) {
	svc := &systemSettingService{repo: &registrationSettingRepo{}, cache: make(map[string]*types.SystemSetting)}
	ctx := context.WithValue(context.Background(), types.UserIDContextKey, "system-admin")
	for _, mode := range []string{"self_serve", "invite_register", "invite_only"} {
		row, err := svc.Update(ctx, "auth.registration_mode", mode)
		if err != nil {
			t.Fatalf("mode %q rejected: %v", mode, err)
		}
		if len(row.Enum) != 3 || svc.GetString(ctx, "auth.registration_mode", "", "") != mode {
			t.Fatalf("saved mode %q must be effective and expose all three choices", mode)
		}
	}
	if _, err := svc.Update(ctx, "auth.registration_mode", "unknown"); err == nil {
		t.Fatal("unknown registration mode accepted")
	}
}

func TestGalleryPolicyValidationBeforeWrite(t *testing.T) {
	const key = "gallery.policy"
	const initial = `{"overrides":{"builtin:caption":{"in_searchfield":false,"in_filter":true,"in_sortfield":true}}}`
	repo := &registrationSettingRepo{}
	svc := &systemSettingService{repo: repo, cache: make(map[string]*types.SystemSetting)}
	ctx := context.WithValue(context.Background(), types.UserIDContextKey, "system-admin")
	_, err := svc.Update(ctx, key, initial)
	require.NoError(t, err)
	original := repo.row
	for _, raw := range []any{
		42, " ", "null", "invalid", "[]", `{} {}`, `{"mode":"all"}`, `{"status":{}}`,
		`{"sources":null}`, `{"sources":{"builtin":null}}`, `{"sources":{"builtin":1}}`,
		`{"sources":{"unknown":true}}`, `{"sources":{"builtin":true,"builtin":false}}`,
		`{"overrides":[]}`, `{"overrides":{"builtin:unknown":{}}}`, `{"overrides":{"builtin:caption":null}}`,
		`{"overrides":{"builtin:caption":{"in_filter":null}}}`,
		`{"overrides":{"builtin:caption":{"in_sortfield":"true"}}}`,
		`{"overrides":{"builtin:caption":{"IN_FILTER":false}}}`, `{"overrides":{"builtin:caption":{"extra":true}}}`,
	} {
		_, err = svc.Update(ctx, key, raw)
		require.Error(t, err, "%v", raw)
		require.Same(t, original, repo.row)
		require.Equal(t, initial, svc.GetString(ctx, key, "", ""))
	}
	for _, raw := range []string{`{"sources":{"builtin":false}}`, "{}", "", initial} {
		_, err = svc.Update(ctx, key, raw)
		require.NoError(t, err)
		require.Equal(t, raw, svc.GetString(ctx, key, "", ""))
	}
}
