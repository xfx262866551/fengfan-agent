package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func openBootstrapTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Tenant{}, &types.User{}, &types.TenantMember{}))
	return db
}

func TestBootstrapEmptyDB_ExplicitPassword(t *testing.T) {
	db := openBootstrapTestDB(t)
	t.Setenv(bootstrapPasswordEnvVar, "InitPass!2026#Secure")
	t.Setenv("ORG_STRUCTURE_COMPANY_NAME", "Acme Corp")

	ctx := context.Background()
	bootstrapSystemAdmin(ctx, nil, db, "admin@acme.example")

	var user types.User
	require.NoError(t, db.Where("email = ?", "admin@acme.example").First(&user).Error)
	assert.True(t, user.IsSystemAdmin)
	assert.True(t, user.IsActive)
	assert.Equal(t, "admin", user.Username)
	assert.NotZero(t, user.TenantID)
	assert.NoError(t, bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte("InitPass!2026#Secure")))

	var tenant types.Tenant
	require.NoError(t, db.Where("id = ?", user.TenantID).First(&tenant).Error)
	assert.Nil(t, tenant.ParentID)
	assert.Equal(t, "Acme Corp", tenant.Name)
	assert.Equal(t, "active", tenant.Status)

	var member types.TenantMember
	require.NoError(t, db.Where("user_id = ? AND tenant_id = ?", user.ID, tenant.ID).First(&member).Error)
	assert.Equal(t, types.TenantRoleOwner, member.Role)
	assert.Equal(t, types.TenantMemberStatusActive, member.Status)

	// Re-running bootstrap on already-initialized DB is an idempotent no-op.
	bootstrapSystemAdmin(ctx, nil, db, "admin@acme.example")
	var userCount int64
	require.NoError(t, db.Model(&types.User{}).Count(&userCount).Error)
	assert.Equal(t, int64(1), userCount)
}

func TestBootstrapEmptyDB_GeneratedPasswordCredentialsFile(t *testing.T) {
	db := openBootstrapTestDB(t)
	tmpDir := t.TempDir()
	credsFile := filepath.Join(tmpDir, "nested", ".bootstrap_admin_credentials")
	t.Setenv(bootstrapPasswordEnvVar, "")
	t.Setenv(bootstrapCredsFileEnvVar, credsFile)

	ctx := context.Background()
	bootstrapSystemAdmin(ctx, nil, db, "ops@company.example")

	raw, err := os.ReadFile(credsFile)
	require.NoError(t, err)

	if runtime.GOOS != "windows" {
		info, statErr := os.Stat(credsFile)
		require.NoError(t, statErr)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	}

	var gotEmail, gotPass string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "email=") {
			gotEmail = strings.TrimPrefix(line, "email=")
		} else if strings.HasPrefix(line, "password=") {
			gotPass = strings.TrimPrefix(line, "password=")
		}
	}
	assert.Equal(t, "ops@company.example", gotEmail)
	assert.Len(t, gotPass, bootstrapGeneratedPwdLen)

	var user types.User
	require.NoError(t, db.Where("email = ?", "ops@company.example").First(&user).Error)
	assert.True(t, user.IsSystemAdmin)
	assert.NoError(t, bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(gotPass)))
}

func TestBootstrapNonEmptyDB_ExistingUserIdempotentPromotionAndNoAutoCreate(t *testing.T) {
	db := openBootstrapTestDB(t)
	ctx := context.Background()

	tenant := &types.Tenant{Name: "Existing", Status: "active"}
	require.NoError(t, db.Create(tenant).Error)
	existing := &types.User{
		ID:            "u-existing",
		Username:      "alice",
		Email:         "alice@example.com",
		PasswordHash:  "hash",
		TenantID:      tenant.ID,
		IsActive:      true,
		IsSystemAdmin: false,
	}
	require.NoError(t, db.Create(existing).Error)

	// Missing user on non-empty DB must NOT auto-create a user.
	bootstrapSystemAdmin(ctx, nil, db, "stranger@example.com")
	var count int64
	require.NoError(t, db.Model(&types.User{}).Count(&count).Error)
	assert.Equal(t, int64(1), count)

	// Existing user promoted when no system admin exists yet.
	bootstrapSystemAdmin(ctx, nil, db, "alice@example.com")
	var promoted types.User
	require.NoError(t, db.Where("id = ?", "u-existing").First(&promoted).Error)
	assert.True(t, promoted.IsSystemAdmin)

	// Second user must NOT be promoted once an admin already exists.
	second := &types.User{
		ID:            "u-second",
		Username:      "bob",
		Email:         "bob@example.com",
		PasswordHash:  "hash",
		TenantID:      tenant.ID,
		IsActive:      true,
		IsSystemAdmin: false,
	}
	require.NoError(t, db.Create(second).Error)
	bootstrapSystemAdmin(ctx, nil, db, "bob@example.com")
	var bob types.User
	require.NoError(t, db.Where("id = ?", "u-second").First(&bob).Error)
	assert.False(t, bob.IsSystemAdmin)
}

func TestBootstrapEmptyDB_CredentialsWriteFailureRollsBackUser(t *testing.T) {
	db := openBootstrapTestDB(t)
	ctx := context.Background()

	// Point credentials file inside a regular file so MkdirAll/write fails cleanly on all OSes.
	blockerFile := filepath.Join(t.TempDir(), "not-a-dir")
	require.NoError(t, os.WriteFile(blockerFile, []byte("x"), 0o600))
	t.Setenv(bootstrapPasswordEnvVar, "")
	t.Setenv(bootstrapCredsFileEnvVar, filepath.Join(blockerFile, "sub", "creds.txt"))

	bootstrapSystemAdmin(ctx, nil, db, "lockout-safe@company.example")

	var count int64
	require.NoError(t, db.Model(&types.User{}).Count(&count).Error)
	assert.Equal(t, int64(0), count, "credentials file write failure must roll back user creation to prevent permanent lockout")
}
