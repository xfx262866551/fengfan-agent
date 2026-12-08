package service

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
)

// 钉钉通讯录事件订阅（tasks.md 任务6 的增量通道）：
//
// 钉钉把通讯录变更（user_add_org / user_leave_org / org_dept_create …）
// 以**加密回调**推给注册的回调地址。安全模型：
//   - 先校验 msg_signature（sha1 排序拼接 token/timestamp/nonce/encrypt）；
//   - 再用 aes_key 解密载荷，取 corp_id 与事件列表；
//   - **绝不信任事件载荷里的权限语义**：事件只当作"该去重新对账"的信号，
//     真实数据仍从钉钉 API 拉取。这样即使有人拿到回调地址并构造合法签名
//     （需要 token），也无法凭构造的事件直接授予或撤销内部权限。
//
// 防抖：短时间内多个事件合并为一次对账（DingTalk 常成批推送）。

// ErrInvalidDingTalkCallback 签名或载荷无效（调用方按 401/400 处理，不泄露细节）。
var ErrInvalidDingTalkCallback = errors.New("dingtalk callback: invalid signature or payload")

// DingTalkCallbackConfig 是回调凭据（钉钉开发者后台「事件订阅」页可查）。
type DingTalkCallbackConfig struct {
	Token   string
	AESKey  string
	CorpID  string
	AgentID string
}

// NewDingTalkCallbackConfigFromEnv 读取 DINGTALK_CALLBACK_TOKEN /
// DINGTALK_CALLBACK_AES_KEY（可选 DINGTALK_CORP_ID）。凭据不全都返回 nil。
func NewDingTalkCallbackConfigFromEnv() *DingTalkCallbackConfig {
	token := strings.TrimSpace(os.Getenv("DINGTALK_CALLBACK_TOKEN"))
	aesKey := strings.TrimSpace(os.Getenv("DINGTALK_CALLBACK_AES_KEY"))
	if token == "" || aesKey == "" {
		return nil
	}
	return &DingTalkCallbackConfig{
		Token: token, AESKey: aesKey,
		CorpID:  strings.TrimSpace(os.Getenv("DINGTALK_CORP_ID")),
		AgentID: strings.TrimSpace(os.Getenv("DINGTALK_AGENT_ID")),
	}
}

// dingTalkEncryptedCallback 是钉钉推送的加密信封。
type dingTalkEncryptedCallback struct {
	Encrypt      string `json:"encrypt"`
	MsgSignature string `json:"msg_signature"`
	Signature    string `json:"signature"`
	TimeStamp    string `json:"timeStamp"`
	Timestamp    string `json:"timestamp"`
	Nonce        string `json:"nonce"`
}

// dingTalkDirectoryEvent 是解密后的通讯录事件载荷（只取需要的字段）。
type dingTalkDirectoryEvent struct {
	EventType string   `json:"EventType"`
	EventID   string   `json:"EventId"`
	CorpID    string   `json:"CorpId"`
	DeptID    []int64  `json:"DeptId"`
	UserID    []string `json:"UserId"`
}

const dingTalkCallbackReplayWindow = 5 * time.Minute

func parseDingTalkCallbackTimestamp(tsStr string) (time.Time, bool) {
	tsStr = strings.TrimSpace(tsStr)
	if tsStr == "" {
		return time.Time{}, false
	}
	v, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil || v <= 0 {
		return time.Time{}, false
	}
	if v > 1_000_000_000_000 {
		return time.UnixMilli(v), true
	}
	return time.Unix(v, 0), true
}

// VerifyAndDecrypt 兼容旧签名（无 URL Query 参数且不强制当前时间窗，供存量单测调用）。
func (c *DingTalkCallbackConfig) VerifyAndDecrypt(body []byte) ([]dingTalkDirectoryEvent, error) {
	events, _, err := c.verifyAndDecryptInternal("", "", "", body, time.Time{}, false)
	return events, err
}

