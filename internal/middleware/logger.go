package middleware

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const (
	maxBodySize = 1024 * 10 // 最大记录10KB的body内容
	// bodyTruncatedMarker 是日志里跟在被截断的 body 后面的标记。
	bodyTruncatedMarker = "... [内容过长，已截断]"
)

// replayedBody 把日志窥探消费掉的字节还给 handler，让它读到的 body 与没有这层
// 中间件时完全一致；Close 仍然关闭原始 body，连接得以释放。
type replayedBody struct {
	io.Reader
	io.Closer
}

// loggerResponseBodyWriter 自定义ResponseWriter用于捕获响应内容（用于logger中间件）
type loggerResponseBodyWriter struct {
	gin.ResponseWriter
	body *bytes.Buffer
}

// Write 重写Write方法，同时写入buffer和原始writer
// 限制buffer大小，避免SSE等流式响应导致内存无限增长
func (r loggerResponseBodyWriter) Write(b []byte) (int, error) {
	if r.body.Len() < maxBodySize {
		remaining := maxBodySize - r.body.Len()
		if len(b) <= remaining {
			r.body.Write(b)
		} else {
			r.body.Write(b[:remaining])
		}
	}
	return r.ResponseWriter.Write(b)
}

// sensitiveFieldRegex matches JSON keys whose value must never reach the log.
// $1 captures the original key (with quotes) so the log keeps the field name and
// only the value becomes "***".
//
// The list is deliberately generic *and* denylist-shaped: a key allowlist is the
// wrong shape here because the miss mode is silent credential exfiltration. The
// entries below cover the fields this product actually accepts:
//   - object storage: access_key_id, secret_access_key, secret_id, secret_key,
//     access_key, session_token (COS / TOS / OSS / OBS / S3 / MinIO)
//   - IM channels:  app_secret, app_key, encoding_aes_key, encrypt_key,
//     verification_token, tenant_access_token, bot_token, webhook_secret
//   - generic:      any key ending in _key / _secret / _token / _password
//
// The key part is suffix-shaped, not an exact enumeration. The previous exact
// list silently missed mineru_api_key, corp_secret, hmac_secret, api_token,
// callback_token and generated_password — every one of which the product
// actually accepts. Over-redaction (a cache_key, say) is the acceptable failure
// mode; leaking a credential is not.
//
// Two shapes are deliberately excluded:
//   - "tokens" (max_tokens, total_tokens): the alternative ends at `token` and
//     the pattern then requires a closing quote, so the trailing "s" saves it.
//   - numeric values (max_tokens: 4096): the value pattern requires an opening
//     quote, so bare numbers never match.
var sensitiveFieldRegex = regexp.MustCompile(
	`(?i)("(?:` +
		// Suffix families: any prefix + credential-shaped ending.
		`[a-z0-9_-]*(?:password|passwd)|` +
		`[a-z0-9_-]*secret(?:[_-]?id|[_-]?key|[_-]?access[_-]?key)?|` +
		`[a-z0-9_-]*api[_-]?key|` +
		`[a-z0-9_-]*access[_-]?key(?:[_-]?id)?|` +
		`[a-z0-9_-]*private[_-]?key|` +
		`[a-z0-9_-]*aes[_-]?key|` +
		`[a-z0-9_-]*encrypt[_-]?key|` +
		`[a-z0-9_-]*token|` +
		`[a-z0-9_-]*ticket|` +
		`[a-z0-9_-]*credential(?:s)?|` +
		// Fixed shapes that are not suffix-friendly. webhook_url can carry a
		// bot access_token in its query string, so it is treated as a secret.
		`webhook[_-]?url|pairing[_-]?link|` +
		`authorization(?:[_-]?(?:url|attempt))?|assertion` +
		`)")\s*:\s*"[^"]*"`,
)

// unterminatedSecretRegex catches a sensitive key whose value has no closing
// quote because the 10 KB log cap cut the body mid-value. sanitizeBody runs
// before truncation, but a body can already be shorter than the cap and still
// end mid-value if the client sent a malformed payload; this is the belt to
// that braces.
var unterminatedSecretRegex = regexp.MustCompile(
	`(?i)("(?:[a-z0-9_-]*(?:password|passwd|secret|token|ticket|credential)|` +
		`[a-z0-9_-]*api[_-]?key|[a-z0-9_-]*access[_-]?key(?:[_-]?id)?|` +
		`[a-z0-9_-]*private[_-]?key|webhook[_-]?url)` + `")\s*:\s*"[^"]*$`,
)

