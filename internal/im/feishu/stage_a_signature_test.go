package feishu

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func encryptFeishuTestBody(t *testing.T, encryptKey, plain string) string {
	t.Helper()
	keyHash := sha256.Sum256([]byte(encryptKey))
	block, err := aes.NewCipher(keyHash[:])
	require.NoError(t, err)
	iv := make([]byte, aes.BlockSize)
	raw := []byte(plain)
	pad := aes.BlockSize - (len(raw) % aes.BlockSize)
	raw = append(raw, bytes.Repeat([]byte{byte(pad)}, pad)...)
	ct := make([]byte, len(raw))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(ct, raw)
	return base64.StdEncoding.EncodeToString(append(iv, ct...))
}

func TestStageAFeishuVerifyCallbackEnforcesSignatureAndReplayWindow(t *testing.T) {
	gin.SetMode(gin.TestMode)
	adapter, err := NewAdapter(RegionFeishu, "cli_a", "sec", "v-tok", "enc-secret-key", "")
	require.NoError(t, err)

	enc := encryptFeishuTestBody(t, "enc-secret-key", `{"header":{"token":"v-tok","event_type":"im.message.receive_v1"}}`)
	rawBody := fmt.Sprintf(`{"encrypt":%q}`, enc)

	// 1. Missing X-Lark-Signature must fail
	w1 := httptest.NewRecorder()
	c1, _ := gin.CreateTestContext(w1)
	c1.Request = httptest.NewRequest(http.MethodPost, "/callback", bytes.NewBufferString(rawBody))
	assert.ErrorContains(t, adapter.VerifyCallback(c1), "missing Feishu signature headers")

	// 2. Expired timestamp (>5m) must fail
	oldTS := strconv.FormatInt(time.Now().Add(-10*time.Minute).Unix(), 10)
	nonce := "n-1"
	sumOld := sha256.Sum256([]byte(oldTS + nonce + "enc-secret-key" + rawBody))
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest(http.MethodPost, "/callback", bytes.NewBufferString(rawBody))
	c2.Request.Header.Set("X-Lark-Request-Timestamp", oldTS)
	c2.Request.Header.Set("X-Lark-Request-Nonce", nonce)
	c2.Request.Header.Set("X-Lark-Signature", fmt.Sprintf("%x", sumOld))
	assert.ErrorContains(t, adapter.VerifyCallback(c2), "replay window")

	// 3. Valid fresh signature passes
	nowTS := strconv.FormatInt(time.Now().Unix(), 10)
	sumValid := sha256.Sum256([]byte(nowTS + nonce + "enc-secret-key" + rawBody))
	w3 := httptest.NewRecorder()
	c3, _ := gin.CreateTestContext(w3)
	c3.Request = httptest.NewRequest(http.MethodPost, "/callback", bytes.NewBufferString(rawBody))
	c3.Request.Header.Set("X-Lark-Request-Timestamp", nowTS)
	c3.Request.Header.Set("X-Lark-Request-Nonce", nonce)
	c3.Request.Header.Set("X-Lark-Signature", fmt.Sprintf("%x", sumValid))
	assert.NoError(t, adapter.VerifyCallback(c3))

	// 4. Plaintext downgrade without "encrypt" when encryptKey is configured MUST fail VerifyCallback & ParseCallback (PROD-P1-12)
	plainEvent := `{"header":{"token":"v-tok","event_type":"im.message.receive_v1"}}`
	w4 := httptest.NewRecorder()
	c4, _ := gin.CreateTestContext(w4)
	c4.Request = httptest.NewRequest(http.MethodPost, "/callback", bytes.NewBufferString(plainEvent))
	assert.Error(t, adapter.VerifyCallback(c4))
	_, parseErr := adapter.ParseCallback(c4)
	assert.Error(t, parseErr)
}

func TestStageAFeishuHandleURLVerificationBlocksPlaintextDowngradeAndBadToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	adapter, err := NewAdapter(RegionFeishu, "cli_a", "sec", "v-tok", "enc-secret-key", "")
	require.NoError(t, err)

	// 1. Plaintext challenge when encryptKey is configured must be rejected (downgrade blocked)
	w1 := httptest.NewRecorder()
	c1, _ := gin.CreateTestContext(w1)
	c1.Request = httptest.NewRequest(http.MethodPost, "/cb", bytes.NewBufferString(`{"challenge":"ch-1","token":"v-tok"}`))
	assert.False(t, adapter.HandleURLVerification(c1))

	// 2. Encrypted challenge with wrong verification token must be rejected
	encBadTok := encryptFeishuTestBody(t, "enc-secret-key", `{"challenge":"ch-1","token":"wrong-token"}`)
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest(http.MethodPost, "/cb", bytes.NewBufferString(fmt.Sprintf(`{"encrypt":%q}`, encBadTok)))
	assert.False(t, adapter.HandleURLVerification(c2))

	// 3. Encrypted challenge with valid verification token succeeds
	encGood := encryptFeishuTestBody(t, "enc-secret-key", `{"challenge":"ch-ok","token":"v-tok"}`)
	w3 := httptest.NewRecorder()
	c3, _ := gin.CreateTestContext(w3)
	c3.Request = httptest.NewRequest(http.MethodPost, "/cb", bytes.NewBufferString(fmt.Sprintf(`{"encrypt":%q}`, encGood)))
	assert.True(t, adapter.HandleURLVerification(c3))
	assert.Contains(t, w3.Body.String(), `"challenge":"ch-ok"`)
}
