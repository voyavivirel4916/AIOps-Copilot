package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/voyavivirel4916/AIOps-Copilot/internal/executor"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/repository"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/service"
)

func newBusinessTestRouter(t *testing.T) *gin.Engine {
	t.Helper()

	incidentRepo := repository.NewMemoryIncidentRepository()
	diagnosisRepo := repository.NewMemoryDiagnosisRepository()
	diagnosisExecutor := executor.NewDiagnosisExecutor(10, 1)
	t.Cleanup(diagnosisExecutor.Stop)

	return NewRouter(
		service.NewIncidentService(incidentRepo),
		service.NewDiagnosisService(incidentRepo, diagnosisRepo, diagnosisExecutor),
	)
}

func performJSONRequest(
	router http.Handler,
	method, path, body string,
) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func decodeJSONResponse(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()

	if contentType := rec.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "application/json") {
		t.Fatalf("expected JSON Content-Type, got %q", contentType)
	}

	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("response body is not valid JSON: %v; body: %q", err, rec.Body.String())
	}
	return body
}

func assertResponse(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) map[string]any {
	t.Helper()

	if rec.Code != status {
		t.Fatalf("expected status %d, got %d: %s", status, rec.Code, rec.Body.String())
	}
	body := decodeJSONResponse(t, rec)
	if code != "" && body["code"] != code {
		t.Fatalf("expected response code %q, got %#v", code, body["code"])
	}
	return body
}

func TestBusinessHandlersRejectInvalidJSONAndMissingFields(t *testing.T) {
	router := newBusinessTestRouter(t)
	tests := []struct {
		name string
		path string
		body string
	}{
		{name: "incident invalid JSON", path: "/incidents", body: "{"},
		{name: "incident missing fields", path: "/incidents", body: `{"id":"inc-001"}`},
		{name: "diagnosis invalid JSON", path: "/diagnoses", body: "{"},
		{name: "diagnosis missing fields", path: "/diagnoses", body: `{"id":"diag-001"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := performJSONRequest(router, http.MethodPost, tt.path, tt.body)
			assertResponse(t, rec, http.StatusBadRequest, "invalid_request")
		})
	}
}

func TestBusinessHandlersReturnNotFound(t *testing.T) {
	router := newBusinessTestRouter(t)
	tests := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{
			name:   "diagnosis incident does not exist",
			method: http.MethodPost,
			path:   "/diagnoses",
			body:   `{"id":"diag-001","incident_id":"missing"}`,
		},
		{
			name:   "diagnosis does not exist",
			method: http.MethodGet,
			path:   "/diagnoses/missing",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := performJSONRequest(router, tt.method, tt.path, tt.body)
			assertResponse(t, rec, http.StatusNotFound, "not_found")
		})
	}
}

func TestBusinessHandlersReturnConflictForDuplicateCreation(t *testing.T) {
	router := newBusinessTestRouter(t)
	incidentBody := `{"id":"inc-001","service_id":"svc-001","title":"database timeout"}`
	diagnosisBody := `{"id":"diag-001","incident_id":"inc-001"}`

	assertResponse(t,
		performJSONRequest(router, http.MethodPost, "/incidents", incidentBody),
		http.StatusCreated, "",
	)
	assertResponse(t,
		performJSONRequest(router, http.MethodPost, "/incidents", incidentBody),
		http.StatusConflict, "conflict",
	)
	assertResponse(t,
		performJSONRequest(router, http.MethodPost, "/diagnoses", diagnosisBody),
		http.StatusAccepted, "",
	)
	assertResponse(t,
		performJSONRequest(router, http.MethodPost, "/diagnoses", diagnosisBody),
		http.StatusConflict, "conflict",
	)
}

func TestBusinessHandlersCreateIncidentAndCompleteDiagnosis(t *testing.T) {
	router := newBusinessTestRouter(t)
	incidentRec := performJSONRequest(
		router,
		http.MethodPost,
		"/incidents",
		`{"id":"inc-001","service_id":"svc-001","title":"database timeout"}`,
	)
	incidentBody := assertResponse(t, incidentRec, http.StatusCreated, "")
	if incidentBody["id"] != "inc-001" ||
		incidentBody["service_id"] != "svc-001" ||
		incidentBody["title"] != "database timeout" {
		t.Fatalf("unexpected incident response body: %#v", incidentBody)
	}

	diagnosisRec := performJSONRequest(
		router,
		http.MethodPost,
		"/diagnoses",
		`{"id":"diag-001","incident_id":"inc-001"}`,
	)
	diagnosisBody := assertResponse(t, diagnosisRec, http.StatusAccepted, "")
	if diagnosisBody["id"] != "diag-001" ||
		diagnosisBody["incident_id"] != "inc-001" ||
		diagnosisBody["status"] != "pending" {
		t.Fatalf("unexpected diagnosis acceptance body: %#v", diagnosisBody)
	}

	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	for {
		rec := performJSONRequest(router, http.MethodGet, "/diagnoses/diag-001", "")
		body := assertResponse(t, rec, http.StatusOK, "")
		if body["id"] != "diag-001" || body["incident_id"] != "inc-001" {
			t.Fatalf("unexpected diagnosis response body: %#v", body)
		}
		if body["status"] == "completed" {
			if body["result"] != "database connection timeout" {
				t.Fatalf("unexpected diagnosis result: %#v", body["result"])
			}
			break
		}
		if body["status"] != "pending" && body["status"] != "running" {
			t.Fatalf("unexpected diagnosis status: %#v", body["status"])
		}

		select {
		case <-deadline.C:
			t.Fatalf("diagnosis did not complete; last response: %#v", body)
		default:
			runtime.Gosched()
		}
	}
}

func TestLogDiagnosisRequiresConfiguredAnalyzer(t *testing.T) {
	router := newBusinessTestRouter(t)
	assertResponse(t, performJSONRequest(router, http.MethodPost, "/incidents",
		`{"id":"inc-log","service_id":"svc-001","title":"log check"}`), http.StatusCreated, "")
	response := performJSONRequest(router, http.MethodPost, "/diagnoses",
		`{"id":"diag-log","incident_id":"inc-log","log_text":"connect mysql: i/o timeout"}`)
	assertResponse(t, response, http.StatusInternalServerError, "internal_error")
}
