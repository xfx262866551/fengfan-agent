package handler

import (
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/gin-gonic/gin"
)

// DingTalkDirectoryWebhookHandler 接收钉钉通讯录事件订阅回调（任务6 增量通道）。
//
// 安全与语义：
//   - 先验签 + 解密（service 层），失败统一 401，不泄露原因；
//   - 事件只作为「该重新对账了」的信号，权限数据始终由对账从钉钉 API 重拉；
//   - 立即返回 success，对账在防抖窗口后异步执行（钉钉超时会重推）。
type DingTalkDirectoryWebhookHandler struct {
	config    *service.DingTalkCallbackConfig
	debouncer *service.DirectorySyncDebouncer
}

// NewDingTalkDirectoryWebhookHandler constructs the handler.
// 未配置回调凭据时 config 为 nil —— 端点返回 404（视为未启用）。
func NewDingTalkDirectoryWebhookHandler(
	config *service.DingTalkCallbackConfig,
	debouncer *service.DirectorySyncDebouncer,
) *DingTalkDirectoryWebhookHandler {
	return &DingTalkDirectoryWebhookHandler{config: config, debouncer: debouncer}
}

// Callback godoc
// @Summary      钉钉通讯录事件订阅回调
// @Description  验签+解密后触发一次目录对账；事件载荷不直接改动权限
// @Tags         企业平台
// @Accept       json
// @Produce      json
// @Success      200 {object} map[string]any
// @Failure      401 {object} map[string]any
// @Router       /dingtalk/directory/callback [post]
func (h *DingTalkDirectoryWebhookHandler) Callback(c *gin.Context) {
	if h.config == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false})
		return
	}
	// 钉钉回调体很小（<8KB）；设上限避免被大体积请求消耗。
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 64<<10))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false})
		return
	}
	querySig := strings.TrimSpace(c.Query("signature"))
	if querySig == "" {
		querySig = strings.TrimSpace(c.Query("msg_signature"))
	}
	queryTS := strings.TrimSpace(c.Query("timestamp"))
	if queryTS == "" {
		queryTS = strings.TrimSpace(c.Query("timeStamp"))
	}
	queryNonce := strings.TrimSpace(c.Query("nonce"))

	now := time.Now()
	_, isCheckURL, err := h.config.VerifyAndDecryptRequest(querySig, queryTS, queryNonce, body, now)
	if err != nil {
		// 不区分"签名错/解密失败/格式错"，避免回调地址被探测。
		c.JSON(http.StatusUnauthorized, gin.H{"success": false})
		return
	}
	if !isCheckURL && h.debouncer != nil {
		h.debouncer.Trigger(c.Request.Context())
	}
	ack, ackErr := h.config.BuildEncryptedAck("success", now)
	if ackErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false})
		return
	}
	// 严格按钉钉事件订阅协议仅返回 4 个字符串键（msg_signature / timeStamp / nonce / encrypt），
	// 防止网关将额外布尔或数值字段按 Map<String,String> 反序列化时报错。
	c.JSON(http.StatusOK, ack)
}
