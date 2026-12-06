package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/voyavivirel4916/AIOps-Copilot/internal/domain"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/executor"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/repository"
)

func TestCreateDiagnosisRequiresExistingIncident(t *testing.T) {
	incidentRepo := repository.NewMemoryIncidentRepository()
	diagnosisRepo := repository.NewMemoryDiagnosisRepository()
	exec := executor.NewDiagnosisExecutor(10, 2)
	defer exec.Stop()

	svc := NewDiagnosisService(incidentRepo, diagnosisRepo, exec)

	// 没有保存 inc-001，直接申请诊断。
	_, err := svc.CreateDiagnosis("diag-001", "inc-001")

	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	if _, exists, err := diagnosisRepo.FindByID("diag-001"); err != nil || exists {
		t.Fatal("rejected diagnosis should not be saved")
	}

	// 补上故障事件，再提交同一个诊断申请。
	err = incidentRepo.Save(domain.Incident{
		ID:        "inc-001",
		ServiceID: "svc-001",
		Title:     "database timeout",
	})
	if err != nil {
		t.Fatal(err)
	}

	d, err := svc.CreateDiagnosis("diag-001", "inc-001")
	if err != nil {
		t.Fatal(err)
	}

	_, exists, lookupErr := diagnosisRepo.FindByID(d.ID)

	if lookupErr != nil {
		t.Fatal(lookupErr)
	}
	if !exists {
		t.Fatal("expected diagnosis to be saved")
	}
}

func TestRunDiagnosisSavesResult(t *testing.T) {
	incidentRepo := repository.NewMemoryIncidentRepository()
	diagnosisRepo := repository.NewMemoryDiagnosisRepository()
	exec := executor.NewDiagnosisExecutor(10, 2)
	defer exec.Stop()

	svc := NewDiagnosisService(incidentRepo, diagnosisRepo, exec)

	d, err := domain.NewDiagnosis("diag-001", "inc-001")
	if err != nil {
		t.Fatal(err)
	}
	if err := diagnosisRepo.Save(d); err != nil {
		t.Fatal(err)
	}

	result, err := svc.runDiagnosis(context.Background(), d.ID)
	if err != nil {
		t.Fatal(err)
	}

	saved, exists, lookupErr := diagnosisRepo.FindByID(d.ID)

	if lookupErr != nil {
		t.Fatal(lookupErr)
	}
	if !exists ||
		saved.Status() != domain.DiagnosisCompleted ||
		saved.Result != result {
		t.Fatalf("unexpected saved diagnosis: %+v", saved)
	}
}

func TestCreateDiagnosisMarksFailedWhenExecutorQueueIsFull(t *testing.T) {
	exec := executor.NewDiagnosisExecutor(1, 1)
	started := make(chan struct{})
	release := make(chan struct{})
	defer func() {
		close(release)
		exec.Stop()
	}()

	blockingJob := executor.DiagnosisJob{
		ID: "blocking",
		Run: func(context.Context) (string, error) {
			close(started)
			<-release
			return "", nil
		},
	}
	if err := exec.Submit(context.Background(), blockingJob); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("worker did not start blocking job")
	}

	if err := exec.Submit(context.Background(), executor.DiagnosisJob{
		ID:  "queued",
		Run: func(context.Context) (string, error) { return "", nil },
	}); err != nil {
		t.Fatal(err)
	}

	incidentRepo := repository.NewMemoryIncidentRepository()
	if err := incidentRepo.Save(domain.Incident{
		ID:        "inc-001",
		ServiceID: "svc-001",
		Title:     "database timeout",
	}); err != nil {
		t.Fatal(err)
	}

	diagnosisRepo := repository.NewMemoryDiagnosisRepository()
	svc := NewDiagnosisService(incidentRepo, diagnosisRepo, exec)

	_, err := svc.CreateDiagnosis("diag-001", "inc-001")
	if !errors.Is(err, executor.ErrQueueFull) {
		t.Fatalf("expected ErrQueueFull, got %v", err)
	}

	failed, exists, lookupErr := diagnosisRepo.FindByID("diag-001")

	if lookupErr != nil {
		t.Fatal(lookupErr)
	}
	if !exists || failed.Status() != domain.DiagnosisFailed {
		t.Fatalf("expected rejected diagnosis to be failed, got %+v", failed)
	}
}

func TestCreateDiagnosisRunsAsExecutorJob(t *testing.T) {
	incidentRepo := repository.NewMemoryIncidentRepository()
	if err := incidentRepo.Save(domain.Incident{
		ID:        "inc-001",
		ServiceID: "svc-001",
		Title:     "database timeout",
	}); err != nil {
		t.Fatal(err)
	}

	diagnosisRepo := repository.NewMemoryDiagnosisRepository()
	exec := executor.NewDiagnosisExecutor(10, 1)
	defer exec.Stop()
	svc := NewDiagnosisService(incidentRepo, diagnosisRepo, exec)

	if _, err := svc.CreateDiagnosis("diag-001", "inc-001"); err != nil {
		t.Fatal(err)
	}

	deadline := time.After(time.Second)
	for {
		d, exists, lookupErr := diagnosisRepo.FindByID("diag-001")
		if lookupErr != nil {
			t.Fatal(lookupErr)
		}
		if exists && d.Status() == domain.DiagnosisCompleted {
			if d.Result != "database connection timeout" {
				t.Fatalf("unexpected diagnosis result: %q", d.Result)
			}
			break
		}

		select {
		case <-deadline:
			t.Fatalf("diagnosis job did not complete: %+v", d)
		case <-time.After(time.Millisecond):
		}
	}
}

func TestCreateDiagnosisMarksFailedWhenExecutorIsStopped(t *testing.T) {
	incidentRepo := repository.NewMemoryIncidentRepository()
	if err := incidentRepo.Save(domain.Incident{
		ID:        "inc-001",
		ServiceID: "svc-001",
		Title:     "database timeout",
	}); err != nil {
		t.Fatal(err)
	}

	diagnosisRepo := repository.NewMemoryDiagnosisRepository()
	exec := executor.NewDiagnosisExecutor(1, 1)
	exec.Stop()
	svc := NewDiagnosisService(incidentRepo, diagnosisRepo, exec)

	_, err := svc.CreateDiagnosis("diag-001", "inc-001")
	if !errors.Is(err, executor.ErrExecutorStopped) {
		t.Fatalf("expected ErrExecutorStopped, got %v", err)
	}

	d, exists, lookupErr := diagnosisRepo.FindByID("diag-001")

	if lookupErr != nil {
		t.Fatal(lookupErr)
	}
	if !exists || d.Status() != domain.DiagnosisFailed {
		t.Fatalf("expected rejected diagnosis to be failed, got %+v", d)
	}
}