// dataURIRegex matches an inline data URI whose payload is base64. Request logs
// are capped at 10KB, and an image upload still fills that cap with file bytes.
var dataURIRegex = regexp.MustCompile(`(?i)\bdata:[^\s"'<>]{0,128};base64,[A-Za-z0-9+/=\r\n]*`)

// sanitizeBody 清理敏感信息，并把 data URI 的 base64 载荷换成长度标记。
func sanitizeBody(body string) string {
	redacted := dataURIRegex.ReplaceAllStringFunc(body, redactDataURI)
	redacted = sensitiveFieldRegex.ReplaceAllString(redacted, `$1:"***"`)
	// Second pass for a value the truncation cut before its closing quote.
	return unterminatedSecretRegex.ReplaceAllStringFunc(redacted, func(m string) string {
		if i := strings.Index(m, ":"); i > 0 {
			return m[:i] + `:"***"`
		}
		return `"***"`
	})
}

func redactDataURI(match string) string {
	marker := ";base64,"
	idx := strings.Index(strings.ToLower(match), marker)
	if idx < 0 {
		return "data:[redacted]"
	}
	payloadLen := len(match) - idx - len(marker)
	return fmt.Sprintf("%s;base64,[redacted %d chars]", match[:idx], payloadLen)
}

var sensitiveQueryFields = map[string]struct{}{
	"access_token":          {},
	"authorization_attempt": {},
	"code":                  {},
	"id_token":              {},
	"refresh_token":         {},
	"state":                 {},
	// ticket is the sandbox terminal's WebSocket handshake credential. A
	// browser cannot set Authorization on an upgrade, so it travels in the
	// query string; anyone holding it for its 2-minute TTL can open a shell
	// in the session's sandbox, which is why it must never reach a log line.
	"ticket": {},
	"token":  {},
}

// sanitizeQuery prevents OAuth authorization codes, CSRF/attempt state, and
// handshake credentials from being copied into access logs. Parsing the query
// also covers repeated and percent-encoded parameters without relying on
// fragile string replacement.
func sanitizeQuery(raw string) string {
	values, err := url.ParseQuery(raw)
	if err != nil {
		return "[invalid query omitted]"
	}
	for key := range values {
		if _, sensitive := sensitiveQueryFields[strings.ToLower(key)]; sensitive {
			values[key] = []string{"***"}
		}
	}
	return values.Encode()
}

// readRequestBody 读取请求体（限制大小用于日志，但把剩余字节原样交还后续handler）
func readRequestBody(c *gin.Context) string {
	if c.Request.Body == nil {
		return ""
	}

	// 检查Content-Type，只记录JSON类型
	contentType := c.GetHeader("Content-Type")
	if !strings.Contains(contentType, "application/json") &&
		!strings.Contains(contentType, "application/x-www-form-urlencoded") &&
		!strings.Contains(contentType, "text/") {
		return "[非文本类型，已跳过]"
	}

	// 重置request body：把已窥探的前缀接回未读取的剩余部分，handler 仍能读到完整
	// 数据，但中间件自身只驻留日志需要的那点字节。
	//
	// 这里原本是无上限的 io.ReadAll(c.Request.Body)。Logger 注册在 Auth 之前
	// （router.go NewRouter），因此对所有请求执行，而任何路由的
	// http.MaxBytesReader（limitJSONBody / limitUploadBody / browserskill 的 4 KiB
	// 授权接口）都是在 handler 里才装上的：body 早已被整体读进内存，那些 cap 只剩
	// 报错的意义，没有限住内存的作用。没有 cap 的路由（对话、检索、IM webhook、
	// MCP 端点）则连上限都不存在。
	bodyBytes, err := io.ReadAll(io.LimitReader(c.Request.Body, maxBodySize+1))
	originalBody := c.Request.Body
	c.Request.Body = &replayedBody{
		Reader: io.MultiReader(bytes.NewReader(bodyBytes), originalBody),
		Closer: originalBody,
	}
	if err != nil {
		return "[读取请求体失败]"
	}

	// 用于日志的body（限制大小）
	truncated := len(bodyBytes) > maxBodySize
	if truncated {
		bodyBytes = bodyBytes[:maxBodySize]
	}

	bodyStr := string(bodyBytes)
	if truncated {
		bodyStr += bodyTruncatedMarker
	}

	return sanitizeBody(bodyStr)
}

