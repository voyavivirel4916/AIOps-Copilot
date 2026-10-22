package http

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log"
	"log/slog"
	stdhttp "net/http"
	"time"

	"github.com/gin-gonic/gin"
)

type requestIDContextKey struct{}

// newRequestID 为每个请求生成一个便于日志追踪的唯一标识。
func newRequestID() string {
	bytes := make([]byte, 16)

	if _, err := rand.Read(bytes); err != nil {
		return time.Now().Format("20060102150405.000000000")
	}

	return hex.EncodeToString(bytes)
}

// RequestIDMiddleware 为请求分配 ID，并把它放进 Gin 上下文、
// 标准库请求上下文和响应头，方便后续处理与客户端排查问题。
func RequestIDMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		requestID := newRequestID()

		c.Set("request_id", requestID)

		c.Header(
			"X-Request-ID",
			requestID,
		)

		ctx := context.WithValue(
			c.Request.Context(),
			requestIDContextKey{},
			requestID,
		)

		c.Request = c.Request.WithContext(ctx)

		// 继续执行后续中间件和路由处理函数；它们返回后，本中间件再结束。
		c.Next()
	}
}

// AccessLogMiddleware 在请求处理前后计时，并记录请求和响应的概要信息。
func AccessLogMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()

		// 等下游处理完成后，才能取得最终状态码和完整耗时。
		c.Next()

		duration := time.Since(start)

		requestID, _ := c.Get("request_id")

		slog.Info("http request",
			"request_id", requestID,
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", c.Writer.Status(),
			"latency", duration.String(),
			"error_code", c.GetString("error_code"),
		)
	}
}

// RecoveryMiddleware 捕获下游处理过程中未处理的 panic，避免请求处理协程崩溃，
// 并向客户端返回统一的 500 响应。
func RecoveryMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if recovered := recover(); recovered != nil {
				log.Printf(
					"panic recovered: %v",
					recovered,
				)

				c.Set("error_code", "internal_error")

				// 中止后续处理，并返回通用错误信息，不向客户端暴露内部细节。
				c.AbortWithStatusJSON(
					stdhttp.StatusInternalServerError,
					errorResponse{
						Code:    "internal_error",
						Message: "internal server error",
					},
				)
			}
		}()

		c.Next()
	}
}
