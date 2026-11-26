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

	signDing := func(tsMs int64, sec string, rawBody []byte) (string, string, string) {
		tsStr := strconv.FormatInt(tsMs, 10)
		m := hmac.New(sha256.New, []byte(sec))
		m.Write([]byte(tsStr + "\n" + sec))
		bm := hmac.New(sha256.New, []byte(sec))
		bm.Write([]byte(tsStr + "\n"))
		bm.Write(rawBody)
		return tsStr, base64.StdEncoding.EncodeToString(m.Sum(nil)), base64.StdEncoding.EncodeToString(bm.Sum(nil))
	}

	tsStr, sig, bodySig := signDing(now.UnixMilli(), secret, body)
	hdr := http.Header{}
	hdr.Set("timestamp", tsStr)
	hdr.Set("sign", sig)
	hdr.Set("X-DingTalk-Body-Sign", bodySig)

	parsed, err := VerifyAndParseApprovalCallback(types.IMApprovalChannelDingTalk, &ApprovalCallbackRawRequest{
		Headers: hdr,
		Body:    body,
		Now:     now,
	}, ApprovalChannelSecrets{DingTalkSecret: secret})
	require.NoError(t, err)
	require.Equal(t, "nonce-dt-1", parsed.ActionNonce)
	require.Equal(t, types.IMApprovalDecisionApprove, parsed.Decision)
	require.Equal(t, "dt-admin", parsed.ExternalUserID)

	// Missing X-DingTalk-Body-Sign with valid (timestamp, sign) MUST be rejected with 401
	hdrNoBodySign := http.Header{}
	hdrNoBodySign.Set("timestamp", tsStr)
	hdrNoBodySign.Set("sign", sig)
	_, err = VerifyAndParseApprovalCallback(types.IMApprovalChannelDingTalk, &ApprovalCallbackRawRequest{
		Headers: hdrNoBodySign,
		Body:    body,
		Now:     now,
	}, ApprovalChannelSecrets{DingTalkSecret: secret})
	require.ErrorIs(t, err, ErrApprovalCallbackUnauthorized)

	// Tampered body with valid (timestamp, sign) and old body sign MUST be rejected with 401
	tamperedBody := []byte(`{"external_user_id":"dt-other-admin","action_nonce":"nonce-dt-1","decision":"approve"}`)
	_, err = VerifyAndParseApprovalCallback(types.IMApprovalChannelDingTalk, &ApprovalCallbackRawRequest{
		Headers: hdr,
		Body:    tamperedBody,
		Now:     now,
	}, ApprovalChannelSecrets{DingTalkSecret: secret})
	require.ErrorIs(t, err, ErrApprovalCallbackUnauthorized)

	// Tampered X-DingTalk-Body-Sign MUST be rejected with 401
	hdrBadBodySign := hdr.Clone()
	hdrBadBodySign.Set("X-DingTalk-Body-Sign", "dGFtcGVyZWQtYm9keS1zaWdu")
	_, err = VerifyAndParseApprovalCallback(types.IMApprovalChannelDingTalk, &ApprovalCallbackRawRequest{
		Headers: hdrBadBodySign,
		Body:    body,
		Now:     now,
	}, ApprovalChannelSecrets{DingTalkSecret: secret})
	require.ErrorIs(t, err, ErrApprovalCallbackUnauthorized)

	_, err = VerifyAndParseApprovalCallback(types.IMApprovalChannelDingTalk, &ApprovalCallbackRawRequest{
		Headers: hdr,
		Body:    body,
		Now:     now,
	}, ApprovalChannelSecrets{})
	require.ErrorIs(t, err, ErrApprovalCallbackUnauthorized)

	forgedHdr := http.Header{}
	forgedHdr.Set("timestamp", tsStr)
	forgedHdr.Set("sign", "Zm9yZ2VkLXNpZ25hdHVyZQ==")
	forgedHdr.Set("X-DingTalk-Body-Sign", bodySig)
	_, err = VerifyAndParseApprovalCallback(types.IMApprovalChannelDingTalk, &ApprovalCallbackRawRequest{
		Headers: forgedHdr,
		Body:    body,
		Now:     now,
	}, ApprovalChannelSecrets{DingTalkSecret: secret})
	require.ErrorIs(t, err, ErrApprovalCallbackUnauthorized)

	oldTsStr, oldSig, oldBodySig := signDing(now.Add(-6*time.Minute).UnixMilli(), secret, body)
	oldHdr := http.Header{}
	oldHdr.Set("timestamp", oldTsStr)
	oldHdr.Set("sign", oldSig)
	oldHdr.Set("X-DingTalk-Body-Sign", oldBodySig)
	_, err = VerifyAndParseApprovalCallback(types.IMApprovalChannelDingTalk, &ApprovalCallbackRawRequest{
		Headers: oldHdr,
		Body:    body,
		Now:     now,
	}, ApprovalChannelSecrets{DingTalkSecret: secret})
	require.ErrorIs(t, err, ErrApprovalCallbackUnauthorized)

	// Path A: DingTalk encrypted envelope (msg_signature + AES-CBC + corp_id)
	dtToken := "dt-enc-token"
	dtAESRaw := "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"
	dtCorpID := "ding-corp-159"
	dtAESKey, err := base64.StdEncoding.DecodeString(dtAESRaw + "=")
	require.NoError(t, err)
	var dtBuf bytes.Buffer
	dtBuf.WriteString("0123456789abcdef")
	dtLen := make([]byte, 4)
	binary.BigEndian.PutUint32(dtLen, uint32(len(body)))
	dtBuf.Write(dtLen)
	dtBuf.Write(body)
	dtBuf.WriteString(dtCorpID)
	dtPadded := encryptTestPKCS7(dtBuf.Bytes(), 32)
	dtBlk, err := aes.NewCipher(dtAESKey)
	require.NoError(t, err)
	dtCT := make([]byte, len(dtPadded))
	cipher.NewCBCEncrypter(dtBlk, dtAESKey[:aes.BlockSize]).CryptBlocks(dtCT, dtPadded)
	dtEncB64 := base64.StdEncoding.EncodeToString(dtCT)
	dtTS := strconv.FormatInt(now.Unix(), 10)
	dtNonce := "dt-enc-nonce"
	dtParts := []string{dtToken, dtTS, dtNonce, dtEncB64}
	sort.Strings(dtParts)
	dtSH := sha1.New()
	dtSH.Write([]byte(strings.Join(dtParts, "")))
	dtMsgSig := hex.EncodeToString(dtSH.Sum(nil))
	dtEnvBody, _ := json.Marshal(map[string]string{
		"encrypt":       dtEncB64,
		"msg_signature": dtMsgSig,
		"timeStamp":     dtTS,
		"nonce":         dtNonce,
	})
	dtEncParsed, err := VerifyAndParseApprovalCallback(types.IMApprovalChannelDingTalk, &ApprovalCallbackRawRequest{
		Body: dtEnvBody,
		Now:  now,
	}, ApprovalChannelSecrets{
		DingTalkToken:          dtToken,
		DingTalkEncodingAESKey: dtAESRaw,
		DingTalkCorpID:         dtCorpID,
	})
	require.NoError(t, err)
	require.Equal(t, "nonce-dt-1", dtEncParsed.ActionNonce)

	_, err = VerifyAndParseApprovalCallback(types.IMApprovalChannelDingTalk, &ApprovalCallbackRawRequest{
		Body: dtEnvBody,
		Now:  now,
	}, ApprovalChannelSecrets{
		DingTalkToken:          dtToken,
		DingTalkEncodingAESKey: dtAESRaw,
		DingTalkCorpID:         "ding-other-corp",
	})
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

	// Empty WeComCorpID MUST fail closed with 401
	_, err = VerifyAndParseApprovalCallback(types.IMApprovalChannelWeCom, &ApprovalCallbackRawRequest{
		Query: query,
		Body:  xmlBody,
		Now:   now,
	}, ApprovalChannelSecrets{WeComToken: token, WeComEncodingAESKey: aesRawKey, WeComCorpID: ""})
	require.ErrorIs(t, err, ErrApprovalCallbackUnauthorized)

	// Malicious msgLen = 0xFFFFFFF0 MUST NOT panic (uint32 integer overflow guard)
	var ovBuf bytes.Buffer
	ovBuf.WriteString("0123456789abcdef")
	ovLenBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(ovLenBytes, 0xFFFFFFF0)
	ovBuf.Write(ovLenBytes)
	ovBuf.WriteString("short")
	ovBuf.WriteString(corpID)
	ovPadded := encryptTestPKCS7(ovBuf.Bytes(), 32)
	ovCT := make([]byte, len(ovPadded))
	cipher.NewCBCEncrypter(block, aesKey[:aes.BlockSize]).CryptBlocks(ovCT, ovPadded)
	ovB64 := base64.StdEncoding.EncodeToString(ovCT)
	ovParts := []string{token, ts, nonce, ovB64}
	sort.Strings(ovParts)
	ovSH := sha1.New()
	ovSH.Write([]byte(strings.Join(ovParts, "")))
	ovSig := hex.EncodeToString(ovSH.Sum(nil))
	require.NotPanics(t, func() {
		_, ovErr := VerifyAndParseApprovalCallback(types.IMApprovalChannelWeCom, &ApprovalCallbackRawRequest{
			Query: map[string]string{"msg_signature": ovSig, "timestamp": ts, "nonce": nonce},
			Body:  []byte(fmt.Sprintf(`<xml><Encrypt><![CDATA[%s]]></Encrypt></xml>`, ovB64)),
			Now:   now,
		}, ApprovalChannelSecrets{WeComToken: token, WeComEncodingAESKey: aesRawKey, WeComCorpID: corpID})
		require.ErrorIs(t, ovErr, ErrApprovalCallbackUnauthorized)
	})

	// WeCom GET echostr handshake returns decrypted challenge
	echoChallenge := "wecom-echo-challenge-159"
	var echoBuf bytes.Buffer
	echoBuf.WriteString("0123456789abcdef")
	echoLen := make([]byte, 4)
	binary.BigEndian.PutUint32(echoLen, uint32(len(echoChallenge)))
	echoBuf.Write(echoLen)
	echoBuf.WriteString(echoChallenge)
	echoBuf.WriteString(corpID)
	echoPadded := encryptTestPKCS7(echoBuf.Bytes(), 32)
	echoCT := make([]byte, len(echoPadded))
	cipher.NewCBCEncrypter(block, aesKey[:aes.BlockSize]).CryptBlocks(echoCT, echoPadded)
	echoB64 := base64.StdEncoding.EncodeToString(echoCT)
	echoParts := []string{token, ts, nonce, echoB64}
	sort.Strings(echoParts)
	echoSH := sha1.New()
	echoSH.Write([]byte(strings.Join(echoParts, "")))
	echoSig := hex.EncodeToString(echoSH.Sum(nil))
	echoParsed, err := VerifyAndParseApprovalCallback(types.IMApprovalChannelWeCom, &ApprovalCallbackRawRequest{
		HTTPMethod: http.MethodGet,
		Query: map[string]string{
			"msg_signature": echoSig,
			"timestamp":     ts,
			"nonce":         nonce,
			"echostr":       echoB64,
		},
		Now: now,
	}, ApprovalChannelSecrets{WeComToken: token, WeComEncodingAESKey: aesRawKey, WeComCorpID: corpID})
	require.NoError(t, err)
	require.True(t, echoParsed.IsChallenge)
	require.Equal(t, echoChallenge, echoParsed.Challenge)
}

