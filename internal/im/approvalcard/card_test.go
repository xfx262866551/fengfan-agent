package approvalcard

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func encryptTestPKCS7(data []byte, blockSize int) []byte {
	pad := blockSize - (len(data) % blockSize)
	if pad == 0 {
		pad = blockSize
	}
	out := make([]byte, len(data)+pad)
	copy(out, data)
	for i := len(data); i < len(out); i++ {
		out[i] = byte(pad)
	}
	return out
}

func TestBuildApprovalCardPayloadsAndPlainTextFallback(t *testing.T) {
	for _, ch := range []string{
		types.IMApprovalChannelDingTalk,
		types.IMApprovalChannelFeishu,
		types.IMApprovalChannelWeCom,
	} {
		spec := types.IMApprovalCardSpec{
			ActionNonce:   "nonce-test-123",
			Channel:       ch,
			ApprovalType:  types.IMApprovalTypeJoinRequest,
			BusinessID:    "req-99",
			TenantID:      11,
			Title:         "入部申请审批",
			Summary:       "申请加入研发部",
			ApplicantName: "张三",
			DetailURL:     "https://ff.local/approvals",
			ExpiresAt:     time.Now().Add(24 * time.Hour),
		}
		payload, err := BuildApprovalCardPayload(spec)
		require.NoError(t, err)
		raw, err := json.Marshal(payload)
		require.NoError(t, err)
		require.Contains(t, string(raw), "nonce-test-123")
		require.Contains(t, string(raw), "通过")
		require.Contains(t, string(raw), "驳回")

		fb := BuildApprovalPlainTextFallback(spec)
		require.Contains(t, fb, "入部申请审批")
		require.Contains(t, fb, "张三")
	}
}

func TestVerifyAndParseDingTalkApprovalCallback(t *testing.T) {
	now := time.Unix(1735000000, 0).UTC()
	secret := "dingtalk-super-secret"
	body := []byte(`{"external_user_id":"dt-admin","action_nonce":"nonce-dt-1","decision":"approve"}`)

	signDing := func(tsMs int64, sec string) (string, string) {
		tsStr := strconv.FormatInt(tsMs, 10)
		m := hmac.New(sha256.New, []byte(sec))
		m.Write([]byte(tsStr + "\n" + sec))
		return tsStr, base64.StdEncoding.EncodeToString(m.Sum(nil))
	}

	tsStr, sig := signDing(now.UnixMilli(), secret)
	hdr := http.Header{}
	hdr.Set("timestamp", tsStr)
	hdr.Set("sign", sig)

	parsed, err := VerifyAndParseApprovalCallback(types.IMApprovalChannelDingTalk, &ApprovalCallbackRawRequest{
		Headers: hdr,
		Body:    body,
		Now:     now,
	}, ApprovalChannelSecrets{DingTalkSecret: secret})
	require.NoError(t, err)
	require.Equal(t, "nonce-dt-1", parsed.ActionNonce)
	require.Equal(t, types.IMApprovalDecisionApprove, parsed.Decision)
	require.Equal(t, "dt-admin", parsed.ExternalUserID)

	_, err = VerifyAndParseApprovalCallback(types.IMApprovalChannelDingTalk, &ApprovalCallbackRawRequest{
		Headers: hdr,
		Body:    body,
		Now:     now,
	}, ApprovalChannelSecrets{})
	require.ErrorIs(t, err, ErrApprovalCallbackUnauthorized)

	forgedHdr := http.Header{}
	forgedHdr.Set("timestamp", tsStr)
	forgedHdr.Set("sign", "Zm9yZ2VkLXNpZ25hdHVyZQ==")
	_, err = VerifyAndParseApprovalCallback(types.IMApprovalChannelDingTalk, &ApprovalCallbackRawRequest{
		Headers: forgedHdr,
		Body:    body,
		Now:     now,
	}, ApprovalChannelSecrets{DingTalkSecret: secret})
	require.ErrorIs(t, err, ErrApprovalCallbackUnauthorized)

	oldTsStr, oldSig := signDing(now.Add(-6*time.Minute).UnixMilli(), secret)
	oldHdr := http.Header{}
	oldHdr.Set("timestamp", oldTsStr)
	oldHdr.Set("sign", oldSig)
	_, err = VerifyAndParseApprovalCallback(types.IMApprovalChannelDingTalk, &ApprovalCallbackRawRequest{
		Headers: oldHdr,
		Body:    body,
		Now:     now,
	}, ApprovalChannelSecrets{DingTalkSecret: secret})
	require.ErrorIs(t, err, ErrApprovalCallbackUnauthorized)
}

