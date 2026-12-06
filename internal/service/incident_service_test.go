package service

import (
	"errors"
	"testing"

	"github.com/voyavivirel4916/AIOps-Copilot/internal/domain"
)

type fakeIncidentRepository struct {
	incidents map[string]domain.Incident
	saveErr   error
	findErr   error
}

func (r *fakeIncidentRepository) Save(
	incident domain.Incident,
) error {
	if r.saveErr != nil {
		return r.saveErr
	}

	r.incidents[incident.ID] = incident
	return nil
}

func (r *fakeIncidentRepository) CreateIfAbsent(
	incident domain.Incident,
) (bool, error) {
	if r.saveErr != nil {
		return false, r.saveErr
	}
	if _, exists := r.incidents[incident.ID]; exists {
		return false, nil
	}

	r.incidents[incident.ID] = incident
	return true, nil
}

func (r *fakeIncidentRepository) FindByID(
	id string,
) (domain.Incident, bool, error) {
	incident, ok := r.incidents[id]
	return incident, ok, r.findErr
}

func TestGetIncidentSuccess(t *testing.T) {
	repo := &fakeIncidentRepository{
		incidents: map[string]domain.Incident{
			"inc-001": {
				ID:        "inc-001",
				ServiceID: "svc-001",
				Title:     "database timeout",
			},
		},
	}

	svc := NewIncidentService(repo)

	incident, err := svc.GetIncident("inc-001")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if incident.ID != "inc-001" {
		t.Errorf("expected inc-001, got %s", incident.ID)
	}
}

// 要找的id为空
func TestGetIncidentEmptyID(t *testing.T) {
	repo := &fakeIncidentRepository{
		incidents: make(map[string]domain.Incident),
	}

	svc := NewIncidentService(repo)

	_, err := svc.GetIncident("")

	if err == nil {
		t.Fatal("expected error, got nil")
	}

	var validationErr domain.ValidationError

	if !errors.As(err, &validationErr) {
		t.Fatalf("expected ValidationError, got %T", err)
	}

	if validationErr.Field != "id" {
		t.Errorf("expected field id, got %s", validationErr.Field)
	}
}

// 要找的incident不能不存在
func TestGetIncidentNotFound(t *testing.T) {
	repo := &fakeIncidentRepository{
		incidents: make(map[string]domain.Incident),
	}

	svc := NewIncidentService(repo)

	_, err := svc.GetIncident("inc-999")

	if err == nil {
		t.Fatal("expected error, got nil")
	}

	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

// 创建成功
func TestCreateIncidentSuccess(t *testing.T) {
	repo := &fakeIncidentRepository{
		incidents: make(map[string]domain.Incident),
	}

	svc := NewIncidentService(repo)

	incident := domain.Incident{
		ID:        "inc-001",
		ServiceID: "svc-001",
		Title:     "database timeout",
	}

	err := svc.CreateIncident(incident)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	saved, ok := repo.incidents["inc-001"]

	if !ok {
		t.Fatal("expected incident to be saved")
	}

	if saved.Title != "database timeout" {
		t.Errorf("unexpected title: %s", saved.Title)
	}
}

// 重复id
func TestCreateIncidentConflict(t *testing.T) {
	repo := &fakeIncidentRepository{
		incidents: map[string]domain.Incident{
			"inc-001": {
				ID:    "inc-001",
				Title: "existing incident",
			},
		},
	}

	svc := NewIncidentService(repo)

	err := svc.CreateIncident(domain.Incident{
		ID:    "inc-001",
		Title: "new incident",
	})

	if err == nil {
		t.Fatal("expected error, got nil")
	}

	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict, got %v", err)
	}
}

// fake的价值，不把数据库搞垮就能测试数据库失败的情况
func TestCreateIncidentDependencyFailure(t *testing.T) {
	repo := &fakeIncidentRepository{
		incidents: make(map[string]domain.Incident),
		saveErr:   errors.New("disk failure"),
	}

	svc := NewIncidentService(repo)

	err := svc.CreateIncident(domain.Incident{
		ID:    "inc-001",
		Title: "database timeout",
	})

	if err == nil {
		t.Fatal("expected error, got nil")
	}

	var dependencyErr domain.DependencyError

	if !errors.As(err, &dependencyErr) {
		t.Fatalf("expected DependencyError, got %T", err)
	}

	if dependencyErr.Dependency != "incident repository" {
		t.Errorf(
			"unexpected dependency: %s",
			dependencyErr.Dependency,
		)
	}
}

func TestCreateIncidentValidation(t *testing.T) {
	tests := []struct {
		name     string
		incident domain.Incident
		field    string
	}{
		{
			name: "empty id",
			incident: domain.Incident{
				ID:    "",
				Title: "database timeout",
			},
			field: "id",
		},
		{
			name: "empty title",
			incident: domain.Incident{
				ID:    "inc-001",
				Title: "",
			},
			field: "title",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeIncidentRepository{
				incidents: make(map[string]domain.Incident),
			}

			svc := NewIncidentService(repo)

			err := svc.CreateIncident(tt.incident)

			if err == nil {
				t.Fatal("expected error, got nil")
			}

			var validationErr domain.ValidationError

			if !errors.As(err, &validationErr) {
				t.Fatalf(
					"expected ValidationError, got %T",
					err,
				)
			}

			if validationErr.Field != tt.field {
				t.Errorf(
					"expected field %s, got %s",
					tt.field,
					validationErr.Field,
				)
			}
		})
	}
}

func TestCreateDiagnosisIncidentLookupFailure(t *testing.T) {
	cause := errors.New("database unavailable")
	svc := NewDiagnosisService(&fakeIncidentRepository{findErr: cause}, nil, nil)
	_, err := svc.CreateDiagnosis("diag-001", "inc-002")
	var dep domain.DependencyError
	if !errors.As(err, &dep) || !errors.Is(err, cause) {
		t.Fatalf("expected repository failure, got %v", err)
	}
}
