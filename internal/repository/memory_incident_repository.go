package repository

import (
	"sync"

	"github.com/voyavivirel4916/AIOps-Copilot/internal/domain"
)

// 自动满足IncidentRepository，隐式实现接口
type MemoryIncidentRepository struct {
	mu   sync.RWMutex
	data map[string]domain.Incident //nil map 可以读，但不能写
	//要真正能写，必须m = make(map[string]int)，可以看下面的构造函数
}

func NewMemoryIncidentRepository() *MemoryIncidentRepository {
	return &MemoryIncidentRepository{
		data: make(map[string]domain.Incident),
	}
}

func (r *MemoryIncidentRepository) CreateIfAbsent(
	incident domain.Incident,
) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.data[incident.ID]; exists {
		return false, nil
	}

	r.data[incident.ID] = incident
	return true, nil
}

func (r *MemoryIncidentRepository) Save(incident domain.Incident) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.data[incident.ID] = incident
	return nil
}

func (r *MemoryIncidentRepository) FindByID(id string) (domain.Incident, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	incident, ok := r.data[id]
	return incident, ok, nil
}

// 验证：请编译器确认 *MemoryIncidentRepository
// 确实实现了 IncidentRepository
var _ domain.IncidentRepository = (*MemoryIncidentRepository)(nil)
