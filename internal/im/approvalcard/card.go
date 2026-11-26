package approvalcard

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

const approvalCallbackMaxSkew = 5 * time.Minute

var (
	ErrApprovalCallbackUnauthorized = errors.New("im approval callback: signature or credentials invalid")
	ErrApprovalCallbackBadRequest   = errors.New("im approval callback: invalid payload")
)

// ApprovalChannelSecrets holds per-channel verification secrets resolved from DB/env.
type ApprovalChannelSecrets struct {
	DingTalkSecret          string
	FeishuEncryptKey        string
	FeishuVerificationToken string
	WeComToken              string
	WeComEncodingAESKey     string
	WeComCorpID             string
}

// ApprovalCallbackRawRequest carries the raw HTTP inputs from POST /api/v1/im/callbacks/:channel/approval.
type ApprovalCallbackRawRequest struct {
	Channel    string
	Headers    http.Header
	Query      map[string]string
	Body       []byte
	Now        time.Time
	HTTPMethod string
}

// ParsedApprovalCallback holds the verified external identity and button decision.
type ParsedApprovalCallback struct {
	Channel        string
	ActionNonce    string
	Decision       string
	ExternalUserID string
	UnionID        string
	IsChallenge    bool
	Challenge      string
}

// BuildApprovalCardPayload builds channel-native interactive approval card JSON
// containing Approve/Reject buttons bound to action_nonce (任务159/A85).
func BuildApprovalCardPayload(spec types.IMApprovalCardSpec) (map[string]any, error) {
	ch := strings.ToLower(strings.TrimSpace(spec.Channel))
	if strings.TrimSpace(spec.ActionNonce) == "" {
		return nil, fmt.Errorf("build approval card: action_nonce is required")
	}
	title := strings.TrimSpace(spec.Title)
	if title == "" {
		title = "待审批事项"
	}
	summary := strings.TrimSpace(spec.Summary)
	applicant := strings.TrimSpace(spec.ApplicantName)

	bodyMD := fmt.Sprintf("### %s\n", title)
	if applicant != "" {
		bodyMD += fmt.Sprintf("- 申请人：%s\n", applicant)
	}
	if summary != "" {
		bodyMD += fmt.Sprintf("- 说明：%s\n", summary)
	}
	if spec.BusinessID != "" {
		bodyMD += fmt.Sprintf("- 申请单号：%s\n", spec.BusinessID)
	}

	approveActionURL := buildCardActionURL(spec.CallbackURL, spec.Channel, spec.ActionNonce, types.IMApprovalDecisionApprove)
	rejectActionURL := buildCardActionURL(spec.CallbackURL, spec.Channel, spec.ActionNonce, types.IMApprovalDecisionReject)

	switch ch {
	case types.IMApprovalChannelDingTalk:
		return map[string]any{
			"msgtype": "actionCard",
			"actionCard": map[string]any{
				"title":          title,
				"text":           bodyMD,
				"btnOrientation": "1",
				"btns": []map[string]any{
					{
						"title":     "通过",
						"actionURL": approveActionURL,
						"params": map[string]any{
							"action_nonce":  spec.ActionNonce,
							"decision":      types.IMApprovalDecisionApprove,
							"approval_type": spec.ApprovalType,
							"business_id":   spec.BusinessID,
						},
					},
					{
						"title":     "驳回",
						"actionURL": rejectActionURL,
						"params": map[string]any{
							"action_nonce":  spec.ActionNonce,
							"decision":      types.IMApprovalDecisionReject,
							"approval_type": spec.ApprovalType,
							"business_id":   spec.BusinessID,
						},
					},
				},
			},
		}, nil

	case types.IMApprovalChannelFeishu:
		return map[string]any{
			"msg_type": "interactive",
			"card": map[string]any{
				"config": map[string]any{
					"wide_screen_mode": true,
				},
				"header": map[string]any{
					"template": "blue",
					"title": map[string]any{
						"tag":     "plain_text",
						"content": title,
					},
				},
				"elements": []map[string]any{
					{
						"tag": "div",
						"text": map[string]any{
							"tag":     "lark_md",
							"content": bodyMD,
						},
					},
					{
						"tag": "action",
						"actions": []map[string]any{
							{
								"tag":  "button",
								"type": "primary",
								"text": map[string]any{"tag": "plain_text", "content": "通过"},
								"value": map[string]any{
									"action_nonce":  spec.ActionNonce,
									"decision":      types.IMApprovalDecisionApprove,
									"approval_type": spec.ApprovalType,
									"business_id":   spec.BusinessID,
								},
							},
							{
								"tag":  "button",
								"type": "danger",
								"text": map[string]any{"tag": "plain_text", "content": "驳回"},
								"value": map[string]any{
									"action_nonce":  spec.ActionNonce,
									"decision":      types.IMApprovalDecisionReject,
									"approval_type": spec.ApprovalType,
									"business_id":   spec.BusinessID,
								},
							},
						},
					},
				},
			},
		}, nil

	case types.IMApprovalChannelWeCom:
		return map[string]any{
			"msgtype": "template_card",
			"template_card": map[string]any{
				"card_type": "button_interaction",
				"main_title": map[string]any{
					"title": title,
					"desc":  applicant,
				},
				"sub_title_text": summary,
				"task_id":        spec.ActionNonce,
				"button_list": []map[string]any{
					{
						"text":  "通过",
						"style": 1,
						"key":   types.IMApprovalDecisionApprove + ":" + spec.ActionNonce,
					},
					{
						"text":  "驳回",
						"style": 3,
						"key":   types.IMApprovalDecisionReject + ":" + spec.ActionNonce,
					},
				},
			},
		}, nil

	default:
		return nil, fmt.Errorf("build approval card: unsupported channel %q", spec.Channel)
	}
}

