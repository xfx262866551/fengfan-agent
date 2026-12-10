package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/i18n"
	"github.com/Tencent/WeKnora/internal/logger"
)

// ErrorHandler 是一个处理应用错误的中间件
func ErrorHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		// 处理请求
		c.Next()

		// 检查是否有错误
		if len(c.Errors) > 0 {
			// 获取最后一个错误
			err := c.Errors.Last().Err

			// 检查是否为应用错误
			if appErr, ok := errors.IsAppError(err); ok {
				// ErrInternalServer 的 message 常常是 err.Error() 的直传结果
				// （handler 里有上百处 NewInternalServerError(err.Error())），
				// 里面可能带 SQLSTATE、表名、驱动错误甚至连接串片段。这类信息
				// 只能进服务端日志，不能返回给客户端。Recovery 中间件对 panic
				// 已经是这个口径，这里保持一致。
				if appErr.Code == errors.ErrInternalServer {
					logger.Errorf(c.Request.Context(),
						"[ErrorHandler] internal error on %s %s: %v",
						c.Request.Method, c.Request.URL.Path, appErr.Message)
					c.JSON(appErr.HTTPCode, gin.H{
						"success": false,
						"error": gin.H{
							"code":    appErr.Code,
							"message": i18n.LocalizeErrorMessage(c.Request.Context(), appErr.Code, "服务器内部错误"),
							"details": nil,
						},
					})
					return
				}

				// Localise without mutating the original *AppError.
				localMsg := i18n.LocalizeErrorMessage(
					c.Request.Context(), appErr.Code, appErr.Message,
				)
				c.JSON(appErr.HTTPCode, gin.H{
					"success": false,
					"error": gin.H{
						"code":    appErr.Code,
						"message": localMsg,
						"details": appErr.Details,
					},
				})
				return
			}

			// 处理其他类型的错误
			logger.Errorf(c.Request.Context(),
				"[ErrorHandler] untyped error on %s %s: %v",
				c.Request.Method, c.Request.URL.Path, err)
			c.JSON(http.StatusInternalServerError, gin.H{
				"success": false,
				"error": gin.H{
					"code":    errors.ErrInternalServer,
					"message": i18n.LocalizeErrorMessage(c.Request.Context(), errors.ErrInternalServer, "服务器内部错误"),
				},
			})
		}
	}
}
