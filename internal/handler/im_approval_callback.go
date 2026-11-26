package handler

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/im/approvalcard"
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

// HandleApprovalCallback handles POST /api/v1/im/callbacks/:channel/approval.
func (h *IMApprovalCallbackHandler) HandleApprovalCallback(c *gin.Context) {
	if h == nil || h.svc == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"success": false,
			"error":   gin.H{"message": "im approval callback service unavailable"},
		})
		return
	}

	channel := strings.ToLower(strings.TrimSpace(c.Param("channel")))
	bodyBytes, err := io.ReadAll(io.LimitReader(c.Request.Body, maxApprovalCallbackBodyBytes))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"error":   gin.H{"message": "failed to read callback body"},
		})
		return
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
		switch {
		case errors.Is(err, service.ErrApprovalUnauthorized):
			status = http.StatusUnauthorized
		case errors.Is(err, service.ErrApprovalForbidden):
			status = http.StatusForbidden
		case errors.Is(err, service.ErrApprovalCardNotFound):
			status = http.StatusNotFound
		case errors.Is(err, service.ErrApprovalAlreadyConsumed), errors.Is(err, service.ErrApprovalCardExpired):
			status = http.StatusConflict
		case errors.Is(err, service.ErrApprovalBadRequest):
			status = http.StatusBadRequest
		}
		c.JSON(status, gin.H{
			"success": false,
			"error":   gin.H{"message": err.Error()},
		})
		return
	}

	if res != nil && res.Challenge != "" {
		c.JSON(http.StatusOK, gin.H{"challenge": res.Challenge})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}
