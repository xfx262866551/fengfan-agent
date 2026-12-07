// Bootstrap-time hooks that run after the DI container is built but
// before the HTTP server starts listening. These are deliberately
// best-effort: any failure here only warns and does NOT abort startup.
// The reasoning is that an operator running with a misconfigured env
// var should still be able to bring the server up (and fix the issue
// from the running instance) rather than have a typo brick the deploy.
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/dig"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

const (
	// bootstrapEnvVar names the email of the initial system administrator.
	//
	// Behavior (PROD-P0-11):
	//   - If the database has 0 users (fresh production deploy with registration disabled),
	//     atomically creates the initial superadmin account + company root workspace
	//     (with active owner membership). Password comes from
	//     WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_PASSWORD, or a 20-char CSPRNG password written
	//     with 0600 permissions to WEKNORA_BOOTSTRAP_CREDENTIALS_FILE (never logged).
	//   - If users already exist and the email matches an existing user, idempotently
	//     promotes them to system admin ONLY when no system admin exists yet.
	bootstrapEnvVar          = "WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_EMAIL"
	bootstrapPasswordEnvVar  = "WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_PASSWORD"
	bootstrapCredsFileEnvVar = "WEKNORA_BOOTSTRAP_CREDENTIALS_FILE"
	bootstrapGeneratedPwdLen = 20
)

var errBootstrapDBNotEmpty = errors.New("bootstrap skipped: users table is not empty")

// runStartupBootstrap consults the env and applies any one-shot
// bootstrap actions.
func runStartupBootstrap(c *dig.Container) {
	ctx := context.Background()

	// Legacy hash repair for migration 000065 placeholder rows. Invoked each
	// startup but short-circuits with a cheap EXISTS once every row is
	// backfilled (no api_key decryption on the steady-state path).
	if err := c.Invoke(func(apiKeySvc interfaces.TenantAPIKeyService) {
		if n, err := apiKeySvc.BackfillMissingKeyHashes(ctx); err != nil {
			logger.Warnf(ctx, "[bootstrap] tenant api key hash backfill failed: %v", err)
		} else if n > 0 {
			logger.Infof(ctx, "[bootstrap] backfilled %d legacy tenant api key hash(es)", n)
		}
	}); err != nil {
		logger.Warnf(ctx, "[bootstrap] failed to resolve TenantAPIKeyService: %v", err)
	}

	email := strings.TrimSpace(os.Getenv(bootstrapEnvVar))
	if email == "" {
		return
	}
	// dig.Invoke resolves UserService and *gorm.DB from the container; if
	// registration is broken we warn loudly without aborting startup.
	if err := c.Invoke(func(userSvc interfaces.UserService, db *gorm.DB) {
		bootstrapSystemAdmin(ctx, userSvc, db, email)
	}); err != nil {
		logger.Warnf(ctx, "[bootstrap] failed to resolve UserService/DB: %v", err)
	}
}

// bootstrapSystemAdmin either promotes an existing user to system administrator
// (when no system admin exists yet) OR, on a brand-new empty database (0 users),
// atomically creates the initial system administrator + company root workspace
// with active owner membership.
func bootstrapSystemAdmin(ctx context.Context, userSvc interfaces.UserService, db *gorm.DB, email string) {
	email = strings.TrimSpace(email)
	if email == "" {
		return
	}

	var user *types.User
	var lookupErr error
	if userSvc != nil {
		user, lookupErr = userSvc.GetUserByEmail(ctx, email)
	} else if db != nil {
		var u types.User
		if err := db.WithContext(ctx).Where("email = ?", email).First(&u).Error; err == nil {
			user = &u
		} else {
			lookupErr = err
		}
	}

	if lookupErr == nil && user != nil {
		promoteExistingBootstrapAdmin(ctx, userSvc, db, user, email)
		return
	}

	// User does not exist yet: check whether the database has 0 users.
	if db == nil {
		logger.Warnf(ctx,
			"[bootstrap] %s=%s: user lookup failed (have they signed up yet?): %v",
			bootstrapEnvVar, email, lookupErr)
		return
	}

	var totalUsers int64
	if err := db.WithContext(ctx).Model(&types.User{}).Unscoped().Count(&totalUsers).Error; err != nil {
		logger.Warnf(ctx,
			"[bootstrap] %s=%s: failed to count existing users: %v",
			bootstrapEnvVar, email, err)
		return
	}
	if totalUsers > 0 {
		logger.Warnf(ctx,
			"[bootstrap] %s=%s: user not found and %d user(s) already exist; skipping initial admin creation",
			bootstrapEnvVar, email, totalUsers)
		return
	}

	createInitialBootstrapAdmin(ctx, db, email)
}