// VerifyAndDecryptRequest 合并钉钉开放平台 URL Query 参数（signature/timestamp/nonce）与请求体，
// 强制 ±5 分钟防重放窗口，并识别 check_url 握手事件。
func (c *DingTalkCallbackConfig) VerifyAndDecryptRequest(
	querySig, queryTS, queryNonce string, body []byte, now time.Time,
) ([]dingTalkDirectoryEvent, bool, error) {
	if now.IsZero() {
		now = time.Now()
	}
	return c.verifyAndDecryptInternal(querySig, queryTS, queryNonce, body, now, true)
}

func (c *DingTalkCallbackConfig) verifyAndDecryptInternal(
	querySig, queryTS, queryNonce string, body []byte, now time.Time, enforceReplayWindow bool,
) ([]dingTalkDirectoryEvent, bool, error) {
	if c == nil || c.Token == "" || c.AESKey == "" {
		return nil, false, ErrInvalidDingTalkCallback
	}
	var envelope dingTalkEncryptedCallback
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, false, ErrInvalidDingTalkCallback
	}
	if envelope.MsgSignature == "" {
		envelope.MsgSignature = envelope.Signature
	}
	if querySig != "" {
		envelope.MsgSignature = querySig
	}
	if envelope.TimeStamp == "" {
		envelope.TimeStamp = envelope.Timestamp
	}
	if queryTS != "" {
		envelope.TimeStamp = queryTS
	}
	if queryNonce != "" {
		envelope.Nonce = queryNonce
	}
	if envelope.Encrypt == "" || envelope.MsgSignature == "" {
		return nil, false, ErrInvalidDingTalkCallback
	}
	if enforceReplayWindow {
		if envelope.TimeStamp == "" || envelope.Nonce == "" {
			return nil, false, ErrInvalidDingTalkCallback
		}
		ts, ok := parseDingTalkCallbackTimestamp(envelope.TimeStamp)
		if !ok {
			return nil, false, ErrInvalidDingTalkCallback
		}
		delta := now.Sub(ts)
		if delta < 0 {
			delta = -delta
		}
		if delta > dingTalkCallbackReplayWindow {
			logger.Warnf(context.Background(), "[dingtalk-directory] callback timestamp outside replay window")
			return nil, false, ErrInvalidDingTalkCallback
		}
	}
	if !c.verifySignature(envelope) {
		logger.Warnf(context.Background(), "[dingtalk-directory] callback signature mismatch")
		return nil, false, ErrInvalidDingTalkCallback
	}
	plaintext, envelopeCorpID, err := c.decrypt(envelope.Encrypt)
	if err != nil {
		return nil, false, ErrInvalidDingTalkCallback
	}
	events, err := parseDingTalkEvents(plaintext)
	if err != nil {
		return nil, false, ErrInvalidDingTalkCallback
	}
	if c.CorpID != "" {
		if envelopeCorpID != "" && envelopeCorpID != c.CorpID {
			logger.Warnf(context.Background(),
				"[dingtalk-directory] callback envelope corp mismatch: got=%s want=%s",
				envelopeCorpID, c.CorpID)
			return nil, false, ErrInvalidDingTalkCallback
		}
		for _, ev := range events {
			if ev.CorpID != "" && ev.CorpID != c.CorpID {
				logger.Warnf(context.Background(),
					"[dingtalk-directory] callback event corp mismatch: got=%s want=%s", ev.CorpID, c.CorpID)
				return nil, false, ErrInvalidDingTalkCallback
			}
		}
	}
	isCheckURL := len(events) > 0
	for _, ev := range events {
		if ev.EventType != "check_url" {
			isCheckURL = false
			break
		}
	}
	return events, isCheckURL, nil
}