func buildCardActionURL(baseURL, channel, nonce, decision string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return fmt.Sprintf("/api/v1/im/callbacks/%s/approval?action_nonce=%s&decision=%s", channel, nonce, decision)
	}
	return fmt.Sprintf("%s?action_nonce=%s&decision=%s", base, nonce, decision)
}

// BuildApprovalPlainTextFallback builds a plain-text notification used whenever
// interactive card credentials are absent or card push fails, preserving existing flows.
func BuildApprovalPlainTextFallback(spec types.IMApprovalCardSpec) string {
	parts := []string{
		fmt.Sprintf("【审批通知】%s", strings.TrimSpace(spec.Title)),
	}
	if s := strings.TrimSpace(spec.ApplicantName); s != "" {
		parts = append(parts, "申请人："+s)
	}
	if s := strings.TrimSpace(spec.Summary); s != "" {
		parts = append(parts, "详情："+s)
	}
	if s := strings.TrimSpace(spec.DetailURL); s != "" {
		parts = append(parts, "请前往系统审批："+s)
	}
	return strings.Join(parts, "\n")
}

// VerifyAndParseApprovalCallback performs fail-closed native cryptographic verification
// for DingTalk, Feishu, and WeCom interactive approval callbacks.
// Unconfigured secrets ALWAYS fail closed with ErrApprovalCallbackUnauthorized.
func VerifyAndParseApprovalCallback(
	channel string, req *ApprovalCallbackRawRequest, secrets ApprovalChannelSecrets,
) (*ParsedApprovalCallback, error) {
	if req == nil {
		return nil, ErrApprovalCallbackBadRequest
	}
	ch := strings.ToLower(strings.TrimSpace(channel))
	now := req.Now
	if now.IsZero() {
		now = time.Now()
	}
	switch ch {
	case types.IMApprovalChannelDingTalk:
		return verifyAndParseDingTalkApprovalCallback(req, secrets, now)
	case types.IMApprovalChannelFeishu:
		return verifyAndParseFeishuApprovalCallback(req, secrets, now)
	case types.IMApprovalChannelWeCom:
		return verifyAndParseWeComApprovalCallback(req, secrets, now)
	default:
		return nil, fmt.Errorf("%w: unsupported channel %q", ErrApprovalCallbackBadRequest, channel)
	}
}

func headerOrQuery(req *ApprovalCallbackRawRequest, keys ...string) string {
	for _, k := range keys {
		if req.Headers != nil {
			if v := strings.TrimSpace(req.Headers.Get(k)); v != "" {
				return v
			}
		}
		if req.Query != nil {
			if v := strings.TrimSpace(req.Query[strings.ToLower(k)]); v != "" {
				return v
			}
			if v := strings.TrimSpace(req.Query[k]); v != "" {
				return v
			}
		}
	}
	return ""
}

