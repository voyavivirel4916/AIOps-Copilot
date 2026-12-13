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

type panicAnalyzer struct{}

func (panicAnalyzer) Analyze(_ context.Context, logs string) (diagnostic.Report, error) {
	if logs == "private input" {
		panic(logs)
	}
	return diagnostic.Report{Summary: "ok", PossibleCauses: []string{}, Evidence: []string{logs}, NextChecks: []string{"check"}}, nil
}

func TestPanicThenSuccessOnSingleWorker(t *testing.T) {
	checkSingleWorker(t, repository.NewMemoryDiagnosisRepository())
}

type panicOnFailureSave struct {
	domain.DiagnosisRepository
	attempts int
}

func (r *panicOnFailureSave) Save(d domain.Diagnosis) error {
	if d.Status() == domain.DiagnosisFailed {
		r.attempts++
		if r.attempts == 1 {
			panic("interrupted failure write")
		}
	}
	return r.DiagnosisRepository.Save(d)
}

func TestOnCompletePanic(t *testing.T) {
	repo := &panicOnFailureSave{DiagnosisRepository: repository.NewMemoryDiagnosisRepository()}
	checkSingleWorker(t, repo)
	if repo.attempts != 2 {
		t.Fatalf("failure writes = %d, want 2", repo.attempts)
	}
}

func checkSingleWorker(t *testing.T, repo domain.DiagnosisRepository) {
	t.Helper()
	incidents := repository.NewMemoryIncidentRepository()
	if err := incidents.Save(domain.Incident{ID: "inc", ServiceID: "svc", Title: "timeout"}); err != nil {
		t.Fatal(err)
	}
	pool := executor.NewDiagnosisExecutor(2, 1)
	defer pool.Stop()
	svc := NewDiagnosisServiceWithAnalyzer(incidents, repo, pool, panicAnalyzer{})
	for _, job := range []struct{ id, input string }{{"first", "private input"}, {"second", "healthy"}} {
		if _, err := svc.CreateDiagnosisWithLog(job.id, "inc", job.input); err != nil {
			t.Fatal(err)
		}
	}
	pool.Stop()
	for id, want := range map[string]domain.DiagnosisStatus{"first": domain.DiagnosisFailed, "second": domain.DiagnosisCompleted} {
		d, found, err := repo.FindByID(id)
		if err != nil || !found || d.Status() != want {
			t.Fatalf("%s status=%s found=%v err=%v", id, d.Status(), found, err)
		}
	}
}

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
