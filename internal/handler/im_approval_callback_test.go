package handler

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/im/approvalcard"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func TestIMApprovalCallbackHTTPZeroTrustStatuses(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.User{}, &types.ExternalIdentity{}, &types.IMApprovalCard{}, &types.Tenant{}, &types.TenantMember{}))

	const secret = "handler-test-secret-159"
	t.Setenv("DINGTALK_APPROVAL_CALLBACK_SECRET", secret)
	t.Setenv("RATE_LIMIT_IM_APPROVAL_MAX", "3")
	t.Setenv("RATE_LIMIT_IM_APPROVAL_WINDOW_SEC", "60")

	cardRepo := repository.NewIMApprovalCardRepository(db)
	identityRepo := repository.NewExternalIdentityRepository(db)
	userRepo := repository.NewUserRepository(db)
	tenantRepo := repository.NewTenantRepository(db)
	memberSvc := service.NewTenantMemberService(repository.NewTenantMemberRepository(db), nil, nil, nil)

	svc := service.NewIMApprovalCardService(db, cardRepo, identityRepo, userRepo, tenantRepo, memberSvc, nil, nil, nil, nil).
		WithSecretResolver(func(_ context.Context, ch string) (approvalcard.ApprovalChannelSecrets, error) {
			if ch == types.IMApprovalChannelDingTalk {
				return approvalcard.ApprovalChannelSecrets{DingTalkSecret: secret}, nil
			}
			return approvalcard.ApprovalChannelSecrets{}, nil
		})

	h := NewIMApprovalCallbackHandler(svc)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	// Registered BEFORE any Auth middleware (unauthenticated IM callback endpoint)
	r.POST("/api/v1/im/callbacks/:channel/approval", middleware.IMApprovalCallbackRateLimit(), h.HandleApprovalCallback)

	// 1. Forged signature -> 401 without JWT header
	w1 := httptest.NewRecorder()
	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/im/callbacks/dingtalk/approval",
		bytes.NewBufferString(`{"external_user_id":"dt-x","action_nonce":"n1","decision":"approve"}`))
	req1.RemoteAddr = "10.99.0.1:12345"
	req1.Header.Set("timestamp", strconv.FormatInt(time.Now().UnixMilli(), 10))
	req1.Header.Set("sign", "forged-bad-sign")
	r.ServeHTTP(w1, req1)
	require.Equal(t, http.StatusUnauthorized, w1.Code)

	// 2. Valid signature, unmapped user -> 403
	nowMs := strconv.FormatInt(time.Now().UnixMilli(), 10)
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(nowMs + "\n" + secret))
	validSign := base64.StdEncoding.EncodeToString(m.Sum(nil))

	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/im/callbacks/dingtalk/approval",
		bytes.NewBufferString(`{"external_user_id":"dt-unmapped","action_nonce":"n1","decision":"approve"}`))
	req2.RemoteAddr = "10.99.0.1:12345"
	req2.Header.Set("timestamp", nowMs)
	req2.Header.Set("sign", validSign)
	r.ServeHTTP(w2, req2)
	require.Equal(t, http.StatusForbidden, w2.Code)

	// 3. Burst hits rate limit -> 429
	w3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodPost, "/api/v1/im/callbacks/dingtalk/approval", bytes.NewBufferString(`{}`))
	req3.RemoteAddr = "10.99.0.1:12345"
	r.ServeHTTP(w3, req3)
	require.Equal(t, http.StatusUnauthorized, w3.Code)

	w4 := httptest.NewRecorder()
	req4 := httptest.NewRequest(http.MethodPost, "/api/v1/im/callbacks/dingtalk/approval", bytes.NewBufferString(`{}`))
	req4.RemoteAddr = "10.99.0.1:12345"
	r.ServeHTTP(w4, req4)
	require.Equal(t, http.StatusTooManyRequests, w4.Code)
}
