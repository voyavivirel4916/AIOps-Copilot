package service

import (
	"context"
	"testing"
	"time"

	"github.com/voyavivirel4916/AIOps-Copilot/internal/diagnostic"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/domain"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/executor"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/repository"
)

type waitingAnalyzer struct{}

func (waitingAnalyzer) Analyze(ctx context.Context, logs string) (diagnostic.Report, error) {
	<-ctx.Done()
	return diagnostic.Report{}, ctx.Err()
}

func TestDiagnosisModelTimeoutIsSavedAsFailed(t *testing.T) {
	incidents := repository.NewMemoryIncidentRepository()
	if err := incidents.Save(domain.Incident{ID: "inc-timeout", ServiceID: "svc-001", Title: "timeout"}); err != nil {
		t.Fatal(err)
	}
	diagnoses := repository.NewMemoryDiagnosisRepository()
	worker := executor.NewDiagnosisExecutor(1, 1)
	defer worker.Stop()
	svc := NewDiagnosisServiceWithAnalyzer(incidents, diagnoses, worker, waitingAnalyzer{})
	svc.analysisTimeout = 20 * time.Millisecond
	if _, err := svc.CreateDiagnosisWithLog("diag-timeout", "inc-timeout", "input log"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		d, found, err := diagnoses.FindByID("diag-timeout")
		if err != nil || !found {
			t.Fatalf("missing diagnosis: found=%t err=%v", found, err)
		}
		if d.Status() == domain.DiagnosisFailed {
			t.Logf("after model deadline: stored status=%s result=%q", d.Status(), d.Result)
			if d.Result != "" {
				t.Fatal("timeout should not save success")
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("task stuck in %s", d.Status())
		}
		time.Sleep(time.Millisecond)
	}
}
