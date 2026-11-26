package handler

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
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
	r.GET("/api/v1/im/callbacks/:channel/approval", middleware.IMApprovalCallbackRateLimit(), h.HandleApprovalCallback)
	r.POST("/api/v1/im/callbacks/:channel/approval", middleware.IMApprovalCallbackRateLimit(), h.HandleApprovalCallback)

	// 1. Forged signature -> 401 without JWT header
	w1 := httptest.NewRecorder()
	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/im/callbacks/dingtalk/approval",
		bytes.NewBufferString(`{"external_user_id":"dt-x","action_nonce":"n1","decision":"approve"}`))
	req1.RemoteAddr = "10.99.0.1:12345"
	req1.Header.Set("timestamp", strconv.FormatInt(time.Now().UnixMilli(), 10))
	req1.Header.Set("sign", "forged-bad-sign")
	req1.Header.Set("X-DingTalk-Body-Sign", "forged-body-sign")
	r.ServeHTTP(w1, req1)
	require.Equal(t, http.StatusUnauthorized, w1.Code)

	// 1b. Valid (timestamp, sign) WITHOUT X-DingTalk-Body-Sign -> 401
	nowMs := strconv.FormatInt(time.Now().UnixMilli(), 10)
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(nowMs + "\n" + secret))
	validSign := base64.StdEncoding.EncodeToString(m.Sum(nil))
	validBody := []byte(`{"external_user_id":"dt-unmapped","action_nonce":"n1","decision":"approve"}`)

	wNoBodySig := httptest.NewRecorder()
	reqNoBodySig := httptest.NewRequest(http.MethodPost, "/api/v1/im/callbacks/dingtalk/approval", bytes.NewBuffer(validBody))
	reqNoBodySig.RemoteAddr = "10.99.0.1:12345"
	reqNoBodySig.Header.Set("timestamp", nowMs)
	reqNoBodySig.Header.Set("sign", validSign)
	r.ServeHTTP(wNoBodySig, reqNoBodySig)
	require.Equal(t, http.StatusUnauthorized, wNoBodySig.Code)

	// 2. Valid signature + body signature, unmapped user -> 403
	bm := hmac.New(sha256.New, []byte(secret))
	bm.Write([]byte(nowMs + "\n"))
	bm.Write(validBody)
	validBodySign := base64.StdEncoding.EncodeToString(bm.Sum(nil))

	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/im/callbacks/dingtalk/approval", bytes.NewBuffer(validBody))
	req2.RemoteAddr = "10.99.0.1:12345"
	req2.Header.Set("timestamp", nowMs)
	req2.Header.Set("sign", validSign)
	req2.Header.Set("X-DingTalk-Body-Sign", validBodySign)
	r.ServeHTTP(w2, req2)
	require.Equal(t, http.StatusForbidden, w2.Code)

	// 3. Burst hits rate limit -> 429
	w4 := httptest.NewRecorder()
	req4 := httptest.NewRequest(http.MethodPost, "/api/v1/im/callbacks/dingtalk/approval", bytes.NewBufferString(`{}`))
	req4.RemoteAddr = "10.99.0.1:12345"
	r.ServeHTTP(w4, req4)
	require.Equal(t, http.StatusTooManyRequests, w4.Code)

	// 4. Oversized >1 MiB body -> 413 Request Entity Too Large
	wBig := httptest.NewRecorder()
	oversized := bytes.Repeat([]byte("a"), (1<<20)+16)
	reqBig := httptest.NewRequest(http.MethodPost, "/api/v1/im/callbacks/feishu/approval", bytes.NewReader(oversized))
	reqBig.RemoteAddr = "10.99.0.2:12345"
	r.ServeHTTP(wBig, reqBig)
	require.Equal(t, http.StatusRequestEntityTooLarge, wBig.Code)

	// 5. Nil body does not panic
	wNil := httptest.NewRecorder()
	reqNil := httptest.NewRequest(http.MethodPost, "/api/v1/im/callbacks/feishu/approval", nil)
	reqNil.Body = nil
	reqNil.RemoteAddr = "10.99.0.2:12345"
	require.NotPanics(t, func() { r.ServeHTTP(wNil, reqNil) })
	require.Equal(t, http.StatusUnauthorized, wNil.Code)

	// 6. Random invalid channel names share _invalid_:<ip> bucket and hit 429
	for i := 0; i < 3; i++ {
		wInv := httptest.NewRecorder()
		reqInv := httptest.NewRequest(http.MethodPost, "/api/v1/im/callbacks/rand-ch-"+strconv.Itoa(i)+"/approval", bytes.NewBufferString(`{}`))
		reqInv.RemoteAddr = "10.99.0.3:12345"
		r.ServeHTTP(wInv, reqInv)
		require.Equal(t, http.StatusBadRequest, wInv.Code)
	}
	wInv429 := httptest.NewRecorder()
	reqInv429 := httptest.NewRequest(http.MethodPost, "/api/v1/im/callbacks/rand-ch-999/approval", bytes.NewBufferString(`{}`))
	reqInv429.RemoteAddr = "10.99.0.3:12345"
	r.ServeHTTP(wInv429, reqInv429)
	require.Equal(t, http.StatusTooManyRequests, wInv429.Code)
}

