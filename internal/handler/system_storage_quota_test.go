package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type storageQuotaSettings struct {
	interfaces.SystemSettingService
}

func (storageQuotaSettings) GetInt(_ context.Context, key, _ string, def int64) int64 {
	if key == "tenant.default_storage_quota_mb" {
		return 50
	}
	return def
}

type bulkQuotaTenantService struct {
	interfaces.TenantService
	quota int64
}

func (s *bulkQuotaTenantService) BulkSetStorageQuota(_ context.Context, quota int64) (int64, error) {
	s.quota = quota
	return 3, nil
}

func TestApplyDefaultStorageQuotaUsesMBOverride(t *testing.T) {
	tenants := &bulkQuotaTenantService{}
	h := &SystemHandler{tenantSvc: tenants, systemSettingSvc: storageQuotaSettings{}}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/system/admin/tenants/apply-default-storage-quota", nil)
	h.ApplyDefaultStorageQuotaToAllTenants(c)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, int64(50*1024*1024), tenants.quota)
	var response struct {
		Affected   int64   `json:"affected"`
		QuotaBytes int64   `json:"quota_bytes"`
		QuotaGB    float64 `json:"quota_gb"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	require.Equal(t, int64(3), response.Affected)
	require.Equal(t, tenants.quota, response.QuotaBytes)
	require.Equal(t, 50.0/1024, response.QuotaGB)
}

type quotaUserService struct {
	interfaces.UserService
	user *types.User
}

func (s *quotaUserService) GetUserByID(context.Context, string) (*types.User, error) {
	return s.user, nil
}

type quotaAuditService struct {
	interfaces.AuditLogService
	entries []*types.AuditLog
}

func (s *quotaAuditService) Log(_ context.Context, entry *types.AuditLog) error {
	s.entries = append(s.entries, entry)
	return nil
}

func newUserQuotaHandlerHarness(t *testing.T) (*SystemHandler, *gorm.DB, *quotaAuditService) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.EnterpriseKBColumns{}, &types.UserStorageQuota{}, &types.Knowledge{},
	))
	require.NoError(t, db.Create(&types.EnterpriseKBColumns{
		ID: "kb-personal", TenantID: 7, CreatorID: "u1", Name: "personal",
		Hierarchy: "personal", DataLevel: "normal",
	}).Error)
	require.NoError(t, db.Create(&types.Knowledge{
		ID: "kn-keep", TenantID: 7, KnowledgeBaseID: "kb-personal", Title: "keep",
	}).Error)
	require.NoError(t, db.Create(&types.UserStorageQuota{
		UserID: "u1", TenantID: 7, QuotaBytes: 1024, UsedBytes: 500,
	}).Error)

	audit := &quotaAuditService{}
	h := &SystemHandler{
		userSvc:      &quotaUserService{user: &types.User{ID: "u1", Username: "u1"}},
		userQuotaSvc: service.NewUserStorageQuotaService(db, repository.NewEnterpriseTierMetaRepository(db)),
		auditSvc:     audit,
	}
	return h, db, audit
}

// A36③④：后台降额只改上限，占用与内容保留，并写审计（原值/新值/操作人）。
func TestSetUserStorageQuotaLoweringKeepsContentAndAudits(t *testing.T) {
	h, db, audit := newUserQuotaHandlerHarness(t)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "user_id", Value: "u1"}}
	c.Request = httptest.NewRequest(http.MethodPut, "/system/admin/users/u1/storage-quota",
		strings.NewReader(`{"quota_bytes":100}`))
	c.Request.Header.Set("Content-Type", "application/json")

	h.SetUserStorageQuota(c)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	var quota types.UserStorageQuota
	require.NoError(t, db.Where("user_id = ?", "u1").First(&quota).Error)
	assert.Equal(t, int64(100), quota.QuotaBytes)
	assert.Equal(t, int64(500), quota.UsedBytes, "lowering quota must keep used_bytes")

	var contentCount int64
	require.NoError(t, db.Model(&types.Knowledge{}).Where("id = ?", "kn-keep").Count(&contentCount).Error)
	assert.Equal(t, int64(1), contentCount, "lowering quota must never delete content")

	require.Len(t, audit.entries, 1)
	entry := audit.entries[0]
	assert.Equal(t, types.AuditActionUserStorageQuotaUpdated, entry.Action)
	assert.Equal(t, "u1", entry.TargetUserID)
	var details map[string]any
	require.NoError(t, json.Unmarshal([]byte(entry.Details), &details))
	assert.Equal(t, float64(1024), details["old_quota_bytes"])
	assert.Equal(t, float64(100), details["new_quota_bytes"])
	assert.Equal(t, float64(500), details["used_bytes"])
}

func TestGetUserStorageQuotaReturnsUsedAndDefault(t *testing.T) {
	h, _, _ := newUserQuotaHandlerHarness(t)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "user_id", Value: "u1"}}
	c.Request = httptest.NewRequest(http.MethodGet, "/system/admin/users/u1/storage-quota", nil)
	h.GetUserStorageQuota(c)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	var response struct {
		QuotaBytes int64 `json:"quota_bytes"`
		UsedBytes  int64 `json:"used_bytes"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	assert.Equal(t, int64(1024), response.QuotaBytes)
	assert.Equal(t, int64(500), response.UsedBytes)

	// 未上过传的用户返回默认 3 GiB、占用 0。
	h.userSvc = &quotaUserService{user: &types.User{ID: "u2"}}
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "user_id", Value: "u2"}}
	c.Request = httptest.NewRequest(http.MethodGet, "/system/admin/users/u2/storage-quota", nil)
	h.GetUserStorageQuota(c)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	assert.Equal(t, types.DefaultUserStorageQuotaBytes, response.QuotaBytes)
	assert.Equal(t, int64(0), response.UsedBytes)
}

// A36④：上传被拒时错误消息必须带当前占用与上限。
func TestStorageQuotaErrorMappingIncludesUsageAndCap(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	require.True(t, handleStorageQuotaError(c, types.NewPersonalStorageQuotaExceededError(500, 100)))
	require.Len(t, c.Errors, 1)
	assert.Contains(t, c.Errors[0].Error(), "500")
	assert.Contains(t, c.Errors[0].Error(), "100")

	// 旧租户额度错误仍然映射为 400，但只给通用文案（没有按人数值）。
	require.True(t, handleStorageQuotaError(c, types.NewStorageQuotaExceededError()))
	require.False(t, handleStorageQuotaError(c, assert.AnError))
}
