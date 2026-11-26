package handler

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/im/approvalcard"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

const maxApprovalCallbackBodyBytes = 1 << 20 // 1 MiB

// IMApprovalCallbackHandler handles zero-trust interactive approval callbacks
// from DingTalk, Feishu, and WeCom (任务159/A85).
type IMApprovalCallbackHandler struct {
	svc *service.IMApprovalCardService
}

// NewIMApprovalCallbackHandler constructs IMApprovalCallbackHandler.
func NewIMApprovalCallbackHandler(svc *service.IMApprovalCardService) *IMApprovalCallbackHandler {
	return &IMApprovalCallbackHandler{svc: svc}
}

// HandleApprovalCallback handles GET/POST /api/v1/im/callbacks/:channel/approval.
func (h *IMApprovalCallbackHandler) HandleApprovalCallback(c *gin.Context) {
	if h == nil || h.svc == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"success": false,
			"error":   gin.H{"message": "im approval callback service unavailable"},
		})
		return
	}

	channel := strings.ToLower(strings.TrimSpace(c.Param("channel")))
	var bodyBytes []byte
	if c.Request != nil && c.Request.Body != nil {
		var err error
		bodyBytes, err = io.ReadAll(io.LimitReader(c.Request.Body, maxApprovalCallbackBodyBytes+1))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"error":   gin.H{"message": "failed to read callback body"},
			})
			return
		}
		if len(bodyBytes) > maxApprovalCallbackBodyBytes {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{
				"success": false,
				"error":   gin.H{"message": "callback body too large"},
			})
			return
		}
	}

	queryMap := make(map[string]string, len(c.Request.URL.Query()))
	for k, vals := range c.Request.URL.Query() {
		if len(vals) > 0 {
			queryMap[k] = vals[0]
		}
	}

	res, err := h.svc.HandleCallback(c.Request.Context(), channel, &approvalcard.ApprovalCallbackRawRequest{
		Channel:    channel,
		Headers:    c.Request.Header.Clone(),
		Query:      queryMap,
		Body:       bodyBytes,
		Now:        time.Now(),
		HTTPMethod: c.Request.Method,
	})
	if err != nil {
		status := http.StatusInternalServerError
		msg := err.Error()
		switch {
		case errors.Is(err, service.ErrApprovalUnauthorized):
			status = http.StatusUnauthorized
		case errors.Is(err, service.ErrApprovalForbidden):
			status = http.StatusForbidden
		case errors.Is(err, service.ErrApprovalCardNotFound):
			status = http.StatusNotFound
		case errors.Is(err, service.ErrApprovalAlreadyConsumed),
			errors.Is(err, service.ErrApprovalCardExpired),
			errors.Is(err, service.ErrApprovalBusinessConflict):
			status = http.StatusConflict
		case errors.Is(err, service.ErrApprovalBadRequest):
			status = http.StatusBadRequest
		default:
			logger.Errorf(c.Request.Context(), "[im-approval] callback internal error channel=%s err=%v", channel, err)
			msg = "internal server error"
		}
		c.JSON(status, gin.H{
			"success": false,
			"error":   gin.H{"message": msg},
		})
		return
	}

	if res != nil && res.Challenge != "" {
		if channel == types.IMApprovalChannelWeCom && strings.EqualFold(c.Request.Method, http.MethodGet) {
			c.String(http.StatusOK, res.Challenge)
			return
		}
		c.JSON(http.StatusOK, gin.H{"challenge": res.Challenge})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}