func parseFlexibleTimestamp(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, errors.New("empty timestamp")
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return time.Time{}, err
	}
	if n >= 1_000_000_000_000 {
		return time.UnixMilli(n), nil
	}
	return time.Unix(n, 0), nil
}

func timestampWithinWindow(ts time.Time, now time.Time) bool {
	diff := now.Sub(ts)
	if diff < 0 {
		diff = -diff
	}
	return diff <= approvalCallbackMaxSkew
}

func verifyAndParseDingTalkApprovalCallback(
	req *ApprovalCallbackRawRequest, secrets ApprovalChannelSecrets, now time.Time,
) (*ParsedApprovalCallback, error) {
	secret := strings.TrimSpace(secrets.DingTalkSecret)
	if secret == "" {
		return nil, ErrApprovalCallbackUnauthorized
	}
	tsStr := headerOrQuery(req, "timestamp", "X-DingTalk-Timestamp")
	sign := headerOrQuery(req, "sign", "X-DingTalk-Sign")
	if tsStr == "" || sign == "" {
		return nil, ErrApprovalCallbackUnauthorized
	}
	ts, err := parseFlexibleTimestamp(tsStr)
	if err != nil || !timestampWithinWindow(ts, now) {
		return nil, ErrApprovalCallbackUnauthorized
	}

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(tsStr + "\n" + secret))
	expectedSign := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(sign), []byte(expectedSign)) != 1 {
		return nil, ErrApprovalCallbackUnauthorized
	}

	if bodySign := headerOrQuery(req, "X-DingTalk-Body-Sign"); bodySign != "" {
		bmac := hmac.New(sha256.New, []byte(secret))
		bmac.Write([]byte(tsStr + "\n"))
		bmac.Write(req.Body)
		expBodySign := base64.StdEncoding.EncodeToString(bmac.Sum(nil))
		if subtle.ConstantTimeCompare([]byte(bodySign), []byte(expBodySign)) != 1 {
			return nil, ErrApprovalCallbackUnauthorized
		}
	}

	return parseJSONApprovalBody(types.IMApprovalChannelDingTalk, req.Body)
}

func verifyAndParseFeishuApprovalCallback(
	req *ApprovalCallbackRawRequest, secrets ApprovalChannelSecrets, now time.Time,
) (*ParsedApprovalCallback, error) {
	encryptKey := strings.TrimSpace(secrets.FeishuEncryptKey)
	verifyToken := strings.TrimSpace(secrets.FeishuVerificationToken)
	if encryptKey == "" && verifyToken == "" {
		return nil, ErrApprovalCallbackUnauthorized
	}

	tsHeader := headerOrQuery(req, "X-Lark-Request-Timestamp", "timestamp")
	nonceHeader := headerOrQuery(req, "X-Lark-Request-Nonce", "nonce")
	sigHeader := headerOrQuery(req, "X-Lark-Signature")

	if encryptKey != "" {
		if tsHeader == "" || nonceHeader == "" || sigHeader == "" {
			return nil, ErrApprovalCallbackUnauthorized
		}
		ts, err := parseFlexibleTimestamp(tsHeader)
		if err != nil || !timestampWithinWindow(ts, now) {
			return nil, ErrApprovalCallbackUnauthorized
		}
		h := sha256.New()
		h.Write([]byte(tsHeader + nonceHeader + encryptKey))
		h.Write(req.Body)
		expected := hex.EncodeToString(h.Sum(nil))
		if subtle.ConstantTimeCompare([]byte(strings.ToLower(sigHeader)), []byte(expected)) != 1 {
			return nil, ErrApprovalCallbackUnauthorized
		}
	}

	raw := req.Body
	var encEnv struct {
		Encrypt string `json:"encrypt"`
	}
	if err := json.Unmarshal(req.Body, &encEnv); err == nil && encEnv.Encrypt != "" {
		if encryptKey == "" {
			return nil, ErrApprovalCallbackUnauthorized
		}
		decrypted, err := decryptFeishuPayload(encryptKey, encEnv.Encrypt)
		if err != nil {
			return nil, ErrApprovalCallbackUnauthorized
		}
		raw = decrypted
	}

	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, ErrApprovalCallbackBadRequest
	}

	if encryptKey == "" {
		tsRaw := tsHeader
		if tsRaw == "" {
			if hdr, ok := doc["header"].(map[string]any); ok {
				tsRaw = fmt.Sprint(hdr["create_time"])
			}
			if tsRaw == "" || tsRaw == "<nil>" {
				tsRaw = fmt.Sprint(doc["timestamp"])
			}
		}
		ts, err := parseFlexibleTimestamp(tsRaw)
		if err != nil || !timestampWithinWindow(ts, now) {
			return nil, ErrApprovalCallbackUnauthorized
		}
	}

	if verifyToken != "" {
		tok := stringField(doc, "token")
		if tok == "" {
			if hdr, ok := doc["header"].(map[string]any); ok {
				tok = stringField(hdr, "token")
			}
		}
		if tok == "" || subtle.ConstantTimeCompare([]byte(tok), []byte(verifyToken)) != 1 {
			return nil, ErrApprovalCallbackUnauthorized
		}
	}

	if challenge := stringField(doc, "challenge"); challenge != "" {
		return &ParsedApprovalCallback{
			Channel:     types.IMApprovalChannelFeishu,
			IsChallenge: true,
			Challenge:   challenge,
		}, nil
	}

	return extractParsedApprovalFromMap(types.IMApprovalChannelFeishu, doc)
}