func promoteExistingBootstrapAdmin(
	ctx context.Context,
	userSvc interfaces.UserService,
	db *gorm.DB,
	user *types.User,
	email string,
) {
	if user.IsSystemAdmin {
		logger.Infof(ctx,
			"[bootstrap] %s=%s: user %s is already a system admin (no-op)",
			bootstrapEnvVar, email, user.ID)
		return
	}
	var total int64
	if userSvc != nil {
		var err error
		_, total, err = userSvc.ListSystemAdmins(ctx, 0, 1)
		if err != nil {
			logger.Warnf(ctx,
				"[bootstrap] %s=%s: cannot verify existing system admins, skipping promotion: %v",
				bootstrapEnvVar, email, err)
			return
		}
	} else if db != nil {
		if err := db.WithContext(ctx).Model(&types.User{}).
			Where("is_system_admin = ?", true).Count(&total).Error; err != nil {
			logger.Warnf(ctx,
				"[bootstrap] %s=%s: cannot verify existing system admins, skipping promotion: %v",
				bootstrapEnvVar, email, err)
			return
		}
	}
	if total > 0 {
		logger.Infof(ctx,
			"[bootstrap] %s=%s: %d system admin(s) already exist; not promoting user %s",
			bootstrapEnvVar, email, total, user.ID)
		return
	}
	user.IsSystemAdmin = true
	var updateErr error
	if userSvc != nil {
		updateErr = userSvc.UpdateUser(ctx, user)
	} else if db != nil {
		updateErr = db.WithContext(ctx).Model(&types.User{}).
			Where("id = ?", user.ID).Update("is_system_admin", true).Error
	}
	if updateErr != nil {
		logger.Warnf(ctx,
			"[bootstrap] %s=%s: failed to promote user %s: %v",
			bootstrapEnvVar, email, user.ID, updateErr)
		return
	}
	logger.Infof(ctx,
		"[bootstrap] promoted user %s (%s) to system admin via %s",
		user.ID, email, bootstrapEnvVar)
}