// BuildEncryptedAck 生成钉钉开放平台订阅握手与回调要求的标准加密响应体（默认明文 "success"）。
func (c *DingTalkCallbackConfig) BuildEncryptedAck(msg string, now time.Time) (map[string]string, error) {
	if c == nil || c.Token == "" || c.AESKey == "" {
		return nil, ErrInvalidDingTalkCallback
	}
	if msg == "" {
		msg = "success"
	}
	if now.IsZero() {
		now = time.Now()
	}
	key, err := base64.StdEncoding.DecodeString(c.AESKey + "=")
	if err != nil {
		if key, err = base64.StdEncoding.DecodeString(c.AESKey); err != nil {
			return nil, err
		}
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("dingtalk callback: aes key must be 32 bytes, got %d", len(key))
	}
	var random16 [16]byte
	if _, err := io.ReadFull(rand.Reader, random16[:]); err != nil {
		return nil, err
	}
	msgBytes := []byte(msg)
	corpBytes := []byte(c.CorpID)
	raw := make([]byte, 0, 16+4+len(msgBytes)+len(corpBytes)+aes.BlockSize)
	raw = append(raw, random16[:]...)
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(msgBytes)))
	raw = append(raw, lenBuf[:]...)
	raw = append(raw, msgBytes...)
	raw = append(raw, corpBytes...)

	padLen := aes.BlockSize - (len(raw) % aes.BlockSize)
	if padLen == 0 {
		padLen = aes.BlockSize
	}
	raw = append(raw, bytes.Repeat([]byte{byte(padLen)}, padLen)...)

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	ciphertext := make([]byte, len(raw))
	cipher.NewCBCEncrypter(block, key[:aes.BlockSize]).CryptBlocks(ciphertext, raw)
	encStr := base64.StdEncoding.EncodeToString(ciphertext)

	var nonceBytes [8]byte
	_, _ = io.ReadFull(rand.Reader, nonceBytes[:])
	nonceStr := fmt.Sprintf("%x", nonceBytes[:])
	tsStr := strconv.FormatInt(now.UnixMilli(), 10)

	parts := []string{c.Token, tsStr, nonceStr, encStr}
	sort.Strings(parts)
	sum := sha1.Sum([]byte(strings.Join(parts, "")))
	sig := fmt.Sprintf("%x", sum)

	return map[string]string{
		"msg_signature": sig,
		"timeStamp":     tsStr,
		"nonce":         nonceStr,
		"encrypt":       encStr,
	}, nil
}

// verifySignature 计算并恒时比较 msg_signature：
// sha1 拼接顺序 = 字典序排序后的 token/timestamp/nonce/encrypt。
//
// 注意：SHA-1 是钉钉开放平台**协议规定**的签名算法（与其文档一致），
// 不是本实现的选择——换成 SHA-256 会导致所有合法回调验签失败。
// 因此安全边界不依赖 SHA-1 的抗碰撞性：签名只是第一道门，真正的作用是
//
//	(1) 证明请求方知道 callback token（共享密钥，无法从公网猜测）；
//	(2) 之后的 AES-CBC 解密再校验 corp_id；
//	(3) 事件载荷从不直接改动权限，只触发重新对账（见文件头）。
//
// 也就是说，即使将来有人能用 SHA-1 碰撞构造出同一 digest，他能做的也只是
// 让一次对账被触发，而拿不到任何额外权限。
func (c *DingTalkCallbackConfig) verifySignature(envelope dingTalkEncryptedCallback) bool {
	parts := []string{c.Token, envelope.TimeStamp, envelope.Nonce, envelope.Encrypt}
	sort.Strings(parts)
	sum := sha1.Sum([]byte(strings.Join(parts, "")))
	expected := fmt.Sprintf("%x", sum)
	return subtle.ConstantTimeCompare([]byte(expected), []byte(strings.ToLower(envelope.MsgSignature))) == 1
}