func TestVerifyAndParseFeishuApprovalCallback(t *testing.T) {
	now := time.Unix(1735000000, 0).UTC()
	encryptKey := "feishu-encrypt-key-159"
	verifyTok := "feishu-verify-token-159"

	plain := `{"token":"` + verifyTok + `","operator":{"open_id":"ou_feishu_admin"},"action":{"value":{"action_nonce":"nonce-fs-1","decision":"reject"}}}`
	keyHash := sha256.Sum256([]byte(encryptKey))
	block, err := aes.NewCipher(keyHash[:])
	require.NoError(t, err)
	iv := []byte("0123456789abcdef")
	padded := encryptTestPKCS7([]byte(plain), aes.BlockSize)
	ct := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(ct, padded)
	full := append(append([]byte{}, iv...), ct...)
	body, _ := json.Marshal(map[string]string{"encrypt": base64.StdEncoding.EncodeToString(full)})

	ts := strconv.FormatInt(now.Unix(), 10)
	nonce := "fs-nonce"
	h := sha256.New()
	h.Write([]byte(ts + nonce + encryptKey))
	h.Write(body)
	sig := hex.EncodeToString(h.Sum(nil))

	hdr := http.Header{}
	hdr.Set("X-Lark-Request-Timestamp", ts)
	hdr.Set("X-Lark-Request-Nonce", nonce)
	hdr.Set("X-Lark-Signature", sig)

	parsed, err := VerifyAndParseApprovalCallback(types.IMApprovalChannelFeishu, &ApprovalCallbackRawRequest{
		Headers: hdr,
		Body:    body,
		Now:     now,
	}, ApprovalChannelSecrets{FeishuEncryptKey: encryptKey, FeishuVerificationToken: verifyTok})
	require.NoError(t, err)
	require.Equal(t, "nonce-fs-1", parsed.ActionNonce)
	require.Equal(t, types.IMApprovalDecisionReject, parsed.Decision)
	require.Equal(t, "ou_feishu_admin", parsed.ExternalUserID)

	hdrBad := hdr.Clone()
	hdrBad.Set("X-Lark-Signature", strings.Repeat("0", 64))
	_, err = VerifyAndParseApprovalCallback(types.IMApprovalChannelFeishu, &ApprovalCallbackRawRequest{
		Headers: hdrBad,
		Body:    body,
		Now:     now,
	}, ApprovalChannelSecrets{FeishuEncryptKey: encryptKey, FeishuVerificationToken: verifyTok})
	require.ErrorIs(t, err, ErrApprovalCallbackUnauthorized)

	_, err = VerifyAndParseApprovalCallback(types.IMApprovalChannelFeishu, &ApprovalCallbackRawRequest{
		Headers: hdr,
		Body:    body,
		Now:     now,
	}, ApprovalChannelSecrets{})
	require.ErrorIs(t, err, ErrApprovalCallbackUnauthorized)
}

func TestVerifyAndParseWeComApprovalCallback(t *testing.T) {
	now := time.Unix(1735000000, 0).UTC()
	token := "wecom-token-159"
	aesRawKey := "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"
	corpID := "ww-corp-159"

	aesKey, err := base64.StdEncoding.DecodeString(aesRawKey + "=")
	require.NoError(t, err)
	xmlPayload := `<xml><FromUserName><![CDATA[wc-admin]]></FromUserName><Event><![CDATA[template_card_event]]></Event><EventKey><![CDATA[approve:nonce-wc-1]]></EventKey><TaskId><![CDATA[nonce-wc-1]]></TaskId></xml>`

	var buf bytes.Buffer
	buf.WriteString("0123456789abcdef")
	lenBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(lenBytes, uint32(len(xmlPayload)))
	buf.Write(lenBytes)
	buf.WriteString(xmlPayload)
	buf.WriteString(corpID)

	padded := encryptTestPKCS7(buf.Bytes(), 32)
	block, err := aes.NewCipher(aesKey)
	require.NoError(t, err)
	ct := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, aesKey[:aes.BlockSize]).CryptBlocks(ct, padded)
	encB64 := base64.StdEncoding.EncodeToString(ct)

	ts := strconv.FormatInt(now.Unix(), 10)
	nonce := "wc-nonce"
	parts := []string{token, ts, nonce, encB64}
	sort.Strings(parts)
	sh := sha1.New()
	sh.Write([]byte(strings.Join(parts, "")))
	msgSig := hex.EncodeToString(sh.Sum(nil))

	xmlBody := []byte(fmt.Sprintf(`<xml><Encrypt><![CDATA[%s]]></Encrypt></xml>`, encB64))
	query := map[string]string{
		"msg_signature": msgSig,
		"timestamp":     ts,
		"nonce":         nonce,
	}

	parsed, err := VerifyAndParseApprovalCallback(types.IMApprovalChannelWeCom, &ApprovalCallbackRawRequest{
		Query: query,
		Body:  xmlBody,
		Now:   now,
	}, ApprovalChannelSecrets{WeComToken: token, WeComEncodingAESKey: aesRawKey, WeComCorpID: corpID})
	require.NoError(t, err)
	require.Equal(t, "nonce-wc-1", parsed.ActionNonce)
	require.Equal(t, types.IMApprovalDecisionApprove, parsed.Decision)
	require.Equal(t, "wc-admin", parsed.ExternalUserID)

	_, err = VerifyAndParseApprovalCallback(types.IMApprovalChannelWeCom, &ApprovalCallbackRawRequest{
		Query: query,
		Body:  xmlBody,
		Now:   now,
	}, ApprovalChannelSecrets{WeComToken: token, WeComEncodingAESKey: aesRawKey, WeComCorpID: "ww-other"})
	require.ErrorIs(t, err, ErrApprovalCallbackUnauthorized)

	badQuery := map[string]string{
		"msg_signature": strings.Repeat("a", 40),
		"timestamp":     ts,
		"nonce":         nonce,
	}
	_, err = VerifyAndParseApprovalCallback(types.IMApprovalChannelWeCom, &ApprovalCallbackRawRequest{
		Query: badQuery,
		Body:  xmlBody,
		Now:   now,
	}, ApprovalChannelSecrets{WeComToken: token, WeComEncodingAESKey: aesRawKey, WeComCorpID: corpID})
	require.ErrorIs(t, err, ErrApprovalCallbackUnauthorized)
}