func decryptFeishuPayload(encryptKey, encrypted string) ([]byte, error) {
	cipherBytes, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		return nil, err
	}
	keyHash := sha256.Sum256([]byte(encryptKey))
	block, err := aes.NewCipher(keyHash[:])
	if err != nil {
		return nil, err
	}
	if len(cipherBytes) < aes.BlockSize || len(cipherBytes)%aes.BlockSize != 0 {
		return nil, errors.New("invalid ciphertext size")
	}
	iv := cipherBytes[:aes.BlockSize]
	ciphertext := make([]byte, len(cipherBytes)-aes.BlockSize)
	copy(ciphertext, cipherBytes[aes.BlockSize:])
	if len(ciphertext) == 0 || len(ciphertext)%aes.BlockSize != 0 {
		return nil, errors.New("invalid ciphertext body")
	}
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(ciphertext, ciphertext)
	return unpadPKCS7(ciphertext, aes.BlockSize)
}

type wecomEncryptedEnvelope struct {
	XMLName xml.Name `xml:"xml"`
	Encrypt string   `xml:"Encrypt"`
}

type wecomDecryptedEventXML struct {
	XMLName      xml.Name `xml:"xml"`
	FromUserName string   `xml:"FromUserName"`
	CreateTime   int64    `xml:"CreateTime"`
	Event        string   `xml:"Event"`
	EventKey     string   `xml:"EventKey"`
	TaskID       string   `xml:"TaskId"`
}

