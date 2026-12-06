package handler

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const cbTestKey = "0123456789abcdef0123456789abcdef"

func cbTestConfig() *service.DingTalkCallbackConfig {
	return &service.DingTalkCallbackConfig{
		Token:  "tok",
		AESKey: base64.StdEncoding.EncodeToString([]byte(cbTestKey))[:43],
		CorpID: "corp-1",
	}
}

func cbEncrypt(t *testing.T, aesKey43, msg, corp string) string {
	t.Helper()
	key, err := base64.StdEncoding.DecodeString(aesKey43 + "=")
	require.NoError(t, err)
	plain := append(bytes.Repeat([]byte{0x22}, 16), 0, 0, 0, 0)
	binary.BigEndian.PutUint32(plain[16:20], uint32(len(msg)))
	plain = append(plain, []byte(msg)...)
	plain = append(plain, []byte(corp)...)
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	plain = append(plain, bytes.Repeat([]byte{byte(pad)}, pad)...)
	block, err := aes.NewCipher(key)
	require.NoError(t, err)
	out := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, key[:16]).CryptBlocks(out, plain)
	return base64.StdEncoding.EncodeToString(out)
}

func cbBody(t *testing.T, cfg *service.DingTalkCallbackConfig, eventJSON string) []byte {
	t.Helper()
	enc := cbEncrypt(t, cfg.AESKey, eventJSON, cfg.CorpID)
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	nonce := "n1"
	// SHA-1 是钉钉开放平台协议规定的 msg_signature 算法（非本项目选择）：
	// 测试必须复刻协议才能构造出生产环境会接受的合法回调。
	parts := []string{cfg.Token, ts, nonce, enc}
	sort.Strings(parts)
	sum := sha1.Sum([]byte(strings.Join(parts, "")))
	body, err := json.Marshal(map[string]string{
		"encrypt": enc, "msg_signature": fmt.Sprintf("%x", sum),
		"timeStamp": ts, "nonce": nonce,
	})
	require.NoError(t, err)
	return body
}

type cbCountingSyncer struct{ n int64 }

func (c *cbCountingSyncer) Sync(context.Context) (*service.DingTalkSyncResult, error) {
	atomic.AddInt64(&c.n, 1)
	return &service.DingTalkSyncResult{}, nil
}

func cbPost(h *DingTalkDirectoryWebhookHandler, body []byte) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/cb", h.Callback)
	req := httptest.NewRequest(http.MethodPost, "/cb", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// 未配置凭据 → 404（视为端点未启用，不暴露存在性）
func TestWebhookCallbackNotFoundWhenUnconfigured(t *testing.T) {
	h := NewDingTalkDirectoryWebhookHandler(nil, nil)
	w := cbPost(h, []byte(`{}`))
	assert.Equal(t, http.StatusNotFound, w.Code)
}

// 验签失败 → 401，且不回显原因
func TestWebhookCallbackUnauthorizedOnBadSignature(t *testing.T) {
	cfg := cbTestConfig()
	h := NewDingTalkDirectoryWebhookHandler(cfg, nil)
	body := cbBody(t, cfg, `{"EventType":"user_add_org","UserId":["u1"]}`)
	var env map[string]string
	require.NoError(t, json.Unmarshal(body, &env))
	env["msg_signature"] = strings.Repeat("a", 40)
	tampered, err := json.Marshal(env)
	require.NoError(t, err)

	w := cbPost(h, tampered)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.NotContains(t, w.Body.String(), "signature")
}

// 合法回调 → 200 且触发一次（防抖后）对账
func TestWebhookCallbackTriggersReconcile(t *testing.T) {
	cfg := cbTestConfig()
	syncer := &cbCountingSyncer{}
	deb := service.NewDirectorySyncDebouncer(syncer, 30*time.Millisecond)
	t.Cleanup(deb.Stop)
	h := NewDingTalkDirectoryWebhookHandler(cfg, deb)

	w := cbPost(h, cbBody(t, cfg, `{"EventType":"user_add_org","UserId":["u1"]}`))
	require.Equal(t, http.StatusOK, w.Code)
	var ack map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &ack))
	assert.Len(t, ack, 4, "DingTalk callback ACK must strictly contain the 4 string keys")
	assert.NotEmpty(t, ack["msg_signature"])
	assert.NotEmpty(t, ack["timeStamp"])
	assert.NotEmpty(t, ack["nonce"])
	assert.NotEmpty(t, ack["encrypt"])

	require.Eventually(t, func() bool { return atomic.LoadInt64(&syncer.n) == 1 },
		time.Second, 10*time.Millisecond)
}

func TestWebhookCallbackQueryParamsCheckURLAndReplayRejection(t *testing.T) {
	cfg := cbTestConfig()
	syncer := &cbCountingSyncer{}
	deb := service.NewDirectorySyncDebouncer(syncer, 20*time.Millisecond)
	t.Cleanup(deb.Stop)
	h := NewDingTalkDirectoryWebhookHandler(cfg, deb)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/cb", h.Callback)

	// 1. check_url with URL query signature/timestamp/nonce returns 200 encrypted ACK without triggering syncer
	encCheck := cbEncrypt(t, cfg.AESKey, `{"EventType":"check_url"}`, cfg.CorpID)
	tsFresh := strconv.FormatInt(time.Now().UnixMilli(), 10)
	nonce := "qnonce"
	parts := []string{cfg.Token, tsFresh, nonce, encCheck}
	sort.Strings(parts)
	sig := fmt.Sprintf("%x", sha1.Sum([]byte(strings.Join(parts, ""))))
	rawBody, _ := json.Marshal(map[string]string{"encrypt": encCheck})

	req1 := httptest.NewRequest(
		http.MethodPost,
		fmt.Sprintf("/cb?signature=%s&timestamp=%s&nonce=%s", sig, tsFresh, nonce),
		bytes.NewReader(rawBody),
	)
	req1.Header.Set("Content-Type", "application/json")
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, req1)
	require.Equal(t, http.StatusOK, w1.Code)
	time.Sleep(50 * time.Millisecond)
	assert.Equal(t, int64(0), atomic.LoadInt64(&syncer.n), "check_url must not trigger directory sync")

	// 2. Stale timestamp (>5m) returns 401
	tsStale := strconv.FormatInt(time.Now().Add(-10*time.Minute).UnixMilli(), 10)
	partsStale := []string{cfg.Token, tsStale, nonce, encCheck}
	sort.Strings(partsStale)
	sigStale := fmt.Sprintf("%x", sha1.Sum([]byte(strings.Join(partsStale, ""))))
	req2 := httptest.NewRequest(
		http.MethodPost,
		fmt.Sprintf("/cb?signature=%s&timestamp=%s&nonce=%s", sigStale, tsStale, nonce),
		bytes.NewReader(rawBody),
	)
	req2.Header.Set("Content-Type", "application/json")
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	assert.Equal(t, http.StatusUnauthorized, w2.Code)
}

// 超大请求体被判为无效（不因体积耗尽内存）
func TestWebhookCallbackRejectsOversizedBody(t *testing.T) {
	cfg := cbTestConfig()
	h := NewDingTalkDirectoryWebhookHandler(cfg, nil)
	huge := bytes.Repeat([]byte("x"), 128<<10)
	w := cbPost(h, huge)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}
