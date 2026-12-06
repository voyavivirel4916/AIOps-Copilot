package repository

import (
	"sync"
	"sync/atomic"
	"testing"

	"github.com/voyavivirel4916/AIOps-Copilot/internal/domain"
)

func TestDiagnosisSaveAndUpdate(t *testing.T) {
	// 创建待测的内存仓库和一条初始状态为 pending 的诊断记录。
	repo := NewMemoryDiagnosisRepository()

	d, err := domain.NewDiagnosis("diag-001", "inc-001")
	if err != nil {
		t.Fatal(err)
	}

	// 首次保存后，确认可以按 ID 找回记录且状态未改变。
	if err := repo.Save(d); err != nil {
		t.Fatal(err)
	}

	got, ok, lookupErr := repo.FindByID("diag-001")

	if lookupErr != nil {
		t.Fatal(lookupErr)
	}
	if !ok || got.Status() != domain.DiagnosisPending {
		t.Fatal("expected saved pending diagnosis")
	}

	// 模拟后台执行：将诊断从 pending 推进到 running，再完成并写入结果。
	if !got.Start() || !got.Complete("database connection timeout") {
		t.Fatal("unexpected state transition")
	}

	// 保存状态变更后的副本，验证仓库支持更新已有记录。
	if err := repo.Save(got); err != nil {
		t.Fatal(err)
	}

	// 再次读取，确认完成状态和诊断结果都已更新到仓库。
	updated, ok, lookupErr := repo.FindByID("diag-001")
	if lookupErr != nil {
		t.Fatal(lookupErr)
	}
	if !ok ||
		updated.Status() != domain.DiagnosisCompleted ||
		updated.Result != "database connection timeout" {
		t.Fatalf("unexpected diagnosis: %+v", updated)
	}
}

func TestMemoryDiagnosisRepositoryCreateIfAbsentIsAtomic(t *testing.T) {
	repo := NewMemoryDiagnosisRepository()
	const attempts = 32

	var created atomic.Int32
	var wg sync.WaitGroup
	wg.Add(attempts)

	for i := 0; i < attempts; i++ {
		go func() {
			defer wg.Done()
			d, err := domain.NewDiagnosis("diag-001", "inc-001")
			if err != nil {
				t.Errorf("NewDiagnosis returned error: %v", err)
				return
			}
			ok, err := repo.CreateIfAbsent(d)
			if err != nil {
				t.Errorf("CreateIfAbsent returned error: %v", err)
				return
			}
			if ok {
				created.Add(1)
			}
		}()
	}

	wg.Wait()

	if got := created.Load(); got != 1 {
		t.Fatalf("expected one successful creation, got %d", got)
	}
	if _, exists, err := repo.FindByID("diag-001"); err != nil || !exists {
		t.Fatal("expected diagnosis to be stored")
	}
}