func verifyAndParseWeComApprovalCallback(
	req *ApprovalCallbackRawRequest, secrets ApprovalChannelSecrets, now time.Time,
) (*ParsedApprovalCallback, error) {
	token := strings.TrimSpace(secrets.WeComToken)
	aesKeyRaw := strings.TrimSpace(secrets.WeComEncodingAESKey)
	if token == "" || aesKeyRaw == "" {
		return nil, ErrApprovalCallbackUnauthorized
	}
	msgSig := headerOrQuery(req, "msg_signature", "X-WeCom-Signature")
	tsStr := headerOrQuery(req, "timestamp", "X-WeCom-Timestamp")
	nonceStr := headerOrQuery(req, "nonce", "X-WeCom-Nonce")
	if msgSig == "" || tsStr == "" || nonceStr == "" {
		return nil, ErrApprovalCallbackUnauthorized
	}
	ts, err := parseFlexibleTimestamp(tsStr)
	if err != nil || !timestampWithinWindow(ts, now) {
		return nil, ErrApprovalCallbackUnauthorized
	}

	var encryptStr string
	var xmlEnv wecomEncryptedEnvelope
	if xmlErr := xml.Unmarshal(req.Body, &xmlEnv); xmlErr == nil && strings.TrimSpace(xmlEnv.Encrypt) != "" {
		encryptStr = strings.TrimSpace(xmlEnv.Encrypt)
	} else {
		var jsonEnv struct {
			Encrypt string `json:"encrypt"`
		}
		if jErr := json.Unmarshal(req.Body, &jsonEnv); jErr == nil && strings.TrimSpace(jsonEnv.Encrypt) != "" {
			encryptStr = strings.TrimSpace(jsonEnv.Encrypt)
		}
	}
	if encryptStr == "" {
		return nil, ErrApprovalCallbackUnauthorized
	}

	parts := []string{token, tsStr, nonceStr, encryptStr}
	sort.Strings(parts)
	h := sha1.New()
	h.Write([]byte(strings.Join(parts, "")))
	computedSig := hex.EncodeToString(h.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(strings.ToLower(msgSig)), []byte(computedSig)) != 1 {
		return nil, ErrApprovalCallbackUnauthorized
	}

	aesKey, err := base64.StdEncoding.DecodeString(aesKeyRaw + "=")
	if err != nil || len(aesKey) != 32 {
		return nil, ErrApprovalCallbackUnauthorized
	}
	plaintext, err := decryptWeComPayload(aesKey, encryptStr, strings.TrimSpace(secrets.WeComCorpID))
	if err != nil {
		return nil, ErrApprovalCallbackUnauthorized
	}

	var xmlEv wecomDecryptedEventXML
	if xmlErr := xml.Unmarshal(plaintext, &xmlEv); xmlErr == nil && strings.TrimSpace(xmlEv.FromUserName) != "" {
		nonce, decision := splitWeComDecisionKey(xmlEv.EventKey, xmlEv.TaskID)
		parsed := &ParsedApprovalCallback{
			Channel:        types.IMApprovalChannelWeCom,
			ActionNonce:    nonce,
			Decision:       normalizeApprovalDecision(decision),
			ExternalUserID: strings.TrimSpace(xmlEv.FromUserName),
		}
		if parsed.ActionNonce == "" || parsed.Decision == "" || parsed.ExternalUserID == "" {
			return nil, ErrApprovalCallbackBadRequest
		}
		return parsed, nil
	}

	return parseJSONApprovalBody(types.IMApprovalChannelWeCom, plaintext)
}

func decryptWeComPayload(aesKey []byte, encrypted, expectedCorpID string) ([]byte, error) {
	cipherBytes, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(aesKey)
	if err != nil {
		return nil, err
	}
	if len(cipherBytes) < aes.BlockSize || len(cipherBytes)%aes.BlockSize != 0 {
		return nil, errors.New("invalid ciphertext size")
	}
	iv := aesKey[:aes.BlockSize]
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(cipherBytes, cipherBytes)
	unpadded, err := unpadPKCS7(cipherBytes, 32)
	if err != nil {
		return nil, err
	}
	if len(unpadded) < 20 {
		return nil, errors.New("plaintext too short")
	}
	msgLen := binary.BigEndian.Uint32(unpadded[16:20])
	if uint32(len(unpadded)) < 20+msgLen {
		return nil, errors.New("message length mismatch")
	}
	msgBytes := unpadded[20 : 20+msgLen]
	corpID := string(unpadded[20+msgLen:])
	if expectedCorpID != "" && subtle.ConstantTimeCompare([]byte(corpID), []byte(expectedCorpID)) != 1 {
		return nil, errors.New("corp_id mismatch")
	}
	return msgBytes, nil
}

func unpadPKCS7(data []byte, maxPad int) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("empty plaintext")
	}
	pad := int(data[len(data)-1])
	if pad <= 0 || pad > maxPad || pad > len(data) {
		return nil, errors.New("invalid pkcs7 padding")
	}
	for i := 0; i < pad; i++ {
		if data[len(data)-1-i] != byte(pad) {
			return nil, errors.New("invalid pkcs7 padding byte")
		}
	}
	return data[:len(data)-pad], nil
}

