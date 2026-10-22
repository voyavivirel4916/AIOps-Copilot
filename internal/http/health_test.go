package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/voyavivirel4916/AIOps-Copilot/internal/executor"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/repository"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/service"
)

func TestHealthRoute(t *testing.T) {
	incidentRepository := repository.NewMemoryIncidentRepository()
	incidentService := service.NewIncidentService(incidentRepository)
	diagnosisRepository := repository.NewMemoryDiagnosisRepository()
	diagnosisExecutor := executor.NewDiagnosisExecutor(10, 2)
	defer diagnosisExecutor.Stop()
	diagnosisService := service.NewDiagnosisService(
		incidentRepository,
		diagnosisRepository,
		diagnosisExecutor,
	)
	router := NewRouter(incidentService, diagnosisService)

	req := httptest.NewRequest(
		http.MethodGet,
		"/health",
		nil,
	)

	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	res := rec.Result()

	if res.StatusCode != http.StatusOK {
		t.Errorf("expected status 200, got %d", res.StatusCode)
	}

	contentType := res.Header.Get("Content-Type")

	if !strings.HasPrefix(contentType, "application/json") {
		t.Errorf(
			"expected Content-Type application/json, got %s",
			contentType,
		)
	}
}