func TestIMApprovalCallbackWeComGetHandshakeAndNo500Leak(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.User{}, &types.ExternalIdentity{}, &types.IMApprovalCard{}, &types.Tenant{}, &types.TenantMember{}))

	const (
		wcToken  = "wc-tok-handler"
		wcAESRaw = "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"
		wcCorp   = "ww-corp-handler"
	)
	aesKey, err := base64.StdEncoding.DecodeString(wcAESRaw + "=")
	require.NoError(t, err)
	challenge := "wecom-get-challenge-ok"
	var buf bytes.Buffer
	buf.WriteString("0123456789abcdef")
	lenBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(lenBytes, uint32(len(challenge)))
	buf.Write(lenBytes)
	buf.WriteString(challenge)
	buf.WriteString(wcCorp)
	pad := 32 - (buf.Len() % 32)
	for i := 0; i < pad; i++ {
		buf.WriteByte(byte(pad))
	}
	blk, err := aes.NewCipher(aesKey)
	require.NoError(t, err)
	ct := make([]byte, buf.Len())
	cipher.NewCBCEncrypter(blk, aesKey[:aes.BlockSize]).CryptBlocks(ct, buf.Bytes())
	echoB64 := base64.StdEncoding.EncodeToString(ct)
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	nonce := "n-echo"
	parts := []string{wcToken, ts, nonce, echoB64}
	sort.Strings(parts)
	sh := sha1.New()
	sh.Write([]byte(strings.Join(parts, "")))
	sig := hex.EncodeToString(sh.Sum(nil))

	cardRepo := repository.NewIMApprovalCardRepository(db)
	svc := service.NewIMApprovalCardService(db, cardRepo, repository.NewExternalIdentityRepository(db), repository.NewUserRepository(db), repository.NewTenantRepository(db), nil, nil, nil, nil, nil).
		WithSecretResolver(func(_ context.Context, ch string) (approvalcard.ApprovalChannelSecrets, error) {
			if ch == types.IMApprovalChannelWeCom {
				return approvalcard.ApprovalChannelSecrets{
					WeComToken:          wcToken,
					WeComEncodingAESKey: wcAESRaw,
					WeComCorpID:         wcCorp,
				}, nil
			}
			return approvalcard.ApprovalChannelSecrets{}, nil
		})
	h := NewIMApprovalCallbackHandler(svc)
	r := gin.New()
	r.GET("/api/v1/im/callbacks/:channel/approval", h.HandleApprovalCallback)
	r.POST("/api/v1/im/callbacks/:channel/approval", h.HandleApprovalCallback)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/im/callbacks/wecom/approval", nil)
	q := req.URL.Query()
	q.Set("msg_signature", sig)
	q.Set("timestamp", ts)
	q.Set("nonce", nonce)
	q.Set("echostr", echoB64)
	req.URL.RawQuery = q.Encode()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, challenge, w.Body.String())

	// Force an internal DB error after signature verification -> 500 must NOT leak raw err.Error()
	sqlDB, dbErr := db.DB()
	require.NoError(t, dbErr)
	_ = sqlDB.Close()

	plain := `{"external_user_id":"dt-admin","action_nonce":"n500","decision":"approve"}`
	var evBuf bytes.Buffer
	evBuf.WriteString("0123456789abcdef")
	evLen := make([]byte, 4)
	binary.BigEndian.PutUint32(evLen, uint32(len(plain)))
	evBuf.Write(evLen)
	evBuf.WriteString(plain)
	evBuf.WriteString(wcCorp)
	evPad := 32 - (evBuf.Len() % 32)
	for i := 0; i < evPad; i++ {
		evBuf.WriteByte(byte(evPad))
	}
	evCT := make([]byte, evBuf.Len())
	cipher.NewCBCEncrypter(blk, aesKey[:aes.BlockSize]).CryptBlocks(evCT, evBuf.Bytes())
	evB64 := base64.StdEncoding.EncodeToString(evCT)
	evParts := []string{wcToken, ts, nonce, evB64}
	sort.Strings(evParts)
	evSH := sha1.New()
	evSH.Write([]byte(strings.Join(evParts, "")))
	evSig := hex.EncodeToString(evSH.Sum(nil))
	postReq := httptest.NewRequest(http.MethodPost, "/api/v1/im/callbacks/wecom/approval?msg_signature="+evSig+"&timestamp="+ts+"&nonce="+nonce,
		bytes.NewBufferString(`<xml><Encrypt><![CDATA[`+evB64+`]]></Encrypt></xml>`))
	w500 := httptest.NewRecorder()
	r.ServeHTTP(w500, postReq)
	require.Equal(t, http.StatusInternalServerError, w500.Code)
	require.Contains(t, w500.Body.String(), `"internal server error"`)
	require.NotContains(t, w500.Body.String(), "database is closed")
}
