package repository

import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestStageATenantMemberRepoFiltersInactiveRowsByDefault(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.User{}, &types.TenantMember{}))

	repo := NewTenantMemberRepository(db).(*tenantMemberRepository)
	ctx := context.Background()

	require.NoError(t, db.Create(&types.User{ID: "u-active", Username: "alice", Email: "alice@example.com", IsActive: true}).Error)
	require.NoError(t, db.Create(&types.User{ID: "u-suspended", Username: "bob", Email: "bob@example.com", IsActive: true}).Error)

	require.NoError(t, repo.Create(ctx, &types.TenantMember{
		UserID: "u-active", TenantID: 10, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive,
	}))
	require.NoError(t, repo.Create(ctx, &types.TenantMember{
		UserID: "u-suspended", TenantID: 10, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusSuspended,
	}))
	require.NoError(t, repo.Create(ctx, &types.TenantMember{
		UserID: "u-suspended", TenantID: 11, Role: types.TenantRoleViewer, Status: types.TenantMemberStatusInvited,
	}))

	gotSuspended, err := repo.Get(ctx, "u-suspended", 10)
	require.NoError(t, err)
	assert.Nil(t, gotSuspended, "suspended row must not be returned by Get")

	gotAny, err := repo.GetAnyStatus(ctx, "u-suspended", 10)
	require.NoError(t, err)
	require.NotNil(t, gotAny)
	assert.Equal(t, types.TenantMemberStatusSuspended, gotAny.Status)

	byUser, err := repo.ListByUser(ctx, "u-suspended")
	require.NoError(t, err)
	assert.Empty(t, byUser)

	byTenant, err := repo.ListByTenant(ctx, 10)
	require.NoError(t, err)
	require.Len(t, byTenant, 1)
	assert.Equal(t, "u-active", byTenant[0].UserID)

	total, err := repo.CountFilteredByTenant(ctx, 10, "")
	require.NoError(t, err)
	assert.Equal(t, int64(1), total)

	paged, err := repo.ListPagedByTenant(ctx, 10, "bob", 0, 20)
	require.NoError(t, err)
	assert.Empty(t, paged)

	err = repo.UpdateRole(ctx, "u-suspended", 10, types.TenantRoleOwner)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound, "UpdateRole must not promote suspended rows")
}

func TestStageAMCPOAuthRepositoryEncryptsSecretsAtRest(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.MCPOAuthClient{}, &types.MCPOAuthToken{}))

	repo := NewMCPOAuthRepository(db).(*mcpOAuthRepository)
	ctx := context.Background()

	clientIn := &types.MCPOAuthClient{
		TenantID:     1,
		ServiceID:    "svc-oauth",
		ClientID:     "cid-1",
		ClientSecret: "plain-client-secret",
		RedirectURI:  "https://ai.example.com/cb",
	}
	require.NoError(t, repo.SaveClient(ctx, clientIn))
	assert.Equal(t, "plain-client-secret", clientIn.ClientSecret, "caller struct should not be mutated with ciphertext")

	var rawClientSecret string
	require.NoError(t, db.Raw("SELECT client_secret FROM mcp_oauth_clients WHERE tenant_id = 1 AND service_id = ?", "svc-oauth").Scan(&rawClientSecret).Error)
	assert.Contains(t, rawClientSecret, utils.EncPrefix)

	loadedClient, err := repo.GetClient(ctx, 1, "svc-oauth")
	require.NoError(t, err)
	require.NotNil(t, loadedClient)
	assert.Equal(t, "plain-client-secret", loadedClient.ClientSecret)

	principal := types.Principal{Type: types.PrincipalWebUser, ID: "u-1"}
	tokIn := &types.MCPOAuthToken{
		TenantID:      1,
		PrincipalType: principal.Type,
		PrincipalID:   principal.ID,
		ServiceID:     "svc-oauth",
		AccessToken:   "plain-access-tok",
		RefreshToken:  "plain-refresh-tok",
		TokenType:     "Bearer",
		ExpiresAt:     time.Now().Add(time.Hour),
	}
	require.NoError(t, repo.SaveTokenForPrincipal(ctx, tokIn))

	var rawTok struct {
		AccessToken  string
		RefreshToken string
	}
	require.NoError(t, db.Raw("SELECT access_token, refresh_token FROM mcp_oauth_tokens WHERE tenant_id = 1 AND service_id = ?", "svc-oauth").Scan(&rawTok).Error)
	assert.Contains(t, rawTok.AccessToken, utils.EncPrefix)
	assert.Contains(t, rawTok.RefreshToken, utils.EncPrefix)

	loadedTok, err := repo.GetTokenForPrincipal(ctx, 1, principal, "svc-oauth")
	require.NoError(t, err)
	require.NotNil(t, loadedTok)
	assert.Equal(t, "plain-access-tok", loadedTok.AccessToken)
	assert.Equal(t, "plain-refresh-tok", loadedTok.RefreshToken)
}

func TestStageAAuthTokenAtomicRefreshCASWinsExactlyOnce(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cas.db")
	db, err := gorm.Open(sqlite.Open(dbPath+"?_busy_timeout=5000"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	defer sqlDB.Close()
	require.NoError(t, db.AutoMigrate(&types.AuthToken{}))

	repo := NewAuthTokenRepository(db).(*authTokenRepository)
	ctx := context.Background()
	require.NoError(t, repo.CreateToken(ctx, &types.AuthToken{
		ID:        "tok-cas-1",
		UserID:    "u-1",
		Token:     "rt-value-1",
		TokenType: "refresh_token",
		ExpiresAt: time.Now().Add(time.Hour).UTC(),
		IsRevoked: false,
	}))

	var wins atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			won, err := repo.RevokeUnrevokedRefreshToken(ctx, "rt-value-1")
			require.NoError(t, err)
			if won {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	assert.Equal(t, int32(1), wins.Load(), "concurrent CAS refresh revocation must allow at most 1 winner")
}
