package middleware

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/authrevocation"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func makeRawTestJWT(userID string, iat int64) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payloadBytes, _ := json.Marshal(map[string]any{
		"user_id": userID,
		"iat":     iat,
		"exp":     iat + 3600,
	})
	payload := base64.RawURLEncoding.EncodeToString(payloadBytes)
	return fmt.Sprintf("%s.%s.sig", header, payload)
}

type revocationTokenUserService struct {
	dispatchUserService
	tokenTenantID uint64
}

func (s *revocationTokenUserService) ValidateToken(_ context.Context, token string) (*types.User, uint64, error) {
	uid, _, ok := extractJWTSubjectAndIAT(token)
	if !ok {
		return nil, 0, context.Canceled
	}
	u, err := s.GetUserByID(context.Background(), uid)
	if err != nil {
		return nil, 0, err
	}
	return u, s.tokenTenantID, nil
}

func TestAuthWithRevocationRejectsWithinOneSecond(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := authrevocation.NewStore(nil)
	members := newFakeMemberService()
	members.seedActive("u-offboard", 7, types.TenantRoleContributor)
	users := map[string]*types.User{
		"u-offboard": {ID: "u-offboard", TenantID: 7, IsActive: true},
	}

	r := gin.New()
	r.Use(AuthWithRevocation(
		&fakeTenantService{tenant: &types.Tenant{ID: 7}},
		&revocationTokenUserService{
			dispatchUserService: dispatchUserService{t: t, users: users},
			tokenTenantID:       7,
		},
		members,
		nil,
		nil,
		cfgWithRBAC(true),
		store,
	))
	r.GET("/api/v1/knowledge-bases", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	issuedAt := time.Now().Unix()
	jwtToken := makeRawTestJWT("u-offboard", issuedAt)

	// 1. 离职前正常放行
	w1 := httptest.NewRecorder()
	req1 := httptest.NewRequest(http.MethodGet, "/api/v1/knowledge-bases", nil)
	req1.Header.Set("Authorization", "Bearer "+jwtToken)
	r.ServeHTTP(w1, req1)
	require.Equal(t, http.StatusOK, w1.Code)

	// 2. 写入吊销水位，验证即刻（远小于 1s）401 拦截
	start := time.Now()
	require.NoError(t, store.MarkRevoked(context.Background(), "u-offboard", time.Unix(issuedAt, 0).UTC()))

	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/knowledge-bases", nil)
	req2.Header.Set("Authorization", "Bearer "+jwtToken)
	r.ServeHTTP(w2, req2)
	require.Equal(t, http.StatusUnauthorized, w2.Code)
	require.Less(t, time.Since(start), time.Second)
}

type countingRejectUserService struct {
	dispatchUserService
}

func (s *countingRejectUserService) ValidateToken(_ context.Context, _ string) (*types.User, uint64, error) {
	return nil, 0, context.Canceled
}

func TestAuthWithRevocationIgnoresForgedTokensAndUnifies401Message(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := authrevocation.NewStore(nil)
	members := newFakeMemberService()
	members.seedActive("u-rev", 7, types.TenantRoleContributor)
	revokedAt := time.Now().UTC()
	users := map[string]*types.User{
		"u-rev": {ID: "u-rev", TenantID: 7, IsActive: true},
	}

	// Forged token fails ValidateToken and receives the same 401 message without touching revocation state.
	rForged := gin.New()
	rForged.Use(AuthWithRevocation(
		&fakeTenantService{tenant: &types.Tenant{ID: 7}},
		&countingRejectUserService{dispatchUserService: dispatchUserService{t: t, users: users}},
		members, nil, nil, cfgWithRBAC(true), store,
	))
	rForged.GET("/api/v1/knowledge-bases", func(c *gin.Context) { c.Status(http.StatusOK) })

	forgedJWT := makeRawTestJWT("u-rev", revokedAt.Unix())
	wForged := httptest.NewRecorder()
	reqForged := httptest.NewRequest(http.MethodGet, "/api/v1/knowledge-bases", nil)
	reqForged.Header.Set("Authorization", "Bearer "+forgedJWT)
	rForged.ServeHTTP(wForged, reqForged)
	require.Equal(t, http.StatusUnauthorized, wForged.Code)

	// Revoked valid token also receives the unified invalid/expired token 401 message (no oracle).
	require.NoError(t, store.MarkRevoked(context.Background(), "u-rev", revokedAt))
	rValid := gin.New()
	rValid.Use(AuthWithRevocation(
		&fakeTenantService{tenant: &types.Tenant{ID: 7}},
		&revocationTokenUserService{dispatchUserService: dispatchUserService{t: t, users: users}, tokenTenantID: 7},
		members, nil, nil, cfgWithRBAC(true), store,
	))
	rValid.GET("/api/v1/knowledge-bases", func(c *gin.Context) { c.Status(http.StatusOK) })

	wValid := httptest.NewRecorder()
	reqValid := httptest.NewRequest(http.MethodGet, "/api/v1/knowledge-bases", nil)
	reqValid.Header.Set("Authorization", "Bearer "+forgedJWT)
	rValid.ServeHTTP(wValid, reqValid)
	require.Equal(t, http.StatusUnauthorized, wValid.Code)
	require.Equal(t, wForged.Body.String(), wValid.Body.String())
}

func TestAuthWithRevocationFallsBackToDBWatermarkWhenCacheCold(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := authrevocation.NewStore(nil)
	members := newFakeMemberService()
	members.seedActive("u-cold", 7, types.TenantRoleContributor)
	revokedAt := time.Now().UTC()
	users := map[string]*types.User{
		"u-cold": {
			ID:                 "u-cold",
			TenantID:           7,
			IsActive:           true,
			TokensRevokedAfter: &revokedAt,
		},
	}

	r := gin.New()
	r.Use(AuthWithRevocation(
		&fakeTenantService{tenant: &types.Tenant{ID: 7}},
		&revocationTokenUserService{
			dispatchUserService: dispatchUserService{t: t, users: users},
			tokenTenantID:       7,
		},
		members,
		nil,
		nil,
		cfgWithRBAC(true),
		store,
	))
	r.GET("/api/v1/knowledge-bases", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	jwtToken := makeRawTestJWT("u-cold", revokedAt.Unix())
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/knowledge-bases", nil)
	req.Header.Set("Authorization", "Bearer "+jwtToken)
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusUnauthorized, w.Code)
	require.True(t, store.IsRevoked(context.Background(), "u-cold", revokedAt.Unix()))
}
