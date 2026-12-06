package repository

import (
	"sync"

	"github.com/voyavivirel4916/AIOps-Copilot/internal/domain"
)

type MemoryDiagnosisRepository struct {
	mu   sync.RWMutex
	data map[string]domain.Diagnosis
}

func NewMemoryDiagnosisRepository() *MemoryDiagnosisRepository {
	return &MemoryDiagnosisRepository{
		data: make(map[string]domain.Diagnosis),
	}
}

func (r *MemoryDiagnosisRepository) CreateIfAbsent(
	d domain.Diagnosis,
) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.data[d.ID]; exists {
		return false, nil
	}

	r.data[d.ID] = d
	return true, nil
}

func (r *MemoryDiagnosisRepository) Save(d domain.Diagnosis) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.data[d.ID] = d
	return nil
}

func (r *MemoryDiagnosisRepository) FindByID(
	id string,
) (domain.Diagnosis, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	d, ok := r.data[id]
	return d, ok, nil
}

var _ domain.DiagnosisRepository = (*MemoryDiagnosisRepository)(nil)
