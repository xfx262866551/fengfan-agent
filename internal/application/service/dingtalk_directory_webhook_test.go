package service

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
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 测试用回调凭据（aes_key 必须是 32 字节 base64 去 padding = 43 字符）。
var testCallbackKey = "0123456789abcdef0123456789abcdef" // 32 bytes

func testCallbackConfig() *DingTalkCallbackConfig {
	return &DingTalkCallbackConfig{
		Token:  "test-token",
		AESKey: base64.StdEncoding.EncodeToString([]byte(testCallbackKey))[:43],
		CorpID: "ding-corp-1",
	}
}

// encryptDingTalkPayload 复刻钉钉的加密格式，用于构造合法回调：
// plaintext = random(16) + msgLen(4,BE) + msg + corpId，AES-CBC + PKCS7。
func encryptDingTalkPayload(t *testing.T, aesKey43, msg, corpID string) (string, error) {
	t.Helper()
	key, err := base64.StdEncoding.DecodeString(aesKey43 + "=")
	require.NoError(t, err)
	require.Len(t, key, 32)

	body := []byte(msg)
	plain := make([]byte, 0, 20+len(body)+len(corpID))
	plain = append(plain, bytes.Repeat([]byte{0x11}, 16)...)
	lenBuf := make([]byte, 4)
	binary.BigEndian.PutUint32(lenBuf, uint32(len(body)))
	plain = append(plain, lenBuf...)
	plain = append(plain, body...)
	plain = append(plain, []byte(corpID)...)

	// PKCS7 填充
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	plain = append(plain, bytes.Repeat([]byte{byte(pad)}, pad)...)

	block, err := aes.NewCipher(key)
	require.NoError(t, err)
	out := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, key[:aes.BlockSize]).CryptBlocks(out, plain)
	return base64.StdEncoding.EncodeToString(out), nil
}

func signCallback(token, ts, nonce, encrypt string) string {
	parts := []string{token, ts, nonce, encrypt}
	sort.Strings(parts)
	sum := sha1.Sum([]byte(strings.Join(parts, "")))
	return fmt.Sprintf("%x", sum)
}

func buildCallbackBody(t *testing.T, cfg *DingTalkCallbackConfig, eventJSON, corpID string) []byte {
	t.Helper()
	encrypt, err := encryptDingTalkPayload(t, cfg.AESKey, eventJSON, corpID)
	require.NoError(t, err)
	ts, nonce := "1700000000", "nonce-1"
	envelope := map[string]string{
		"encrypt":       encrypt,
		"msg_signature": signCallback(cfg.Token, ts, nonce, encrypt),
		"timeStamp":     ts,
		"nonce":         nonce,
	}
	body, err := json.Marshal(envelope)
	require.NoError(t, err)
	return body
}

// 正例：合法签名 + 正确 corp → 解出事件
func TestDingTalkCallbackVerifyAndDecrypt(t *testing.T) {
	cfg := testCallbackConfig()
	body := buildCallbackBody(t, cfg,
		`{"EventType":"user_add_org","UserId":["u1"],"CorpId":"ding-corp-1"}`, "ding-corp-1")

	events, err := cfg.VerifyAndDecrypt(body)
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, "user_add_org", events[0].EventType)
	assert.Equal(t, []string{"u1"}, events[0].UserID)
}

// 正例：批量事件形态 event_list
func TestDingTalkCallbackBatchEvents(t *testing.T) {
	cfg := testCallbackConfig()
	body := buildCallbackBody(t, cfg,
		`{"event_list":[{"EventType":"user_leave_org","UserId":["u2"]},{"EventType":"org_dept_create","DeptId":[10]}]}`,
		"ding-corp-1")
	events, err := cfg.VerifyAndDecrypt(body)
	require.NoError(t, err)
	require.Len(t, events, 2)
	assert.Equal(t, "user_leave_org", events[0].EventType)
	assert.Equal(t, []int64{10}, events[1].DeptID)
}

