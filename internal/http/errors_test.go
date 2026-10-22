package http

import (
	"errors"
	stdhttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/voyavivirel4916/AIOps-Copilot/internal/domain"
)

func TestWriteError(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{
			name: "validation error",
			err: domain.ValidationError{
				Field:   "title",
				Message: "cannot be empty",
			},
			wantStatus: stdhttp.StatusBadRequest,
			wantCode:   "validation_error",
		},
		{
			name:       "not found",
			err:        domain.ErrNotFound,
			wantStatus: stdhttp.StatusNotFound,
			wantCode:   "not_found",
		},
		{
			name:       "conflict",
			err:        domain.ErrConflict,
			wantStatus: stdhttp.StatusConflict,
			wantCode:   "conflict",
		},
		{
			name: "dependency failure",
			err: domain.DependencyError{
				Dependency: "incident repository",
				Err:        errors.New("disk failure"),
			},
			wantStatus: stdhttp.StatusInternalServerError,
			wantCode:   "internal_error",
		},
		{
			name:       "unknown error",
			err:        errors.New("something unexpected"),
			wantStatus: stdhttp.StatusInternalServerError,
			wantCode:   "internal_error",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()

			writeError(rec, tt.err)

			if rec.Code != tt.wantStatus {
				t.Errorf(
					"expected status %d, got %d",
					tt.wantStatus,
					rec.Code,
				)
			}

			if !strings.Contains(rec.Body.String(), tt.wantCode) {
				t.Errorf(
					"expected body to contain %q, got %s",
					tt.wantCode,
					rec.Body.String(),
				)
			}
		})
	}
}

//不能在http响应出内部错误信息测试
func TestWriteErrorDoesNotLeakDependencyDetails(t *testing.T) {
	rec := httptest.NewRecorder()

	err := domain.DependencyError{
		Dependency: "incident repository",
		Err:        errors.New("database password=secret123"),
	}

	writeError(rec, err)

	body := rec.Body.String()

	if strings.Contains(body, "secret123") {
		t.Fatal("response leaked internal error details")
	}
}