func createInitialBootstrapAdmin(ctx context.Context, db *gorm.DB, email string) {
	password := strings.TrimSpace(os.Getenv(bootstrapPasswordEnvVar))
	generated := false
	if password == "" {
		gen, err := generateBootstrapPassword(bootstrapGeneratedPwdLen)
		if err != nil {
			logger.Warnf(ctx, "[bootstrap] failed to generate CSPRNG initial admin password: %v", err)
			return
		}
		password = gen
		generated = true
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		logger.Warnf(ctx, "[bootstrap] failed to hash initial admin password: %v", err)
		return
	}

	username := deriveBootstrapUsername(email)
	rootName := strings.TrimSpace(os.Getenv("ORG_STRUCTURE_COMPANY_NAME"))
	if rootName == "" {
		rootName = "公司"
	}

	var createdUserID string
	var rootTenantID uint64
	var credsPath string
	var wroteCredsFile bool
	if generated {
		credsPath = resolveBootstrapCredentialsFilePath()
	}
	now := time.Now().UTC()

	txErr := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&types.User{}).Unscoped().Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return errBootstrapDBNotEmpty
		}

		var rootTenant types.Tenant
		err := tx.Where("parent_id IS NULL").Order("id ASC").First(&rootTenant).Error
		if err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			rootTenant = types.Tenant{
				Name:         rootName,
				Description:  "Company root workspace",
				Status:       "active",
				StorageQuota: 10 * 1024 * 1024 * 1024,
				CreatedAt:    now,
				UpdatedAt:    now,
			}
			if err := tx.Create(&rootTenant).Error; err != nil {
				return fmt.Errorf("create company root workspace: %w", err)
			}
		}

		user := &types.User{
			ID:            uuid.New().String(),
			Username:      username,
			Email:         email,
			PasswordHash:  string(hashedPassword),
			TenantID:      rootTenant.ID,
			IsActive:      true,
			IsSystemAdmin: true,
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if err := tx.Create(user).Error; err != nil {
			return fmt.Errorf("create initial system admin user: %w", err)
		}

		member := &types.TenantMember{
			UserID:      user.ID,
			TenantID:    rootTenant.ID,
			Role:        types.TenantRoleOwner,
			Status:      types.TenantMemberStatusActive,
			JobCategory: types.JobCategoryGeneral,
			JoinedAt:    now,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := tx.Create(member).Error; err != nil {
			return fmt.Errorf("create root owner membership: %w", err)
		}

		// PROD-P0-11: Persist generated credentials file BEFORE committing the DB transaction so a
		// read-only rootfs or unmounted storage path rolls back the user row instead of permanently
		// locking out the deployment.
		if generated {
			if err := writeBootstrapCredentialsFile(credsPath, email, password); err != nil {
				return fmt.Errorf("write bootstrap credentials file %s: %w", credsPath, err)
			}
			wroteCredsFile = true
		}

		createdUserID = user.ID
		rootTenantID = rootTenant.ID
		return nil
	})
	if txErr != nil {
		if wroteCredsFile && credsPath != "" {
			_ = os.Remove(credsPath)
		}
		if errors.Is(txErr, errBootstrapDBNotEmpty) {
			logger.Infof(ctx, "[bootstrap] initial admin already provisioned by another instance (no-op)")
			return
		}
		logger.Warnf(ctx, "[bootstrap] failed to provision initial system admin (%s): %v", email, txErr)
		return
	}

	if generated {
		logger.Infof(ctx,
			"[bootstrap] created initial system admin %s (%s) on root workspace %d; "+
				"initial credentials written to %s",
			createdUserID, email, rootTenantID, credsPath)
		return
	}

	logger.Infof(ctx,
		"[bootstrap] created initial system admin %s (%s) on root workspace %d via %s",
		createdUserID, email, rootTenantID, bootstrapEnvVar)
}

func resolveBootstrapCredentialsFilePath() string {
	if custom := strings.TrimSpace(os.Getenv(bootstrapCredsFileEnvVar)); custom != "" {
		return custom
	}
	baseDir := strings.TrimSpace(os.Getenv("LOCAL_STORAGE_BASE_DIR"))
	if baseDir == "" {
		baseDir = filepath.Join(".", "data", "files")
	}
	return filepath.Join(baseDir, ".bootstrap_admin_credentials")
}

func writeBootstrapCredentialsFile(path, email, password string) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	content := fmt.Sprintf("email=%s\npassword=%s\n", email, password)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(content); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	_ = os.Chmod(path, 0o600)
	return nil
}

func deriveBootstrapUsername(email string) string {
	local := email
	if at := strings.IndexByte(email, '@'); at > 0 {
		local = email[:at]
	}
	local = strings.TrimSpace(local)
	if local == "" {
		local = "admin"
	}
	if len(local) > 100 {
		local = local[:100]
	}
	return local
}

func generateBootstrapPassword(length int) (string, error) {
	if length < 12 {
		length = bootstrapGeneratedPwdLen
	}
	const (
		upper  = "ABCDEFGHJKLMNPQRSTUVWXYZ"
		lower  = "abcdefghijkmnopqrstuvwxyz"
		digits = "23456789"
		symbol = "!@#$%^&*-_=+"
		all    = upper + lower + digits + symbol
	)
	requiredSets := []string{upper, lower, digits, symbol}
	out := make([]byte, length)
	for i, set := range requiredSets {
		b, err := randomByteFrom(set)
		if err != nil {
			return "", err
		}
		out[i] = b
	}
	for i := len(requiredSets); i < length; i++ {
		b, err := randomByteFrom(all)
		if err != nil {
			return "", err
		}
		out[i] = b
	}
	// Fisher-Yates shuffle using CSPRNG so required classes aren't at fixed positions.
	for i := len(out) - 1; i > 0; i-- {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return "", err
		}
		j := int(n.Int64())
		out[i], out[j] = out[j], out[i]
	}
	return string(out), nil
}

func randomByteFrom(alphabet string) (byte, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
	if err != nil {
		return 0, err
	}
	return alphabet[n.Int64()], nil
}
