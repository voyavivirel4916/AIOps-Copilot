package repository

import (
	"sync"
	"sync/atomic"
	"testing"

	"github.com/voyavivirel4916/AIOps-Copilot/internal/domain"
)

func TestNewMemoryIncidentRepositoryInitializesData(t *testing.T) {
	repo := NewMemoryIncidentRepository()
	//构造函数有没有真的返回一个 repository 对象
	if repo == nil {
		t.Fatal("expected repository, got nil")
	}
	//repository 里面真正用来存 Incident 的 map 有没有被初始化
	if repo.data == nil {
		t.Fatal("expected data map to be initialized")
	}
}

// 更关心创建之后能否正常save的测试方式，更符合实际项目，不依赖内部实现
func TestNewMemoryIncidentRepositoryCanSave(t *testing.T) {
	repo := NewMemoryIncidentRepository()

	incident := domain.Incident{
		ID: "inc-001",
	}

	err := repo.Save(incident)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestMemoryIncidentRepositorySaveAndFind(t *testing.T) {
	repo := NewMemoryIncidentRepository()

	incident := domain.Incident{
		ID:        "inc-001",
		ServiceID: "svc-001",
		Title:     "database timeout",
	}

	err := repo.Save(incident)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, ok, err := repo.FindByID("inc-001")
	if err != nil {
		t.Fatal(err)
	}

	if !ok {
		t.Fatal("expected incident to exist")
	}

	if got.ID != incident.ID {
		t.Errorf("expected ID %s, got %s", incident.ID, got.ID)
	}
}

func TestMemoryIncidentRepositoryFindMissing(t *testing.T) {
	repo := NewMemoryIncidentRepository()

	_, ok, err := repo.FindByID("missing")
	if err != nil {
		t.Fatal(err)
	}

	if ok {
		t.Fatal("expected incident not to exist")
	}
}

func TestMemoryIncidentRepositoryCreateIfAbsentIsAtomic(t *testing.T) {
	repo := NewMemoryIncidentRepository()
	const attempts = 32

	var created atomic.Int32
	var wg sync.WaitGroup
	wg.Add(attempts)

	for i := 0; i < attempts; i++ {
		go func() {
			defer wg.Done()
			ok, err := repo.CreateIfAbsent(domain.Incident{
				ID:    "inc-001",
				Title: "database timeout",
			})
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
	if _, exists, err := repo.FindByID("inc-001"); err != nil || !exists {
		t.Fatal("expected incident to be stored")
	}
}
