package handler

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type passwordSwitch struct {
	tenantPolicySettingService
}

func (s *passwordSwitch) GetBool(_ context.Context, key, _ string, fallback bool) bool {
	if key == "auth.complex_password_enabled" {
		return s.enabled
	}
	return fallback
}

func TestAdminCreatePasswordPolicyHTTP(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, db.AutoMigrate(&types.User{}))
	cfg := &config.Config{Auth: &config.AuthConfig{DefaultTenantMode: config.AuthDefaultTenantModeTenantless}}
	settings := &passwordSwitch{}
	users := service.NewUserService(cfg, repository.NewUserRepository(db), nil, nil, nil, settings)
	audits := &capturingAuditService{}
	handler := &SystemHandler{cfg: cfg, userSvc: users, systemSettingSvc: settings, auditSvc: audits}
	r := createSystemUserRouter(handler, "admin")
	for _, tc := range []struct {
		name, password string
		enabled        bool
		status         int
		count          int64
	}{
		{"weak", "PlainPass9", true, http.StatusBadRequest, 0},
		{"strong", "PlainPass9!", true, http.StatusCreated, 1},
		{"disabled", "PlainPass9", false, http.StatusCreated, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings.enabled = tc.enabled
   var before int64
   require.NoError(t,db.Raw("SELECT total_changes()").Scan(&before).Error)
			w := performCreateSystemUser(t, r, map[string]string{
				"username": tc.name, "email": tc.name + "@example.com", "password": tc.password,
			})
			require.Equal(t, tc.status, w.Code, w.Body.String())
			if tc.status == http.StatusBadRequest {
				require.Contains(t, w.Body.String(), service.DetailPasswordPolicy)
				require.Contains(t, w.Body.String(), "special characters")
				var writes int64
				require.NoError(t, db.Raw("SELECT total_changes()").Scan(&writes).Error)
				require.Equal(t,before,writes)
			}
			var rows int64
			require.NoError(t, db.Unscoped().Model(&types.User{}).Count(&rows).Error)
			require.Equal(t, tc.count, rows)
			require.Len(t, audits.entries, int(tc.count))
		})
	}
}

func TestWrappedComplexPasswordErrorHTTP(t *testing.T) {
	users := &createUserService{err: fmt.Errorf("private context: %w", service.ErrComplexPasswordPolicy)}
	r := createSystemUserRouter(&SystemHandler{userSvc: users}, "admin")
	w := performCreateSystemUser(t, r, validRegisterBody())
	require.Equal(t, http.StatusBadRequest, w.Code)
	require.Contains(t, w.Body.String(), service.DetailPasswordPolicy)
	require.NotContains(t, w.Body.String(), "private context")
}

func TestRegisterAndResetRejectComplexPasswordBeforeWrite(t *testing.T) {
	settings := &tenantPolicySettingService{enabled: true}
	register := newRegisterTestRouter(&AuthHandler{
		systemSettingSvc: settings,
		userService: &stubRegisterUserService{register: func(context.Context, *types.RegisterRequest) (*types.User, error) {
			t.Fatal("weak password reached Register")
			return nil, nil
		}},
	})
	w := doRegister(t, register, validRegisterBody())
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), "special characters")
	users := &resetPasswordUserService{}
	reset := passwordResetRouter(&SystemHandler{systemSettingSvc: settings, userSvc: users}, "admin")
	w = performPasswordReset(t, reset, map[string]string{"email": "user@example.com", "new_password": "PlainPass9"})
	require.Equal(t, http.StatusBadRequest, w.Code)
	require.Contains(t, w.Body.String(), service.DetailPasswordPolicy)
	require.Contains(t, w.Body.String(), "special characters")
	require.Zero(t, users.lookupCalls)
	require.Zero(t, users.resetCalls)
}