func splitWeComDecisionKey(eventKey, taskID string) (nonce string, decision string) {
	eventKey = strings.TrimSpace(eventKey)
	if idx := strings.IndexByte(eventKey, ':'); idx > 0 {
		decision = eventKey[:idx]
		nonce = eventKey[idx+1:]
	}
	if nonce == "" {
		nonce = strings.TrimSpace(taskID)
	}
	return strings.TrimSpace(nonce), strings.TrimSpace(decision)
}

func parseJSONApprovalBody(channel string, raw []byte) (*ParsedApprovalCallback, error) {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, ErrApprovalCallbackBadRequest
	}
	return extractParsedApprovalFromMap(channel, doc)
}

func extractParsedApprovalFromMap(channel string, doc map[string]any) (*ParsedApprovalCallback, error) {
	nonce := stringField(doc, "action_nonce")
	decision := stringField(doc, "decision")
	extUser := firstNonEmpty(
		stringField(doc, "external_user_id"),
		stringField(doc, "userId"),
		stringField(doc, "user_id"),
		stringField(doc, "senderStaffId"),
		stringField(doc, "open_id"),
	)
	unionID := firstNonEmpty(
		stringField(doc, "union_id"),
		stringField(doc, "unionId"),
	)

	if contentMap, ok := doc["content"].(map[string]any); ok {
		if cardPriv, ok := contentMap["cardPrivateData"].(map[string]any); ok {
			if params, ok := cardPriv["params"].(map[string]any); ok {
				if nonce == "" {
					nonce = stringField(params, "action_nonce")
				}
				if decision == "" {
					decision = stringField(params, "decision")
				}
			}
		}
	}
	if valueMap, ok := doc["value"].(map[string]any); ok {
		if nonce == "" {
			nonce = stringField(valueMap, "action_nonce")
		}
		if decision == "" {
			decision = stringField(valueMap, "decision")
		}
	}
	if actionMap, ok := doc["action"].(map[string]any); ok {
		if valueMap, ok := actionMap["value"].(map[string]any); ok {
			if nonce == "" {
				nonce = stringField(valueMap, "action_nonce")
			}
			if decision == "" {
				decision = stringField(valueMap, "decision")
			}
		}
	}
	if opMap, ok := doc["operator"].(map[string]any); ok {
		if extUser == "" {
			extUser = firstNonEmpty(
				stringField(opMap, "open_id"),
				stringField(opMap, "user_id"),
			)
		}
		if unionID == "" {
			unionID = stringField(opMap, "union_id")
		}
	}
	if evMap, ok := doc["event"].(map[string]any); ok {
		if opMap, ok := evMap["operator"].(map[string]any); ok {
			if extUser == "" {
				extUser = firstNonEmpty(
					stringField(opMap, "open_id"),
					stringField(opMap, "user_id"),
				)
			}
			if unionID == "" {
				unionID = stringField(opMap, "union_id")
			}
		}
		if actMap, ok := evMap["action"].(map[string]any); ok {
			if valMap, ok := actMap["value"].(map[string]any); ok {
				if nonce == "" {
					nonce = stringField(valMap, "action_nonce")
				}
				if decision == "" {
					decision = stringField(valMap, "decision")
				}
			}
		}
	}
	if (nonce == "" || decision == "") && stringField(doc, "event_key") != "" {
		kNonce, kDec := splitWeComDecisionKey(stringField(doc, "event_key"), stringField(doc, "task_id"))
		if nonce == "" {
			nonce = kNonce
		}
		if decision == "" {
			decision = kDec
		}
	}

	decision = normalizeApprovalDecision(decision)
	if strings.TrimSpace(nonce) == "" || decision == "" || (extUser == "" && unionID == "") {
		return nil, ErrApprovalCallbackBadRequest
	}
	return &ParsedApprovalCallback{
		Channel:        channel,
		ActionNonce:    strings.TrimSpace(nonce),
		Decision:       decision,
		ExternalUserID: extUser,
		UnionID:        unionID,
	}, nil
}

func normalizeApprovalDecision(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "approve", "approved", "pass", "agree", "1":
		return types.IMApprovalDecisionApprove
	case "reject", "rejected", "deny", "refuse", "0":
		return types.IMApprovalDecisionReject
	default:
		return ""
	}
}

func stringField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[key]; ok {
		if s, ok := v.(string); ok {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