// decrypt 用 aes_key 解 PKCS7 填充的 AES-CBC 载荷，
// 明文结构：random(16) + msgLen(4, 大端) + msg + corpId。
// 返回 msg 与明文尾部的 corpId（钉钉协议强制写入，不依赖事件 JSON 字段）。
func (c *DingTalkCallbackConfig) decrypt(encrypted string) (message []byte, corpID string, err error) {
	// 钉钉给的 aes_key 是 base64 去掉 padding 的 43 字符，补齐后 32 字节。
	key, err := base64.StdEncoding.DecodeString(c.AESKey + "=")
	if err != nil {
		// 也接受已带 padding 的写法
		if key, err = base64.StdEncoding.DecodeString(c.AESKey); err != nil {
			return nil, "", err
		}
	}
	if len(key) != 32 {
		return nil, "", fmt.Errorf("dingtalk callback: aes key must be 32 bytes, got %d", len(key))
	}
	ciphertext, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		return nil, "", err
	}
	if len(ciphertext) == 0 || len(ciphertext)%aes.BlockSize != 0 {
		return nil, "", errors.New("dingtalk callback: ciphertext not block aligned")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, "", err
	}
	iv := key[:aes.BlockSize]
	plain := make([]byte, len(ciphertext))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, ciphertext)
	plain, err = pkcs7Unpad(plain, aes.BlockSize)
	if err != nil {
		return nil, "", err
	}
	if len(plain) < 20 {
		return nil, "", errors.New("dingtalk callback: plaintext too short")
	}
	msgLen := int(binary.BigEndian.Uint32(plain[16:20]))
	if msgLen <= 0 || 20+msgLen > len(plain) {
		return nil, "", errors.New("dingtalk callback: bad message length")
	}
	// 剩余部分是 corpId（可能为空——老版本或不带该字段的回调）。
	return plain[20 : 20+msgLen], string(bytes.TrimSpace(plain[20+msgLen:])), nil
}

// pkcs7Unpad 去除 PKCS#7 填充（严格校验，坏填充一律报错）。
func pkcs7Unpad(data []byte, blockSize int) ([]byte, error) {
	if len(data) == 0 || len(data)%blockSize != 0 {
		return nil, errors.New("pkcs7: invalid length")
	}
	pad := int(data[len(data)-1])
	if pad == 0 || pad > blockSize || pad > len(data) {
		return nil, errors.New("pkcs7: invalid padding")
	}
	for _, b := range data[len(data)-pad:] {
		if int(b) != pad {
			return nil, errors.New("pkcs7: inconsistent padding")
		}
	}
	return data[:len(data)-pad], nil
}

// parseDingTalkEvents 解析载荷。兼容两种形态：
//   - {"EventType": "...", "DeptId": [...], "UserId": [...]}（单事件）
//   - {"event_list": [{...}, ...]}（批量）
func parseDingTalkEvents(plaintext []byte) ([]dingTalkDirectoryEvent, error) {
	trimmed := bytes.TrimSpace(plaintext)
	if len(trimmed) == 0 {
		return nil, errors.New("dingtalk callback: empty payload")
	}
	var batch struct {
		EventList []dingTalkDirectoryEvent `json:"event_list"`
		dingTalkDirectoryEvent
	}
	if err := json.Unmarshal(trimmed, &batch); err != nil {
		return nil, err
	}
	if len(batch.EventList) > 0 {
		return batch.EventList, nil
	}
	if batch.EventType == "" && len(batch.UserID) == 0 && len(batch.DeptID) == 0 {
		return nil, errors.New("dingtalk callback: no recognizable event")
	}
	return []dingTalkDirectoryEvent{batch.dingTalkDirectoryEvent}, nil
}

// NewSingleflightIMDirectorySyncer wraps an IMOffboardAwareSyncer with IMDirectorySyncSingleflight
// and adapts it to DirectorySyncer so webhook-triggered reconciliation gets offboard token
// revocation, job-profile writeback, and mutual exclusion with scheduled/manual syncs.
func NewSingleflightIMDirectorySyncer(
	provider string, syncer IMOffboardAwareSyncer, sf *IMDirectorySyncSingleflight,
) DirectorySyncer {
	if syncer == nil {
		return nil
	}
	return &singleflightIMDirectorySyncer{provider: provider, inner: syncer, sf: sf}
}

