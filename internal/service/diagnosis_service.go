package service

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/voyavivirel4916/AIOps-Copilot/internal/domain"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/executor"
)

type DiagnosisService struct {
	incidentRepo  domain.IncidentRepository
	diagnosisRepo domain.DiagnosisRepository
	executor      *executor.DiagnosisExecutor
}

func NewDiagnosisService(
	incidentRepo domain.IncidentRepository,
	diagnosisRepo domain.DiagnosisRepository,
	exec *executor.DiagnosisExecutor,
) *DiagnosisService {
	return &DiagnosisService{
		incidentRepo:  incidentRepo,
		diagnosisRepo: diagnosisRepo,
		executor:      exec,
	}
}

func (s *DiagnosisService) CreateDiagnosis(
	id, incidentID string,
) (domain.Diagnosis, error) {
	if id == "" {
		return domain.Diagnosis{}, domain.ValidationError{
			Field:   "id",
			Message: "cannot be empty",
		}
	}
	if incidentID == "" {
		return domain.Diagnosis{}, domain.ValidationError{
			Field:   "incident_id",
			Message: "cannot be empty",
		}
	}

	if _, exists := s.incidentRepo.FindByID(incidentID); !exists {
		return domain.Diagnosis{},
			fmt.Errorf("incident %s: %w", incidentID, domain.ErrNotFound)
	}

	d, err := domain.NewDiagnosis(id, incidentID)
	if err != nil {
		return domain.Diagnosis{}, err
	}

	created, err := s.diagnosisRepo.CreateIfAbsent(d)
	if err != nil {
		return domain.Diagnosis{}, domain.DependencyError{
			Dependency: "diagnosis repository",
			Err:        err,
		}
	}
	if !created {
		return domain.Diagnosis{},
			fmt.Errorf("diagnosis %s: %w", id, domain.ErrConflict)
	}

	job := executor.DiagnosisJob{
		ID: id,
		Run: func(context.Context) (string, error) {
			return s.runDiagnosis(id)
		},
		OnComplete: func(_ string, err error) {
			if err == nil {
				return
			}

			log.Printf("diagnosis %s execution failed: %v", id, err)

			if failErr := s.failDiagnosis(id); failErr != nil {
				log.Printf("failed to mark diagnosis %s as failed: %v", id, failErr)
			}
		},
	}

	if err := s.executor.Submit(context.Background(), job); err != nil {
		submitErr := domain.DependencyError{
			Dependency: "diagnosis executor",
			Err:        err,
		}
		if failErr := s.failDiagnosis(id); failErr != nil {
			return domain.Diagnosis{}, errors.Join(submitErr, failErr)
		}
		return domain.Diagnosis{}, submitErr
	}

	return d, nil
}

func (s *DiagnosisService) GetDiagnosis(
	id string,
) (domain.Diagnosis, error) {
	if id == "" {
		return domain.Diagnosis{}, domain.ValidationError{
			Field:   "id",
			Message: "cannot be empty",
		}
	}

	d, exists := s.diagnosisRepo.FindByID(id)
	if !exists {
		return domain.Diagnosis{},
			fmt.Errorf("diagnosis %s: %w", id, domain.ErrNotFound)
	}

	return d, nil
}

func (s *DiagnosisService) failDiagnosis(id string) error {
	d, exists := s.diagnosisRepo.FindByID(id)
	if !exists {
		return fmt.Errorf("find diagnosis %s to mark failed: %w", id, domain.ErrNotFound)
	}

	if !d.Fail() {
		return fmt.Errorf("cannot mark diagnosis %s as failed: %w", id, domain.ErrConflict)
	}

	if err := s.diagnosisRepo.Save(d); err != nil {
		return domain.DependencyError{
			Dependency: "diagnosis repository",
			Err:        err,
		}
	}

	return nil
}

func (s *DiagnosisService) runDiagnosis(id string) (string, error) {
	d, exists := s.diagnosisRepo.FindByID(id)
	if !exists {
		return "", fmt.Errorf(
			"diagnosis %s: %w", id, domain.ErrNotFound,
		)
	}

	if !d.Start() {
		return "", fmt.Errorf(
			"cannot start diagnosis %s: %w", id, domain.ErrConflict,
		)
	}
	if err := s.diagnosisRepo.Save(d); err != nil {
		return "", domain.DependencyError{
			Dependency: "diagnosis repository",
			Err:        err,
		}
	}

	// 暂时模拟诊断；后面再替换成真正的诊断逻辑。
	result := "database connection timeout"

	if !d.Complete(result) {
		return "", fmt.Errorf(
			"cannot complete diagnosis %s: %w", id, domain.ErrConflict,
		)
	}
	if err := s.diagnosisRepo.Save(d); err != nil {
		return "", domain.DependencyError{
			Dependency: "diagnosis repository",
			Err:        err,
		}
	}

	return result, nil
}
