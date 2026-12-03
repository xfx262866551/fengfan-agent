package handler

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
)

func newNotificationHandlerTestEngine(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(
		sqlite.Open(filepath.Join(t.TempDir(), "notif.db")),
		&gorm.Config{Logger: gormlogger.Discard},
	)
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&types.Notification{}))

	notifSvc := service.NewNotificationService(db)
	h := NewAutomationHandler(nil, notifSvc)

	engine := gin.New()
	engine.Use(middleware.ErrorHandler())
	engine.Use(func(c *gin.Context) {
		ctx := types.WithCaller(c.Request.Context(), types.Caller{
			TenantID: 1,
			UserID:   "u-notif",
			Role:     types.TenantRoleViewer,
		})
		ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "u-notif"})
		ctx = context.WithValue(ctx, types.TenantIDContextKey, uint64(1))
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	engine.POST("/api/v1/notifications/read", h.MarkNotificationsRead)
	return engine, db
}

func seedUnreadNotifications(t *testing.T, db *gorm.DB, ids ...string) {
	t.Helper()
	require.NoError(t, db.Where("1 = 1").Delete(&types.Notification{}).Error)
	now := time.Now()
	for _, id := range ids {
		require.NoError(t, db.Create(&types.Notification{
			ID:        id,
			TenantID:  1,
			UserID:    "u-notif",
			Kind:      types.NotificationAutomationSucceeded,
			Title:     "title-" + id,
			CreatedAt: now,
		}).Error)
	}
}

func unreadIDs(t *testing.T, db *gorm.DB) []string {
	t.Helper()
	var rows []types.Notification
	require.NoError(t, db.Where("read_at IS NULL").Order("id ASC").Find(&rows).Error)
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return out
}

// TestMarkNotificationsRead_RealHandlerCompat 走真实 Handler + SQLite + ErrorHandler，
// 锁住三条契约：
//  1. 既有前端 GlobalInvitationBell.vue 的旧负载（{"ids":["n1"]} / {"ids":[]} / 空 body）保持 200 且语义不变；
//  2. 显式 scope=listed 传空 ids 返回 400 且绝不清空数据库未读行；
//  3. 非法 scope 返回 400 而非 500，scope=all 正常清空全部未读。
func TestMarkNotificationsRead_RealHandlerCompat(t *testing.T) {
	engine, db := newNotificationHandlerTestEngine(t)

	cases := []struct {
		name       string
		body       string
		wantStatus int
		wantUnread []string
	}{
		{
			name:       "legacy payload: specific ids without scope",
			body:       `{"ids":["n1"]}`,
			wantStatus: http.StatusOK,
			wantUnread: []string{"n2"},
		},
		{
			name:       "legacy payload: empty ids marks all read (GlobalInvitationBell mark-all)",
			body:       `{"ids":[]}`,
			wantStatus: http.StatusOK,
			wantUnread: []string{},
		},
		{
			name:       "legacy payload: empty body marks all read",
			body:       ``,
			wantStatus: http.StatusOK,
			wantUnread: []string{},
		},
		{
			name:       "explicit scope=listed with empty ids returns 400 and leaves unread intact",
			body:       `{"scope":"listed","ids":[]}`,
			wantStatus: http.StatusBadRequest,
			wantUnread: []string{"n1", "n2"},
		},
		{
			name:       "explicit scope=listed with specific id marks only listed",
			body:       `{"scope":"listed","ids":["n1"]}`,
			wantStatus: http.StatusOK,
			wantUnread: []string{"n2"},
		},
		{
			name:       "explicit scope=all marks every unread notification read",
			body:       `{"scope":"all"}`,
			wantStatus: http.StatusOK,
			wantUnread: []string{},
		},
		{
			name:       "invalid scope returns 400 (not 500) and leaves unread intact",
			body:       `{"scope":"bogus","ids":["n1"]}`,
			wantStatus: http.StatusBadRequest,
			wantUnread: []string{"n1", "n2"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			seedUnreadNotifications(t, db, "n1", "n2")
			req := httptest.NewRequest(http.MethodPost, "/api/v1/notifications/read", bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			engine.ServeHTTP(rec, req)

			assert.Equal(t, tc.wantStatus, rec.Code, "body=%s", rec.Body.String())
			assert.Equal(t, tc.wantUnread, unreadIDs(t, db))
		})
	}
}