// isValidRequestID accepts only 1..128 bytes of safe printable ASCII [A-Za-z0-9._:-].
func isValidRequestID(id string) bool {
	if len(id) < 1 || len(id) > 128 {
		return false
	}
	for i := 0; i < len(id); i++ {
		b := id[i]
		isAlphaNum := (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9')
		if !isAlphaNum && b != '.' && b != '_' && b != ':' && b != '-' {
			return false
		}
	}
	return true
}

// RequestID middleware adds a unique request ID to the context
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		// Get request ID from header or generate a new one
		requestID := c.GetHeader("X-Request-ID")
		if !isValidRequestID(requestID) {
			requestID = uuid.New().String()
		}
		safeRequestID := secutils.SanitizeForLog(requestID)
		// Set request ID in header
		c.Header("X-Request-ID", requestID)

		// Set request ID in context
		c.Set(types.RequestIDContextKey.String(), requestID)

		// Set logger in context
		requestLogger := logger.GetLogger(c)
		requestLogger = requestLogger.WithField("request_id", safeRequestID)
		c.Set(types.LoggerContextKey.String(), requestLogger)

		// Set request ID in the global context for logging
		c.Request = c.Request.WithContext(
			context.WithValue(
				context.WithValue(c.Request.Context(), types.RequestIDContextKey, requestID),
				types.LoggerContextKey, requestLogger,
			),
		)

		c.Next()
	}
}

// skipsBodyLogging reports routes whose bodies carry credentials, page
// content or screenshots. Their access metadata is still logged; their
// bodies are never read or buffered. sanitizeBody is no substitute: it only
// knows fixed key names, and a value containing \" ends its match early.
//
// The credential routes below are listed explicitly because a key allowlist is
// the wrong defense shape here — the miss mode is silent credential
// exfiltration into json-file logs, which then reach whatever ships them.
func skipsBodyLogging(path string) bool {
	return strings.HasPrefix(path, "/api/v1/local-browser/") ||
		path == "/api/v1/me/browser" || strings.HasSuffix(path, "/local-browser") ||
		strings.HasPrefix(path, "/api/v1/agent/secure-forms/") ||
		path == "/api/v1/me/credential-vault" || strings.HasPrefix(path, "/api/v1/me/credential-vault/") ||
		// Object storage endpoints carry access_key_id / secret_access_key /
		// secret_id / secret_key in the body.
		strings.HasPrefix(path, "/api/v1/storage-backends") ||
		// Datasource credentials. Registered routes are SINGULAR
		// (/api/v1/datasource/validate-credentials, /api/v1/datasource/:id/credentials),
		// so a "/datasources" plural prefix never matched. The plain list/read
		// routes must still be logged, so this keys on the credential-bearing
		// suffixes rather than on the segment alone.
		hasPathSegment(path, "datasource") &&
			(strings.Contains(path, "credential") || strings.Contains(path, "/validate")) ||
		// External datasource credentials live under /api/v1/tenants/:id/..., so
		// matching them needs a segment test rather than a prefix.
		strings.Contains(path, "/external-data-sources") ||
		// IM channel secrets: app_secret, encoding_aes_key, verification_token,
		// bot_token, callback_token, callback_secret, webhook_url. The create
		// route is /api/v1/agents/:id/im-channels (no trailing slash), so both a
		// bare prefix and a "/im-channels/" contains-test missed it.
		hasPathSegment(path, "im-channels") ||
		// Tenant API principal HMAC secret.
		strings.HasSuffix(path, "/api-principal-config") ||
		// Parser engine API keys (MinerU / PaddleOCR).
		strings.HasSuffix(path, "/kv/parser-engine-config") ||
		strings.Contains(path, "/system/parser-engines/check") ||
		// Admin-provisioned users: the response carries generated_password.
		strings.HasSuffix(path, "/admin/users/create") ||
		// Department member provisioning returns generated_password too.
		strings.Contains(path, "/departments/") && strings.HasSuffix(path, "/members") ||
		// Model provider credentials.
		strings.HasPrefix(path, "/api/v1/models") && strings.Contains(path, "credential") ||
		// MCP service credentials / OAuth secrets.
		strings.HasPrefix(path, "/api/v1/mcp-services") && strings.Contains(path, "credential") ||
		// Web search provider API keys.
		strings.HasPrefix(path, "/api/v1/web-search") && strings.Contains(path, "credential")
}

