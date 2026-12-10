package http

import (
	"encoding/json"
	"errors"
	"log"
	stdhttp "net/http"

	"github.com/gin-gonic/gin"

	"github.com/voyavivirel4916/AIOps-Copilot/internal/domain"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/executor"
)

type errorResponse struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeError(w stdhttp.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json")

	var validationErr domain.ValidationError
	var dependencyErr domain.DependencyError

	switch {
	//参数不合法：400
	case errors.As(err, &validationErr):
		writeJSONError(
			w,
			stdhttp.StatusBadRequest,
			"validation_error",
			validationErr.Error(),
		)
		//找不到资源：404
	case errors.Is(err, domain.ErrNotFound):
		writeJSONError(
			w,
			stdhttp.StatusNotFound,
			"not_found",
			"resource not found",
		)
		//资源冲突：409
	case errors.Is(err, domain.ErrConflict):
		writeJSONError(
			w,
			stdhttp.StatusConflict,
			"conflict",
			"resource conflict",
		)
		//外部依赖出错：500
	case errors.As(err, &dependencyErr):
		log.Printf("dependency error: %v", err)
		//日志记录内部错误，响应不暴露 SQL / 堆栈 / API Key
		writeJSONError(
			w,
			stdhttp.StatusInternalServerError,
			"internal_error",
			"internal server error",
		)

	default:
		log.Printf("unexpected error: %v", err)

		writeJSONError(
			w,
			stdhttp.StatusInternalServerError,
			"internal_error",
			"internal server error",
		)
	}
}

func writeJSONError(
	w stdhttp.ResponseWriter,
	status int,
	code string,
	message string,
) {
	w.WriteHeader(status)

	_ = json.NewEncoder(w).Encode(errorResponse{
		Code:    code,
		Message: message,
	})
}

func writeGinError(c *gin.Context, err error) {
	var validationErr domain.ValidationError
	var dependencyErr domain.DependencyError

	switch {
	case errors.Is(err, executor.ErrQueueFull):
		c.Header("Retry-After", "1")
		c.Set("error_code", "queue_full")
		c.JSON(stdhttp.StatusServiceUnavailable, errorResponse{Code: "queue_full", Message: "diagnosis queue is full"})
	case errors.As(err, &validationErr):
		c.Set("error_code", "validation_error")
		c.JSON(
			stdhttp.StatusBadRequest,
			errorResponse{
				Code:    "validation_error",
				Message: validationErr.Error(),
			},
		)

	case errors.Is(err, domain.ErrNotFound):
		c.Set("error_code", "not_found")
		c.JSON(
			stdhttp.StatusNotFound,
			errorResponse{
				Code:    "not_found",
				Message: "resource not found",
			},
		)

	case errors.Is(err, domain.ErrConflict):
		c.Set("error_code", "conflict")
		c.JSON(
			stdhttp.StatusConflict,
			errorResponse{
				Code:    "conflict",
				Message: "resource conflict",
			},
		)

	case errors.As(err, &dependencyErr):
		log.Printf("dependency error: %v", err)
		c.Set("error_code", "internal_error")

		c.JSON(
			stdhttp.StatusInternalServerError,
			errorResponse{
				Code:    "internal_error",
				Message: "internal server error",
			},
		)

	default:
		log.Printf("unexpected error: %v", err)
		c.Set("error_code", "internal_error")

		c.JSON(
			stdhttp.StatusInternalServerError,
			errorResponse{
				Code:    "internal_error",
				Message: "internal server error",
			},
		)
	}
}