func TestFeishuNumericTimestampAndMarkdownEscaping(t *testing.T) {
	now := time.Unix(1735000000, 0).UTC()
	verifyTok := "fs-verify-tok"
	body := []byte(fmt.Sprintf(
		`{"token":%q,"timestamp":%d,"operator":{"open_id":"ou_1"},"action":{"value":{"action_nonce":"n1","decision":"approve"}}}`,
		verifyTok, now.Unix(),
	))
	parsed, err := VerifyAndParseApprovalCallback(types.IMApprovalChannelFeishu, &ApprovalCallbackRawRequest{
		Body: body,
		Now:  now,
	}, ApprovalChannelSecrets{FeishuVerificationToken: verifyTok})
	require.NoError(t, err)
	require.Equal(t, "n1", parsed.ActionNonce)

	payload, err := BuildApprovalCardPayload(types.IMApprovalCardSpec{
		ActionNonce:   "n1",
		Channel:       types.IMApprovalChannelFeishu,
		Title:         "标题*[测试]",
		ApplicantName: "张三(研发)\n恶意",
		Summary:       "注入\n- [点击钓鱼](https://evil.test)",
		BusinessID:    "biz_1",
	})
	require.NoError(t, err)
	cardMap := payload["card"].(map[string]any)
	elems := cardMap["elements"].([]map[string]any)
	mdContent := elems[0]["text"].(map[string]any)["content"].(string)
	require.NotContains(t, mdContent, "\n[点击钓鱼]")
	require.Contains(t, mdContent, `\[点击钓鱼\]\(https://evil.test\)`)
	require.Contains(t, mdContent, `标题\*\[测试\]`)
	require.Contains(t, mdContent, `张三\(研发\) 恶意`)
}