// hasPathSegment reports whether any element of the URL path equals segment.
// Route parameters break naive prefix matching: /api/v1/agents/:id/im-channels
// does not start with /api/v1/im-channels, but it does contain the segment.
func hasPathSegment(path, segment string) bool {
	for _, part := range strings.Split(path, "/") {
		if part == segment {
			return true
		}
	}
	return false
}

// Logger middleware logs request details with request ID, input and output
func Logger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		path := c.Request.URL.Path
		raw := c.Request.URL.RawQuery

		isWikiStats := strings.HasPrefix(path, "/api/v1/knowledgebase/") && strings.HasSuffix(path, "/wiki/stats")
		if strings.HasPrefix(path, "/assets/") || isWikiStats {
			c.Next()
			return
		}

		browserTraffic := skipsBodyLogging(path)
		// 读取请求体（在Next之前读取，因为Next会消费body）
		var requestBody string
		if !browserTraffic && (c.Request.Method == "POST" || c.Request.Method == "PUT" || c.Request.Method == "PATCH") {
			requestBody = readRequestBody(c)
		}

		// 创建响应体捕获器
		responseBody := &bytes.Buffer{}
		responseWriter := &loggerResponseBodyWriter{
			ResponseWriter: c.Writer,
			body:           responseBody,
		}
		if !browserTraffic {
			c.Writer = responseWriter
		}

		// Process request
		c.Next()

		// Get request ID from context
		requestID, exists := c.Get(types.RequestIDContextKey.String())
		requestIDStr := "unknown"
		if exists {
			if idStr, ok := requestID.(string); ok && idStr != "" {
				requestIDStr = idStr
			}
		}
		safeRequestID := secutils.SanitizeForLog(requestIDStr)

		// Calculate latency
		latency := time.Since(start)

		// Get client IP and status code
		clientIP := c.ClientIP()
		statusCode := c.Writer.Status()
		method := c.Request.Method

		if raw != "" {
			path = path + "?" + sanitizeQuery(raw)
		}

		// 读取响应体
		responseBodyStr := ""
		if responseBody.Len() > 0 {
			contentType := c.Writer.Header().Get("Content-Type")
			if strings.Contains(contentType, "text/event-stream") {
				responseBodyStr = "[SSE流式响应，已跳过]"
			} else if strings.Contains(contentType, "application/json") ||
				strings.Contains(contentType, "text/") {
				bodyBytes := responseBody.Bytes()
				if len(bodyBytes) >= maxBodySize {
					responseBodyStr = string(bodyBytes[:maxBodySize]) + "... [内容过长，已截断]"
				} else {
					responseBodyStr = string(bodyBytes)
				}
				responseBodyStr = sanitizeBody(responseBodyStr)
			} else {
				responseBodyStr = "[非文本类型，已跳过]"
			}
		}

		// 构建日志消息
		logMsg := logger.GetLogger(c)
		logMsg = logMsg.WithFields(map[string]interface{}{
			"request_id":  safeRequestID,
			"method":      method,
			"path":        secutils.SanitizeForLog(path),
			"status_code": statusCode,
			"size":        c.Writer.Size(),
			"latency":     latency.String(),
			"client_ip":   secutils.SanitizeForLog(clientIP),
		})

		// 添加请求体（如果有）
		if requestBody != "" {
			logMsg = logMsg.WithField("request_body", secutils.SanitizeForLog(requestBody))
		}

		// 添加响应体（如果有）
		if responseBodyStr != "" {
			logMsg = logMsg.WithField("response_body", secutils.SanitizeForLog(responseBodyStr))
		}
		if last := c.Errors.Last(); last != nil && last.Err != nil {
			logMsg = logMsg.WithField("error", secutils.SanitizeForLog(last.Err.Error()))
		}
		switch {
		case statusCode >= 500:
			logMsg.Error()
		case statusCode >= 400:
			logMsg.Warn()
		default:
			logMsg.Info()
		}
	}
}