type singleflightIMDirectorySyncer struct {
	provider string
	inner    IMOffboardAwareSyncer
	sf       *IMDirectorySyncSingleflight
}

func (s *singleflightIMDirectorySyncer) Sync(ctx context.Context) (*DingTalkSyncResult, error) {
	if s.sf != nil {
		release := s.sf.TryAcquire(s.provider)
		if release == nil {
			logger.Infof(ctx, "[%s-directory] webhook reconciliation skipped: sync already in flight", s.provider)
			return &DingTalkSyncResult{}, nil
		}
		defer release()
	}
	res, err := s.inner.Sync(ctx)
	if err != nil {
		return nil, err
	}
	if res == nil || res.DingTalkSyncResult == nil {
		return &DingTalkSyncResult{}, nil
	}
	return res.DingTalkSyncResult, nil
}

// DirectorySyncDebouncer 把短时间内的多个通讯录事件合并为一次对账。
// 事件只作触发信号：真实数据始终由对账重新拉取（见文件头注释）。
type DirectorySyncDebouncer struct {
	syncer DirectorySyncer
	window time.Duration
	now    func() time.Time

	mu      sync.Mutex
	pending bool
	stopped bool
	lastRun time.Time
	timer   *time.Timer
	runCtx  context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

// NewDirectorySyncDebouncer constructs the debouncer. window<=0 defaults to 30s.
func NewDirectorySyncDebouncer(syncer DirectorySyncer, window time.Duration) *DirectorySyncDebouncer {
	if window <= 0 {
		window = 30 * time.Second
	}
	runCtx, cancel := context.WithCancel(context.Background())
	return &DirectorySyncDebouncer{
		syncer: syncer,
		window: window,
		now:    time.Now,
		runCtx: runCtx,
		cancel: cancel,
	}
}

// Trigger schedules one reconciliation. It never runs inline: the HTTP callback
// must answer DingTalk quickly (DingTalk retries on timeout).
func (d *DirectorySyncDebouncer) Trigger(ctx context.Context) {
	if d == nil {
		return
	}
	if d.syncer == nil {
		// 回调凭据配了但 DINGTALK_APP_KEY/SECRET 没配：验签通过却无法对账。
		// 明确告警，避免"回调 200 一切正常"的假象掩盖配置缺失。
		logger.Warnf(ctx,
			"[dingtalk-directory] directory event received but no directory client is configured "+
				"(set DINGTALK_APP_KEY/DINGTALK_APP_SECRET); reconciliation skipped")
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped || d.pending {
		return // 已停机或窗口内已有待执行的对账
	}
	d.pending = true
	d.timer = time.AfterFunc(d.window, func() {
		d.run()
	})
}

// run executes the deferred reconciliation and clears the pending flag.
func (d *DirectorySyncDebouncer) run() {
	d.mu.Lock()
	if d.stopped {
		d.pending = false
		d.mu.Unlock()
		return
	}
	d.pending = false
	d.lastRun = d.now()
	parentCtx := d.runCtx
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	d.wg.Add(1)
	d.mu.Unlock()
	defer d.wg.Done()

	ctx, cancel := context.WithTimeout(parentCtx, 5*time.Minute)
	defer cancel()
	if _, err := d.syncer.Sync(ctx); err != nil {
		logger.Warnf(ctx, "[dingtalk-directory] event-triggered reconciliation failed: %v", err)
		return
	}
	logger.Infof(ctx, "[dingtalk-directory] event-triggered reconciliation done")
}

// Stop cancels pending and in-flight reconciliations and waits for completion (shutdown path).
func (d *DirectorySyncDebouncer) Stop() {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.stopped = true
	if d.timer != nil {
		d.timer.Stop()
	}
	d.pending = false
	cancel := d.cancel
	d.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	d.wg.Wait()
}
