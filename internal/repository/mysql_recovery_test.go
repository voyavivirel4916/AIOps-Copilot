package repository

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/domain"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/executor"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/service"
)

// The child exits abruptly while a real worker is blocked and another job is queued.
func TestMySQLCrashChild(t *testing.T) {
	name := os.Getenv("AIOPS_CRASH_TEST_DATABASE")
	if name == "" {
		t.Skip("subprocess helper")
	}
	if !strings.HasPrefix(name, "aiops_test_") {
		t.Fatal("child requires an isolated test database")
	}
	cfg := mysql.NewConfig()
	cfg.User, cfg.Passwd = "root", os.Getenv("AIOPS_TEST_MYSQL_PASSWORD")
	cfg.Net, cfg.Addr, cfg.DBName = "tcp", "127.0.0.1:3306", name
	cfg.Timeout, cfg.ReadTimeout, cfg.WriteTimeout = 5*time.Second, 5*time.Second, 5*time.Second
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	repo := NewMySQLDiagnosisRepository(db)
	running, err := domain.NewDiagnosis("crash-running", "inc-002")
	if err != nil {
		t.Fatal(err)
	}
	if created, err := repo.CreateIfAbsent(running); err != nil || !created {
		t.Fatalf("create running fixture: created=%t err=%v", created, err)
	}
	worker := executor.NewDiagnosisExecutor(2, 1)
	started := make(chan error, 1)
	blocked := make(chan struct{})
	err = worker.Submit(context.Background(), executor.DiagnosisJob{
		ID: running.ID,
		Run: func(context.Context) (string, error) {
			running.Start()
			err := repo.Save(running)
			started <- err
			if err != nil {
				return "", err
			}
			<-blocked
			return "unreachable result", nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-started:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("worker did not reach running")
	}
	svc := service.NewDiagnosisService(NewMySQLIncidentRepository(db), repo, worker)
	pending, err := svc.CreateDiagnosis("crash-pending", "inc-002")
	if err != nil || pending.Status() != domain.DiagnosisPending {
		t.Fatalf("queue pending job: diagnosis=%+v err=%v", pending, err)
	}
	fmt.Println("child: running job blocked, pending job accepted; exiting without shutdown")
	os.Exit(23)
}

func TestMySQLCrashRecovery(t *testing.T) {
	db := openIncidentTestDB(t)
	var name string
	if err := db.QueryRow("SELECT DATABASE()").Scan(&name); err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, binary, "-test.run=^TestMySQLCrashChild$", "-test.v")
	child.Env = append(os.Environ(), "AIOPS_CRASH_TEST_DATABASE="+name)
	output, err := child.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("child timed out: %s", output)
	}
	if err == nil || child.ProcessState.ExitCode() != 23 {
		t.Fatalf("expected abrupt exit 23: err=%v output=%s", err, output)
	}
	t.Log(strings.TrimSpace(string(output)))
	repo := NewMySQLDiagnosisRepository(db)
	for id, expected := range map[string]domain.DiagnosisStatus{
		"crash-pending": domain.DiagnosisPending,
		"crash-running": domain.DiagnosisRunning,
	} {
		d, found, err := repo.FindByID(id)
		if err != nil || !found || d.Status() != expected {
			t.Fatalf("after crash %s: %+v found=%t err=%v", id, d, found, err)
		}
		t.Logf("after process exit: %s status=%s", id, d.Status())
	}
	failed, err := domain.RestoreDiagnosis("already-failed", "inc-002", domain.DiagnosisFailed, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(failed); err != nil {
		t.Fatal(err)
	}
	count, err := repo.FailInterrupted(ctx)
	// The seed diag-002 is also pending, so three rows need recovery.
	if err != nil || count != 3 {
		t.Fatalf("recovery count=%d expected=3 err=%v", count, err)
	}
	for _, id := range []string{"crash-pending", "crash-running", "diag-002", "already-failed"} {
		d, found, err := repo.FindByID(id)
		if err != nil || !found || d.Status() != domain.DiagnosisFailed {
			t.Fatalf("after recovery %s: %+v found=%t err=%v", id, d, found, err)
		}
	}
	completed, found, err := repo.FindByID("diag-001")
	if err != nil || !found || completed.Status() != domain.DiagnosisCompleted || completed.Result != "database connection timeout" {
		t.Fatalf("completed record changed: %+v found=%t err=%v", completed, found, err)
	}
	count, err = repo.FailInterrupted(ctx)
	if err != nil || count != 0 {
		t.Fatalf("repeated recovery count=%d err=%v", count, err)
	}
	canceled, stop := context.WithCancel(context.Background())
	stop()
	if _, err := repo.FailInterrupted(canceled); err == nil {
		t.Fatal("expected canceled recovery to return an error")
	}
	t.Log("recovery: pending/running -> failed; completed result preserved; repeated recovery changed 0 rows")
}
