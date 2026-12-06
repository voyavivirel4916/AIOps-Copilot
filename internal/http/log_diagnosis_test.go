package http

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/voyavivirel4916/AIOps-Copilot/internal/diagnostic"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/executor"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/repository"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/service"
)

type testLogAnalyzer func(context.Context, string) (diagnostic.Report, error)

func (f testLogAnalyzer) Analyze(ctx context.Context, logs string) (diagnostic.Report, error) {
	return f(ctx, logs)
}

func TestHTTPLogDiagnosisLifecycle(t *testing.T) {
	cases := []struct {
		name           string
		report         diagnostic.Report
		failure        error
		expectedStatus string
	}{
		{
			name:           "valid report",
			report:         diagnostic.Report{Summary: "连接超时", PossibleCauses: []string{"网络问题"}, Evidence: []string{"i/o timeout"}, NextChecks: []string{"检查连接"}},
			expectedStatus: "completed",
		},
		{
			name:           "insufficient information",
			report:         diagnostic.Report{Summary: "信息不足", PossibleCauses: []string{}, Evidence: []string{"service=order-api"}, NextChecks: []string{"补充日志"}},
			expectedStatus: "completed",
		},
		{
			name:           "upstream failure",
			failure:        errors.New("upstream unavailable"),
			expectedStatus: "failed",
		},
		{
			name:           "invented evidence",
			report:         diagnostic.Report{Summary: "错误推断", PossibleCauses: []string{}, Evidence: []string{"server crashed"}, NextChecks: []string{"检查"}},
			expectedStatus: "failed",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			incidents := repository.NewMemoryIncidentRepository()
			diagnoses := repository.NewMemoryDiagnosisRepository()
			worker := executor.NewDiagnosisExecutor(4, 1)
			defer worker.Stop()
			analyzer := testLogAnalyzer(func(ctx context.Context, logs string) (diagnostic.Report, error) {
				if _, exists := ctx.Deadline(); !exists {
					t.Error("model call has no deadline")
				}
				if logs != "service=order-api i/o timeout" {
					t.Errorf("logs changed: %q", logs)
				}
				return tc.report, tc.failure
			})
			svc := service.NewDiagnosisServiceWithAnalyzer(incidents, diagnoses, worker, analyzer)
			router := NewRouter(service.NewIncidentService(incidents), svc)
			assertResponse(t, performJSONRequest(router, http.MethodPost, "/incidents",
				`{"id":"inc-log","service_id":"svc-001","title":"log check"}`), 201, "")
			assertResponse(t, performJSONRequest(router, http.MethodPost, "/diagnoses",
				`{"id":"diag-empty","incident_id":"inc-log"}`), 400, "")
			assertResponse(t, performJSONRequest(router, http.MethodPost, "/diagnoses",
				`{"id":"diag-log","incident_id":"inc-log","log_text":"service=order-api i/o timeout"}`), 202, "")
			deadline := time.Now().Add(2 * time.Second)
			var response map[string]any
			for {
				response = assertResponse(t, performJSONRequest(router, http.MethodGet, "/diagnoses/diag-log", ""), 200, "")
				if response["status"] == tc.expectedStatus {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("expected %s, got %#v", tc.expectedStatus, response)
				}
				time.Sleep(time.Millisecond)
			}
			t.Logf("GET returned HTTP 200, diagnosis status=%v, report=%v", response["status"], response["report"])
			stored, found, err := diagnoses.FindByID("diag-log")
			if err != nil || !found || stored.LogText != "service=order-api i/o timeout" {
				t.Fatalf("input not retained: %+v found=%t err=%v", stored, found, err)
			}
			if tc.expectedStatus == "completed" {
				report, ok := response["report"].(map[string]any)
				if !ok || report["summary"] != tc.report.Summary {
					t.Fatalf("report missing: %#v", response)
				}
			} else if response["report"] != nil || response["result"] != "" {
				t.Fatalf("failure exposed a success result: %#v", response)
			}
		})
	}
}