// 负例：签名被篡改 → 拒绝
func TestDingTalkCallbackRejectsBadSignature(t *testing.T) {
	cfg := testCallbackConfig()
	body := buildCallbackBody(t, cfg, `{"EventType":"user_add_org","UserId":["u1"]}`, "ding-corp-1")
	var envelope map[string]string
	require.NoError(t, json.Unmarshal(body, &envelope))
	envelope["msg_signature"] = strings.Repeat("0", 40)
	tampered, err := json.Marshal(envelope)
	require.NoError(t, err)

	_, err = cfg.VerifyAndDecrypt(tampered)
	assert.ErrorIs(t, err, ErrInvalidDingTalkCallback)
}

// 负例：别家企业的 corp_id → 拒绝（即使签名与密钥都对）
func TestDingTalkCallbackRejectsForeignCorp(t *testing.T) {
	cfg := testCallbackConfig()
	// 用正确 token/key 签名，但载荷里的 corp 不是本企业的
	body := buildCallbackBody(t, cfg, `{"EventType":"user_add_org","UserId":["u1"]}`, "other-corp")
	_, err := cfg.VerifyAndDecrypt(body)
	assert.ErrorIs(t, err, ErrInvalidDingTalkCallback)
}

// 负例：未配置凭据 → 一律拒绝（fail-closed）
func TestDingTalkCallbackDisabledWithoutConfig(t *testing.T) {
	var cfg *DingTalkCallbackConfig
	_, err := cfg.VerifyAndDecrypt([]byte(`{}`))
	assert.ErrorIs(t, err, ErrInvalidDingTalkCallback)

	assert.Nil(t, NewDingTalkCallbackConfigFromEnv())
}

// 负例：非 JSON / 缺字段
func TestDingTalkCallbackRejectsMalformed(t *testing.T) {
	cfg := testCallbackConfig()
	for _, body := range []string{``, `not-json`, `{}`, `{"encrypt":"x"}`} {
		_, err := cfg.VerifyAndDecrypt([]byte(body))
		assert.ErrorIs(t, err, ErrInvalidDingTalkCallback, "body=%q", body)
	}
}

// PKCS7 填充校验：坏填充必须报错（不能静默截断）
func TestPKCS7UnpadStrict(t *testing.T) {
	_, err := pkcs7Unpad([]byte{1, 2, 3}, 16)
	assert.Error(t, err, "未对齐长度")
	_, err = pkcs7Unpad(bytes.Repeat([]byte{0xff}, 16), 16)
	assert.Error(t, err, "填充值越界")
	ok := append(bytes.Repeat([]byte{0x00}, 15), 0x01)
	out, err := pkcs7Unpad(ok, 16)
	require.NoError(t, err)
	assert.Len(t, out, 15)
}

// 防抖：窗口内多次触发只对账一次
func TestDirectorySyncDebouncerCoalesces(t *testing.T) {
	var runs int64
	syncer := &countingSyncer{onSync: func() { atomic.AddInt64(&runs, 1) }}
	d := NewDirectorySyncDebouncer(syncer, 40*time.Millisecond)
	t.Cleanup(d.Stop)

	for i := 0; i < 5; i++ {
		d.Trigger(context.Background())
	}
	require.Eventually(t, func() bool { return atomic.LoadInt64(&runs) == 1 },
		time.Second, 10*time.Millisecond, "5 次触发应合并为 1 次对账")
	time.Sleep(80 * time.Millisecond)
	assert.Equal(t, int64(1), atomic.LoadInt64(&runs), "不应重复对账")
}

// 防抖：Stop 后不再执行
func TestDirectorySyncDebouncerStopCancels(t *testing.T) {
	var runs int64
	syncer := &countingSyncer{onSync: func() { atomic.AddInt64(&runs, 1) }}
	d := NewDirectorySyncDebouncer(syncer, 30*time.Millisecond)
	d.Trigger(context.Background())
	d.Stop()
	time.Sleep(80 * time.Millisecond)
	assert.Zero(t, atomic.LoadInt64(&runs))
}

type countingSyncer struct{ onSync func() }

func (c *countingSyncer) Sync(context.Context) (*DingTalkSyncResult, error) {
	if c.onSync != nil {
		c.onSync()
	}
	return &DingTalkSyncResult{}, nil
}
